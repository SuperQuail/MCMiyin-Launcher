import { useEffect, useState, type CSSProperties } from "react";

import { TITLE_ICON } from "../api/art";
import { api } from "../api/bridge";

/**
 * 自绘标题栏，同时是窗口的拖动区。
 *
 * 窗口是**无边框**的（`Frameless: true`，见 main.go），所以最小化 / 最大化 / 关闭
 * 得自己画。Wails v2 靠 CSS 变量 `--wails-draggable` 决定哪块能拖：
 * 整条标题栏是 `drag`，窗口按钮那几块改成 `no-drag`，否则按钮点不动。
 *
 * 浏览器演示模式下这几个窗口命令是空操作，按钮照常显示。
 */
export function TitleBar({ title }: { title: string }) {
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

  return (
    <header
      className="titlebar"
      style={drag}
      onDoubleClick={(event) => {
        // 双击按钮区不该顺带把窗口最大化
        if ((event.target as HTMLElement | null)?.closest(".winctl")) return;
        toggleMaximise();
      }}
    >
      <img className="titlebar__icon" src={TITLE_ICON} alt="" aria-hidden="true" />
      <span className="titlebar__name">弥音启动器</span>
      <span className="titlebar__sep" aria-hidden="true">
        /
      </span>
      <span className="titlebar__view">{title}</span>

      <div className="winctl" style={noDrag}>
        <button className="winctl__btn" type="button" title="最小化" onClick={() => api.windowMinimise()}>
          <svg viewBox="0 0 12 12" aria-hidden="true">
            <path d="M2.5 6h7" />
          </svg>
        </button>
        <button
          className="winctl__btn"
          type="button"
          title={maximised ? "还原" : "最大化"}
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
        </button>
        <button
          className="winctl__btn winctl__btn--close"
          type="button"
          title="关闭"
          onClick={() => api.windowQuit()}
        >
          <svg viewBox="0 0 12 12" aria-hidden="true">
            <path d="M3 3l6 6" />
            <path d="M9 3l-6 6" />
          </svg>
        </button>
      </div>
    </header>
  );
}
