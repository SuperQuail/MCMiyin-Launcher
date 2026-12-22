import { DECOR, formatDate, loaderIcon, loaderLabel, MIYIN } from "../../api/art";
import type { Instance } from "../../api/types";
import { useAppState, type ViewId } from "../../state/AppState";
import { Button } from "../../ui";
import { Icon } from "../../app/icons";
import "./instances.css";

/** 实例卡（网格里的一格）：图标 + 名称 + 版本 + 加载器徽标。控件是控件层的 `Button`。 */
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
    <div className={"inst" + (selected ? " inst--on" : "")}>
      <Button variant="text" onClick={onSelect}>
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
            <span className="badge">
              {badge && <img className="badge__icon" src={badge} alt="" aria-hidden="true" />}
              {loaderLabel(instance.loader)}
            </span>
          </span>
          <span className="inst__path" title={instance.path}>
            {instance.last_played ? "上次游玩 " + formatDate(instance.last_played) : instance.path}
          </span>
        </span>

        {selected && <span className="inst__current">当前</span>}
      </Button>
    </div>
  );
}

/**
 * 实例管理（对齐 HMCL `GameListPage`）：**卡片网格**，顶部「新建实例」「导入整合包」。
 *
 * 列表来自后端 `ListInstances`；新建与导入尚未接入。
 */
export function InstancesView({ onNavigate }: { onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const selectedId = app.settings.selected_instance;

  return (
    <div className="page instances">
      <header className="page-head">
        <div>
          <h2 className="page-head__title">实例管理</h2>
          {app.settings.game_dir && (
            <p className="page-head__sub">{"游戏目录：" + app.settings.game_dir}</p>
          )}
        </div>
        <div className="page-head__actions">
          <Button variant="primary" onClick={() => app.notify("info", "功能开发中")}>
            <Icon name="plus" />
            新建实例
          </Button>
          <Button variant="outline" onClick={() => app.notify("info", "功能开发中")}>
            <Icon name="import" />
            导入整合包
          </Button>
        </div>
      </header>

      {app.instances.length === 0 ? (
        <div className="empty card">
          <img className="empty__art" src={MIYIN.cry} alt="弥音" />
          <h3 className="empty__title">暂无实例</h3>
          <p className="empty__text">可从下载页安装游戏，或导入整合包。</p>
          <div className="empty__actions">
            <Button variant="primary" onClick={() => onNavigate("download")}>
              前往下载
            </Button>
          </div>
        </div>
      ) : (
        <div className="inst-grid">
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
