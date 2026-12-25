import { useEffect, useRef } from "react";

import { DECOR, MIYIN } from "../api/art";
import { cycleAccountId, instanceIconSrc, instanceSubtitle } from "../api/instances";
import { useAccountAvatars } from "../api/useAccountAvatars";
import { useInstanceIcons } from "../api/useInstanceIcons";
import { t, useI18n } from "../i18n";
import { useAppState, type ViewId } from "../state/AppState";
import { Button } from "../ui";
import { Icon, type IconName } from "./icons";

/** 账号类型 → 显示名。 */
export function accountTypeLabel(type: string): string {
  switch (type.trim().toLowerCase()) {
    case "offline":
      return t("app.accountType.offline");
    case "microsoft":
      return t("app.accountType.microsoft");
    case "authlib":
      return t("app.accountType.authlib");
    default:
      return type || t("app.accountType.unknown");
  }
}

/** 账号类型 → 列表里的短标签。 */
export function accountTypeTag(type: string): string {
  switch (type.trim().toLowerCase()) {
    case "offline":
      return t("app.accountTag.offline");
    case "microsoft":
      return t("app.accountTag.microsoft");
    case "authlib":
      return t("app.accountTag.authlib");
    default:
      return type || t("app.accountTag.unknown");
  }
}

/**
 * 侧栏里的一条普通导航项（图标 + 文字）。
 *
 * 控件本身是控件层的 `Button`（text 变体），方块外形与选中态由外层
 * `.nav__item` 的布局 CSS 给 —— 页面上不手写 `<button>`。
 */
function NavItem({
  icon,
  label,
  active,
  onClick,
}: {
  icon: IconName;
  label: string;
  active: boolean;
  onClick: () => void;
}) {
  return (
    <div className={"nav__item" + (active ? " nav__item--on" : "")}>
      <Button variant="text" current={active} onClick={onClick}>
        <Icon name={icon} />
        <span className="nav__label">{label}</span>
      </Button>
    </div>
  );
}

/**
 * 左侧导航栏（对齐 HMCL 的 `RootPage` 左栏）。
 *
 * 三组，标题与 HMCL 截图一致：**账号**（当前账号卡）、**游戏**（当前实例卡 +
 * 实例管理 + 下载）、**通用**（启动器设置）。分类标题是小号大写字母的淡灰字，
 * 下面压一条细分隔线；点击账号卡与实例卡分别进入账号页与实例设置页
 * （对应 HMCL 的 `AccountAdvancedListItem` / `GameAdvancedListItem`）。
 * 再次点击当前页面对应的入口回到主界面。
 * 账号卡上滚动鼠标滚轮按账号列表顺序循环切换（对齐 HMCL 的滚轮切换）。
 */
export function Sidebar({ view, onNavigate }: { view: ViewId; onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const { t: tr } = useI18n();
  const account = app.selectedAccount;
  const instance = app.selectedInstance;
  const accountCard = useRef<HTMLDivElement | null>(null);
  const avatars = useAccountAvatars(app.accounts);
  const accountAvatar = account ? avatars[account.id] ?? "" : "";
  const instanceIcons = useInstanceIcons(app.instances);

  /** 已在该页面时回到主界面，否则进入目标页面。 */
  function go(target: ViewId): void {
    onNavigate(target === view ? "home" : target);
  }

  // 账号卡滚轮切换：要 preventDefault 只能挂非被动监听
  const { accounts, settings, selectAccount } = app;
  useEffect(() => {
    const node = accountCard.current;
    if (!node) return;
    const onWheel = (event: WheelEvent) => {
      if (accounts.length < 2) return;
      event.preventDefault();
      const next = cycleAccountId(accounts, settings.selected_account, event.deltaY);
      if (next) void selectAccount(next);
    };
    node.addEventListener("wheel", onWheel, { passive: false });
    return () => node.removeEventListener("wheel", onWheel);
  }, [accounts, settings.selected_account, selectAccount]);

  return (
    <aside className="nav" aria-label={tr("app.sidebar.label")}>
      <div className="nav__scroll">
        <div className="nav__group">
          <h2 className="nav__title">{tr("app.sidebar.group.accounts")}</h2>
          <div
            className={"nav__card" + (view === "accounts" ? " nav__card--on" : "")}
            ref={accountCard}
          >
            <Button variant="text" current={view === "accounts"} onClick={() => go("accounts")}>
              <span className="nav__avatar">
                {account ? (
                  accountAvatar ? (
                    <img
                      className="nav__avatar-img"
                      src={accountAvatar}
                      alt=""
                      draggable={false}
                    />
                  ) : (
                    account.name.slice(0, 1).toUpperCase()
                  )
                ) : (
                  <img src={MIYIN.avatar} alt="" aria-hidden="true" />
                )}
              </span>
              <span className="nav__card-text">
                <span className="nav__card-name">
                  {account ? account.name : tr("app.sidebar.noAccount")}
                </span>
                <span className="nav__card-sub">
                  {account ? accountTypeLabel(account.type) : tr("app.sidebar.addAccount")}
                </span>
              </span>
            </Button>
          </div>
        </div>

        <div className="nav__group">
          <h2 className="nav__title">{tr("app.sidebar.group.games")}</h2>
          <div className={"nav__card" + (view === "instance" ? " nav__card--on" : "")}>
            <Button variant="text" current={view === "instance"} onClick={() => go("instance")}>
              <span className="nav__instance-icon">
                <img
                  src={instance ? instanceIconSrc(instance, instanceIcons) : DECOR.craftTable}
                  alt=""
                  aria-hidden="true"
                  onError={(event) => {
                    event.currentTarget.src = DECOR.craftTable;
                  }}
                />
              </span>
              <span className="nav__card-text">
                <span className="nav__card-name">
                  {instance ? instance.name : tr("app.sidebar.noInstance")}
                </span>
                <span className="nav__card-sub">
                  {instance ? instanceSubtitle(instance) : tr("app.sidebar.goInstances")}
                </span>
              </span>
            </Button>
          </div>

          <NavItem
            icon="instances"
            label={tr("app.view.instances")}
            active={view === "instances"}
            onClick={() => go("instances")}
          />
          <NavItem
            icon="download"
            label={tr("app.view.download")}
            active={view === "download"}
            onClick={() => go("download")}
          />
        </div>

        <div className="nav__group">
          <h2 className="nav__title">{tr("app.sidebar.group.general")}</h2>
          <NavItem
            icon="settings"
            label={tr("app.view.settings")}
            active={view === "settings"}
            onClick={() => go("settings")}
          />
        </div>
      </div>

      <div className="nav__foot">
        <span className="nav__version">{app.version ? "v" + app.version : "…"}</span>
        {!app.desktop && <span className="tag tag--demo">{tr("app.sidebar.demo")}</span>}
      </div>
    </aside>
  );
}
