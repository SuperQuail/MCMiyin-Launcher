import { useCallback, useEffect, useState } from "react";

import { DECOR, formatBytes, formatDate, loaderIcon, loaderLabel, MIYIN } from "../../api/art";
import { api } from "../../api/bridge";
import type { ContentTab } from "../../api/instanceContent";
import type { InstanceDetail } from "../../api/types";
import { errorText, useAppState, type ViewId } from "../../state/AppState";
import { Button, Choice } from "../../ui";
import { InstanceContentPanel } from "./InstanceContentPanel";
import { InstanceSettingsPanel } from "./InstanceSettingsPanel";
import { InstallersPanel } from "./InstallersPanel";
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

/** 内容类页签（走 `InstanceContentPanel`）。 */
const CONTENT_TABS: ContentTab[] = [
  "mods",
  "resourcepacks",
  "saves",
  "screenshots",
  "servers",
  "schematics",
];

function isContentTab(tab: TabId): tab is ContentTab {
  return (CONTENT_TABS as string[]).includes(tab);
}

/**
 * 实例设置页（对齐 HMCL `GameInstancePage`）：**顶部横向页签** + 下方内容。
 *
 * 页签复用控件层的 `Choice`（原生 radio，自带键盘与读屏支持），横向 tab 外观
 * 由 `.tabs` 的布局 CSS 实现。顶部实例卡的数据来自 `GetInstanceDetail`
 * （加载器、Java 版本与占用体积）；各页签分别渲染独立设置、加载器列表与内容清单。
 */
export function InstanceView({ onNavigate }: { onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const [tab, setTab] = useState<TabId>("settings");
  const instance = app.selectedInstance;
  const instanceId = instance?.id ?? "";

  const [detail, setDetail] = useState<InstanceDetail | null>(null);

  const loadDetail = useCallback(async () => {
    if (!instanceId) {
      setDetail(null);
      return;
    }
    try {
      setDetail(await api.getInstanceDetail(instanceId));
    } catch (error) {
      app.notify("error", "读取实例详情失败：" + errorText(error));
    }
    // notify 是稳定引用，不参与依赖
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [instanceId]);

  useEffect(() => {
    setDetail(null);
    void loadDetail();
  }, [loadDetail]);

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

  const info = detail && detail.instance.id === instance.id ? detail : null;
  const badge = loaderIcon(instance.loader);
  const installed = info?.loaders ?? [];
  const loaderText =
    installed.length > 0
      ? installed.map((item) => [loaderLabel(item.kind), item.version].filter(Boolean).join(" ")).join(" · ")
      : loaderLabel(instance.loader);
  const metaParts = [instance.version, loaderText];
  if (info?.java_major) metaParts.push("Java " + info.java_major);
  if (info?.size_bytes) metaParts.push(formatBytes(info.size_bytes));
  if (instance.last_played) metaParts.push("上次游玩 " + formatDate(instance.last_played));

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
          <span className="inst-head__meta">{metaParts.join(" · ")}</span>
          {instance.path && (
            <span className="inst-head__path" title={instance.path}>
              {instance.path}
            </span>
          )}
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

      {tab === "settings" && (
        <InstanceSettingsPanel instanceId={instance.id} onSaved={() => void loadDetail()} />
      )}

      {tab === "installers" && (
        <InstallersPanel
          instanceId={instance.id}
          loaders={info?.loaders ?? []}
          onChanged={() => void loadDetail()}
        />
      )}

      {isContentTab(tab) && (
        <InstanceContentPanel key={instance.id + tab} instanceId={instance.id} tab={tab} />
      )}
    </div>
  );
}
