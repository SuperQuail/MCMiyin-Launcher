/**
 * 让 webview 不表现出浏览器行为（对齐 HSCL 的同名模块）。
 *
 * 拦截三类默认操作：刷新 / 打印 / 缩放 / 开发者工具等快捷键，拖文件进窗口导致的
 * 页面跳转，以及中键点击与 Ctrl+滚轮缩放。拦截只调用 `preventDefault`，不阻断事件
 * 冒泡，页面自身的快捷键处理不受影响。
 *
 * 右键菜单不在本模块处理：由外壳的 `ContextMenuHost` 统一接管。
 */

/** 是否为 macOS（组合键里 ⌘ 按 Ctrl 处理）。 */
export const isMac =
  typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || "");

/** 需要拦截的组合：修饰键顺序固定为 ctrl → alt → shift → 键名（小写）。 */
const BLOCKED = new Set([
  "ctrl+r",
  "ctrl+shift+r",
  "f5",
  "ctrl+p",
  "ctrl+u",
  "ctrl+f",
  "ctrl+0",
  "ctrl+=",
  "ctrl++",
  "ctrl+-",
  "alt+arrowleft",
  "alt+arrowright",
  "f12",
  "ctrl+shift+i",
  "ctrl+shift+j",
  "ctrl+shift+c",
  "f7",
]);

/** 单次按键 → 归一化的组合串。 */
export function comboOf(event: KeyboardEvent): string {
  const parts: string[] = [];
  if (event.ctrlKey || (isMac && event.metaKey)) parts.push("ctrl");
  if (event.altKey) parts.push("alt");
  if (event.shiftKey) parts.push("shift");
  parts.push(event.key.toLowerCase());
  return parts.join("+");
}

/** 该不该拦截；`allow` 里的组合原样放过（大小写不敏感），页面已处理的也不再拦。 */
export function shouldBlock(event: KeyboardEvent, allow: string[] = []): boolean {
  if (event.defaultPrevented) return false;
  const combo = comboOf(event);
  if (allow.some((item) => item.toLowerCase() === combo)) return false;
  return BLOCKED.has(combo);
}

export interface GuardOptions {
  /** 放行的组合，例如开发模式下保留开发者工具的快捷键。 */
  allow?: string[];
}

/** 安装拦截并返回卸载函数。 */
export function installWebviewGuards(options: GuardOptions = {}): () => void {
  const allow = options.allow ?? [];

  const onKeyDown = (event: KeyboardEvent) => {
    if (!shouldBlock(event, allow)) return;
    event.preventDefault();
  };
  // 把文件拖到窗口上会触发页面跳转；页面自身的拖放目标会先 preventDefault，这里只兜底
  const onDrag = (event: DragEvent) => {
    if (!event.defaultPrevented) event.preventDefault();
  };
  // 中键点击 = 新窗口 / 新标签
  const onAuxClick = (event: MouseEvent) => {
    if (event.button !== 1) return;
    event.preventDefault();
  };
  // Ctrl+滚轮 = 页面缩放
  const onWheel = (event: WheelEvent) => {
    if (event.ctrlKey) event.preventDefault();
  };

  addEventListener("keydown", onKeyDown, true);
  addEventListener("dragover", onDrag, false);
  addEventListener("drop", onDrag, false);
  addEventListener("auxclick", onAuxClick, true);
  addEventListener("wheel", onWheel, { passive: false, capture: true });

  return () => {
    removeEventListener("keydown", onKeyDown, true);
    removeEventListener("dragover", onDrag, false);
    removeEventListener("drop", onDrag, false);
    removeEventListener("auxclick", onAuxClick, true);
    removeEventListener("wheel", onWheel, { capture: true });
  };
}
