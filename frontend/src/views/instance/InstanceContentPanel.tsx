import { useCallback, useEffect, useRef, useState } from "react";

import { formatBytes, formatDate } from "../../api/art";
import { api } from "../../api/bridge";
import {
  applyContentEnabled,
  applyContentRemoved,
  contentItemsOf,
  contentItemSubtitle,
  contentTabConfig,
  filterContentItems,
  type ContentTab,
} from "../../api/instanceContent";
import type {
  ContentItem,
  ContentKindRemote,
  InstanceContent,
  InstanceServer,
  LocalFileUpdate,
  WorldBackup,
} from "../../api/types";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Checkbox, Field, Sheet } from "../../ui";
import { FloatingMenu, type MenuEntry } from "../../app/FloatingMenu";
import { Icon } from "../../app/icons";
import { ServerFormSheet, WorldNameSheet } from "./InstanceContentSheets";

/** 世界行「更多」菜单的宽度（用它把菜单右对齐到触发按钮上）。 */
const MENU_WIDTH = 160;

/** 截图页签里一次最多加载多少张缩略图（避免列表很长时发出大量请求）。 */
const THUMBNAIL_LIMIT = 24;

/** 页签对应的远程内容类型；没有对应关系时返回空串（不能检查更新）。 */
function remoteKindOf(tab: ContentTab): ContentKindRemote | "" {
  if (tab === "mods") return "mod";
  if (tab === "resourcepacks") return "resourcepack";
  return "";
}

/**
 * 实例内容页签（对齐 HMCL 的 `ModListPage` / `ResourcePackListPage` / `WorldListPage` /
 * `ScreenshotsPage` / `ServersPage`）。
 *
 * 进入页签或点「刷新」时读取 `ListInstanceContent`（服务器页签读 `ListInstanceServers`）。
 * 模组与资源包支持启用 / 禁用；模组 / 资源包 / 世界 / 截图支持删除（二次确认）。
 * 世界页签另有「导入世界」与每行的「更多」菜单（重命名 / 复制 / 导出 / 备份 / 删除）
 * 及「备份列表」；服务器页签支持添加 / 编辑 / 删除；截图页签以缩略图网格展示，
 * 点击可看大图。
 */
export function InstanceContentPanel({ instanceId, tab }: { instanceId: string; tab: ContentTab }) {
  const app = useAppState();
  const { t } = useI18n();
  const config = contentTabConfig(tab);
  const [content, setContent] = useState<InstanceContent | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  /** 名称搜索词（对齐 HMCL 内容页签的搜索框）。 */
  const [query, setQuery] = useState("");
  /** 待确认删除的条目。 */
  const [pending, setPending] = useState<ContentItem | null>(null);
  const [removing, setRemoving] = useState(false);
  /** 正在启用 / 禁用的文件名（避免连点）。 */
  const [toggling, setToggling] = useState("");
  /** 正在备份的存档目录名（避免连点）。 */
  const [backingUp, setBackingUp] = useState("");
  /** 备份列表弹窗与其中的备份条目。 */
  const [backupsOpen, setBackupsOpen] = useState(false);
  const [backups, setBackups] = useState<WorldBackup[]>([]);
  const [backupsLoading, setBackupsLoading] = useState(false);
  /** 备份列表里待确认的恢复 / 删除动作。 */
  const [backupAction, setBackupAction] = useState<{ kind: "restore" | "delete"; backup: WorldBackup } | null>(null);
  const [backupBusy, setBackupBusy] = useState(false);
  /** 内容更新弹窗：条目列表、加载与逐项更新状态。 */
  const [updatesOpen, setUpdatesOpen] = useState(false);
  const [updates, setUpdates] = useState<LocalFileUpdate[]>([]);
  const [updatesLoading, setUpdatesLoading] = useState(false);
  const [updatesError, setUpdatesError] = useState("");
  const [updatingFile, setUpdatingFile] = useState("");
  /** 世界行的「更多」菜单。 */
  const [rowMenu, setRowMenu] = useState<{ item: ContentItem; x: number; y: number } | null>(null);
  /** 存档重命名 / 复制弹窗。 */
  const [worldDialog, setWorldDialog] = useState<{ mode: "rename" | "copy"; item: ContentItem } | null>(
    null,
  );
  /** 正在导入世界（避免连点）。 */
  const [importingWorld, setImportingWorld] = useState(false);
  /** 服务器列表（`ListInstanceServers`）。 */
  const [servers, setServers] = useState<InstanceServer[] | null>(null);
  /** 服务器添加 / 编辑弹窗：`index` 为 `null` 表示添加。 */
  const [serverDialog, setServerDialog] = useState<{ index: number | null } | null>(null);
  /** 待确认删除的服务器下标。 */
  const [serverPending, setServerPending] = useState<number | null>(null);
  const [serverBusy, setServerBusy] = useState(false);
  /** 截图缩略图（文件名 → data URI）。 */
  const [thumbs, setThumbs] = useState<Record<string, string>>({});
  const requestedThumbs = useRef(new Set<string>());
  const alive = useRef(true);
  /** 待预览的截图。 */
  const [shotPreview, setShotPreview] = useState<ContentItem | null>(null);

  const savesTab = tab === "saves";
  const serversTab = tab === "servers";
  const shotsTab = tab === "screenshots";

  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  const load = useCallback(async () => {
    if (tab === "servers") {
      setLoading(true);
      setError("");
      try {
        setServers(await api.listInstanceServers(instanceId));
      } catch (cause) {
        setError(t("instance.content.serversFailed", { error: errorText(cause) }));
      } finally {
        setLoading(false);
      }
      return;
    }
    if (!config.field) return;
    setLoading(true);
    setError("");
    try {
      setContent(await api.listInstanceContent(instanceId));
    } catch (cause) {
      setError(errorText(cause));
    } finally {
      setLoading(false);
    }
  }, [config.field, instanceId, tab, t]);

  useEffect(() => {
    setContent(null);
    setServers(null);
    setPending(null);
    setServerPending(null);
    setQuery("");
    void load();
  }, [load]);

  const items = contentItemsOf(content, tab);
  const visible = filterContentItems(items, query);
  const serverList = servers ?? [];
  const needle = query.trim().toLowerCase();
  const visibleServers = serverList
    .map((server, index) => ({ server, index }))
    .filter(
      ({ server }) =>
        !needle ||
        server.name.toLowerCase().includes(needle) ||
        server.address.toLowerCase().includes(needle),
    );
  const listEmpty = serversTab ? serverList.length === 0 : items.length === 0;
  const visibleEmpty = serversTab ? visibleServers.length === 0 : visible.length === 0;

  // 截图缩略图：只加载当前可见的前若干张，失败的保持占位不重试
  useEffect(() => {
    if (!shotsTab) return;
    for (const item of visible.slice(0, THUMBNAIL_LIMIT)) {
      if (requestedThumbs.current.has(item.file_name)) continue;
      requestedThumbs.current.add(item.file_name);
      void api
        .getScreenshotThumbnail(instanceId, item.file_name)
        .then((src) => {
          if (!alive.current || !src) return;
          setThumbs((current) => ({ ...current, [item.file_name]: src }));
        })
        .catch(() => {
          // 缩略图读取失败时保留文件名占位，不提示错误
        });
    }
  }, [shotsTab, visible, instanceId]);

  async function toggle(item: ContentItem, enabled: boolean): Promise<void> {
    if (!config.kind || toggling) return;
    setToggling(item.file_name);
    try {
      await api.setContentEnabled(instanceId, config.kind, item.file_name, enabled);
      setContent((current) =>
        current ? applyContentEnabled(current, config.kind!, item.file_name, enabled) : current,
      );
    } catch (cause) {
      app.notify("error", t("instance.content.toggleFailed", { error: errorText(cause) }));
    } finally {
      setToggling("");
    }
  }

  async function confirmDelete(): Promise<void> {
    if (!pending || !config.kind || removing) return;
    setRemoving(true);
    try {
      await api.deleteContent(instanceId, config.kind, pending.file_name);
      setContent((current) =>
        current ? applyContentRemoved(current, config.kind!, pending.file_name) : current,
      );
      setPending(null);
    } catch (cause) {
      app.notify("error", t("instance.content.deleteFailed", { error: errorText(cause) }));
    } finally {
      setRemoving(false);
    }
  }

  /** 打开「检查更新」弹窗并读取可用更新。 */
  async function openUpdates(): Promise<void> {
    if (!config.kind) return;
    setUpdatesOpen(true);
    setUpdatesLoading(true);
    setUpdatesError("");
    try {
      setUpdates(await api.checkInstanceContentUpdates(instanceId, config.kind, false));
    } catch (cause) {
      setUpdatesError(t("instance.content.updatesFailed", { error: errorText(cause) }));
      setUpdates([]);
    } finally {
      setUpdatesLoading(false);
    }
  }

  /** 安装一条可更新版本；成功后从列表里去掉并刷新本地内容。 */
  async function installUpdate(update: LocalFileUpdate): Promise<boolean> {
    const remoteKind = remoteKindOf(tab);
    if (!remoteKind || !update.new_version_id) return false;
    try {
      await app.installContent(
        {
          source: update.source === "curseforge" ? "curseforge" : "modrinth",
          kind: remoteKind,
          project_id: update.current_project_id ?? "",
          version_id: update.new_version_id,
          instance_id: instanceId,
        },
        update.base_name,
      );
      setUpdates((current) => current.filter((item) => item.file_name !== update.file_name));
      return true;
    } catch (cause) {
      setUpdatesError(t("instance.content.updateFailed", { error: errorText(cause) }));
      return false;
    }
  }

  async function updateOne(update: LocalFileUpdate): Promise<void> {
    if (updatingFile) return;
    setUpdatingFile(update.file_name);
    setUpdatesError("");
    const ok = await installUpdate(update);
    setUpdatingFile("");
    if (ok) {
      app.notify("success", t("instance.content.updateDone", { count: 1 }));
      await load();
    }
  }

  async function updateAll(): Promise<void> {
    if (updatingFile) return;
    setUpdatesError("");
    let count = 0;
    for (const update of [...updates]) {
      setUpdatingFile(update.file_name);
      const ok = await installUpdate(update);
      if (ok) count += 1;
    }
    setUpdatingFile("");
    if (count > 0) {
      app.notify("success", t("instance.content.updateDone", { count }));
      await load();
    }
  }

  /** 读取备份列表（打开弹窗、备份完成与恢复 / 删除之后都调用）。 */
  async function loadBackups(): Promise<void> {
    setBackupsLoading(true);
    try {
      setBackups(await api.listWorldBackups(instanceId));
    } catch (cause) {
      app.notify("error", t("instance.content.backupsFailed", { error: errorText(cause) }));
    } finally {
      setBackupsLoading(false);
    }
  }

  async function openBackups(): Promise<void> {
    setBackupsOpen(true);
    setBackupAction(null);
    await loadBackups();
  }

  async function backupWorld(item: ContentItem): Promise<void> {
    if (backingUp) return;
    setBackingUp(item.file_name);
    try {
      const path = await api.backupWorld(instanceId, item.file_name);
      app.notify("success", t("instance.content.backupCreated", { path: path || item.name }));
      if (backupsOpen) await loadBackups();
    } catch (cause) {
      app.notify("error", t("instance.content.backupCreateFailed", { error: errorText(cause) }));
    } finally {
      setBackingUp("");
    }
  }

  async function confirmBackupAction(): Promise<void> {
    if (!backupAction || backupBusy) return;
    setBackupBusy(true);
    try {
      if (backupAction.kind === "restore") {
        const world = await api.restoreWorldBackup(instanceId, backupAction.backup.path);
        app.notify(
          "success",
          t("instance.content.restored", { name: world || backupAction.backup.world }),
        );
        await load();
      } else {
        await api.deleteWorldBackup(instanceId, backupAction.backup.path);
        app.notify("info", t("instance.content.backupDeleted"));
      }
      setBackupAction(null);
      await loadBackups();
    } catch (cause) {
      const key =
        backupAction.kind === "restore"
          ? "instance.content.restoreFailed"
          : "instance.content.deleteBackupFailed";
      app.notify("error", t(key, { error: errorText(cause) }));
    } finally {
      setBackupBusy(false);
    }
  }

  /** 导入世界：用户取消（返回空串）时什么都不做。 */
  async function importWorld(): Promise<void> {
    if (importingWorld) return;
    setImportingWorld(true);
    const name = await app.importWorld(instanceId);
    setImportingWorld(false);
    if (name) await load();
  }

  /** 世界行的「更多」菜单（对齐 HMCL `WorldListPage` 的行操作）。 */
  function worldMenuItems(item: ContentItem): MenuEntry[] {
    return [
      {
        id: "rename",
        label: t("common.rename"),
        onSelect: () => setWorldDialog({ mode: "rename", item }),
      },
      { id: "copy", label: t("common.copy"), onSelect: () => setWorldDialog({ mode: "copy", item }) },
      {
        id: "export",
        label: t("common.export"),
        onSelect: () => void app.exportWorld(instanceId, item.file_name),
      },
      { id: "sep", separator: true },
      { id: "delete", label: t("common.delete"), onSelect: () => setPending(item) },
    ];
  }

  /** 保存服务器列表：提交完整列表，成功后同步本地状态。 */
  async function saveServers(next: InstanceServer[]): Promise<boolean> {
    const ok = await app.saveInstanceServers(instanceId, next);
    if (ok) setServers(next);
    return ok;
  }

  async function submitServer(server: InstanceServer): Promise<boolean> {
    const list = serverList;
    const index = serverDialog?.index ?? null;
    const next =
      index === null ? [...list, server] : list.map((item, at) => (at === index ? server : item));
    const ok = await saveServers(next);
    if (ok) {
      app.notify(
        "success",
        t(index === null ? "instance.content.serverAdded" : "instance.content.serverUpdated"),
      );
    }
    return ok;
  }

  async function confirmDeleteServer(): Promise<void> {
    if (serverPending === null || serverBusy) return;
    setServerBusy(true);
    const next = serverList.filter((_, index) => index !== serverPending);
    const ok = await saveServers(next);
    setServerBusy(false);
    if (!ok) return;
    setServerPending(null);
    app.notify("info", t("instance.content.serverDeleted"));
  }

  return (
    <section className="panel card inst-content">
      <header className="inst-content__bar">
        <h4 className="panel__title">{config.title}</h4>
        {config.field && !listEmpty && (
          <div className="inst-content__search">
            <Field>
              <input
                type="text"
                placeholder={t("common.search")}
                value={query}
                onChange={(event) => setQuery(event.target.value)}
              />
            </Field>
          </div>
        )}
        <div className="inst-content__actions">
          <Button variant="tonal" loading={loading} onClick={() => void load()}>
            {t("common.refresh")}
          </Button>
          {remoteKindOf(tab) && (
            <Button variant="tonal" onClick={() => void openUpdates()}>
              {t("instance.content.checkUpdates")}
            </Button>
          )}
          {savesTab && (
            <>
              <Button variant="tonal" loading={importingWorld} onClick={() => void importWorld()}>
                {t("instance.content.importWorld")}
              </Button>
              <Button variant="tonal" onClick={() => void openBackups()}>
                {t("instance.content.backups")}
              </Button>
            </>
          )}
          {serversTab && (
            <Button variant="tonal" onClick={() => setServerDialog({ index: null })}>
              {t("instance.content.serverAdd")}
            </Button>
          )}
          {config.field && (
            <Button variant="tonal" onClick={() => void app.openInstanceFolder(instanceId, config.folder)}>
              {t("common.openFolder")}
            </Button>
          )}
        </div>
      </header>

      {error ? (
        <div className="inst-content__empty">
          <p className="inst-content__empty-title">{t("common.loadFailed")}</p>
          <p className="inst-content__empty-text">{error}</p>
          <Button variant="primary" onClick={() => void load()}>
            {t("common.retry")}
          </Button>
        </div>
      ) : listEmpty ? (
        <div className="inst-content__empty">
          <p className="inst-content__empty-title">
            {loading ? t("common.loading") : t("common.empty")}
          </p>
        </div>
      ) : visibleEmpty ? (
        <div className="inst-content__empty">
          <p className="inst-content__empty-title">{t("common.searchEmpty")}</p>
        </div>
      ) : shotsTab ? (
        <ul className="inst-shots">
          {visible.map((item) => (
            <li key={item.file_name} className="inst-shots__item">
              <div className="inst-shots__thumb">
                <Button
                  variant="text"
                  title={t("instance.content.shotPreview")}
                  onClick={() => setShotPreview(item)}
                >
                  {thumbs[item.file_name] ? (
                    <img src={thumbs[item.file_name]} alt="" />
                  ) : (
                    <span className="inst-shots__fallback">{t("instance.content.shotMissing")}</span>
                  )}
                </Button>
              </div>
              <div className="inst-shots__text">
                <span className="inst-shots__name" title={item.file_name}>
                  {item.name}
                </span>
                <span className="inst-shots__sub">{contentItemSubtitle(item)}</span>
              </div>
              <Button variant="text" title={t("common.delete")} onClick={() => setPending(item)}>
                {t("common.delete")}
              </Button>
            </li>
          ))}
        </ul>
      ) : serversTab ? (
        <ul className="inst-content__list">
          {visibleServers.map(({ server, index }) => (
            <li key={server.address + "#" + index} className="inst-content__row">
              <div className="inst-content__text">
                <span className="inst-content__name" title={server.name}>
                  {server.name}
                </span>
                <span className="inst-content__sub" title={server.address}>
                  {server.address}
                </span>
              </div>
              {server.accept_textures && (
                <span className="tag">{t("instance.content.serverAcceptTextures")}</span>
              )}
              <Button variant="text" onClick={() => setServerDialog({ index })}>
                {t("common.edit")}
              </Button>
              <Button variant="text" onClick={() => setServerPending(index)}>
                {t("common.delete")}
              </Button>
            </li>
          ))}
        </ul>
      ) : (
        <ul className="inst-content__list">
          {visible.map((item) => (
            <li
              key={item.file_name}
              className={
                "inst-content__row" +
                (config.toggleable && !item.enabled ? " inst-content__row--off" : "")
              }
            >
              <div className="inst-content__text">
                <span className="inst-content__name" title={item.file_name}>
                  {item.name}
                </span>
                <span className="inst-content__sub">{contentItemSubtitle(item)}</span>
              </div>

              {config.toggleable && (
                <Checkbox
                  checked={item.enabled}
                  disabled={toggling === item.file_name}
                  onChange={(checked) => void toggle(item, checked)}
                >
                  {t("common.enable")}
                </Checkbox>
              )}
              {savesTab && (
                <>
                  <Button
                    variant="text"
                    loading={backingUp === item.file_name}
                    title={t("instance.content.backup")}
                    onClick={() => void backupWorld(item)}
                  >
                    {t("instance.content.backup")}
                  </Button>
                  <Button
                    variant="text"
                    title={t("instance.content.more")}
                    onClick={(event) => {
                      const rect = event.currentTarget.getBoundingClientRect();
                      setRowMenu({ item, x: rect.right - MENU_WIDTH, y: rect.bottom + 4 });
                    }}
                  >
                    <Icon name="moreVert" />
                  </Button>
                </>
              )}
              {config.removable && !savesTab && (
                <Button variant="text" title={t("common.delete")} onClick={() => setPending(item)}>
                  {t("common.delete")}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}

      {rowMenu && (
        <FloatingMenu
          x={rowMenu.x}
          y={rowMenu.y}
          items={worldMenuItems(rowMenu.item)}
          onClose={() => setRowMenu(null)}
        />
      )}

      {worldDialog && (
        <WorldNameSheet
          key={worldDialog.mode + worldDialog.item.file_name}
          mode={worldDialog.mode}
          instanceId={instanceId}
          item={worldDialog.item}
          existing={items.map((item) => item.file_name)}
          onClose={() => setWorldDialog(null)}
          onDone={() => void load()}
        />
      )}

      {serverDialog && (
        <ServerFormSheet
          key={serverDialog.index ?? "add"}
          server={serverDialog.index === null ? null : serverList[serverDialog.index] ?? null}
          onClose={() => setServerDialog(null)}
          onSubmit={submitServer}
        />
      )}

      {serverPending !== null && (
        <Sheet
          title={t("instance.content.serverDeleteTitle")}
          onClose={() => setServerPending(null)}
          actions={
            <>
              <Button onClick={() => setServerPending(null)}>{t("common.cancel")}</Button>
              <Button variant="danger" loading={serverBusy} onClick={() => void confirmDeleteServer()}>
                {t("common.delete")}
              </Button>
            </>
          }
        >
          <p className="sheet__note">
            {t("instance.content.serverDeleteConfirm", {
              name: serverList[serverPending]?.name ?? "",
            })}
          </p>
        </Sheet>
      )}

      {shotPreview && (
        <Sheet
          className="inst-shot-sheet"
          title={t("instance.content.shotPreview")}
          onClose={() => setShotPreview(null)}
          actions={<Button onClick={() => setShotPreview(null)}>{t("common.close")}</Button>}
        >
          {thumbs[shotPreview.file_name] ? (
            <img className="inst-shot-sheet__img" src={thumbs[shotPreview.file_name]} alt="" />
          ) : (
            <p className="sheet__note">{t("instance.content.shotMissing")}</p>
          )}
          <p className="sheet__note">
            {[shotPreview.name, contentItemSubtitle(shotPreview)].filter(Boolean).join(" · ")}
          </p>
        </Sheet>
      )}

      {pending && (
        <Sheet
          title={t("instance.content.deleteTitle", { label: config.itemLabel })}
          onClose={() => setPending(null)}
          actions={
            <>
              <Button onClick={() => setPending(null)}>{t("common.cancel")}</Button>
              <Button variant="danger" loading={removing} onClick={() => void confirmDelete()}>
                {t("common.delete")}
              </Button>
            </>
          }
        >
          <p className="sheet__note">
            {t("instance.content.deleteConfirm", { label: config.itemLabel, name: pending.name })}
          </p>
        </Sheet>
      )}

      {updatesOpen && (
        <Sheet
          className="inst-updates"
          title={t("instance.content.updatesTitle")}
          onClose={() => setUpdatesOpen(false)}
          actions={
            <>
              {updates.length > 1 && (
                <Button variant="tonal" loading={updatingFile !== ""} onClick={() => void updateAll()}>
                  {t("instance.content.updateAll")}
                </Button>
              )}
              <Button onClick={() => setUpdatesOpen(false)}>{t("common.close")}</Button>
            </>
          }
        >
          {updatesError ? (
            <p className="sheet__note">{updatesError}</p>
          ) : updatesLoading ? (
            <p className="sheet__note">{t("common.loading")}</p>
          ) : updates.length === 0 ? (
            <p className="sheet__note">{t("instance.content.updatesEmpty")}</p>
          ) : (
            <ul className="inst-updates__list">
              {updates.map((update) => (
                <li key={update.file_name} className="inst-updates__row">
                  <span className="inst-updates__text">
                    <span className="inst-updates__name" title={update.file_name}>
                      {update.base_name}
                    </span>
                    <span className="inst-updates__sub">
                      {t("instance.content.updateVersion", {
                        from: update.current_version_name ?? "",
                        to: update.new_version_name,
                      })}
                    </span>
                  </span>
                  <Button
                    variant="tonal"
                    loading={updatingFile === update.file_name}
                    disabled={updatingFile !== "" && updatingFile !== update.file_name}
                    onClick={() => void updateOne(update)}
                  >
                    {t("instance.content.updateOne")}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </Sheet>
      )}

      {backupsOpen && (
        <Sheet
          className="inst-backups"
          title={
            backupAction
              ? backupAction.kind === "restore"
                ? t("instance.content.restoreTitle")
                : t("instance.content.deleteBackupTitle")
              : t("instance.content.backups")
          }
          onClose={() => {
            setBackupsOpen(false);
            setBackupAction(null);
          }}
          actions={
            backupAction ? (
              <>
                <Button onClick={() => setBackupAction(null)}>{t("common.cancel")}</Button>
                <Button
                  variant={backupAction.kind === "restore" ? "primary" : "danger"}
                  loading={backupBusy}
                  onClick={() => void confirmBackupAction()}
                >
                  {backupAction.kind === "restore" ? t("common.restore") : t("common.delete")}
                </Button>
              </>
            ) : (
              <Button onClick={() => setBackupsOpen(false)}>{t("common.close")}</Button>
            )
          }
        >
          {backupAction ? (
            <p className="sheet__note">
              {backupAction.kind === "restore"
                ? t("instance.content.restoreConfirm", { name: backupAction.backup.world })
                : t("instance.content.deleteBackupConfirm", { name: backupAction.backup.world })}
            </p>
          ) : backups.length === 0 ? (
            <p className="sheet__note">
              {backupsLoading ? t("common.loading") : t("instance.content.noBackups")}
            </p>
          ) : (
            <ul className="inst-backups__list">
              {backups.map((backup) => (
                <li key={backup.path} className="inst-backups__row">
                  <span className="inst-backups__text">
                    <span className="inst-backups__name" title={backup.path}>
                      {backup.world}
                    </span>
                    <span className="inst-backups__sub">
                      {[formatBytes(backup.size), formatDate(backup.created)].filter(Boolean).join(" · ")}
                    </span>
                  </span>
                  <Button
                    variant="text"
                    onClick={() => setBackupAction({ kind: "restore", backup })}
                  >
                    {t("common.restore")}
                  </Button>
                  <Button
                    variant="text"
                    onClick={() => setBackupAction({ kind: "delete", backup })}
                  >
                    {t("common.delete")}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </Sheet>
      )}
    </section>
  );
}
