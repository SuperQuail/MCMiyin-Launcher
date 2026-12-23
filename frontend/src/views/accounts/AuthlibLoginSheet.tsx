import { useCallback, useEffect, useState } from "react";

import type { AuthServer } from "../../api/types";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Field, Select, Sheet } from "../../ui";

/**
 * 外置登录弹窗（对齐 HMCL `account.create.authlibInjector`）。
 *
 * 认证服务器列表来自 `ListAuthServers`，可在这里添加与删除；用户名与密码提交给
 * `AddAuthlibAccount`。成功后由 AppState 刷新并选中账号、关闭弹窗；失败时在弹窗内
 * 显示原因且不关闭。
 */
export function AuthlibLoginSheet({ onClose }: { onClose: () => void }) {
  const app = useAppState();
  const [servers, setServers] = useState<AuthServer[]>([]);
  const [serverUrl, setServerUrl] = useState("");
  const [loading, setLoading] = useState(false);
  const [addUrl, setAddUrl] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [serverBusy, setServerBusy] = useState(false);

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
      setError("请选择认证服务器");
      return;
    }
    if (!username.trim()) {
      setError("请输入用户名");
      return;
    }
    if (!password) {
      setError("请输入密码");
      return;
    }
    setBusy(true);
    setError("");
    try {
      await app.addAuthlibAccount(serverUrl, username.trim(), password);
      onClose();
    } catch (failure) {
      setError(errorText(failure));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Sheet
      className="authlib-sheet"
      title="外置登录"
      onClose={onClose}
      actions={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" loading={busy} onClick={() => void submit()}>
            登录
          </Button>
        </>
      }
    >
      <div className="authlib-form">
        <div className="authlib-form__row">
          <span className="authlib-form__label">认证服务器</span>
          <div className="authlib-form__control">
            <Select
              value={serverUrl}
              options={servers.map((item) => ({ value: item.url, label: item.name || item.url }))}
              disabled={loading || servers.length === 0}
              ariaLabel="认证服务器"
              onChange={setServerUrl}
            />
            <Button
              variant="tonal"
              disabled={!serverUrl || serverBusy}
              onClick={() => void removeServer()}
            >
              删除
            </Button>
          </div>
        </div>

        <div className="authlib-form__row">
          <span className="authlib-form__label">添加服务器</span>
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
              添加
            </Button>
          </div>
        </div>

        <Field label="用户名" wide>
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

        <Field label="密码" wide>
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
    </Sheet>
  );
}
