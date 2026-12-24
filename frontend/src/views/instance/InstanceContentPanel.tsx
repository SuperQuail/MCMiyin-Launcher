import { useCallback, useEffect, useState } from "react";

import { formatBytes, formatDate } from "../../api/art";
import { api } from "../../api/bridge";
import {
  applyContentEnabled,
  applyContentRemoved,
  contentItemsOf,
  contentItemSubtitle,
  contentTabConfig,
  type ContentTab,
} from "../../api/instanceContent";
import type { ContentItem, InstanceContent, WorldBackup } from "../../api/types";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Checkbox, Sheet } from "../../ui";

/**
 * 实例内容页签（对齐 HMCL 的 `ModListPage` / `ResourcePackListPage` / `WorldListPage` /
 * `ScreenshotsPage` / `ServersPage`）。
 *
 * 进入页签或点「刷新」时读取 `ListInstanceContent`；模组与资源包支持启用 / 禁用，
 * 模组 / 资源包 / 世界 / 截图支持删除（二次确认）；工具栏的「打开文件夹」调用
 * `OpenInstanceFolder` 打开对应子目录。世界页签另有「备份」与「备份列表」
 * （对齐 HMCL `WorldListPage` 的备份管理：创建备份、恢复与删除）。
 */
export function InstanceContentPanel({ instanceId, tab }: { instanceId: string; tab: ContentTab }) {
  const app = useAppState();
  const { t } = useI18n();
  const config = contentTabConfig(tab);
  const [content, setContent] = useState<InstanceContent | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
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

  const savesTab = tab === "saves";

  const load = useCallback(async () => {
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
  }, [config.field, instanceId]);

  useEffect(() => {
    setContent(null);
    setPending(null);
    void load();
  }, [load]);

  const items = contentItemsOf(content, tab);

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

  return (
    <section className="panel card inst-content">
      <header className="inst-content__bar">
        <h4 className="panel__title">{config.title}</h4>
        <div className="inst-content__actions">
          <Button variant="tonal" loading={loading} onClick={() => void load()}>
            {t("common.refresh")}
          </Button>
          {savesTab && (
            <Button variant="tonal" onClick={() => void openBackups()}>
              {t("instance.content.backups")}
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
      ) : items.length === 0 ? (
        <div className="inst-content__empty">
          <p className="inst-content__empty-title">
            {loading ? t("common.loading") : t("common.empty")}
          </p>
        </div>
      ) : (
        <ul className="inst-content__list">
          {items.map((item) => (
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
                <Button
                  variant="text"
                  loading={backingUp === item.file_name}
                  title={t("instance.content.backup")}
                  onClick={() => void backupWorld(item)}
                >
                  {t("instance.content.backup")}
                </Button>
              )}
              {config.removable && (
                <Button variant="text" title={t("common.delete")} onClick={() => setPending(item)}>
                  {t("common.delete")}
                </Button>
              )}
            </li>
          ))}
        </ul>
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
