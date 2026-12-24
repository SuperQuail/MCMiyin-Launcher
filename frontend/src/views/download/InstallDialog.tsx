import { useCallback, useEffect, useMemo, useState } from "react";

import { api } from "../../api/bridge";
import {
  buildInstallRequest,
  defaultInstallName,
  installerOptions,
  loaderVersions,
  needsLoaderVersion,
  optifineOptions,
  optifineVersions,
  supportsOptifine,
} from "../../api/installers";
import { VANILLA_LOADER, validateInstanceName } from "../../api/instances";
import type { LoaderOption } from "../../api/types";
import { gameKindLabel } from "../../api/versions";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Field, Select, Sheet } from "../../ui";
import { InstallErrorSheet } from "./InstallErrorSheet";
import { InstallProgress } from "./InstallProgress";

/**
 * 安装向导的表单状态（对齐 HMCL 的安装设置）：加载器清单、加载器版本、OptiFine 与实例名称。
 *
 * 加载器清单来自 `ListLoaders`：读取中与失败时下拉禁用，失败时可重试；
 * 不可用的加载器不进入下拉选项，原版始终可选。OptiFine 只在原版 / Forge / NeoForge
 * 下可选，换到其他加载器时清空。`active` 为假（正在安装或弹窗关闭）时不读取。
 */
function useInstallForm(version: string | null, active: boolean) {
  const app = useAppState();
  const [loaders, setLoaders] = useState<LoaderOption[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState("");
  const [loader, setLoader] = useState(VANILLA_LOADER);
  const [loaderVersion, setLoaderVersion] = useState("");
  const [optifine, setOptifine] = useState("");
  const [name, setName] = useState("");
  /** 用户手动填写实例名称后，切换加载器不再覆盖它。 */
  const [nameEdited, setNameEdited] = useState(false);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    if (!version) return;
    setLoading(true);
    setLoadError("");
    try {
      const list = await api.listLoaders(version);
      setLoaders(list ?? []);
    } catch (error) {
      setLoadError(errorText(error));
    } finally {
      setLoading(false);
    }
  }, [version]);

  // 换版本时把表单复位（实例名称回到该版本的默认值）
  useEffect(() => {
    setLoader(VANILLA_LOADER);
    setLoaderVersion("");
    setOptifine("");
    setName(version ? defaultInstallName(version, VANILLA_LOADER) : "");
    setNameEdited(false);
    setLoaders([]);
    setLoadError("");
  }, [version]);

  useEffect(() => {
    if (active) void load();
  }, [active, load]);

  const options = useMemo(() => installerOptions(loaders), [loaders]);
  const versions = useMemo(() => loaderVersions(loaders, loader), [loaders, loader]);
  const optifines = useMemo(() => optifineVersions(loaders), [loaders]);
  const optifineChoices = useMemo(() => optifineOptions(loaders), [loaders]);

  // 加载器版本默认取最新的一项；换回原版时清空
  useEffect(() => {
    setLoaderVersion(needsLoaderVersion(loader) ? (versions[0] ?? "") : "");
  }, [loader, versions]);

  // 清单读取完成后，OptiFine 不可用或换了主加载器时清空已选版本
  useEffect(() => {
    if (!optifine) return;
    if (supportsOptifine(loader) && optifines.includes(optifine)) return;
    setOptifine("");
  }, [loader, optifine, optifines]);

  function changeLoader(next: string): void {
    setLoader(next);
    const nextOptifine = supportsOptifine(next) ? optifine : "";
    if (nextOptifine !== optifine) setOptifine(nextOptifine);
    if (!nameEdited && version) setName(defaultInstallName(version, next, nextOptifine));
  }

  function changeOptifine(next: string): void {
    setOptifine(next);
    if (!nameEdited && version) setName(defaultInstallName(version, loader, next));
  }

  const nameError = validateInstanceName(name);

  async function submit(): Promise<void> {
    if (!version || nameError || busy) return;
    setBusy(true);
    try {
      await app.installGame(buildInstallRequest(version, loader, loaderVersion, name, optifine));
    } finally {
      setBusy(false);
    }
  }

  return {
    loaders,
    loading,
    loadError,
    retry: load,
    loader,
    changeLoader,
    loaderVersion,
    setLoaderVersion,
    optifine,
    changeOptifine,
    optifineChoices,
    optifineAvailable: optifines.length > 0,
    versions,
    name,
    setName: (value: string) => {
      setName(value);
      setNameEdited(true);
    },
    nameError,
    busy,
    submit,
    options,
  };
}

/**
 * 安装弹窗（对齐 HMCL 的安装向导流程）：向导 → 进度 → 失败 / 完成。
 *
 * 挂在**窗口级**（AppShell 里渲染，`Sheet` 自己 portal 到 `document.body`），
 * 所以下载页点「安装」与启动区点「开始游戏」走的是同一个弹窗，切页也不会丢。
 * 对着哪个版本由 `app.installDialog` 决定，进度 / 失败状态来自 `app.install`。
 */
export function InstallDialog() {
  const app = useAppState();
  const { t } = useI18n();
  const { installDialog: dialog, install, closeInstallDialog, acknowledgeInstall } = app;
  const version = dialog?.versionId ?? null;
  const task = version && install && install.versionId === version ? install : null;
  const completed = task?.status === "completed";
  const form = useInstallForm(version, Boolean(version) && !task);
  const installBusy = install?.status === "running";

  // 装完了：自动关窗并清掉记录（toast 与实例刷新在 AppState 里做）
  useEffect(() => {
    if (!version || !completed) return;
    closeInstallDialog();
    acknowledgeInstall();
  }, [acknowledgeInstall, closeInstallDialog, completed, version]);

  if (!version) return null;

  if (task?.status === "failed") {
    return <InstallErrorSheet error={task.error ?? ""} task={task} onClose={closeInstallDialog} />;
  }

  if (task?.status === "running") {
    return (
      <Sheet
        className="install-sheet"
        title={dialog?.title ?? t("install.dialog.installing", { label: dialog?.label ?? version })}
        onClose={closeInstallDialog}
        // 安装中点击遮罩不关闭弹窗（避免误触后看不到进度），仅「取消」按钮执行取消
        dismissOnBackdrop={false}
        actions={
          <Button
            onClick={() => {
              closeInstallDialog();
              void app.cancelInstall();
            }}
          >
            {t("common.cancel")}
          </Button>
        }
      >
        <InstallProgress task={task} />
      </Sheet>
    );
  }

  const loaderOptions = form.loading
    ? [{ value: VANILLA_LOADER, label: t("install.dialog.loading") }]
    : form.loadError
      ? [{ value: VANILLA_LOADER, label: t("install.dialog.loadFailed") }]
      : form.options;

  return (
    <Sheet
      title={t("install.dialog.title")}
      onClose={closeInstallDialog}
      actions={
        <>
          <Button onClick={closeInstallDialog}>{t("common.cancel")}</Button>
          <Button
            variant="primary"
            loading={form.busy}
            disabled={Boolean(form.nameError) || installBusy}
            onClick={() => void form.submit()}
          >
            {t("install.dialog.start")}
          </Button>
        </>
      }
    >
      <div className="install-form">
        <p className="install-form__info">
          <span className="install-form__version">{version}</span>
          {dialog?.kind && <span className="dl-tag">{gameKindLabel(dialog.kind)}</span>}
        </p>

        <div className="install-form__row">
          <span className="install-form__label">{t("content.loader")}</span>
          <div className="install-form__control">
            <Select
              value={form.loader}
              options={loaderOptions}
              disabled={form.loading || Boolean(form.loadError)}
              ariaLabel={t("content.loader")}
              onChange={form.changeLoader}
            />
            {form.loadError && (
              <Button variant="text" onClick={() => void form.retry()}>
                {t("common.retry")}
              </Button>
            )}
          </div>
        </div>

        {needsLoaderVersion(form.loader) && (
          <div className="install-form__row">
            <span className="install-form__label">{t("install.dialog.loaderVersion")}</span>
            <div className="install-form__control">
              <Select
                value={form.loaderVersion}
                options={form.versions.map((item) => ({ value: item, label: item }))}
                disabled={form.loading || form.versions.length === 0}
                ariaLabel={t("install.dialog.loaderVersion")}
                onChange={form.setLoaderVersion}
              />
            </div>
          </div>
        )}

        {supportsOptifine(form.loader) && form.optifineAvailable && (
          <div className="install-form__row">
            <span className="install-form__label">{t("install.dialog.optifine")}</span>
            <div className="install-form__control">
              <Select
                value={form.optifine}
                options={form.optifineChoices}
                ariaLabel={t("install.dialog.optifine")}
                onChange={form.changeOptifine}
              />
            </div>
          </div>
        )}

        <Field label={t("common.instanceName")} error={form.nameError || undefined} wide>
          <input
            type="text"
            value={form.name}
            placeholder={defaultInstallName(version, form.loader, form.optifine)}
            onChange={(event) => form.setName(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter") void form.submit();
            }}
          />
        </Field>
      </div>
    </Sheet>
  );
}
