import { useEffect, useRef } from "react";

import { DECOR, loaderIcon, MIYIN } from "../api/art";
import { cycleAccountId, instanceSubtitle } from "../api/instances";
import { useAppState, type ViewId } from "../state/AppState";
import { Button } from "../ui";
import { Icon, type IconName } from "./icons";

/** 账号类型 → 中文名。 */
export function accountTypeLabel(type: string): string {
  switch (type.trim().toLowerCase()) {
    case "offline":
      return "离线账号";
    case "microsoft":
      return "微软账号";
    case "authlib":
      return "外置登录";
    default:
      return type || "未知类型";
  }
}

/** 账号类型 → 列表里的短标签。 */
export function accountTypeTag(type: string): string {
  switch (type.trim().toLowerCase()) {
    case "offline":
      return "离线";
    case "microsoft":
      return "微软";
    case "authlib":
      return "外置";
    default:
      return type || "未知";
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
    <div className={"nav__item" + (active ? " nav__item--on" : "")} aria-current={active ? "page" : undefined}>
      <Button variant="text" onClick={onClick}>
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
 * 账号卡上滚动鼠标滚轮按账号列表顺序循环切换（对齐 HMCL 的滚轮切换）。
 */
export function Sidebar({ view, onNavigate }: { view: ViewId; onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const account = app.selectedAccount;
  const instance = app.selectedInstance;
  const instanceIcon = instance ? loaderIcon(instance.loader) : null;
  const accountCard = useRef<HTMLDivElement | null>(null);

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
    <aside className="nav" aria-label="主导航">
      <div className="nav__scroll">
        <div className="nav__group">
          <h2 className="nav__title">账号</h2>
          <div
            className={"nav__card" + (view === "accounts" ? " nav__card--on" : "")}
            ref={accountCard}
          >
            <Button variant="text" onClick={() => onNavigate("accounts")}>
              <span className="nav__avatar">
                {account ? (
                  account.name.slice(0, 1).toUpperCase()
                ) : (
                  <img src={MIYIN.avatar} alt="" aria-hidden="true" />
                )}
              </span>
              <span className="nav__card-text">
                <span className="nav__card-name">{account ? account.name : "没有游戏账号"}</span>
                <span className="nav__card-sub">
                  {account ? accountTypeLabel(account.type) : "添加账号"}
                </span>
              </span>
            </Button>
          </div>
        </div>

        <div className="nav__group">
          <h2 className="nav__title">游戏</h2>
          <div className={"nav__card" + (view === "instance" ? " nav__card--on" : "")}>
            <Button variant="text" onClick={() => onNavigate("instance")}>
              <span className="nav__instance-icon">
                <img
                  src={instanceIcon ?? DECOR.craftTable}
                  alt=""
                  aria-hidden="true"
                  onError={(event) => {
                    event.currentTarget.src = DECOR.craftTable;
                  }}
                />
              </span>
              <span className="nav__card-text">
                <span className="nav__card-name">{instance ? instance.name : "未选择实例"}</span>
                <span className="nav__card-sub">
                  {instance ? instanceSubtitle(instance) : "前往实例管理"}
                </span>
              </span>
            </Button>
          </div>

          <NavItem
            icon="instances"
            label="实例管理"
            active={view === "instances"}
            onClick={() => onNavigate("instances")}
          />
          <NavItem icon="download" label="下载" active={view === "download"} onClick={() => onNavigate("download")} />
        </div>

        <div className="nav__group">
          <h2 className="nav__title">通用</h2>
          <NavItem
            icon="settings"
            label="启动器设置"
            active={view === "settings"}
            onClick={() => onNavigate("settings")}
          />
        </div>
      </div>

      <div className="nav__foot">
        <span className="nav__version">{app.version ? "v" + app.version : "…"}</span>
        {!app.desktop && <span className="tag tag--demo">演示模式</span>}
      </div>
    </aside>
  );
}
