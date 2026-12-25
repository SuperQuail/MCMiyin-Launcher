import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { formatBytes, formatDate, MIYIN, plainNotes } from "../api/art";
import { useI18n } from "../i18n";
import { useAppState, type ViewId } from "../state/AppState";
import { Button, Progress, Sheet, Toast } from "../ui";
import { AccountsView } from "../views/accounts/AccountsView";
import { DownloadView } from "../views/download/DownloadView";
import { InstallDialog } from "../views/download/InstallDialog";
import { HomeView } from "../views/home/HomeView";
import { InstanceView } from "../views/instance/InstanceView";
import { InstancesView } from "../views/instances/InstancesView";
import { CrashSheet } from "../views/launch/CrashSheet";
import { LaunchErrorSheet } from "../views/launch/LaunchErrorSheet";
import { LaunchLogSheet } from "../views/launch/LaunchLogSheet";
import { SettingsView } from "../views/settings/SettingsView";
import { ContextMenu } from "./ContextMenuHost";
import { LaunchPane } from "./LaunchPane";
import { Sidebar } from "./Sidebar";
import { TitleBar } from "./TitleBar";
import { viewTitle } from "./nav";
import { spawnRipple } from "./ripple";

/**
 * 外壳：标题栏 / 左侧导航 / 中间内容区 / 右下角启动区 / 全局提示与弹窗。
 *
 * 布局对齐 HMCL：左栏分类导航，右侧内容区切页，右下角悬浮启动区。
 * 内容区是唯一滚动的地方，切页时回到顶部。首页的内容区只有背景壁纸
 * （壁纸在这一层的 `.app-backdrop` 上），更新入口在标题栏右上角。
 */
export function AppShell() {
  const app = useAppState();
  // 订阅语言：切换语言时外壳重渲染，整棵子树随之取到新文案
  const { t } = useI18n();
  const [view, setView] = useState<ViewId>("home");
  const content = useRef<HTMLElement | null>(null);

  useLayoutEffect(() => {
    if (content.current) content.current.scrollTop = 0;
  }, [view]);

  // 点击波纹：全局监听一次，落点在可点元素上时从按下处扩散
  useEffect(() => {
    window.addEventListener("mousedown", spawnRipple);
    return () => window.removeEventListener("mousedown", spawnRipple);
  }, []);

  const go = (next: ViewId) => setView(next);

  if (!app.ready) {
    return (
      <div className="boot">
        <div className="boot__spinner" aria-hidden="true" />
        <p className="boot__title">{t("app.boot.starting")}</p>
      </div>
    );
  }

  const { check, staged, progress, downloading } = app.update;
  const latest = check?.latest ?? null;
  const notes = plainNotes(latest?.notes);
  const percent =
    progress && progress.total > 0 ? Math.min(100, (progress.done / progress.total) * 100) : null;
  const backdropUrl = app.background.url;

  return (
    <div className="app">
      {/* 背景：背景池里的图片（含自定义），或者「弥音渐变 + 立绘」 */}
      {backdropUrl ? (
        <div className="app-backdrop" style={{ backgroundImage: "url(" + backdropUrl + ")" }} aria-hidden="true" />
      ) : (
        <div className="app-backdrop app-backdrop--miyin" aria-hidden="true">
          <img className="app-backdrop__art" src={MIYIN.wink} alt="" />
        </div>
      )}

      <TitleBar title={viewTitle(view)} />

      <div className="app-body">
        <Sidebar view={view} onNavigate={go} />

        <div className="app-main">
          <main className="content" ref={content}>
            {/* 切页时淡入上移，避免内容突兀替换 */}
            <div className="view" key={view}>
              {view === "home" && <HomeView />}
              {view === "instance" && <InstanceView onNavigate={go} />}
              {view === "instances" && <InstancesView onNavigate={go} />}
              {view === "download" && <DownloadView />}
              {view === "accounts" && <AccountsView />}
              {view === "settings" && <SettingsView />}
            </div>
          </main>

          <LaunchPane />
        </div>
      </div>

      {/* 提示挂在外壳上：切换页面不会丢失未读完的提示 */}
      <Toast
        toasts={app.toasts}
        onClose={app.dismissToast}
        onPause={app.pauseToasts}
        onResume={app.resumeToasts}
      />

      {/* 右键菜单：整个窗口统一拦截原生菜单，输入框里给编辑动作 */}
      <ContextMenu onOpenSettings={() => setView("settings")} />

      {/* 安装弹窗（确认 / 进度 / 失败）：窗口级，下载页与启动区共用 */}
      <InstallDialog />

      {/* 启动相关的窗口：日志 / 崩溃 / 启动失败（都挂窗口级，切页不丢） */}
      <LaunchLogSheet />
      <CrashSheet />
      <LaunchErrorSheet />

      {/* 更新提示：启动时发现新版本自动弹一次；下载完成后弹「重启安装」 */}
      {app.updatePrompt && latest && (
        <Sheet
          title={staged ? t("app.update.ready") : t("app.update.found")}
          onClose={app.closeUpdatePrompt}
          actions={
            <>
              <Button onClick={app.closeUpdatePrompt}>{t("app.update.later")}</Button>
              {staged ? (
                <Button variant="primary" onClick={() => void app.applyUpdate()}>
                  {t("app.update.restart")}
                </Button>
              ) : (
                <Button
                  variant="primary"
                  disabled={downloading}
                  onClick={() => void app.downloadUpdate(latest.version)}
                >
                  {downloading ? t("app.update.downloading") : t("app.update.download")}
                </Button>
              )}
            </>
          }
        >
          <p className="prompt__head">
            <strong className="prompt__version">{latest.version}</strong>
            {latest.prerelease && <span className="tag tag--warn">{t("app.update.prerelease")}</span>}
            <span className="prompt__date">{formatDate(latest.published_at)}</span>
          </p>
          {notes && <p className="prompt__notes">{notes}</p>}

          {downloading && (
            <Progress
              label={t("app.update.progressLabel")}
              detail={
                progress && progress.total > 0
                  ? formatBytes(progress.done) + " / " + formatBytes(progress.total)
                  : t("app.update.progressDetail")
              }
              value={percent}
            />
          )}

          {staged && (
            <p className="sheet__note">
              {staged.bytes
                ? t("app.update.readyNoteSize", {
                    version: staged.version,
                    size: formatBytes(staged.bytes),
                  })
                : t("app.update.readyNote", { version: staged.version })}
            </p>
          )}
          {staged && (
            <p className="sheet__note">
              {t("app.update.executable", { path: staged.executable })}
            </p>
          )}
        </Sheet>
      )}
    </div>
  );
}
