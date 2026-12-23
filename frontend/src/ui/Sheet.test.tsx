import { act, createElement, Fragment, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Sheet } from "./Sheet";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

/**
 * 遮罩弹窗。
 *
 * 覆盖两条容易写反的行为：**默认点击遮罩关闭**，以及**点击卡片内部不关闭**
 * —— 后者出错时，用户点击内容就会关掉弹窗。
 */
const mounted: Array<() => Promise<void>> = [];

afterEach(async () => {
  for (const unmount of mounted.splice(0)) await unmount();
  unmountSheets();
  document.body.innerHTML = "";
});

/**
 * 弹窗 portal 到 document.body（必须相对整个窗口定位，不能留在页面容器里），
 * 所以查询范围是 document.body。
 */
const liveSheets: Array<{ root: ReturnType<typeof createRoot>; host: HTMLElement }> = [];

/** 卸载之前 renderSheet 挂的弹窗：同一个用例里连续渲染多个时，查询只看得到本次的。 */
function unmountSheets() {
  for (const item of liveSheets.splice(0)) {
    act(() => {
      item.root.unmount();
    });
    item.host.remove();
  }
}

function renderSheet(props: Parameters<typeof Sheet>[0]): HTMLElement {
  unmountSheets();
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  act(() => {
    root.render(createElement(Sheet, props));
  });
  liveSheets.push({ root, host });
  return document.body;
}

async function mountSheet(node: ReactNode) {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(node);
  });
  mounted.push(async () => {
    await act(async () => {
      root.unmount();
    });
    host.remove();
  });

  const pick = (selector: string): Element => {
    const found = document.body.querySelector(selector);
    if (!found) throw new Error(`弹窗里没有 ${selector}`);
    return found;
  };

  return {
    pick,
    async click(target: Element) {
      await act(async () => {
        target.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      });
    },
    async rerender(node: ReactNode) {
      await act(async () => {
        root.render(node);
      });
    },
  };
}

/** 在窗口上按一次 Esc（弹窗的键盘监听挂在 window 上）。 */
async function pressEscape() {
  await act(async () => {
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  });
}

describe("Sheet 的结构", () => {
  it("portal 到 document.body，不留在页面容器里", async () => {
    const host = document.createElement("div");
    document.body.appendChild(host);
    const root = createRoot(host);
    await act(async () => {
      root.render(createElement(Sheet, { children: createElement("p", null, "x") }));
    });

    expect(host.querySelector(".sheet"), "弹窗不应留在渲染它的页面容器里").toBeNull();
    expect(document.body.querySelector(".sheet > .sheet__card")).not.toBeNull();

    await act(async () => {
      root.unmount();
    });
    host.remove();
  });

  it("遮罩里套一张卡片", () => {
    const host = renderSheet({ children: createElement("p", null, "内容") });

    expect(host.querySelector(".sheet > .sheet__card")).not.toBeNull();
  });

  it("提供 title 时才渲染标题", () => {
    const withTitle = renderSheet({ title: "导入战役包", children: createElement("p", null, "x") });
    expect(withTitle.querySelector(".sheet__title")?.textContent).toBe("导入战役包");

    const without = renderSheet({ children: createElement("p", null, "x") });
    expect(without.querySelector(".sheet__title")).toBeNull();
  });

  it("提供 actions 时才渲染按钮行，且位于内容之后", () => {
    const withActions = renderSheet({
      children: createElement("p", null, "内容"),
      actions: createElement("button", null, "确定"),
    });
    const actions = withActions.querySelector(".sheet__card > .sheet__actions");
    expect(actions?.textContent).toBe("确定");

    const without = renderSheet({ children: createElement("p", null, "内容") });
    expect(without.querySelector(".sheet__actions")).toBeNull();
  });

  it("className 拼在卡片上（宽窄/尺寸靠它）", () => {
    const host = renderSheet({ className: "sheet--wide", children: createElement("p", null, "x") });

    const card = host.querySelector(".sheet__card");
    expect(card?.classList.contains("sheet__card")).toBe(true);
    expect(card?.classList.contains("sheet--wide")).toBe(true);
    expect(host.querySelector(".sheet")?.classList.contains("sheet--wide")).toBe(false);
  });

  it("内容在可滚动区里，和 actions 分开（长弹窗只滚内容）", () => {
    const host = renderSheet({
      children: createElement("p", { className: "body" }, "正文"),
      actions: createElement("button", null, "确定"),
    });

    expect(host.querySelector(".sheet__body > .body")?.textContent).toBe("正文");
    expect(host.querySelector(".sheet__body .sheet__actions")).toBeNull();
    expect(host.querySelector(".sheet__card > .sheet__actions")?.textContent).toBe("确定");
  });
});

describe("Sheet 的关闭行为", () => {
  it("默认点击遮罩关闭", async () => {
    const onClose = vi.fn();
    const view = await mountSheet(
      createElement(Sheet, { title: "导入", onClose, children: createElement("p", null, "内容") }),
    );

    await view.click(view.pick(".sheet"));

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("dismissOnBackdrop=false 时点击遮罩不关闭（用于不可中断的弹窗）", async () => {
    const onClose = vi.fn();
    const view = await mountSheet(
      createElement(Sheet, {
        onClose,
        dismissOnBackdrop: false,
        children: createElement("p", null, "正在安装…"),
      }),
    );

    await view.click(view.pick(".sheet"));
    expect(onClose, "有 dismissOnBackdrop=false 就不该关").not.toHaveBeenCalled();

    // 正对照：同一个弹窗换成默认行为就关得掉 —— 证明上面那句"没关"是这道闸拦的，
    // 而不是点击压根没落到处理函数上
    await view.rerender(createElement(Sheet, { onClose, children: createElement("p", null, "正在安装…") }));
    await view.click(view.pick(".sheet"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("点击卡片内部不关闭（否则点击正文就会关掉弹窗）", async () => {
    const onClose = vi.fn();
    const view = await mountSheet(
      createElement(Sheet, { onClose, children: createElement("p", { className: "body" }, "内容") }),
    );

    await view.click(view.pick(".body"));
    expect(onClose).not.toHaveBeenCalled();

    // 正对照：遮罩本身是关得掉的
    await view.click(view.pick(".sheet"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("点击底部按钮区不会关闭弹窗（关闭由按钮自行决定）", async () => {
    const onClose = vi.fn();
    const view = await mountSheet(
      createElement(Sheet, {
        onClose,
        actions: createElement("button", { className: "ok" }, "确定"),
        children: createElement("p", null, "内容"),
      }),
    );

    await view.click(view.pick(".ok"));
    expect(onClose).not.toHaveBeenCalled();

    // 正对照：关得掉的那条路还在
    await view.click(view.pick(".sheet"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("按 Esc 关闭（与点遮罩同义）", async () => {
    const onClose = vi.fn();
    await mountSheet(createElement(Sheet, { onClose, children: createElement("p", null, "内容") }));

    await pressEscape();

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("dismissOnBackdrop=false 时按 Esc 也不关闭", async () => {
    const onClose = vi.fn();
    await mountSheet(
      createElement(Sheet, {
        onClose,
        dismissOnBackdrop: false,
        children: createElement("p", null, "正在安装…"),
      }),
    );

    await pressEscape();

    expect(onClose).not.toHaveBeenCalled();
  });

  it("同时打开多个弹窗时 Esc 只关最上层", async () => {
    const lower = vi.fn();
    const upper = vi.fn();
    await mountSheet(
      createElement(
        Fragment,
        null,
        createElement(Sheet, { onClose: lower, children: createElement("p", null, "下层") }),
        createElement(Sheet, { onClose: upper, children: createElement("p", null, "上层") }),
      ),
    );

    await pressEscape();

    expect(upper).toHaveBeenCalledTimes(1);
    expect(lower).not.toHaveBeenCalled();
  });
});
