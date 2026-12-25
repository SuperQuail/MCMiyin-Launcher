import { useCallback, useEffect, useState } from "react";

import { DECOR, formatBytes, formatDate, loaderLabel, MIYIN } from "../../api/art";
import { api } from "../../api/bridge";
import type { ContentTab } from "../../api/instanceContent";
import { instanceIconSrc } from "../../api/instances";
import type { Instance, InstanceDetail } from "../../api/types";
import { useInstanceIcons } from "../../api/useInstanceIcons";
import { useI18n, type MessageKey } from "../../i18n";
import { errorText, useAppState, type ViewId } from "../../state/AppState";
import { Button, Choice } from "../../ui";
import { FloatingMenu, type MenuEntry } from "../../app/FloatingMenu";
import {
  InstanceDeleteSheet,
  InstanceNameSheet,
  type InstanceAction,
} from "../instances/InstanceActionSheets";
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

/** 「浏览」菜单里能打开的目录（对齐 HMCL `GameInstancePage` 的 `browseList`）。 */
const FOLDER_ENTRIES: { id: string; sub: string; labelKey: MessageKey }[] = [
  { id: "root", sub: "", labelKey: "instance.folder.root" },
  { id: "mods", sub: "mods", labelKey: "instance.folder.mods" },
  { id: "resourcepacks", sub: "resourcepacks", labelKey: "instance.folder.resourcepacks" },
  { id: "shaderpacks", sub: "shaderpacks", labelKey: "instance.folder.shaderpacks" },
  { id: "saves", sub: "saves", labelKey: "instance.folder.saves" },
  { id: "screenshots", sub: "screenshots", labelKey: "instance.folder.screenshots" },
  { id: "logs", sub: "logs", labelKey: "instance.folder.logs" },
  { id: "crashReports", sub: "crash-reports", labelKey: "instance.folder.crashReports" },
];

/** 打开的头部菜单：哪个菜单、出现在视口的哪个位置。 */
interface HeadMenuState {
  kind: "browse" | "manage";
  x: number;
  y: number;
}

/**
 * 实例设置页（对齐 HMCL `GameInstancePage`）：**顶部横向页签** + 下方内容。
 *
 * 页签复用控件层的 `Choice`（原生 radio，自带键盘与读屏支持），横向 tab 外观
 * 由 `.tabs` 的布局 CSS 实现。顶部实例卡的数据来自 `GetInstanceDetail`
 * （加载器、Java 版本与占用体积），右侧的「浏览」「管理」菜单分别打开实例目录
 * 与实例级操作（测试游戏、启动脚本、重命名、复制、删除、导出整合包等）。
 * 各页签分别渲染独立设置、加载器列表与内容清单。
 */
export function InstanceView({ onNavigate }: { onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const { t } = useI18n();
  const [tab, setTab] = useState<TabId>("settings");
  const instance = app.selectedInstance;
  const instanceId = instance?.id ?? "";

  const [detail, setDetail] = useState<InstanceDetail | null>(null);
  const icons = useInstanceIcons(app.instances);
  /** 头部「浏览」/「管理」菜单。 */
  const [menu, setMenu] = useState<HeadMenuState | null>(null);
  /** 管理菜单里需要弹窗确认的动作（重命名 / 复制 / 删除）。 */
  const [action, setAction] = useState<InstanceAction | null>(null);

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

  /** 点头部按钮时按按钮位置展开菜单。 */
  function openMenu(kind: HeadMenuState["kind"], event: { currentTarget: HTMLElement }): void {
    const rect = event.currentTarget.getBoundingClientRect();
    setMenu({ kind, x: rect.left, y: rect.bottom + 4 });
  }

  /** 更换实例图标：先选图，用户取消时什么都不做。 */
  async function changeIcon(target: Instance): Promise<void> {
    const path = await app.pickInstanceIcon();
    if (!path) return;
    await app.setInstanceIcon(target.id, path);
  }

  /** 「浏览」菜单：打开实例目录与各子目录（对齐 HMCL 的文件夹列表）。 */
  function browseItems(target: Instance): MenuEntry[] {
    return FOLDER_ENTRIES.map((entry) => ({
      id: entry.id,
      label: t(entry.labelKey),
      onSelect: () => void app.openInstanceFolder(target.id, entry.sub),
    }));
  }

  /** 「管理」菜单：顺序与文案对齐 HMCL `GameInstancePage` 的 `managementList`。 */
  function manageItems(target: Instance): MenuEntry[] {
    return [
      { id: "test", label: t("instances.menu.test"), onSelect: () => void app.testGame(target.id) },
      {
        id: "script",
        label: t("instances.menu.script"),
        onSelect: () => void app.generateLaunchScript(target.id),
      },
      { id: "sep-1", separator: true },
      {
        id: "rename",
        label: t("instances.menu.rename"),
        onSelect: () => setAction({ kind: "rename", instance: target }),
      },
      {
        id: "duplicate",
        label: t("instances.menu.duplicate"),
        onSelect: () => setAction({ kind: "duplicate", instance: target }),
      },
      {
        id: "remove",
        label: t("instances.menu.remove"),
        onSelect: () => setAction({ kind: "delete", instance: target }),
      },
      {
        id: "export",
        label: t("instances.menu.export"),
        onSelect: () => void app.exportModpack(target.id),
      },
      {
        id: "update-modpack",
        label: t("instances.menu.updateModpack"),
        onSelect: () => void app.updateModpack(target.id),
      },
      {
        id: "change-icon",
        label: t("instances.menu.changeIcon"),
        onSelect: () => void changeIcon(target),
      },
      ...(target.icon
        ? [
            {
              id: "reset-icon",
              label: t("instances.menu.resetIcon"),
              onSelect: () => void app.clearInstanceIcon(target.id),
            },
          ]
        : []),
      { id: "sep-2", separator: true },
      {
        id: "screenshots",
        label: t("instanceContent.tab.screenshots"),
        onSelect: () => setTab("screenshots"),
      },
      {
        id: "servers",
        label: t("instanceContent.tab.servers"),
        onSelect: () => setTab("servers"),
      },
    ];
  }

  return (
    <div className="page instance">
      <header className="inst-head card">
        <span className="inst-head__icon">
          <img
            src={instanceIconSrc(instance, icons)}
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
        <div className="inst-head__actions">
          <Button variant="outline" onClick={(event) => openMenu("browse", event)}>
            {t("instance.browse")}
          </Button>
          <Button variant="outline" onClick={(event) => openMenu("manage", event)}>
            {t("instance.manage")}
          </Button>
        </div>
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

      {menu && (
        <FloatingMenu
          x={menu.x}
          y={menu.y}
          items={menu.kind === "browse" ? browseItems(instance) : manageItems(instance)}
          onClose={() => setMenu(null)}
        />
      )}

      {action?.kind === "delete" && (
        <InstanceDeleteSheet
          key={action.instance.id}
          instance={action.instance}
          onClose={() => setAction(null)}
        />
      )}

      {(action?.kind === "rename" || action?.kind === "duplicate") && (
        <InstanceNameSheet
          key={action.kind + action.instance.id}
          mode={action.kind}
          instance={action.instance}
          existing={app.instances.map((item) => item.id)}
          onClose={() => setAction(null)}
        />
      )}
    </div>
  );
}
