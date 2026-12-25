import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AppStateProvider, useAppState } from "../../state/AppState";
import { Button } from "../../ui";
import { InstallDialog } from "./InstallDialog";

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

/** 外层按钮用来发起安装与打开另一个版本的弹窗，弹窗挂在窗口级。 */
function Harness() {
  const app = useAppState();
  return createElement(
    "div",
    null,
    createElement(Button, {
      onClick: () => {
        void app.startInstall("1.21.4");
        app.openInstallDialog("1.21.4");
      },
      children: "发起安装",
    }),
    createElement(Button, {
      onClick: () => app.openInstallDialog("1.21.3"),
      children: "切换版本",
    }),
    createElement(InstallDialog),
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

describe("安装弹窗", () => {
  it("安装进行中再点别的版本，弹窗仍显示正在进行的进度", async () => {
    vi.useFakeTimers();
    await mount();

    await act(async () => {
      buttonByText("发起安装")!.click();
    });
    await flush(2);
    expect(bodyText()).toContain("正在安装");
    expect(bodyText()).toContain("1.21.4");

    await act(async () => {
      buttonByText("切换版本")!.click();
    });
    await flush(2);

    // 弹窗没有被换成安装向导：仍是进行中的进度与「取消」按钮
    expect(bodyText()).toContain("正在安装 1.21.4");
    expect(buttonByText("开始安装")).toBeUndefined();
    expect(buttonByText("取消")).toBeDefined();
  });

  it("安装结束后再点版本会打开安装向导", async () => {
    vi.useFakeTimers();
    await mount();

    await act(async () => {
      buttonByText("发起安装")!.click();
    });
    await flush(2);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(6000);
    });
    await flush();
    // 装完自动关窗
    expect(bodyText()).not.toContain("正在安装");

    await act(async () => {
      buttonByText("切换版本")!.click();
    });
    await flush(2);

    expect(bodyText()).toContain("1.21.3");
    expect(buttonByText("开始安装")).toBeDefined();
  });
});
