import { useState } from "react";

import { MIYIN } from "../../api/art";
import { useAccountAvatars } from "../../api/useAccountAvatars";
import type { Account } from "../../api/types";
import { copyText } from "../../app/clipboard";
import { accountTypeTag } from "../../app/Sidebar";
import { useI18n } from "../../i18n";
import { useAppState } from "../../state/AppState";
import { Button, Field, Sheet } from "../../ui";
import { AccountSkinSheet } from "./AccountSkinSheet";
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
  /** 正在查看皮肤的账号。 */
  const [skinAccount, setSkinAccount] = useState<Account | null>(null);
  /** 换过皮肤后头像缓存作废：自增触发重新拉取。 */
  const [avatarReset, setAvatarReset] = useState(0);

  /** 账号 id → 头像 data URL；缺失时渲染首字母。 */
  const avatars = useAccountAvatars(app.accounts, avatarReset);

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

  /** 复制账号 UUID（对齐 HMCL `account.copy_uuid`）。 */
  async function copyUuid(account: Account): Promise<void> {
    const ok = await copyText(account.uuid);
    app.notify(ok ? "success" : "error", t(ok ? "accounts.uuidCopied" : "notify.copyFailed"));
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
                  <Button variant="text" onClick={() => setSkinAccount(account)}>
                    {t("accounts.skin")}
                  </Button>
                  {account.type !== "offline" && (
                    <Button variant="text" onClick={() => void app.refreshAccount(account.id)}>
                      {t("accounts.refresh")}
                    </Button>
                  )}
                  <Button variant="text" onClick={() => void copyUuid(account)}>
                    {t("accounts.copyUuid")}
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

      {skinAccount && (
        <AccountSkinSheet
          account={skinAccount}
          onClose={() => setSkinAccount(null)}
          onChanged={() => setAvatarReset((value) => value + 1)}
        />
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
