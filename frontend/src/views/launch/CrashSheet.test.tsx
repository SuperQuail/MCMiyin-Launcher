import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { AppStateProvider, useAppState } from "../../state/AppState";
import { Button } from "../../ui";
import { CrashSheet } from "./CrashSheet";
import { LaunchLogSheet } from "./LaunchLogSheet";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

interface Mounted {
  root: Root;
  host: HTMLElement;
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

async function flush(rounds = 6): Promise<void> {
  for (let round = 0; round < rounds; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

/** 外层按钮用来刷新实例列表与启动实例，窗口级弹窗一并挂上。 */
function Harness() {
  const app = useAppState();
  return createElement(
    "div",
    null,
    createElement(Button, { onClick: () => void app.refresh(), children: "刷新" }),
    createElement(Button, {
      onClick: () => void app.launchInstance("crash-demo"),
      children: "启动",
    }),
    createElement(CrashSheet),
    createElement(LaunchLogSheet),
  );
}

async function mount(): Promise<Mounted> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(createElement(AppStateProvider, null, createElement(Harness)));
  });
  await flush();
  const item = { root, host };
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

/** 把一个演示实例改名成 crash 开头（演示后端据此推崩溃事件），刷新后启动它。 */
async function crashOnce(): Promise<void> {
  const list = await api.listInstances();
  if (!list.some((item) => item.id === "crash-demo")) {
    await act(async () => {
      await api.renameInstance("1.20.4-vanilla", "crash-demo");
    });
  }
  await act(async () => {
    buttonByText("刷新")!.click();
  });
  await flush();
  await act(async () => {
    buttonByText("启动")!.click();
  });
  await flush();
  await act(async () => {
    await vi.advanceTimersByTimeAsync(6000);
  });
  await flush();
}

describe("崩溃弹窗", () => {
  it("崩溃后弹出并展示原因、游戏信息与报告，点查看日志回到日志窗口", async () => {
    vi.useFakeTimers();
    await mount();
    await crashOnce();

    expect(bodyText()).toContain("游戏意外退出");
    expect(bodyText()).toContain("崩溃原因");
    expect(bodyText()).toContain("Minecraft Crash Report");

    await act(async () => {
      buttonByText("查看日志")!.click();
    });
    await flush(2);

    expect(bodyText()).not.toContain("游戏意外退出");
    expect(bodyText()).toContain("日志 - crash-demo");
    expect(bodyText()).toContain("已崩溃");
  });

  it("关闭按钮只关掉崩溃弹窗，不打开日志窗口", async () => {
    vi.useFakeTimers();
    await mount();
    await crashOnce();

    await act(async () => {
      buttonByText("关闭")!.click();
    });
    await flush(2);

    expect(bodyText()).not.toContain("游戏意外退出");
    expect(bodyText()).not.toContain("日志 - crash-demo");
  });
});
