import { useCallback, useEffect, useState } from "react";

import { DECOR, formatBytes, formatDate, loaderIcon, loaderLabel, MIYIN } from "../../api/art";
import { api } from "../../api/bridge";
import type { ContentTab } from "../../api/instanceContent";
import type { InstanceDetail } from "../../api/types";
import { useI18n, type MessageKey } from "../../i18n";
import { errorText, useAppState, type ViewId } from "../../state/AppState";
import { Button, Choice } from "../../ui";
import { InstanceContentPanel } from "./InstanceContentPanel";
import { InstanceNBTPanel } from "./InstanceNBTPanel";
import { InstanceSettingsPanel } from "./InstanceSettingsPanel";
import { InstallersPanel } from "./InstallersPanel";
import "./instance.css";

/** 实例设置页的页签标识。 */
type TabId =
  | "settings"
  | "installers"
  | "mods"
  | "resourcepacks"
  | "saves"
  | "schematics"
  | "screenshots"
  | "servers"
  | "nbt";

/** 实例设置页的页签（顺序与文案取自 HMCL `GameInstancePage`）。 */
const TABS: { value: TabId; labelKey: MessageKey }[] = [
  { value: "settings", labelKey: "instance.tab.settings" },
  { value: "installers", labelKey: "instance.tab.installers" },
  { value: "mods", labelKey: "instanceContent.tab.mods" },
  { value: "resourcepacks", labelKey: "instanceContent.tab.resourcepacks" },
  { value: "saves", labelKey: "instanceContent.tab.saves" },
  { value: "schematics", labelKey: "instanceContent.tab.schematics" },
  { value: "screenshots", labelKey: "instanceContent.tab.screenshots" },
  { value: "servers", labelKey: "instanceContent.tab.servers" },
  { value: "nbt", labelKey: "instance.tab.nbt" },
];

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
  const { t } = useI18n();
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
      app.notify("error", t("instance.detailFailed", { error: errorText(error) }));
    }
    // notify 是稳定引用，不参与依赖
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [instanceId, t]);

  useEffect(() => {
    setDetail(null);
    void loadDetail();
  }, [loadDetail]);

  if (!instance) {
    return (
      <div className="page instance">
        <div className="empty card">
          <img className="empty__art" src={MIYIN.cry} alt={t("settings.about.artAlt")} />
          <h3 className="empty__title">{t("common.noInstance")}</h3>
          <p className="empty__text">{t("instance.noInstanceHint")}</p>
          <div className="empty__actions">
            <Button variant="primary" onClick={() => onNavigate("instances")}>
              {t("instance.goInstances")}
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
  if (instance.last_played) {
    metaParts.push(t("instance.lastPlayed", { date: formatDate(instance.last_played) }));
  }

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
          {t("instances.menu.manage")}
        </Button>
      </header>

      {/* 顶部横向页签 */}
      <div className="tabs">
        <Choice
          name="instance-tab"
          value={tab}
          options={TABS.map((item) => ({ value: item.value, label: t(item.labelKey) }))}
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

      {tab === "nbt" && <InstanceNBTPanel key={instance.id + "-nbt"} instanceId={instance.id} />}
    </div>
  );
}
