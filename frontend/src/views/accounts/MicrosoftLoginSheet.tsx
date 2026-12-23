import { useCallback, useEffect, useRef, useState } from "react";

import { api } from "../../api/bridge";
import type { MicrosoftLogin } from "../../api/types";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Progress, Sheet } from "../../ui";

/**
 * 微软设备码登录弹窗（对齐 HMCL `account.methods.microsoft.methods.device`）。
 *
 * 打开时调用 `StartMicrosoftLogin` 取验证码与登录页面地址；用户在浏览器里输入验证码后，
 * 后端轮询到结果会推送 `auth:microsoft-login`。成功时关闭弹窗（账号刷新与选中由 AppState
 * 处理），失败时在弹窗里显示原因并可重试。关闭弹窗会取消仍在等待的会话。
 */
export function MicrosoftLoginSheet({ onClose }: { onClose: () => void }) {
  const app = useAppState();
  const [login, setLogin] = useState<MicrosoftLogin | null>(null);
  const [error, setError] = useState("");
  const [starting, setStarting] = useState(false);
  /** 会话仍在等待后端结果：关闭弹窗时要取消它。 */
  const pending = useRef(false);

  const start = useCallback(async () => {
    setStarting(true);
    setError("");
    setLogin(null);
    try {
      const next = await app.startMicrosoftLogin();
      pending.current = true;
      setLogin(next);
    } catch (failure) {
      pending.current = false;
      setError(errorText(failure));
    } finally {
      setStarting(false);
    }
  }, [app]);

  useEffect(() => {
    void start();
    const off = api.onMicrosoftLogin((event) => {
      pending.current = false;
      if (event.ok) {
        onClose();
        return;
      }
      setError(event.error || "登录失败");
    });
    return () => {
      off();
      if (!pending.current) return;
      pending.current = false;
      void api.cancelMicrosoftLogin().catch(() => undefined);
    };
    // 只在打开时启动一次会话
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <Sheet
      className="mslogin-sheet"
      title="微软登录"
      onClose={onClose}
      actions={
        <>
          {error && (
            <Button variant="tonal" loading={starting} onClick={() => void start()}>
              重试
            </Button>
          )}
          <Button variant="primary" onClick={onClose}>
            关闭
          </Button>
        </>
      }
    >
      {error ? (
        <>
          <p className="mslogin__error">{error}</p>
          <p className="mslogin__hint">可在「启动器设置 → 账号」中配置微软登录客户端 ID。</p>
        </>
      ) : starting && !login ? (
        <div className="mslogin__wait">
          <Progress value={null} />
        </div>
      ) : login ? (
        <>
          <p className="mslogin__hint">在浏览器中打开登录页面并输入以下验证码。</p>
          <p className="mslogin__code" title={login.user_code}>
            {login.user_code}
          </p>
          <p className="mslogin__uri" title={login.verification_uri}>
            {login.verification_uri}
          </p>
          <div className="mslogin__wait">
            <Progress value={null} />
          </div>
          <p className="mslogin__status">等待浏览器完成登录…</p>
          <div className="mslogin__actions">
            <Button variant="tonal" onClick={() => void app.openUrl(login.verification_uri)}>
              打开登录页面
            </Button>
          </div>
        </>
      ) : (
        <div className="mslogin__wait">
          <Progress value={null} />
        </div>
      )}
    </Sheet>
  );
}
