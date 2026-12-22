import { useLayoutEffect, useRef, useState } from "react";

import { formatBytes, MIYIN } from "../api/art";
import { useAppState, type ViewId } from "../state/AppState";
import { Button, Sheet, Toast } from "../ui";
import { AccountsView } from "../views/accounts/AccountsView";
import { DownloadView } from "../views/download/DownloadView";
import { HomeView } from "../views/home/HomeView";
import { InstanceView } from "../views/instance/InstanceView";
import { InstancesView } from "../views/instances/InstancesView";
import { SettingsView } from "../views/settings/SettingsView";
import { LaunchPane } from "./LaunchPane";
import { Sidebar } from "./Sidebar";
import { TitleBar } from "./TitleBar";
import { VIEW_TITLES } from "./nav";

/**
 * 外壳：标题栏 / 左侧导航 / 中间内容区 / 右下角启动区 / 全局提示与弹窗。
 *
 * 布局对齐 HMCL：左栏分类导航，右侧内容区切页，右下角悬浮启动区。
 * 内容区是唯一滚动的地方，切页时回到顶部。
 */
export function AppShell() {
  const app = useAppState();
  const [view, setView] = useState<ViewId>("home");
  /** 已经选过「稍后」的那一个更新包（按 version+archive 认，重新下载会再问一次）。 */
  const [dismissed, setDismissed] = useState<string | null>(null);
  const content = useRef<HTMLElement | null>(null);

  useLayoutEffect(() => {
    if (content.current) content.current.scrollTop = 0;
  }, [view]);

  const go = (next: ViewId) => setView(next);

  if (!app.ready) {
    return (
      <div className="boot">
        <div className="boot__spinner" aria-hidden="true" />
        <p className="boot__title">正在启动…</p>
      </div>
    );
  }

  const staged = app.update.staged;
  const stagedKey = staged ? staged.version + "|" + staged.archive : null;
  const showInstallSheet = staged !== null && stagedKey !== dismissed;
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

      <TitleBar title={VIEW_TITLES[view]} />

      <div className="app-body">
        <Sidebar view={view} onNavigate={go} />

        <div className="app-main">
          <main className="content" ref={content}>
            {/* 切页时淡入上移，免得页面像被「啪」地换掉 */}
            <div className="view" key={view}>
              {view === "home" && <HomeView onNavigate={go} />}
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

      {/* 提示挂在外壳上：切页不该把没读完的提示弄丢 */}
      <Toast
        toasts={app.toasts}
        onClose={app.dismissToast}
        onPause={app.pauseToasts}
        onResume={app.resumeToasts}
      />

      {/* 更新包下载完成后：问一句再重启安装 */}
      {showInstallSheet && staged && (
        <Sheet
          title="更新已就绪"
          onClose={() => setDismissed(stagedKey)}
          actions={
            <>
              <Button
                onClick={() => {
                  setDismissed(stagedKey);
                  app.notify("info", "更新已暂存，可在设置页安装");
                }}
              >
                稍后
              </Button>
              <Button variant="primary" onClick={() => void app.applyUpdate()}>
                重启安装
              </Button>
            </>
          }
        >
          <p className="sheet__text">
            新版本 <strong>{staged.version}</strong> 已下载完成
            {staged.bytes ? "（" + formatBytes(staged.bytes) + "）" : ""}。
          </p>
          <p className="sheet__note">可执行文件：{staged.executable}</p>
        </Sheet>
      )}
    </div>
  );
}
