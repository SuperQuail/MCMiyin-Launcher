import { useEffect, useRef, useState } from "react";

import { pendingAvatarIds, pruneAvatars } from "../../api/accountAvatar";
import { MIYIN } from "../../api/art";
import { api } from "../../api/bridge";
import type { Account } from "../../api/types";
import { accountTypeTag } from "../../app/Sidebar";
import { useI18n } from "../../i18n";
import { useAppState } from "../../state/AppState";
import { Button, Field, Sheet } from "../../ui";
import { AuthlibLoginSheet } from "./AuthlibLoginSheet";
import { MicrosoftLoginSheet } from "./MicrosoftLoginSheet";
import "./accounts.css";

/** 正在打开的登录弹窗。 */
type LoginSheet = "microsoft" | "authlib" | null;

/**
 * 账号页（对齐 HMCL `AccountListPage` 的「添加账户」）。
 *
 * 三种登录方式：离线账号（`AddOfflineAccount`）、微软账号（浏览器登录或设备代码）、
 * 外置登录（authlib-injector）。列表里可切换当前账号与删除账号。
 */
export function AccountsView() {
  const app = useAppState();
  const { t } = useI18n();
  const [name, setName] = useState("");
  const [pendingDelete, setPendingDelete] = useState<Account | null>(null);
  const [busy, setBusy] = useState(false);
  const [login, setLogin] = useState<LoginSheet>(null);

  /** 账号 id → 头像 data URL；缺失时渲染首字母。 */
  const [avatars, setAvatars] = useState<Record<string, string>>({});
  /** 已发出请求的账号 id（含在途与已完成），避免重复拉取。 */
  const requested = useRef(new Set<string>());
  /** 组件是否仍然挂载：卸载后忽略迟到的头像结果。 */
  const alive = useRef(true);

  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  useEffect(() => {
    const present = new Set(app.accounts.map((account) => account.id));
    for (const id of [...requested.current]) {
      if (!present.has(id)) requested.current.delete(id);
    }
    setAvatars((current) => pruneAvatars(current, app.accounts));

    for (const id of pendingAvatarIds(app.accounts, avatars, requested.current)) {
      requested.current.add(id);
      void api
        .getAccountAvatar(id)
        .then((src) => {
          if (!alive.current || !src) return;
          setAvatars((current) => ({ ...current, [id]: src }));
        })
        .catch(() => {
          // 离线账号或读取失败时保留首字母兜底，不提示错误
        });
    }
  }, [app.accounts, avatars]);

  const trimmed = name.trim();
  const duplicated = app.accounts.some(
    (account) => account.type === "offline" && account.name.toLowerCase() === trimmed.toLowerCase(),
  );
  /** 名字里出现字母、数字、下划线以外的字符（对齐 HMCL 的用户名建议，不阻止创建）。 */
  const specialChars = trimmed.length > 0 && !/^[A-Za-z0-9_]+$/.test(trimmed);
  const nameHint = duplicated
    ? t("accounts.hint.exists")
    : specialChars
      ? t("accounts.hint.charset")
      : t("accounts.hint.length");

  async function create(): Promise<void> {
    if (!trimmed || duplicated) return;
    setBusy(true);
    await app.addOfflineAccount(trimmed);
    setBusy(false);
    setName("");
  }

  return (
    <div className="page accounts">
      <header className="accounts__head">
        <h2 className="accounts__title">{t("app.view.accounts")}</h2>
        <p className="accounts__sub">{t("accounts.sub")}</p>
      </header>

      <section className="card accounts__new">
        <div className="accounts__row">
          <Field label={t("accounts.new")} hint={nameHint} invalid={duplicated} wide>
            <input
              type="text"
              placeholder="Miyin"
              maxLength={16}
              value={name}
              onChange={(event) => setName(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") void create();
              }}
            />
          </Field>
          <Button
            variant="primary"
            disabled={!trimmed || duplicated || busy}
            loading={busy}
            onClick={() => void create()}
          >
            {t("accounts.create")}
          </Button>
        </div>

        <div className="accounts__row accounts__row--methods">
          <Button variant="tonal" onClick={() => setLogin("microsoft")}>
            {t("accounts.microsoft.title")}
          </Button>
          <Button variant="tonal" onClick={() => setLogin("authlib")}>
            {t("accounts.authlib.title")}
          </Button>
        </div>
      </section>

      {app.accounts.length === 0 ? (
        <div className="empty card">
          <img className="empty__art" src={MIYIN.cry} alt={t("settings.about.artAlt")} />
          <h3 className="empty__title">{t("accounts.empty")}</h3>
          <p className="empty__text">{t("accounts.emptyHint")}</p>
        </div>
      ) : (
        <ul className="accounts__list">
          {app.accounts.map((account) => {
            const selected = account.id === app.settings.selected_account;
            const avatar = avatars[account.id];
            return (
              <li key={account.id} className={"account card" + (selected ? " account--on" : "")}>
                {avatar ? (
                  <img
                    className="account__avatar account__avatar--img"
                    src={avatar}
                    alt=""
                    draggable={false}
                  />
                ) : (
                  <span className="account__avatar">{account.name.slice(0, 1).toUpperCase()}</span>
                )}
                <span className="account__text">
                  <span className="account__name">
                    {account.name}
                    {selected && <span className="tag tag--accent">{t("accounts.current")}</span>}
                    <span className="tag">{accountTypeTag(account.type)}</span>
                  </span>
                  <span className="account__meta">{account.uuid}</span>
                </span>
                <span className="account__actions">
                  <Button
                    variant={selected ? "text" : "tonal"}
                    disabled={selected}
                    onClick={() => void app.selectAccount(account.id)}
                  >
                    {selected ? t("accounts.selected") : t("accounts.switch")}
                  </Button>
                  <Button variant="danger" onClick={() => setPendingDelete(account)}>
                    {t("common.delete")}
                  </Button>
                </span>
              </li>
            );
          })}
        </ul>
      )}

      {login === "microsoft" && <MicrosoftLoginSheet onClose={() => setLogin(null)} />}
      {login === "authlib" && <AuthlibLoginSheet onClose={() => setLogin(null)} />}

      {pendingDelete && (
        <Sheet
          title={t("accounts.deleteTitle")}
          onClose={() => setPendingDelete(null)}
          actions={
            <>
              <Button onClick={() => setPendingDelete(null)}>{t("common.cancel")}</Button>
              <Button
                variant="danger"
                onClick={() => {
                  const target = pendingDelete;
                  setPendingDelete(null);
                  void app.removeAccount(target.id);
                }}
              >
                {t("common.delete")}
              </Button>
            </>
          }
        >
          <p className="sheet__text">
            {t("accounts.deleteConfirm", { name: pendingDelete.name })}
          </p>
        </Sheet>
      )}
    </div>
  );
}
