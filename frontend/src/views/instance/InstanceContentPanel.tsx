import { useCallback, useEffect, useState } from "react";

import { api } from "../../api/bridge";
import {
  applyContentEnabled,
  applyContentRemoved,
  contentItemsOf,
  contentItemSubtitle,
  contentTabConfig,
  type ContentTab,
} from "../../api/instanceContent";
import type { ContentItem, InstanceContent } from "../../api/types";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Checkbox, Sheet } from "../../ui";

/**
 * 实例内容页签（对齐 HMCL 的 `ModListPage` / `ResourcePackListPage` / `WorldListPage` /
 * `ScreenshotsPage` / `ServersPage`）。
 *
 * 进入页签或点「刷新」时读取 `ListInstanceContent`；模组与资源包支持启用 / 禁用，
 * 模组 / 资源包 / 世界 / 截图支持删除（二次确认）；工具栏的「打开文件夹」调用
 * `OpenInstanceFolder` 打开对应子目录。
 */
export function InstanceContentPanel({ instanceId, tab }: { instanceId: string; tab: ContentTab }) {
  const app = useAppState();
  const config = contentTabConfig(tab);
  const [content, setContent] = useState<InstanceContent | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  /** 待确认删除的条目。 */
  const [pending, setPending] = useState<ContentItem | null>(null);
  const [removing, setRemoving] = useState(false);
  /** 正在启用 / 禁用的文件名（避免连点）。 */
  const [toggling, setToggling] = useState("");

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
      app.notify("error", "切换启用状态失败：" + errorText(cause));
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
      app.notify("error", "删除失败：" + errorText(cause));
    } finally {
      setRemoving(false);
    }
  }

  return (
    <section className="panel card inst-content">
      <header className="inst-content__bar">
        <h4 className="panel__title">{config.title}</h4>
        <div className="inst-content__actions">
          <Button variant="tonal" loading={loading} onClick={() => void load()}>
            刷新
          </Button>
          {config.field && (
            <Button variant="tonal" onClick={() => void app.openInstanceFolder(instanceId, config.folder)}>
              打开文件夹
            </Button>
          )}
        </div>
      </header>

      {error ? (
        <div className="inst-content__empty">
          <p className="inst-content__empty-title">读取失败</p>
          <p className="inst-content__empty-text">{error}</p>
          <Button variant="primary" onClick={() => void load()}>
            重试
          </Button>
        </div>
      ) : items.length === 0 ? (
        <div className="inst-content__empty">
          <p className="inst-content__empty-title">{loading ? "读取中…" : "暂无内容"}</p>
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
                  启用
                </Checkbox>
              )}
              {config.removable && (
                <Button variant="text" title="删除" onClick={() => setPending(item)}>
                  删除
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}

      {pending && (
        <Sheet
          title={"删除" + config.itemLabel}
          onClose={() => setPending(null)}
          actions={
            <>
              <Button onClick={() => setPending(null)}>取消</Button>
              <Button variant="danger" loading={removing} onClick={() => void confirmDelete()}>
                删除
              </Button>
            </>
          }
        >
          <p className="sheet__note">
            确定要删除{config.itemLabel}「{pending.name}」吗？此操作无法撤销。
          </p>
        </Sheet>
      )}
    </section>
  );
}
