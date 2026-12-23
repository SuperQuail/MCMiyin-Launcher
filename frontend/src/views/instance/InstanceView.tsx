import { useState } from "react";

import { DECOR, formatDate, loaderIcon, loaderLabel, MIYIN } from "../../api/art";
import { useAppState, type ViewId } from "../../state/AppState";
import { Button, Choice } from "../../ui";
import "./instance.css";

/** 实例设置页的页签（顺序与中文文案取自 HMCL `GameInstancePage`）。 */
const TABS = [
  { value: "settings", label: "游戏设置" },
  { value: "installers", label: "自动安装" },
  { value: "mods", label: "模组管理" },
  { value: "resourcepacks", label: "资源包管理" },
  { value: "saves", label: "世界管理" },
  { value: "schematics", label: "原理图管理" },
  { value: "screenshots", label: "截图" },
  { value: "servers", label: "服务器" },
] as const;

type TabId = (typeof TABS)[number]["value"];

/** 每个页签的占位文案与配图。 */
const TAB_PLACEHOLDER: Record<TabId, { art: string; text: string }> = {
  settings: { art: DECOR.craftTable, text: "" },
  installers: { art: DECOR.furnace, text: "已安装的加载器。" },
  mods: { art: DECOR.chest, text: "实例 mods 目录下的模组。" },
  resourcepacks: { art: DECOR.unknownPack, text: "实例资源包。" },
  saves: { art: DECOR.grass, text: "实例存档。" },
  schematics: { art: DECOR.craftTable, text: "实例 schematics 目录下的原理图。" },
  screenshots: { art: DECOR.command, text: "实例 screenshots 目录的图片。" },
  servers: { art: DECOR.unknownServer, text: "servers.dat 中的服务器。" },
};

/**
 * 实例设置页（对齐 HMCL `GameInstancePage`）：**顶部横向页签** + 下方内容。
 *
 * 页签复用控件层的 `Choice`（原生 radio，自带键盘与读屏支持），横向 tab 外观
 * 由 `.tabs` 的布局 CSS 实现。目前只有「游戏设置」有真实数据，其余为占位。
 */
export function InstanceView({ onNavigate }: { onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const [tab, setTab] = useState<TabId>("settings");
  const instance = app.selectedInstance;

  if (!instance) {
    return (
      <div className="page instance">
        <div className="empty card">
          <img className="empty__art" src={MIYIN.cry} alt="弥音" />
          <h3 className="empty__title">未选择实例</h3>
          <p className="empty__text">请在实例管理中选择实例。</p>
          <div className="empty__actions">
            <Button variant="primary" onClick={() => onNavigate("instances")}>
              前往实例管理
            </Button>
          </div>
        </div>
      </div>
    );
  }

  const badge = loaderIcon(instance.loader);
  const placeholder = TAB_PLACEHOLDER[tab];

  return (
    <div className="page instance">
      <header className="inst-head card">
        <span className="inst-head__icon">
          <img
            src={instance.icon ?? badge ?? DECOR.craftTable}
            alt=""
            aria-hidden="true"
            onError={(event) => {
              event.currentTarget.src = DECOR.craftTable;
            }}
          />
        </span>
        <span className="inst-head__text">
          <span className="inst-head__name">{instance.name}</span>
          <span className="inst-head__meta">
            {instance.version} · {loaderLabel(instance.loader)}
            {instance.last_played ? " · 上次游玩 " + formatDate(instance.last_played) : ""}
          </span>
        </span>
        <Button variant="outline" onClick={() => onNavigate("instances")}>
          实例管理
        </Button>
      </header>

      {/* 顶部横向页签 */}
      <div className="tabs">
        <Choice
          name="instance-tab"
          value={tab}
          options={TABS.map((item) => ({ value: item.value, label: item.label }))}
          onChange={(value) => setTab(value)}
        />
      </div>

      {tab === "settings" ? (
        <section className="panel card inst-panel">
          <header className="panel__head">
            <h4 className="panel__title">游戏设置</h4>
          </header>
          <dl className="kv">
            <dt>实例名称</dt>
            <dd>{instance.name}</dd>
            <dt>游戏版本</dt>
            <dd>{instance.version}</dd>
            <dt>加载器</dt>
            <dd>{loaderLabel(instance.loader)}</dd>
            {instance.java_major ? (
              <>
                <dt>Java 版本</dt>
                <dd>Java {instance.java_major}</dd>
              </>
            ) : null}
            <dt>游戏目录</dt>
            <dd className="kv__path">{app.settings.game_dir || "（未设置）"}</dd>
            <dt>实例路径</dt>
            <dd className="kv__path">{instance.path}</dd>
            <dt>Java 路径</dt>
            <dd className="kv__path">{app.settings.java_path || "（自动探测）"}</dd>
            <dt>最大内存</dt>
            <dd>{app.settings.max_memory_mb} MB</dd>
          </dl>
          <div className="row-actions">
            <Button variant="tonal" onClick={() => app.notify("info", "功能开发中")}>
              独立设置
            </Button>
            <Button variant="outline" onClick={() => app.notify("info", "功能开发中")}>
              打开目录
            </Button>
            <Button onClick={() => onNavigate("settings")}>全局游戏设置</Button>
          </div>
        </section>
      ) : (
        <div className="empty card">
          <img className="empty__art empty__art--sm" src={placeholder.art} alt="" aria-hidden="true" />
          <h3 className="empty__title">{TABS.find((item) => item.value === tab)?.label}</h3>
          <p className="empty__text">{placeholder.text}</p>
        </div>
      )}
    </div>
  );
}
