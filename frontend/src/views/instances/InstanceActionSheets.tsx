import { useState } from "react";

import {
  duplicateInstanceName,
  isInstanceNameTaken,
  validateInstanceName,
} from "../../api/instances";
import type { Instance } from "../../api/types";
import { useI18n } from "../../i18n";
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
  const { t } = useI18n();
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
  const error = formatError || (taken ? t("common.instanceNameTaken") : "");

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
      title={mode === "rename" ? t("instances.rename.title") : t("instances.menu.duplicate")}
      onClose={onClose}
      actions={
        <>
          <Button onClick={onClose}>{t("common.cancel")}</Button>
          <Button
            variant="primary"
            loading={busy}
            disabled={Boolean(error)}
            onClick={() => void submit()}
          >
            {t("common.confirm")}
          </Button>
        </>
      }
    >
      <Field label={t("common.instanceName")} error={error || undefined} wide>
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
  const { t } = useI18n();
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
      title={t("instances.delete.title")}
      onClose={onClose}
      actions={
        <>
          <Button onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="danger" loading={busy} onClick={() => void submit()}>
            {t("common.delete")}
          </Button>
        </>
      }
    >
      <p className="sheet__note">{t("instances.delete.confirm", { name: instance.name })}</p>
    </Sheet>
  );
}
