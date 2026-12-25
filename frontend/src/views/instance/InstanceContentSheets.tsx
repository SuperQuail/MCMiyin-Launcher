import { useState } from "react";

import { duplicateWorldName, validateWorldName } from "../../api/instanceContent";
import type { ContentItem, InstanceServer } from "../../api/types";
import { useI18n } from "../../i18n";
import { useAppState } from "../../state/AppState";
import { Button, Checkbox, Field, Sheet } from "../../ui";

/**
 * 存档重命名 / 复制的命名弹窗。
 *
 * 存档名同时是 `saves` 下的目录名，因此按后端 `checkWorldName` 的规则校验，
 * 且不能与已有存档重名。
 */
export function WorldNameSheet({
  mode,
  instanceId,
  item,
  existing,
  onClose,
  onDone,
}: {
  mode: "rename" | "copy";
  instanceId: string;
  item: ContentItem;
  /** 现有存档目录名（用于查重）。 */
  existing: string[];
  onClose: () => void;
  onDone: () => void;
}) {
  const app = useAppState();
  const { t } = useI18n();
  const [name, setName] = useState(() =>
    mode === "rename" ? item.file_name : duplicateWorldName(item.file_name, existing),
  );
  const [busy, setBusy] = useState(false);

  const current = mode === "rename" ? item.file_name : "";
  const error = validateWorldName(name, existing, current);

  async function submit(): Promise<void> {
    if (error || busy) return;
    setBusy(true);
    const result =
      mode === "rename"
        ? await app.renameWorld(instanceId, item.file_name, name.trim())
        : await app.copyWorld(instanceId, item.file_name, name.trim());
    setBusy(false);
    if (!result) return;
    onDone();
    onClose();
  }

  return (
    <Sheet
      title={
        mode === "rename"
          ? t("instance.content.worldRenameTitle")
          : t("instance.content.worldCopyTitle")
      }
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
      <Field
        label={t("instance.content.worldName")}
        error={error || undefined}
        hint={t("instance.content.worldNameHint")}
        wide
      >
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

/** 服务器添加 / 编辑表单（提交完整列表由调用方处理）。 */
export function ServerFormSheet({
  server,
  onClose,
  onSubmit,
}: {
  /** 编辑时的原条目；添加时为 `null`。 */
  server: InstanceServer | null;
  onClose: () => void;
  onSubmit: (server: InstanceServer) => Promise<boolean>;
}) {
  const { t } = useI18n();
  const [name, setName] = useState(server?.name ?? "");
  const [address, setAddress] = useState(server?.address ?? "");
  const [acceptTextures, setAcceptTextures] = useState(server?.accept_textures ?? false);
  const [busy, setBusy] = useState(false);

  const addressError = address.trim() ? "" : t("instance.content.serverAddressRequired");

  async function submit(): Promise<void> {
    if (addressError || busy) return;
    setBusy(true);
    const ok = await onSubmit({
      name: name.trim(),
      address: address.trim(),
      icon: server?.icon,
      accept_textures: acceptTextures,
    });
    setBusy(false);
    if (ok) onClose();
  }

  return (
    <Sheet
      title={server ? t("instance.content.serverEdit") : t("instance.content.serverAdd")}
      onClose={onClose}
      actions={
        <>
          <Button onClick={onClose}>{t("common.cancel")}</Button>
          <Button
            variant="primary"
            loading={busy}
            disabled={Boolean(addressError)}
            onClick={() => void submit()}
          >
            {t("common.save")}
          </Button>
        </>
      }
    >
      <Field label={t("instance.content.serverName")} wide>
        <input
          type="text"
          value={name}
          autoFocus
          onChange={(event) => setName(event.target.value)}
        />
      </Field>
      <Field
        label={t("instance.content.serverAddress")}
        error={addressError || undefined}
        wide
      >
        <input
          type="text"
          value={address}
          placeholder={t("instance.content.serverAddressPlaceholder")}
          onChange={(event) => setAddress(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter") void submit();
          }}
        />
      </Field>
      <Checkbox checked={acceptTextures} onChange={(checked) => setAcceptTextures(checked)}>
        {t("instance.content.serverAcceptTextures")}
      </Checkbox>
    </Sheet>
  );
}
