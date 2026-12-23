import { useState } from "react";

import { MIYIN } from "../../api/art";
import type { Account } from "../../api/types";
import { accountTypeLabel } from "../../app/Sidebar";
import { useAppState } from "../../state/AppState";
import { Button, Field, Sheet } from "../../ui";
import "./accounts.css";

/**
 * 账号页（对齐 HMCL `AccountListPage` 的离线部分）。
 *
 * 支持离线账号的新建（`AddOfflineAccount`）、切换（`SelectAccount`）与删除
 * （`RemoveAccount`）；微软登录与 authlib-injector 外置登录尚未接入。
 */
export function AccountsView() {
  const app = useAppState();
  const [name, setName] = useState("");
  const [pendingDelete, setPendingDelete] = useState<Account | null>(null);
  const [busy, setBusy] = useState(false);

  const trimmed = name.trim();
  const duplicated = app.accounts.some(
    (account) => account.type === "offline" && account.name.toLowerCase() === trimmed.toLowerCase(),
  );
  /** 名字里出现字母、数字、下划线以外的字符（对齐 HMCL 的用户名建议，不阻止创建）。 */
  const specialChars = trimmed.length > 0 && !/^[A-Za-z0-9_]+$/.test(trimmed);
  const nameHint = duplicated
    ? "账号名已存在"
    : specialChars
      ? "建议仅使用英文字母、数字与下划线"
      : "不超过 16 个字符";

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
        <h2 className="accounts__title">账号</h2>
        <p className="accounts__sub">离线账号在本地生成 UUID。</p>
      </header>

      <section className="card accounts__new">
        <Field
          label="新建离线账号"
          hint={nameHint}
          invalid={duplicated}
          wide
        >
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
        <Button variant="primary" disabled={!trimmed || duplicated || busy} loading={busy} onClick={() => void create()}>
          创建账号
        </Button>
      </section>

      {app.accounts.length === 0 ? (
        <div className="empty card">
          <img className="empty__art" src={MIYIN.cry} alt="弥音" />
          <h3 className="empty__title">暂无账号</h3>
          <p className="empty__text">在上方创建离线账号。</p>
        </div>
      ) : (
        <ul className="accounts__list">
          {app.accounts.map((account) => {
            const selected = account.id === app.settings.selected_account;
            return (
              <li key={account.id} className={"account card" + (selected ? " account--on" : "")}>
                <span className="account__avatar">{account.name.slice(0, 1).toUpperCase()}</span>
                <span className="account__text">
                  <span className="account__name">
                    {account.name}
                    {selected && <span className="tag tag--accent">当前</span>}
                  </span>
                  <span className="account__meta">
                    {accountTypeLabel(account.type)} · {account.uuid}
                  </span>
                </span>
                <span className="account__actions">
                  <Button
                    variant={selected ? "text" : "tonal"}
                    disabled={selected}
                    onClick={() => void app.selectAccount(account.id)}
                  >
                    {selected ? "已选中" : "切换"}
                  </Button>
                  <Button variant="danger" onClick={() => setPendingDelete(account)}>
                    删除
                  </Button>
                </span>
              </li>
            );
          })}
        </ul>
      )}

      {pendingDelete && (
        <Sheet
          title="删除账号"
          onClose={() => setPendingDelete(null)}
          actions={
            <>
              <Button onClick={() => setPendingDelete(null)}>取消</Button>
              <Button
                variant="danger"
                onClick={() => {
                  const target = pendingDelete;
                  setPendingDelete(null);
                  void app.removeAccount(target.id);
                }}
              >
                删除
              </Button>
            </>
          }
        >
          <p className="sheet__text">
            删除离线账号 <strong>{pendingDelete.name}</strong>？存档不受影响，重新创建后 UUID 会变化。
          </p>
        </Sheet>
      )}
    </div>
  );
}
