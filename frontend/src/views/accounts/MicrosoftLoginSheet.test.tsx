import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { DEMO_MICROSOFT_DEVICE_LOGIN, DEMO_MICROSOFT_PROGRESS_MS } from "../../api/demo";
import { AppStateProvider } from "../../state/AppState";
import { MicrosoftLoginSheet } from "./MicrosoftLoginSheet";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

interface Mounted {
  root: Root;
  host: HTMLElement;
  onClose: ReturnType<typeof vi.fn>;
}

const mounted: Mounted[] = [];

afterEach(async () => {
  for (const item of mounted.splice(0)) {
    await act(async () => {
      item.root.unmount();
    });
    item.host.remove();
  }
  document.body.innerHTML = "";
  vi.useRealTimers();
});

/** 挂上演示后端里的微软登录弹窗；弹窗通过 portal 渲染到 document.body。 */
async function mountSheet(): Promise<Mounted> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  const onClose = vi.fn();
  await act(async () => {
    root.render(
      createElement(AppStateProvider, null, createElement(MicrosoftLoginSheet, { onClose })),
    );
  });
  // 设置与账号都是异步读取，多刷几轮微任务让首屏会话落地
  for (let round = 0; round < 4; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
  const item = { root, host, onClose };
  mounted.push(item);
  return item;
}

function buttonByText(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find((button) =>
    (button.textContent ?? "").includes(text),
  );
}

function bodyText(): string {
  return document.body.textContent ?? "";
}

/** 让异步回调（会话启动、事件分发）跑完。 */
async function flush(): Promise<void> {
  for (let round = 0; round < 4; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

describe("MicrosoftLoginSheet", () => {
  it("默认走浏览器流程：展示授权链接与打开、复制按钮", async () => {
    await mountSheet();
    const text = bodyText();
    expect(text).toContain("点击“打开浏览器”按钮，或复制链接到浏览器中完成登录。");
    expect(text).toContain("https://login.live.com/oauth20_authorize.srf");
    expect(buttonByText("打开浏览器")).toBeDefined();
    expect(buttonByText("复制链接")).toBeDefined();
    expect(buttonByText("使用设备代码（二维码）")).toBeDefined();
    expect(buttonByText("账户资料")).toBeDefined();
    expect(buttonByText("购买 Minecraft")).toBeDefined();
  });

  it("切换到设备代码流程后展示用户码与二维码", async () => {
    await mountSheet();
    const switchButton = buttonByText("使用设备代码（二维码）")!;
    await act(async () => {
      switchButton.click();
    });
    await flush();

    const text = bodyText();
    expect(text).toContain(DEMO_MICROSOFT_DEVICE_LOGIN.user_code);
    expect(text).toContain("等待扫码授权…");
    expect(buttonByText("复制代码")).toBeDefined();
    expect(buttonByText("使用浏览器登录")).toBeDefined();

    const qr = document.body.querySelector("svg.mslogin__qr-code");
    expect(qr).not.toBeNull();
    expect(qr?.querySelector("path")?.getAttribute("d")).toMatch(/^M/);
    // 浏览器流程的链接与按钮不再出现
    expect(buttonByText("打开浏览器")).toBeUndefined();
  });

  it("收到授权完成进度后切换到等待完成状态", async () => {
    vi.useFakeTimers();
    await mountSheet();
    await act(async () => {
      buttonByText("使用设备代码（二维码）")!.click();
    });
    await flush();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(DEMO_MICROSOFT_PROGRESS_MS + 10);
    });
    await flush();

    expect(bodyText()).toContain("微软账号授权已完成，正在完成登录，请稍候…");
    expect(buttonByText("复制代码")).toBeUndefined();
  });

  it("登录成功时关闭弹窗", async () => {
    vi.useFakeTimers();
    const { onClose } = await mountSheet();
    expect(onClose).not.toHaveBeenCalled();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    await flush();
    expect(onClose).toHaveBeenCalled();
  });

  it("会话启动失败时展示错误，重试按当前流程重新开始", async () => {
    const spy = vi.spyOn(api, "startMicrosoftLogin").mockRejectedValueOnce(new Error("登录码已过期"));
    await mountSheet();

    expect(spy).toHaveBeenCalledWith("browser");
    expect(bodyText()).toContain("登录码已过期");
    const retry = buttonByText("重试");
    expect(retry).toBeDefined();

    await act(async () => {
      retry!.click();
    });
    await flush();

    expect(spy).toHaveBeenLastCalledWith("browser");
    expect(bodyText()).toContain("点击“打开浏览器”按钮，或复制链接到浏览器中完成登录。");
  });

  it("关闭弹窗时取消仍在等待的会话", async () => {
    const cancel = vi.spyOn(api, "cancelMicrosoftLogin");
    await mountSheet();
    expect(cancel).not.toHaveBeenCalled();

    await act(async () => {
      mounted[0].root.unmount();
    });
    await flush();
    mounted.length = 0;

    expect(cancel).toHaveBeenCalled();
  });
});
