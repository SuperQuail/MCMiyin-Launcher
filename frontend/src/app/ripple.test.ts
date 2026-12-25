import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { RIPPLE_LIFETIME_MS, RIPPLE_TARGETS, rippleSize, spawnRipple } from "./ripple";

beforeEach(() => {
  document.body.innerHTML = "";
  // 外壳挂载时注册的就是这一条监听
  window.addEventListener("mousedown", spawnRipple);
});

afterEach(() => {
  window.removeEventListener("mousedown", spawnRipple);
  document.body.innerHTML = "";
  vi.useRealTimers();
});

function press(target: EventTarget, init: MouseEventInit = {}): MouseEvent {
  const event = new MouseEvent("mousedown", {
    bubbles: true,
    cancelable: true,
    button: 0,
    clientX: 40,
    clientY: 20,
    ...init,
  });
  target.dispatchEvent(event);
  return event;
}

describe("点击波纹", () => {
  it("在控件层按钮上按下时插入一层波纹，超时后移除", () => {
    vi.useFakeTimers();
    document.body.innerHTML = '<button class="btn">启动</button>';
    press(document.querySelector(".btn")!);

    const layer = document.body.querySelector<HTMLElement>(".ripple-layer");
    expect(layer).not.toBeNull();
    expect(layer?.parentElement).toBe(document.body);
    expect(layer?.querySelector(".ripple")).not.toBeNull();

    vi.advanceTimersByTime(RIPPLE_LIFETIME_MS);
    expect(document.body.querySelector(".ripple-layer")).toBeNull();
  });

  it("落点在列表行上时同样生成波纹", () => {
    document.body.innerHTML = '<ul class="dl-vers"><li class="dl-ver"><span>1.21.4</span></li></ul>';
    press(document.body.querySelector(".dl-ver span")!);
    expect(document.body.querySelector(".ripple-layer")).not.toBeNull();
  });

  it("非主键、禁用按钮与普通文本不生成波纹", () => {
    document.body.innerHTML =
      '<button class="btn" disabled>启动</button><p class="plain">说明文字</p>';
    press(document.body.querySelector(".btn")!);
    press(document.body.querySelector(".plain")!);
    expect(document.body.querySelector(".ripple-layer")).toBeNull();

    document.body.innerHTML = '<button class="btn">正常</button>';
    press(document.body.querySelector(".btn")!, { button: 2 });
    expect(document.body.querySelector(".ripple-layer")).toBeNull();
  });

  it("窗口按钮区域不生成波纹", () => {
    document.body.innerHTML = '<div class="winctl"><button class="btn">关闭</button></div>';
    press(document.body.querySelector(".btn")!);
    expect(document.body.querySelector(".ripple-layer")).toBeNull();
  });

  it("波纹直径取目标长边的两倍", () => {
    expect(rippleSize(120, 40)).toBe(240);
    expect(rippleSize(40, 120)).toBe(240);
  });

  it("选择器覆盖控件层按钮与可点列表行", () => {
    for (const selector of [".btn", ".choice__option", ".dl-ver", ".cb-row", ".instances-row"]) {
      expect(RIPPLE_TARGETS).toContain(selector);
    }
  });
});
