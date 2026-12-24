import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { api } from "../../api/bridge";
import {
  isAuthorizedProgress,
  MICROSOFT_PROFILE_URL,
  MICROSOFT_PURCHASE_URL,
  microsoftQrText,
  microsoftSheetStep,
  microsoftWaitText,
  shortenLink,
} from "../../api/microsoftLogin";
import { qrCodeOf } from "../../api/qr";
import type { MicrosoftLogin, MicrosoftLoginFlow } from "../../api/types";
import { copyText } from "../../app/clipboard";
import { useI18n, type MessageKey } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Progress, Sheet } from "../../ui";

/** 二维码四周的静区（模块数）：留足空白才扫得出来。 */
const QR_QUIET_ZONE = 3;

/**
 * 微软登录弹窗（对齐 HMCL `MicrosoftAccountLoginPane`）。
 *
 * 打开即按默认的浏览器流程调用 `StartMicrosoftLogin("browser")`：展示授权链接、
 * 「打开浏览器」与「复制链接」，并可切换到设备代码流程（二维码 + 用户码）。
 * 后端在授权完成时推送 `auth:microsoft-progress`，最终结果走 `auth:microsoft-login`：
 * 成功时关闭弹窗（账号刷新与选中由 AppState 处理），失败时在弹窗内显示原因并可重试。
 * 切换流程与关闭弹窗都会取消仍在等待的会话。
 */
export function MicrosoftLoginSheet({ onClose }: { onClose: () => void }) {
  const app = useAppState();
  const { t } = useI18n();
  const [flow, setFlow] = useState<MicrosoftLoginFlow>("browser");
  const [login, setLogin] = useState<MicrosoftLogin | null>(null);
  const [error, setError] = useState("");
  const [authorized, setAuthorized] = useState(false);
  const [starting, setStarting] = useState(false);

  /** 会话序号：切换流程后，在途请求的结果不再落地。 */
  const session = useRef(0);
  /** 当前流程：进度事件只接受本流程的（订阅只注册一次，靠 ref 读最新值）。 */
  const flowRef = useRef<MicrosoftLoginFlow>("browser");
  /** 后端是否有一个等待结果的会话（关闭或切换流程时要取消它）。 */
  const pending = useRef(false);

  const run = useCallback(
    async (nextFlow: MicrosoftLoginFlow): Promise<void> => {
      const seq = session.current + 1;
      session.current = seq;
      flowRef.current = nextFlow;
      setFlow(nextFlow);
      setStarting(true);
      setError("");
      setLogin(null);
      setAuthorized(false);
      try {
        if (pending.current) {
          pending.current = false;
          await api.cancelMicrosoftLogin().catch(() => undefined);
        }
        const sessionInfo = await app.startMicrosoftLogin(nextFlow);
        if (seq !== session.current) {
          // 已经切到别的流程或关掉弹窗：丢弃这次会话
          void api.cancelMicrosoftLogin().catch(() => undefined);
          return;
        }
        pending.current = true;
        setLogin(sessionInfo);
      } catch (failure) {
        if (seq === session.current) {
          pending.current = false;
          setError(errorText(failure));
        }
      } finally {
        if (seq === session.current) setStarting(false);
      }
    },
    [app],
  );

  useEffect(() => {
    const offLogin = api.onMicrosoftLogin((event) => {
      pending.current = false;
      if (event.ok) {
        onClose();
        return;
      }
      setStarting(false);
      setError(event.error || t("accounts.microsoft.failed"));
    });
    const offProgress = api.onMicrosoftProgress((event) => {
      if (!isAuthorizedProgress(event, flowRef.current)) return;
      setAuthorized(true);
    });
    void run("browser");
    return () => {
      offLogin();
      offProgress();
      session.current += 1;
      if (!pending.current) return;
      pending.current = false;
      void api.cancelMicrosoftLogin().catch(() => undefined);
    };
    // 会话只在打开弹窗时启动一次；`onClose` 与 `t` 在回调里读取，不需要重新订阅
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const copy = useCallback(
    async (text: string, done: MessageKey): Promise<void> => {
      const ok = await copyText(text);
      app.notify(ok ? "info" : "error", ok ? t(done) : t("notify.copyFailed"));
    },
    [app, t],
  );

  const step = microsoftSheetStep({ flow, login, authorized, error });
  const qr = useMemo(() => {
    if (step !== "device" || !login) return null;
    return qrCodeOf(microsoftQrText(login));
  }, [step, login]);

  const actions = (
    <>
      <Button variant="text" onClick={onClose}>
        {t("common.close")}
      </Button>
      {step === "error" && (
        <Button variant="primary" loading={starting} onClick={() => void run(flow)}>
          {t("common.retry")}
        </Button>
      )}
      {step === "browser" && login && (
        <>
          <Button variant="tonal" onClick={() => void copy(login.url, "accounts.microsoft.linkCopied")}>
            {t("accounts.microsoft.copyLink")}
          </Button>
          <Button variant="primary" onClick={() => void app.openUrl(login.url)}>
            {t("accounts.microsoft.openBrowser")}
          </Button>
        </>
      )}
      {step === "device" && login?.user_code && (
        <Button
          variant="tonal"
          onClick={() => void copy(login.user_code ?? "", "accounts.microsoft.codeCopied")}
        >
          {t("accounts.microsoft.copyCode")}
        </Button>
      )}
    </>
  );

  return (
    <Sheet className="mslogin-sheet" title={t("accounts.microsoft.title")} onClose={onClose} actions={actions}>
      {step === "error" ? (
        <p className="mslogin__error">{error}</p>
      ) : step === "authorized" ? (
        <>
          <p className="mslogin__hint">{t("accounts.microsoft.authorized")}</p>
          <div className="mslogin__wait">
            <Progress value={null} />
          </div>
        </>
      ) : step === "browser" && login ? (
        <>
          <p className="mslogin__hint">{t("accounts.microsoft.browserHint")}</p>
          <p className="mslogin__link" title={login.url}>
            {shortenLink(login.url)}
          </p>
          <div className="mslogin__wait">
            <Progress value={null} />
          </div>
          <p className="mslogin__status">{microsoftWaitText("browser")}</p>
        </>
      ) : step === "device" && login ? (
        <div className="mslogin__device">
          <div className="mslogin__qr">
            {qr && (
              <svg
                className="mslogin__qr-code"
                viewBox={`${-QR_QUIET_ZONE} ${-QR_QUIET_ZONE} ${qr.size + QR_QUIET_ZONE * 2} ${qr.size + QR_QUIET_ZONE * 2}`}
                role="img"
                aria-label={t("accounts.microsoft.qrAlt")}
              >
                <path d={qr.path} />
              </svg>
            )}
          </div>
          <div className="mslogin__device-text">
            <p className="mslogin__hint">
              {t("accounts.microsoft.deviceHintPrefix")}
              <Button
                variant="text"
                title={login.verification_uri ?? login.url}
                onClick={() => void app.openUrl(login.verification_uri ?? login.url)}
              >
                {login.verification_uri ?? login.url}
              </Button>
              {t("accounts.microsoft.deviceHintSuffix")}
            </p>
            <p className="mslogin__code" title={login.user_code}>
              {login.user_code}
            </p>
            <p className="mslogin__status">{microsoftWaitText("device")}</p>
          </div>
        </div>
      ) : (
        <>
          <p className="mslogin__hint">{t("accounts.microsoft.starting")}</p>
          <div className="mslogin__wait">
            <Progress value={null} />
          </div>
        </>
      )}

      <div className="mslogin__links">
        {(step === "loading" || step === "browser") && (
          <Button variant="text" onClick={() => void run("device")}>
            {t("accounts.microsoft.useDevice")}
          </Button>
        )}
        {step === "device" && (
          <Button variant="text" onClick={() => void run("browser")}>
            {t("accounts.microsoft.useBrowser")}
          </Button>
        )}
        <Button variant="text" onClick={() => void app.openUrl(MICROSOFT_PROFILE_URL)}>
          {t("accounts.microsoft.profile")}
        </Button>
        <Button variant="text" onClick={() => void app.openUrl(MICROSOFT_PURCHASE_URL)}>
          {t("accounts.microsoft.purchase")}
        </Button>
      </div>
    </Sheet>
  );
}
