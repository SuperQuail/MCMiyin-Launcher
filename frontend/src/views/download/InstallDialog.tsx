import { useCallback, useEffect, useMemo, useState } from "react";

import { api } from "../../api/bridge";
import {
  buildInstallRequest,
  installerOptions,
  loaderVersions,
  needsLoaderVersion,
} from "../../api/installers";
import {
  VANILLA_LOADER,
  defaultInstanceName,
  validateInstanceName,
} from "../../api/instances";
import type { LoaderOption } from "../../api/types";
import { gameKindLabel } from "../../api/versions";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Field, Select, Sheet } from "../../ui";
import { InstallErrorSheet } from "./InstallErrorSheet";
import { InstallProgress } from "./InstallProgress";

/**
 * 安装向导的表单状态（对齐 HMCL 的安装设置）：加载器清单、加载器版本与实例名称。
 *
 * 加载器清单来自 `ListLoaders`：读取中与失败时下拉禁用，失败时可重试；
 * 不可用的加载器不进入下拉选项，原版始终可选。`active` 为假（正在安装或弹窗关闭）时不读取。
 */
function useInstallForm(version: string | null, active: boolean) {
  const app = useAppState();
  const [loaders, setLoaders] = useState<LoaderOption[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState("");
  const [loader, setLoader] = useState(VANILLA_LOADER);
  const [loaderVersion, setLoaderVersion] = useState("");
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
    setName(version ? defaultInstanceName(version, VANILLA_LOADER) : "");
    setNameEdited(false);
    setLoaders([]);
    setLoadError("");
  }, [version]);

  useEffect(() => {
    if (active) void load();
  }, [active, load]);

  const options = useMemo(() => installerOptions(loaders), [loaders]);
  const versions = useMemo(() => loaderVersions(loaders, loader), [loaders, loader]);

  // 加载器版本默认取最新的一项；换回原版时清空
  useEffect(() => {
    setLoaderVersion(needsLoaderVersion(loader) ? (versions[0] ?? "") : "");
  }, [loader, versions]);

  function changeLoader(next: string): void {
    setLoader(next);
    if (!nameEdited && version) setName(defaultInstanceName(version, next));
  }

  const nameError = validateInstanceName(name);

  async function submit(): Promise<void> {
    if (!version || nameError || busy) return;
    setBusy(true);
    try {
      await app.installGame(buildInstallRequest(version, loader, loaderVersion, name));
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
        title={"正在安装 " + (dialog?.label ?? version)}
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
            取消
          </Button>
        }
      >
        <InstallProgress task={task} />
      </Sheet>
    );
  }

  const loaderOptions = form.loading
    ? [{ value: VANILLA_LOADER, label: "加载中…" }]
    : form.loadError
      ? [{ value: VANILLA_LOADER, label: "加载失败" }]
      : form.options;

  return (
    <Sheet
      title="安装"
      onClose={closeInstallDialog}
      actions={
        <>
          <Button onClick={closeInstallDialog}>取消</Button>
          <Button
            variant="primary"
            loading={form.busy}
            disabled={Boolean(form.nameError) || installBusy}
            onClick={() => void form.submit()}
          >
            开始安装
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
          <span className="install-form__label">加载器</span>
          <div className="install-form__control">
            <Select
              value={form.loader}
              options={loaderOptions}
              disabled={form.loading || Boolean(form.loadError)}
              ariaLabel="加载器"
              onChange={form.changeLoader}
            />
            {form.loadError && (
              <Button variant="text" onClick={() => void form.retry()}>
                重试
              </Button>
            )}
          </div>
        </div>

        {needsLoaderVersion(form.loader) && (
          <div className="install-form__row">
            <span className="install-form__label">加载器版本</span>
            <div className="install-form__control">
              <Select
                value={form.loaderVersion}
                options={form.versions.map((item) => ({ value: item, label: item }))}
                disabled={form.loading || form.versions.length === 0}
                ariaLabel="加载器版本"
                onChange={form.setLoaderVersion}
              />
            </div>
          </div>
        )}

        <Field label="实例名称" error={form.nameError || undefined} wide>
          <input
            type="text"
            value={form.name}
            placeholder={defaultInstanceName(version, form.loader)}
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
