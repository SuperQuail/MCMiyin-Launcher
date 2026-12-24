import { useEffect, useState, type CSSProperties, type ReactNode } from "react";

import { TITLE_ICON } from "../api/art";
import { api } from "../api/bridge";
import { useI18n } from "../i18n";
import { useAppState } from "../state/AppState";
import { Button } from "../ui";

/** 一个窗口按钮：控件层是 `Button`，方块外形由外层 `.winctl__slot` 的布局 CSS 给。 */
function WinButton({
  title,
  close = false,
  onClick,
  children,
}: {
  title: string;
  close?: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <span className={"winctl__slot" + (close ? " winctl__slot--close" : "")}>
      <Button variant="text" title={title} onClick={onClick}>
        {children}
      </Button>
    </span>
  );
}

/**
 * 自绘标题栏，同时是窗口的拖动区。
 *
 * 窗口是**无边框**的（`Frameless: true`，见 main.go），所以最小化 / 最大化 / 关闭
 * 得自己画。Wails v2 靠 CSS 变量 `--wails-draggable` 决定哪块能拖：
 * 整条标题栏是 `drag`，窗口按钮区域为 `no-drag`，否则按钮无法点击。
 *
 * 版式对齐 HSCL 的 `TopBar`：左侧白底圆角头像框 + 两行品牌文字，中间是
 * 白色胶囊形的当前页面标题，右侧是更新按钮与窗口按钮。图标用弥音 Q 版，
 * 不使用 HMCL 的 logo。浏览器演示模式下窗口命令是空操作，按钮照常显示。
 *
 * 窗口按钮左侧是更新按钮：**仅在检查到可更新版本时出现**，
 * 没有更新时不渲染任何内容。点击后执行完整更新流程
 * （未下载则下载并显示进度，已下载则重启安装）。
 */
export function TitleBar({ title }: { title: string }) {
  const app = useAppState();
  const { t } = useI18n();
  const [maximised, setMaximised] = useState(false);

  useEffect(() => {
    const sync = () => setMaximised(api.windowIsMaximised());
    sync();
    // 双击标题栏 / Win+↑ 是系统改的窗口状态，只能靠 resize 补上
    window.addEventListener("resize", sync);
    return () => window.removeEventListener("resize", sync);
  }, []);

  const drag = { "--wails-draggable": "drag" } as CSSProperties;
  const noDrag = { "--wails-draggable": "no-drag" } as CSSProperties;

  function toggleMaximise(): void {
    api.windowToggleMaximise();
    // 后端是异步改窗口状态的，下一帧再读一次
    requestAnimationFrame(() => setMaximised(api.windowIsMaximised()));
  }

  const { check, staged, progress, downloading } = app.update;
  const latest = check?.latest ?? null;
  /** 没有可更新的版本时，这一块彻底不显示。 */
  const hasUpdate = Boolean(check?.available && latest);
  const percent =
    progress && progress.total > 0 ? Math.min(100, Math.round((progress.done / progress.total) * 100)) : null;
  /** 按钮文案：未下载「更新 x.y.z」→ 下载中「下载中 42%」→ 已下载「重启安装」。 */
  const updateLabel = staged
    ? t("app.titlebar.restart")
    : downloading
      ? percent !== null
        ? t("app.titlebar.downloading", { percent })
        : t("app.titlebar.downloadingPlain")
      : latest
        ? t("app.titlebar.update", { version: latest.version })
        : "";

  function runUpdate(): void {
    if (downloading) return;
    if (staged) {
      void app.applyUpdate();
      return;
    }
    if (latest) void app.downloadUpdate(latest.version);
  }

  return (
    <header
      className="titlebar"
      style={drag}
      onDoubleClick={(event) => {
        // 双击按钮区域不应触发窗口最大化
        if ((event.target as HTMLElement | null)?.closest(".winctl, .titlebar__update")) return;
        toggleMaximise();
      }}
    >
      <span className="titlebar__brand">
        <img className="titlebar__icon" src={TITLE_ICON} alt="" aria-hidden="true" draggable={false} />
        <span className="titlebar__brand-text">
          <span className="titlebar__name">{t("app.title")}</span>
          <span className="titlebar__sub">{t("app.titlebar.subtitle")}</span>
        </span>
      </span>
      <span className="titlebar__sep" aria-hidden="true">
        /
      </span>
      <span className="titlebar__view" title={title}>
        {title}
      </span>

      {/* 右侧：更新按钮（有更新才画）+ 窗口按钮 */}
      <div className="titlebar__actions" style={noDrag}>
        {hasUpdate && latest && (
          <span className="titlebar__update">
            <Button
              variant="text"
              disabled={downloading}
              title={staged ? t("app.titlebar.restart") : t("app.titlebar.download")}
              onClick={runUpdate}
            >
              {updateLabel}
            </Button>
          </span>
        )}
      </div>

      <div className="winctl" style={noDrag}>
        <WinButton title={t("app.titlebar.minimise")} onClick={() => api.windowMinimise()}>
          <svg viewBox="0 0 12 12" aria-hidden="true">
            <path d="M2.5 6h7" />
          </svg>
        </WinButton>
        <WinButton
          title={maximised ? t("app.titlebar.restore") : t("app.titlebar.maximise")}
          onClick={toggleMaximise}
        >
          {maximised ? (
            <svg viewBox="0 0 12 12" aria-hidden="true">
              <rect x="2.5" y="4.5" width="5" height="5" rx="1" />
              <path d="M4.5 4.5v-2h5v5h-2" />
            </svg>
          ) : (
            <svg viewBox="0 0 12 12" aria-hidden="true">
              <rect x="2.5" y="2.5" width="7" height="7" rx="1.5" />
            </svg>
          )}
        </WinButton>
        <WinButton title={t("app.titlebar.close")} close onClick={() => api.windowQuit()}>
          <svg viewBox="0 0 12 12" aria-hidden="true">
            <path d="M3 3l6 6" />
            <path d="M9 3l-6 6" />
          </svg>
        </WinButton>
      </div>
    </header>
  );
}
