import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { DECOR, MIYIN } from "../../api/art";
import { filterInstances, instanceIconSrc, instanceSubtitle } from "../../api/instances";
import { isLaunching, launchStatusLabel } from "../../api/launch";
import type { Instance } from "../../api/types";
import { useInstanceIcons } from "../../api/useInstanceIcons";
import { useI18n } from "../../i18n";
import { useAppState, type ViewId } from "../../state/AppState";
import { Button, Field } from "../../ui";
import { FloatingMenu, type MenuEntry } from "../../app/FloatingMenu";
import { Icon } from "../../app/icons";
import { useModpackImport } from "../download/ModpackImport";
import {
  InstanceDeleteSheet,
  InstanceNameSheet,
  type InstanceAction,
} from "./InstanceActionSheets";
import "./instances.css";

/** 搜索防抖时长（对齐 HMCL `GameListPage` 的 100ms `PauseTransition`）。 */
const SEARCH_DEBOUNCE_MS = 100;

/** 管理菜单的宽度：用它把菜单右对齐到触发按钮上。 */
const MENU_WIDTH = 196;

/** 正在打开的管理菜单：对哪个实例、出现在视口的哪个位置。 */
interface MenuState {
  instance: Instance;
  x: number;
  y: number;
}

/**
 * 实例管理（对齐 HMCL `GameListPage` / `GameListCell`）：**工具栏 + 两行式列表**。
 *
 * 工具栏是「刷新 / 安装新游戏 / 安装整合包 / 搜索」，搜索时换成输入框（100ms 防抖，
 * Esc 退出）。列表一行一个实例：单选圆点 + 32px 图标 + 两行文本（实例名 / 版本与加载器）
 * + 尾部「实例管理」「管理」按钮。单击选中、右键或点「管理」展开管理菜单
 * （浮层 portal 到 body，对齐 HMCL `GameListCell.createPopup` 的条目顺序）。
 * 进入页面与切换选中项时把选中行滚动到可见（对齐 HMCL `scrollToSelected`）。
 */
export function InstancesView({ onNavigate }: { onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const { t } = useI18n();
  const [searching, setSearching] = useState(false);
  const [query, setQuery] = useState("");
  const [debounced, setDebounced] = useState("");
  const [menu, setMenu] = useState<MenuState | null>(null);
  /** 管理菜单里需要弹窗确认的动作（重命名 / 复制 / 删除）。 */
  const [action, setAction] = useState<InstanceAction | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const modpack = useModpackImport();
  const icons = useInstanceIcons(app.instances);
  const selectedId = app.selectedInstance?.id ?? "";
  const closeMenu = useCallback(() => setMenu(null), []);
  /** 选中行的节点：切换选中项后滚动到它。 */
  const selectedRow = useRef<HTMLLIElement | null>(null);

  // 停止输入 100ms 后再过滤，避免输入过程中列表跳动
  useEffect(() => {
    if (!searching) return;
    const timer = setTimeout(() => setDebounced(query), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [query, searching]);

  const visible = useMemo(
    () => filterInstances(app.instances, searching ? debounced : ""),
    [app.instances, searching, debounced],
  );

  // 选中行滚动到可见（只在进入页面与切换选中项时滚动，避免输入时列表跳动）
  useEffect(() => {
    selectedRow.current?.scrollIntoView({ block: "nearest" });
  }, [selectedId, app.instances.length]);

  async function refreshList(): Promise<void> {
    setRefreshing(true);
    try {
      await app.refresh();
    } finally {
      setRefreshing(false);
    }
  }

  function exitSearch(): void {
    setSearching(false);
    setQuery("");
    setDebounced("");
  }

  function openManage(instance: Instance): void {
    void app.selectInstance(instance.id);
    onNavigate("instance");
  }

  /** 更换实例图标：先选图，用户取消时什么都不做。 */
  async function changeIcon(instance: Instance): Promise<void> {
    const path = await app.pickInstanceIcon();
    if (!path) return;
    await app.setInstanceIcon(instance.id, path);
  }

  /** 管理菜单的条目：顺序与文案取自 HMCL `GameListCell.createPopup`。 */
  function menuItems(instance: Instance): MenuEntry[] {
    return [
      { id: "test", label: t("instances.menu.test"), onSelect: () => void app.testGame(instance.id) },
      {
        id: "script",
        label: t("instances.menu.script"),
        onSelect: () => void app.generateLaunchScript(instance.id),
      },
      { id: "sep-1", separator: true },
      {
        id: "rename",
        label: t("instances.menu.rename"),
        onSelect: () => setAction({ kind: "rename", instance }),
      },
      {
        id: "duplicate",
        label: t("instances.menu.duplicate"),
        onSelect: () => setAction({ kind: "duplicate", instance }),
      },
      {
        id: "remove",
        label: t("instances.menu.remove"),
        onSelect: () => setAction({ kind: "delete", instance }),
      },
      {
        id: "export",
        label: t("instances.menu.export"),
        onSelect: () => void app.exportModpack(instance.id),
      },
      ...(instance.modpack
        ? [
            {
              id: "update-modpack",
              label: t("instances.menu.updateModpack"),
              onSelect: () => void app.updateModpack(instance.id),
            },
          ]
        : []),
      {
        id: "change-icon",
        label: t("instances.menu.changeIcon"),
        onSelect: () => void changeIcon(instance),
      },
      ...(instance.icon
        ? [
            {
              id: "reset-icon",
              label: t("instances.menu.resetIcon"),
              onSelect: () => void app.clearInstanceIcon(instance.id),
            },
          ]
        : []),
      { id: "sep-2", separator: true },
      {
        id: "folder",
        label: t("instances.menu.folder"),
        onSelect: () => void app.openInstanceFolder(instance.id),
      },
      { id: "sep-3", separator: true },
      { id: "manage", label: t("instances.menu.manage"), onSelect: () => openManage(instance) },
    ];
  }

  return (
    <div className="page instances-page">
      <header className="instances-toolbar">
        {searching ? (
          <div className="instances-search">
            <Field>
              <input
                type="text"
                placeholder={t("common.search")}
                value={query}
                autoFocus
                onChange={(event) => setQuery(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Escape") exitSearch();
                }}
              />
            </Field>
            <Button variant="text" title={t("instances.search.exit")} onClick={exitSearch}>
              <Icon name="close" />
            </Button>
          </div>
        ) : (
          <>
            <Button variant="tonal" loading={refreshing} onClick={() => void refreshList()}>
              <Icon name="refresh" />
              {t("common.refresh")}
            </Button>
            <Button variant="tonal" onClick={() => onNavigate("download")}>
              <Icon name="download" />
              {t("instances.toolbar.installGame")}
            </Button>
            <Button variant="tonal" loading={modpack.busy} onClick={() => void modpack.start()}>
              <Icon name="import" />
              {t("instances.toolbar.importModpack")}
            </Button>
            <Button variant="tonal" onClick={() => setSearching(true)}>
              <Icon name="search" />
              {t("common.search")}
            </Button>
          </>
        )}
      </header>

      <section className="instances-panel card">
        {app.instances.length === 0 ? (
          <div className="instances-empty">
            <img className="empty__art" src={MIYIN.cry} alt="" aria-hidden="true" />
            <p className="instances-empty__title">{t("instances.empty.title")}</p>
            <Button variant="primary" onClick={() => onNavigate("download")}>
              {t("instances.empty.action")}
            </Button>
          </div>
        ) : visible.length === 0 ? (
          <div className="instances-empty">
            <p className="instances-empty__title">{t("common.searchEmpty")}</p>
          </div>
        ) : (
          <ul className="instances-list" role="listbox" aria-label={t("instances.list")}>
            {visible.map((instance) => {
              const selected = instance.id === selectedId;
              return (
                <li
                  key={instance.id}
                  ref={selected ? selectedRow : undefined}
                  className={"instances-row" + (selected ? " instances-row--on" : "")}
                  role="option"
                  tabIndex={0}
                  aria-selected={selected}
                  onClick={() => void app.selectInstance(instance.id)}
                  onKeyDown={(event) => {
                    if (event.key !== "Enter" && event.key !== " ") return;
                    event.preventDefault();
                    void app.selectInstance(instance.id);
                  }}
                  onContextMenu={(event) => {
                    event.preventDefault();
                    setMenu({ instance, x: event.clientX, y: event.clientY });
                  }}
                >
                  <span className="instances-radio" aria-hidden="true" />
                  <span className="instances-icon">
                    <img
                      src={instanceIconSrc(instance, icons)}
                      alt=""
                      aria-hidden="true"
                      onError={(event) => {
                        event.currentTarget.src = DECOR.craftTable;
                      }}
                    />
                  </span>
                  <span className="instances-text">
                    <span className="instances-name" title={instance.name}>
                      {instance.name}
                    </span>
                    <span className="instances-sub">{instanceSubtitle(instance)}</span>
                  </span>
                  {isLaunching(app.launches[instance.id]) && (
                    <span className="tag tag--accent">
                      {launchStatusLabel(app.launches[instance.id])}
                    </span>
                  )}
                  <span className="instances-actions">
                    {instance.modpack && (
                      <Button
                        variant="text"
                        title={t("instances.menu.updateModpack")}
                        onClick={(event) => {
                          event.stopPropagation();
                          void app.updateModpack(instance.id);
                        }}
                      >
                        <Icon name="download" />
                      </Button>
                    )}
                    <Button
                      variant="text"
                      title={t("instances.menu.manage")}
                      onClick={(event) => {
                        event.stopPropagation();
                        openManage(instance);
                      }}
                    >
                      <Icon name="settings" />
                    </Button>
                    <Button
                      variant="text"
                      title={t("instances.row.more")}
                      onClick={(event) => {
                        event.stopPropagation();
                        const rect = event.currentTarget.getBoundingClientRect();
                        setMenu({
                          instance,
                          x: rect.right - MENU_WIDTH,
                          y: rect.bottom + 4,
                        });
                      }}
                    >
                      <Icon name="moreVert" />
                    </Button>
                  </span>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      {menu && (
        <FloatingMenu
          x={menu.x}
          y={menu.y}
          items={menuItems(menu.instance)}
          onClose={closeMenu}
        />
      )}

      {modpack.sheet}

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
