import { useEffect, useRef, useState } from "react";

import { useAppState } from "../state/AppState";
import { Icon } from "./icons";

/** 下拉菜单里的条目：这一批全是占位，点了只弹提示。 */
const MENU_ITEMS = [
  { id: "log", label: "启动日志" },
  { id: "instance-settings", label: "实例设置" },
  { id: "launch-script", label: "生成启动脚本" },
] as const;

/**
 * 右下角悬浮的启动区（对齐 HMCL `MainPage` 的 `launchPane`）。
 *
 * 左边是大号圆角启动按钮（有选中实例时把实例名一起写上去，没选实例就是「安装新游戏」），
 * 右边是下拉菜单按钮。**这一批还没接启动引擎** —— 点了先给个 toast 说清楚。
 */
export function LaunchPane() {
  const app = useAppState();
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement | null>(null);
  const instance = app.selectedInstance;

  useEffect(() => {
    if (!open) return;
    const onDown = (event: MouseEvent) => {
      if (box.current?.contains(event.target as Node)) return;
      setOpen(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey);
    };
  }, [open]);

  function placeholder(what: string): void {
    setOpen(false);
    app.notify("info", what + "将在下一批接入");
  }

  return (
    <div className="launch" ref={box}>
      {open && (
        <ul className="launch__menu" role="menu">
          {MENU_ITEMS.map((item) => (
            <li key={item.id}>
              <button
                className="launch__menu-item"
                type="button"
                role="menuitem"
                onClick={() => placeholder("「" + item.label + "」")}
              >
                {item.label}
              </button>
            </li>
          ))}
        </ul>
      )}

      <div className="launch__bar">
        <button
          className="launch__go"
          type="button"
          onClick={() =>
            placeholder(instance ? "启动「" + instance.name + "」" : "安装新游戏")
          }
        >
          <span className="launch__go-title">{instance ? "启动游戏" : "安装新游戏"}</span>
          <span className="launch__go-sub">
            {instance ? instance.name : "还没有实例，先去新建一个"}
          </span>
        </button>
        <button
          className="launch__more"
          type="button"
          title="更多启动选项"
          aria-haspopup="menu"
          aria-expanded={open}
          onClick={() => setOpen((value) => !value)}
        >
          <Icon name="caret" />
        </button>
      </div>
    </div>
  );
}
