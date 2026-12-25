import { afterEach, describe, expect, it } from "vitest";

import { comboOf, installWebviewGuards, shouldBlock } from "./webviewGuards";

let uninstall: (() => void) | null = null;

afterEach(() => {
  uninstall?.();
  uninstall = null;
});

function key(keyName: string, init: KeyboardEventInit = {}): KeyboardEvent {
  return new KeyboardEvent("keydown", { key: keyName, cancelable: true, bubbles: true, ...init });
}

describe("浏览器行为拦截", () => {
  it("组合键归一化：修饰键顺序固定，键名小写", () => {
    expect(comboOf(key("r", { ctrlKey: true }))).toBe("ctrl+r");
    expect(comboOf(key("R", { ctrlKey: true, shiftKey: true }))).toBe("ctrl+shift+r");
    expect(comboOf(key("F5"))).toBe("f5");
    expect(comboOf(key("ArrowLeft", { altKey: true }))).toBe("alt+arrowleft");
  });

  it("刷新、缩放、开发者工具等组合被拦截，普通输入不拦", () => {
    expect(shouldBlock(key("F5"))).toBe(true);
    expect(shouldBlock(key("r", { ctrlKey: true }))).toBe(true);
    expect(shouldBlock(key("=", { ctrlKey: true }))).toBe(true);
    expect(shouldBlock(key("i", { ctrlKey: true, shiftKey: true }))).toBe(true);
    expect(shouldBlock(key("s", { ctrlKey: true }))).toBe(false);
    expect(shouldBlock(key("Escape"))).toBe(false);
  });

  it("放行名单与页面已处理的按键不再拦截", () => {
    expect(shouldBlock(key("F12"), ["F12"])).toBe(false);
    expect(shouldBlock(key("F12"), ["f12"])).toBe(false);
    expect(shouldBlock(key("F12"))).toBe(true);

    const handled = key("F5");
    handled.preventDefault();
    expect(shouldBlock(handled)).toBe(false);
  });

  it("安装后刷新键、Ctrl+滚轮、中键与拖入文件都被拦下", () => {
    uninstall = installWebviewGuards();

    const refresh = key("F5");
    window.dispatchEvent(refresh);
    expect(refresh.defaultPrevented).toBe(true);

    const zoom = new WheelEvent("wheel", { deltaY: -120, ctrlKey: true, cancelable: true });
    window.dispatchEvent(zoom);
    expect(zoom.defaultPrevented).toBe(true);

    const plainWheel = new WheelEvent("wheel", { deltaY: 120, cancelable: true });
    window.dispatchEvent(plainWheel);
    expect(plainWheel.defaultPrevented).toBe(false);

    const middle = new MouseEvent("auxclick", { button: 1, cancelable: true, bubbles: true });
    window.dispatchEvent(middle);
    expect(middle.defaultPrevented).toBe(true);

    const drop = new Event("drop", { cancelable: true, bubbles: true });
    window.dispatchEvent(drop);
    expect(drop.defaultPrevented).toBe(true);
  });

  it("放行名单里的组合不被拦截，卸载后恢复默认行为", () => {
    uninstall = installWebviewGuards({ allow: ["F12"] });
    const devtools = key("F12");
    window.dispatchEvent(devtools);
    expect(devtools.defaultPrevented).toBe(false);

    uninstall();
    uninstall = null;
    const refresh = key("F5");
    window.dispatchEvent(refresh);
    expect(refresh.defaultPrevented).toBe(false);
  });
});
