import { useCallback, useEffect, useMemo, useState } from "react";

import { formatBytes } from "../../api/art";
import { api } from "../../api/bridge";
import {
  firstNBTError,
  nbtEditable,
  nbtErrorMap,
  nbtHasChildren,
  nbtRowName,
  nbtSummary,
  updateNBTValue,
} from "../../api/nbt";
import { nbtKindLabel, type NBTFileEntry, type NBTNode } from "../../api/types";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Field } from "../../ui";
import { Icon } from "../../app/icons";

/** 文件按类别分组的顺序（与后端 `ListNBTFiles` 的排序一致）。 */
const KIND_ORDER = ["world", "player", "server"];

/** 路径 → 展开状态用的键。 */
function pathKey(path: number[]): string {
  return path.join(".");
}

/** 初次读取时的展开状态：根节点与它下面第一层的 compound / list 展开。 */
function initialExpanded(tree: NBTNode): Set<string> {
  const keys = new Set<string>([""]);
  (tree.children ?? []).forEach((child, index) => {
    if (nbtHasChildren(child)) keys.add(String(index));
  });
  return keys;
}

/**
 * 实例的「NBT 编辑」页签：左侧文件列表，右侧可展开的标签树。
 *
 * 文件清单来自 `ListNBTFiles`，选中后读取 `ReadNBTFile`；标量与数组可以就地修改取值，
 * 「保存」把整棵树（含未改动的节点）原样回传给 `WriteNBTFile`。取值非法时禁用保存并标红。
 */
export function InstanceNBTPanel({ instanceId }: { instanceId: string }) {
  const app = useAppState();
  const { t } = useI18n();
  const [files, setFiles] = useState<NBTFileEntry[]>([]);
  const [filesLoading, setFilesLoading] = useState(false);
  const [filesError, setFilesError] = useState("");
  const [selected, setSelected] = useState("");
  const [tree, setTree] = useState<NBTNode | null>(null);
  const [treeLoading, setTreeLoading] = useState(false);
  const [treeError, setTreeError] = useState("");
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set([""]));
  const [saving, setSaving] = useState(false);

  const loadFiles = useCallback(async () => {
    setFilesLoading(true);
    setFilesError("");
    try {
      setFiles(await api.listNBTFiles(instanceId));
    } catch (error) {
      setFilesError(errorText(error));
    } finally {
      setFilesLoading(false);
    }
  }, [instanceId]);

  const loadTree = useCallback(
    async (relativePath: string) => {
      setTreeLoading(true);
      setTreeError("");
      try {
        const next = await api.readNBTFile(instanceId, relativePath);
        setTree(next);
        setExpanded(initialExpanded(next));
      } catch (error) {
        setTree(null);
        setTreeError(errorText(error));
      } finally {
        setTreeLoading(false);
      }
    },
    [instanceId],
  );

  useEffect(() => {
    setSelected("");
    setTree(null);
    setTreeError("");
    void loadFiles();
  }, [loadFiles]);

  const groups = useMemo(() => {
    const ordered = [...files].sort((a, b) => {
      const left = KIND_ORDER.indexOf(a.kind);
      const right = KIND_ORDER.indexOf(b.kind);
      if (left !== right) return left - right;
      return a.name.localeCompare(b.name);
    });
    const result: { kind: string; entries: NBTFileEntry[] }[] = [];
    for (const entry of ordered) {
      const last = result[result.length - 1];
      if (last && last.kind === entry.kind) last.entries.push(entry);
      else result.push({ kind: entry.kind, entries: [entry] });
    }
    return result;
  }, [files]);

  const errors = useMemo(() => (tree ? nbtErrorMap(tree) : {}), [tree]);
  const firstError = tree ? firstNBTError(tree) : "";

  function selectFile(entry: NBTFileEntry): void {
    setSelected(entry.path);
    setTree(null);
    void loadTree(entry.path);
  }

  function toggle(path: number[]): void {
    const key = pathKey(path);
    setExpanded((current) => {
      const next = new Set(current);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }

  function edit(path: number[], value: string): void {
    setTree((current) => (current ? updateNBTValue(current, path, value) : current));
  }

  async function save(): Promise<void> {
    if (!tree || !selected || saving || firstError) return;
    setSaving(true);
    try {
      await api.writeNBTFile(instanceId, selected, tree);
      app.notify("success", t("nbt.saved"));
    } catch (error) {
      app.notify("error", t("nbt.saveFailed", { error: errorText(error) }));
    } finally {
      setSaving(false);
    }
  }

  /** 递归渲染一层节点（返回 JSX，不用子组件以避免每次改动重挂载输入框）。 */
  function renderNode(node: NBTNode, index: number, parentType: string, path: number[]) {
    const key = pathKey(path);
    const open = expanded.has(key);
    const children = node.children ?? [];
    const canExpand = nbtHasChildren(node);
    const editable = nbtEditable(node);
    const error = errors[key] ?? "";
    const name = nbtRowName(node, index, parentType);
    return (
      <li key={key || "root"} className="nbt-node">
        <div className="nbt-node__row">
          {canExpand ? (
            <Button
              variant="text"
              title={open ? t("nbt.collapse") : t("nbt.expand")}
              onClick={() => toggle(path)}
            >
              <span className={"nbt-node__caret" + (open ? " nbt-node__caret--open" : "")}>
                <Icon name="caret" />
              </span>
            </Button>
          ) : (
            <span className="nbt-node__spacer" aria-hidden="true" />
          )}
          <span className="nbt-node__name" title={name}>
            {name}
          </span>
          <span className="nbt-node__type">{node.type}</span>
          {editable ? (
            <Field invalid={Boolean(error)}>
              <input
                type="text"
                value={node.value ?? ""}
                title={error || undefined}
                onChange={(event) => edit(path, event.target.value)}
              />
            </Field>
          ) : (
            <span className="nbt-node__summary">{nbtSummary(node)}</span>
          )}
        </div>
        {canExpand && open && children.length > 0 && (
          <ul className="nbt-tree">
            {children.map((child, childIndex) =>
              renderNode(child, childIndex, node.type, [...path, childIndex]),
            )}
          </ul>
        )}
      </li>
    );
  }

  return (
    <section className="panel card inst-nbt">
      <header className="inst-content__bar">
        <h4 className="panel__title">{t("instance.tab.nbt")}</h4>
        <div className="inst-content__actions">
          <Button variant="tonal" loading={filesLoading} onClick={() => void loadFiles()}>
            {t("common.refresh")}
          </Button>
          <Button
            variant="primary"
            loading={saving}
            disabled={!tree || Boolean(firstError)}
            onClick={() => void save()}
          >
            {t("common.save")}
          </Button>
        </div>
      </header>

      <div className="inst-nbt__body">
        <aside className="inst-nbt__files">
          {filesError ? (
            <div className="inst-content__empty">
              <p className="inst-content__empty-title">{t("common.loadFailed")}</p>
              <p className="inst-content__empty-text">{filesError}</p>
              <Button variant="primary" onClick={() => void loadFiles()}>
                {t("common.retry")}
              </Button>
            </div>
          ) : files.length === 0 ? (
            <div className="inst-content__empty">
              <p className="inst-content__empty-title">
                {filesLoading ? t("common.loading") : t("common.empty")}
              </p>
            </div>
          ) : (
            groups.map((group) => (
              <div key={group.kind} className="inst-nbt__group">
                <p className="inst-nbt__group-title">{nbtKindLabel(group.kind)}</p>
                <ul className="inst-nbt__list">
                  {group.entries.map((entry) => (
                    <li key={entry.path}>
                      <Button
                        variant="text"
                        onClick={() => selectFile(entry)}
                        title={entry.path}
                      >
                        <span
                          className={
                            "inst-nbt__file" + (selected === entry.path ? " inst-nbt__file--on" : "")
                          }
                        >
                          <span className="inst-nbt__file-name">{entry.name}</span>
                          <span className="inst-nbt__file-size">{formatBytes(entry.size)}</span>
                        </span>
                      </Button>
                    </li>
                  ))}
                </ul>
              </div>
            ))
          )}
        </aside>

        <div className="inst-nbt__tree">
          {treeError ? (
            <div className="inst-content__empty">
              <p className="inst-content__empty-title">{t("common.loadFailed")}</p>
              <p className="inst-content__empty-text">{treeError}</p>
              {selected && (
                <Button variant="primary" onClick={() => void loadTree(selected)}>
                  {t("common.retry")}
                </Button>
              )}
            </div>
          ) : treeLoading ? (
            <div className="inst-content__empty">
              <p className="inst-content__empty-title">{t("common.loading")}</p>
            </div>
          ) : !tree ? (
            <div className="inst-content__empty">
              <p className="inst-content__empty-title">{t("nbt.pick")}</p>
            </div>
          ) : (
            <>
              <ul className="nbt-tree nbt-tree--root">{renderNode(tree, 0, "compound", [])}</ul>
              {firstError && <p className="inst-nbt__error">{firstError}</p>}
            </>
          )}
        </div>
      </div>
    </section>
  );
}
