import { useEffect } from "react";

import { useAppState } from "../../state/AppState";
import { Button, Sheet } from "../../ui";
import { InstallErrorSheet } from "./InstallErrorSheet";
import { InstallProgress } from "./InstallProgress";

/**
 * 安装弹窗（对齐 HMCL 的安装向导流程）：确认 → 进度 → 失败 / 完成。
 *
 * 挂在**窗口级**（AppShell 里渲染，`Sheet` 自己 portal 到 `document.body`），
 * 所以下载页点「安装」与启动区点「开始游戏」走的是同一个弹窗，切页也不会丢。
 * 对着哪个版本由 `app.installDialog` 决定，进度 / 失败状态来自 `app.install`。
 */
export function InstallDialog() {
  const app = useAppState();
  const { installDialog: version, install, closeInstallDialog, acknowledgeInstall } = app;
  const task = version && install && install.version === version ? install : null;
  const completed = task?.status === "completed";

  // 装完了：自动关窗并清掉记录（toast 与实例刷新在 AppState 里做）
  useEffect(() => {
    if (!version || !completed) return;
    closeInstallDialog();
    acknowledgeInstall();
  }, [acknowledgeInstall, closeInstallDialog, completed, version]);

  if (!version) return null;

  if (task?.status === "failed") {
    return (
      <InstallErrorSheet error={task.error ?? ""} task={task} onClose={app.closeInstallDialog} />
    );
  }

  if (task?.status === "running") {
    return (
      <Sheet
        className="install-sheet"
        title={"正在安装 " + version}
        onClose={app.closeInstallDialog}
        // 安装中点击遮罩不关闭弹窗（避免误触后看不到进度），仅「取消」按钮执行取消
        dismissOnBackdrop={false}
        actions={
          <Button
            onClick={() => {
              app.closeInstallDialog();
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

  return (
    <Sheet
      title="安装"
      onClose={app.closeInstallDialog}
      actions={
        <>
          <Button onClick={app.closeInstallDialog}>取消</Button>
          <Button
            variant="primary"
            disabled={install?.status === "running"}
            onClick={() => void app.startInstall(version)}
          >
            开始安装
          </Button>
        </>
      }
    >
      <p className="sheet__note">{version}</p>
    </Sheet>
  );
}
