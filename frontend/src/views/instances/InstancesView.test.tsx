import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { createDemoApi } from "../../api/demo";
import type { LauncherApi } from "../../api/types";
import { AppStateProvider } from "../../state/AppState";
import { InstancesView } from "./InstancesView";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

interface Mounted {
  root: Root;
  host: HTMLElement;
}

const mounted: Mounted[] = [];

beforeAll(() => {
  // jsdom 没有实现 scrollIntoView：选中行滚动到可见会调用它
  Element.prototype.scrollIntoView = vi.fn();
});

afterEach(async () => {
  for (const item of mounted.splice(0)) {
    await act(async () => {
      item.root.unmount();
    });
    item.host.remove();
  }
  document.body.innerHTML = "";
  vi.restoreAllMocks();
});

async function flush(rounds = 8): Promise<void> {
  for (let round = 0; round < rounds; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

/** 让全局 `api` 的每个数据方法都转发到一份全新的演示后端（用例之间互不影响）。 */
function freshDemo(): LauncherApi {
  const demo = createDemoApi();
  const source = demo as unknown as Record<string, unknown>;
  const spyOn = vi.spyOn as unknown as (
    object: object,
    key: string,
  ) => { mockImplementation: (fn: (...args: unknown[]) => unknown) => unknown };
  for (const [key, value] of Object.entries(source)) {
    if (typeof value !== "function") continue;
    if (key.startsWith("on") || key.startsWith("window")) continue;
    spyOn(api, key).mockImplementation((...args: unknown[]) =>
      (value as (...rest: unknown[]) => unknown)(...args),
    );
  }
  return demo;
}

async function mount(): Promise<void> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(
      createElement(
        AppStateProvider,
        null,
        createElement(InstancesView, { onNavigate: () => {} }),
      ),
    );
  });
  await flush();
  mounted.push({ root, host });
}

function buttonByText(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find((button) =>
    (button.textContent ?? "").includes(text),
  );
}

/** 打开第一行的「管理」菜单。 */
async function openRowMenu(): Promise<void> {
  await act(async () => {
    document.body.querySelector<HTMLButtonElement>('button[title="管理"]')!.click();
  });
  await flush(2);
}

describe("InstancesView 实例图标", () => {
  it("带自定义图标的实例在列表里显示 data URI", async () => {
    const demo = freshDemo();
    await demo.setInstanceIcon("1.20.1-fabric", "C:\\Users\\demo\\Pictures\\icon.png");
    await mount();

    const custom = [...document.body.querySelectorAll<HTMLImageElement>(".instances-icon img")].find(
      (node) => (node.getAttribute("src") ?? "").startsWith("data:image/"),
    );
    expect(custom).toBeDefined();
  });

  it("管理菜单可更换图标，已有图标时可恢复默认", async () => {
    freshDemo();
    const pick = vi.spyOn(api, "pickInstanceIconFile").mockResolvedValue("C:\\Users\\demo\\icon.png");
    const set = vi.spyOn(api, "setInstanceIcon");
    const clear = vi.spyOn(api, "clearInstanceIcon");
    await mount();

    await openRowMenu();
    await act(async () => {
      buttonByText("更换图标")!.click();
    });
    await flush(10);

    expect(pick).toHaveBeenCalledTimes(1);
    expect(set).toHaveBeenCalledWith("1.20.1-fabric", "C:\\Users\\demo\\icon.png");
    expect(clear).not.toHaveBeenCalled();

    // 图标已设置：菜单里出现「恢复默认图标」
    await openRowMenu();
    expect(buttonByText("恢复默认图标")).toBeDefined();
    await act(async () => {
      buttonByText("恢复默认图标")!.click();
    });
    await flush(10);
    expect(clear).toHaveBeenCalledWith("1.20.1-fabric");
  });

  it("取消选择图标时不调用设置", async () => {
    freshDemo();
    vi.spyOn(api, "pickInstanceIconFile").mockResolvedValue("");
    const set = vi.spyOn(api, "setInstanceIcon");
    await mount();

    await openRowMenu();
    await act(async () => {
      buttonByText("更换图标")!.click();
    });
    await flush(6);
    expect(set).not.toHaveBeenCalled();
  });
});
