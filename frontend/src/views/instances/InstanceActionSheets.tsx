import { useState } from "react";

import {
  duplicateInstanceName,
  isInstanceNameTaken,
  validateInstanceName,
} from "../../api/instances";
import type { Instance } from "../../api/types";
import { useAppState } from "../../state/AppState";
import { Button, Field, Sheet } from "../../ui";

/** 管理菜单里需要弹窗确认的动作。 */
export type InstanceAction =
  | { kind: "rename"; instance: Instance }
  | { kind: "duplicate"; instance: Instance }
  | { kind: "delete"; instance: Instance };

/**
 * 重命名 / 复制实例的命名弹窗（对齐 HMCL `instance.manage.rename` 与
 * `instance.manage.duplicate` 的输入框）。
 *
 * 名称同时是实例目录名，因此按实例 id 规则校验，且不能与已有实例重名。
 */
export function InstanceNameSheet({
  mode,
  instance,
  existing,
  onClose,
}: {
  mode: "rename" | "duplicate";
  instance: Instance;
  /** 现有实例的 id 列表（用于查重）。 */
  existing: string[];
  onClose: () => void;
}) {
  const app = useAppState();
  const [name, setName] = useState(() =>
    mode === "rename" ? instance.id : duplicateInstanceName(instance.id),
  );
  const [busy, setBusy] = useState(false);

  const trimmed = name.trim();
  const formatError = validateInstanceName(trimmed);
  const taken =
    !formatError &&
    trimmed.toLowerCase() !== instance.id.toLowerCase() &&
    isInstanceNameTaken(trimmed, existing);
  const error = formatError || (taken ? "实例名称已存在" : "");

  async function submit(): Promise<void> {
    if (error || busy) return;
    setBusy(true);
    const ok =
      mode === "rename"
        ? await app.renameInstance(instance.id, trimmed)
        : await app.duplicateInstance(instance.id, trimmed);
    setBusy(false);
    if (ok) onClose();
  }

  return (
    <Sheet
      title={mode === "rename" ? "重命名实例" : "复制游戏实例"}
      onClose={onClose}
      actions={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button
            variant="primary"
            loading={busy}
            disabled={Boolean(error)}
            onClick={() => void submit()}
          >
            确定
          </Button>
        </>
      }
    >
      <Field label="实例名称" error={error || undefined} wide>
        <input
          type="text"
          value={name}
          autoFocus
          onChange={(event) => setName(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter") void submit();
          }}
        />
      </Field>
    </Sheet>
  );
}

/** 删除实例的确认弹窗（对齐 HMCL `instance.manage.remove`）。 */
export function InstanceDeleteSheet({
  instance,
  onClose,
}: {
  instance: Instance;
  onClose: () => void;
}) {
  const app = useAppState();
  const [busy, setBusy] = useState(false);

  async function submit(): Promise<void> {
    if (busy) return;
    setBusy(true);
    const ok = await app.deleteInstance(instance.id);
    setBusy(false);
    if (ok) onClose();
  }

  return (
    <Sheet
      title="删除实例"
      onClose={onClose}
      actions={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="danger" loading={busy} onClick={() => void submit()}>
            删除
          </Button>
        </>
      }
    >
      <p className="sheet__note">实例「{instance.name}」及其目录将一并删除，此操作无法撤销。</p>
    </Sheet>
  );
}
