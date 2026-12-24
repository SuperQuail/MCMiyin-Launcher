import { useCallback, useEffect, useState } from "react";

import type { AuthProfile, AuthServer } from "../../api/types";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Field, Select, Sheet } from "../../ui";

/** 弹窗当前步骤：填写账号密码，或从认证服务器返回的角色里选一个。 */
type Step = "form" | "profiles";

/**
 * 外置登录弹窗（对齐 HMCL `account.create.authlibInjector`）。
 *
 * 认证服务器列表来自 `ListAuthServers`，可在这里添加与删除；所选服务器带
 * `register_url` 时提供注册入口。用户名与密码提交给 `BeginAuthlibLogin`：直接返回
 * 账号即完成登录；返回 `ticket` 与候选角色时切到角色列表，选中后再用
 * `CompleteAuthlibLogin` 收尾。成功后由 AppState 刷新并选中账号、关闭弹窗；
 * 失败时在弹窗内显示原因且不关闭。
 */
export function AuthlibLoginSheet({ onClose }: { onClose: () => void }) {
  const app = useAppState();
  const { t } = useI18n();
  const [servers, setServers] = useState<AuthServer[]>([]);
  const [serverUrl, setServerUrl] = useState("");
  const [loading, setLoading] = useState(false);
  const [addUrl, setAddUrl] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [serverBusy, setServerBusy] = useState(false);
  const [step, setStep] = useState<Step>("form");
  const [ticket, setTicket] = useState("");
  const [profiles, setProfiles] = useState<AuthProfile[]>([]);
  const [profileId, setProfileId] = useState("");

  const load = useCallback(
    async (select?: string) => {
      setLoading(true);
      try {
        const list = await app.listAuthServers();
        setServers(list);
        setServerUrl((current) => {
          const wanted = select ?? current;
          if (wanted && list.some((item) => item.url === wanted)) return wanted;
          return list[0]?.url ?? "";
        });
      } catch (failure) {
        setError(errorText(failure));
      } finally {
        setLoading(false);
      }
    },
    [app],
  );

  useEffect(() => {
    void load();
    // 只在打开时读取一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function addServer(): Promise<void> {
    const target = addUrl.trim();
    if (!target || serverBusy) return;
    setServerBusy(true);
    setError("");
    try {
      const server = await app.addAuthServer(target);
      setAddUrl("");
      await load(server.url);
    } catch (failure) {
      setError(errorText(failure));
    } finally {
      setServerBusy(false);
    }
  }

  async function removeServer(): Promise<void> {
    if (!serverUrl || serverBusy) return;
    setServerBusy(true);
    setError("");
    try {
      await app.removeAuthServer(serverUrl);
      await load("");
    } catch (failure) {
      setError(errorText(failure));
    } finally {
      setServerBusy(false);
    }
  }

  async function submit(): Promise<void> {
    if (busy) return;
    if (!serverUrl) {
      setError(t("accounts.authlib.serverRequired"));
      return;
    }
    if (!username.trim()) {
      setError(t("accounts.authlib.usernameRequired"));
      return;
    }
    if (!password) {
      setError(t("accounts.authlib.passwordRequired"));
      return;
    }
    setBusy(true);
    setError("");
    try {
      const result = await app.beginAuthlibLogin(serverUrl, username.trim(), password);
      if (result.account) {
        onClose();
        return;
      }
      if (result.ticket && result.profiles.length > 0) {
        setTicket(result.ticket);
        setProfiles(result.profiles);
        setProfileId(result.profiles[0].id);
        setStep("profiles");
        return;
      }
      setError(t("accounts.authlib.noProfiles"));
    } catch (failure) {
      setError(errorText(failure));
    } finally {
      setBusy(false);
    }
  }

  async function confirmProfile(): Promise<void> {
    if (busy || !ticket || !profileId) return;
    setBusy(true);
    setError("");
    try {
      await app.completeAuthlibLogin(ticket, profileId);
      onClose();
    } catch (failure) {
      setError(errorText(failure));
    } finally {
      setBusy(false);
    }
  }

  function backToForm(): void {
    setStep("form");
    setTicket("");
    setProfiles([]);
    setProfileId("");
    setError("");
  }

  const registerUrl = servers.find((item) => item.url === serverUrl)?.register_url ?? "";

  const actions =
    step === "profiles" ? (
      <>
        <Button onClick={backToForm}>{t("accounts.authlib.back")}</Button>
        <Button
          variant="primary"
          loading={busy}
          disabled={!profileId}
          onClick={() => void confirmProfile()}
        >
          {t("accounts.authlib.confirmCharacter")}
        </Button>
      </>
    ) : (
      <>
        <Button onClick={onClose}>{t("common.cancel")}</Button>
        <Button variant="primary" loading={busy} onClick={() => void submit()}>
          {t("accounts.authlib.login")}
        </Button>
      </>
    );

  return (
    <Sheet
      className="authlib-sheet"
      title={
        step === "profiles"
          ? t("accounts.authlib.selectCharacter")
          : t("accounts.authlib.title")
      }
      onClose={onClose}
      actions={actions}
    >
      {step === "profiles" ? (
        <div className="authlib-form">
          <ul className="authlib-profiles">
            {profiles.map((profile) => (
              <li key={profile.id}>
                <Button
                  variant={profile.id === profileId ? "primary" : "tonal"}
                  onClick={() => setProfileId(profile.id)}
                >
                  <span className="authlib-profile__name">{profile.name}</span>
                  <span className="authlib-profile__id">{profile.id}</span>
                </Button>
              </li>
            ))}
          </ul>

          {error && <p className="authlib-form__error">{error}</p>}
        </div>
      ) : (
        <div className="authlib-form">
          <div className="authlib-form__row">
            <span className="authlib-form__label">{t("accounts.authlib.server")}</span>
            <div className="authlib-form__control">
              <Select
                value={serverUrl}
                options={servers.map((item) => ({ value: item.url, label: item.name || item.url }))}
                disabled={loading || servers.length === 0}
                ariaLabel={t("accounts.authlib.server")}
                onChange={setServerUrl}
              />
              <Button
                variant="tonal"
                disabled={!serverUrl || serverBusy}
                onClick={() => void removeServer()}
              >
                {t("common.delete")}
              </Button>
            </div>
          </div>

          {registerUrl && (
            <div className="authlib-form__links">
              <Button variant="text" title={registerUrl} onClick={() => void app.openUrl(registerUrl)}>
                {t("accounts.authlib.register")}
              </Button>
            </div>
          )}

          <div className="authlib-form__row">
            <span className="authlib-form__label">{t("accounts.authlib.addServer")}</span>
            <div className="authlib-form__control">
              <Field>
                <input
                  type="text"
                  placeholder="https://example.com/api/yggdrasil"
                  value={addUrl}
                  onChange={(event) => setAddUrl(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === "Enter") void addServer();
                  }}
                />
              </Field>
              <Button variant="tonal" loading={serverBusy} disabled={!addUrl.trim()} onClick={() => void addServer()}>
                {t("common.add")}
              </Button>
            </div>
          </div>

          <Field label={t("accounts.authlib.username")} wide>
            <input
              type="text"
              value={username}
              autoComplete="off"
              onChange={(event) => setUsername(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") void submit();
              }}
            />
          </Field>

          <Field label={t("accounts.authlib.password")} wide>
            <input
              type="password"
              value={password}
              autoComplete="off"
              onChange={(event) => setPassword(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") void submit();
              }}
            />
          </Field>

          {error && <p className="authlib-form__error">{error}</p>}
        </div>
      )}
    </Sheet>
  );
}
