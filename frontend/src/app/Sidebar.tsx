import { DECOR, loaderIcon, loaderLabel, MIYIN, TITLE_ICON } from "../api/art";
import { useAppState, type ViewId } from "../state/AppState";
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

/** 侧栏里的一条普通导航项（图标 + 文字）。 */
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
    <button
      className={"nav__item" + (active ? " nav__item--on" : "")}
      type="button"
      aria-current={active ? "page" : undefined}
      onClick={onClick}
    >
      <Icon name={icon} />
      <span className="nav__label">{label}</span>
    </button>
  );
}

/**
 * 左侧导航栏（对齐 HMCL 的 `RootPage` 左栏）。
 *
 * 三组：**账号**（当前账号卡）、**实例**（当前实例卡 + 实例管理 + 下载）、
 * **设置**（启动器设置）。分类标题是小号大写字母的灰字，条目统一图标 + 文字。
 */
export function Sidebar({ view, onNavigate }: { view: ViewId; onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const account = app.selectedAccount;
  const instance = app.selectedInstance;
  const instanceIcon = instance ? loaderIcon(instance.loader) : null;

  return (
    <aside className="nav" aria-label="主导航">
      <div className="nav__scroll">
        <div className="nav__group">
          <h2 className="nav__title">账号</h2>
          <button
            className={"nav__card" + (view === "accounts" ? " nav__card--on" : "")}
            type="button"
            onClick={() => onNavigate("accounts")}
          >
            <span className="nav__avatar">
              {account ? (
                account.name.slice(0, 1).toUpperCase()
              ) : (
                <img src={MIYIN.chibi} alt="" aria-hidden="true" />
              )}
            </span>
            <span className="nav__card-text">
              <span className="nav__card-name">{account ? account.name : "未登录"}</span>
              <span className="nav__card-sub">
                {account ? accountTypeLabel(account.type) : "点击添加账号"}
              </span>
            </span>
          </button>
        </div>

        <div className="nav__group">
          <h2 className="nav__title">实例</h2>
          <button
            className={"nav__card" + (view === "instances" ? " nav__card--on" : "")}
            type="button"
            onClick={() => onNavigate("instances")}
          >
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
              <span className="nav__card-name">{instance ? instance.name : "还没有实例"}</span>
              <span className="nav__card-sub">
                {instance ? instance.version + " · " + loaderLabel(instance.loader) : "去实例管理里新建"}
              </span>
            </span>
          </button>

          <NavItem
            icon="instances"
            label="实例管理"
            active={view === "instances"}
            onClick={() => onNavigate("instances")}
          />
          <NavItem icon="download" label="下载" active={view === "download"} onClick={() => onNavigate("download")} />
        </div>

        <div className="nav__group">
          <h2 className="nav__title">设置</h2>
          <NavItem
            icon="settings"
            label="启动器设置"
            active={view === "settings"}
            onClick={() => onNavigate("settings")}
          />
        </div>
      </div>

      <div className="nav__foot">
        <img className="nav__foot-icon" src={TITLE_ICON} alt="" aria-hidden="true" />
        <span className="nav__version">{app.version ? "v" + app.version : "…"}</span>
        {!app.desktop && <span className="tag tag--demo">演示模式</span>}
      </div>
    </aside>
  );
}
