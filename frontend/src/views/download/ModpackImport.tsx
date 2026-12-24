import { useCallback, useState, type ReactNode } from "react";

import { isInstanceNameTaken } from "../../api/instances";
import {
  modpackInfoRows,
  modpackInstanceName,
  validateModpackInstanceName,
} from "../../api/modpack";
import type { ModpackPreview } from "../../api/types";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Field, Sheet } from "../../ui";

/** 已经选中并读出预览的整合包。 */
interface ModpackImportState {
  path: string;
  preview: ModpackPreview;
  /** 默认实例名称。 */
  name: string;
}

/**
 * 整合包导入的预览弹窗（对齐 HMCL 的整合包安装向导）。
 *
 * 上半部分列出整合包信息，下半部分填实例名称（规则与实例 id 一致）。
 * 「开始安装」调用 `ImportModpack`，之后由窗口级的安装弹窗显示进度与错误。
 */
function ModpackImportSheet({
  state,
  existing,
  onClose,
}: {
  state: ModpackImportState;
  /** 现有实例的 id 列表（用于查重）。 */
  existing: string[];
  onClose: () => void;
}) {
  const app = useAppState();
  const { t } = useI18n();
  const [name, setName] = useState(state.name);
  const [busy, setBusy] = useState(false);
  const installing = app.install?.status === "running";

  const trimmed = name.trim();
  const formatError = validateModpackInstanceName(trimmed);
  const taken = !formatError && isInstanceNameTaken(trimmed, existing);
  const error = formatError || (taken ? t("common.instanceNameTaken") : "");
  const rows = modpackInfoRows(state.preview);

  async function submit(): Promise<void> {
    if (error || busy || installing) return;
    setBusy(true);
    await app.importModpack(state.path, trimmed, state.preview.minecraft_version);
    setBusy(false);
    onClose();
  }

  return (
    <Sheet
      className="modpack-sheet"
      title={t("download.importModpack")}
      onClose={onClose}
      actions={
        <>
          <Button onClick={onClose}>{t("common.cancel")}</Button>
          <Button
            variant="primary"
            loading={busy}
            disabled={Boolean(error) || installing}
            onClick={() => void submit()}
          >
            {t("install.dialog.start")}
          </Button>
        </>
      }
    >
      <div className="modpack-info">
        {rows.map((row) => (
          <div className="modpack-info__row" key={row.label}>
            <span className="modpack-info__label">{row.label}</span>
            <span className="modpack-info__value" title={row.value}>
              {row.value}
            </span>
          </div>
        ))}
      </div>

      {state.preview.description && (
        <p className="modpack-desc">{state.preview.description}</p>
      )}

      <Field label={t("common.instanceName")} error={error || undefined} wide>
        <input
          type="text"
          value={name}
          onChange={(event) => setName(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter") void submit();
          }}
        />
      </Field>
    </Sheet>
  );
}

/**
 * 整合包导入流程：选文件 → 读预览 → 预览弹窗 → 全局安装弹窗。
 *
 * 下载页的「整合包」分类与实例管理页的「安装整合包」共用这一套流程；
 * 返回的 `start` 用来触发，`sheet` 由调用方渲染。
 */
export function useModpackImport(): { start: () => Promise<void>; sheet: ReactNode; busy: boolean } {
  const app = useAppState();
  const { t } = useI18n();
  const [state, setState] = useState<ModpackImportState | null>(null);
  const [busy, setBusy] = useState(false);

  const start = useCallback(async () => {
    if (busy) return;
    setBusy(true);
    try {
      const path = await app.pickModpackFile();
      // 空串表示用户在文件选择框里取消，不做任何操作
      if (!path) return;
      const preview = await app.previewModpack(path);
      setState({ path, preview, name: modpackInstanceName(preview) });
    } catch (error) {
      app.notify("error", t("modpack.import.readFailed", { error: errorText(error) }));
    } finally {
      setBusy(false);
    }
  }, [app, busy, t]);

  const sheet = state ? (
    <ModpackImportSheet
      key={state.path}
      state={state}
      existing={app.instances.map((item) => item.id)}
      onClose={() => setState(null)}
    />
  ) : null;

  return { start, sheet, busy };
}
