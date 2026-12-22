import { DECOR, formatDate, loaderIcon, loaderLabel, MIYIN } from "../../api/art";
import type { Instance } from "../../api/types";
import { useAppState, type ViewId } from "../../state/AppState";
import { Button } from "../../ui";
import { Icon } from "../../app/icons";
import "./instances.css";

/** 实例卡：图标 + 名称 + 版本 + 加载器徽标。 */
function InstanceCard({
  instance,
  selected,
  onSelect,
}: {
  instance: Instance;
  selected: boolean;
  onSelect: () => void;
}) {
  const badge = loaderIcon(instance.loader);
  const icon = instance.icon ?? badge ?? DECOR.craftTable;

  return (
    <button
      className={"inst" + (selected ? " inst--on" : "")}
      type="button"
      aria-pressed={selected}
      onClick={onSelect}
    >
      <span className="inst__icon">
        <img
          src={icon}
          alt=""
          aria-hidden="true"
          onError={(event) => {
            event.currentTarget.src = DECOR.craftTable;
          }}
        />
      </span>

      <span className="inst__body">
        <span className="inst__name">{instance.name}</span>
        <span className="inst__meta">
          <span className="inst__version">{instance.version}</span>
          <span className={"badge" + (badge ? " badge--loader" : "")}>
            {badge && <img className="badge__icon" src={badge} alt="" aria-hidden="true" />}
            {loaderLabel(instance.loader)}
          </span>
        </span>
        <span className="inst__path" title={instance.path}>
          {instance.path}
        </span>
      </span>

      <span className="inst__side">
        {selected && <span className="inst__current">当前实例</span>}
        {instance.last_played && (
          <span className="inst__played">上次游玩 {formatDate(instance.last_played)}</span>
        )}
      </span>
    </button>
  );
}

/**
 * 实例管理（对齐 HMCL `GameListPage`）。
 *
 * 列表来自后端 `ListInstances`；「新建实例」「导入整合包」这一批还是占位。
 */
export function InstancesView({ onNavigate }: { onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const selectedId = app.settings.selected_instance;

  return (
    <div className="page instances">
      <header className="inst-head">
        <div>
          <h2 className="inst-head__title">实例管理</h2>
          <p className="inst-head__sub">
            共 {app.instances.length} 个实例
            {app.settings.game_dir ? " · 游戏目录 " + app.settings.game_dir : ""}
          </p>
        </div>
        <div className="inst-head__actions">
          <Button variant="primary" onClick={() => app.notify("info", "新建实例向导将在下一批接入")}>
            <Icon name="plus" />
            新建实例
          </Button>
          <Button variant="outline" onClick={() => app.notify("info", "导入整合包将在下一批接入")}>
            <Icon name="import" />
            导入整合包
          </Button>
        </div>
      </header>

      {app.instances.length === 0 ? (
        <div className="empty card">
          <img className="empty__art" src={MIYIN.cry} alt="弥音" />
          <h3 className="empty__title">还没有任何实例</h3>
          <p className="empty__text">
            去下载页装一个原版，或者把整合包拖进来。实例会出现在这个列表里。
          </p>
          <div className="empty__actions">
            <Button variant="primary" onClick={() => onNavigate("download")}>
              去下载页
            </Button>
          </div>
        </div>
      ) : (
        <div className="inst-list">
          {app.instances.map((instance) => (
            <InstanceCard
              key={instance.id}
              instance={instance}
              selected={instance.id === selectedId}
              onSelect={() => {
                void app.selectInstance(instance.id);
                app.notify("success", "已切换到实例「" + instance.name + "」");
              }}
            />
          ))}
        </div>
      )}
    </div>
  );
}
