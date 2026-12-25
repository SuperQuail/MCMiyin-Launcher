import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { AppStateProvider, useAppState } from "../../state/AppState";
import { Button } from "../../ui";
import { LaunchLogSheet } from "./LaunchLogSheet";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const mounted: Root[] = [];

afterEach(async () => {
  for (const root of mounted.splice(0)) {
    await act(async () => {
      root.unmount();
    });
  }
  document.body.innerHTML = "";
  vi.restoreAllMocks();
  vi.useRealTimers();
});

async function flush(rounds = 6): Promise<void> {
  for (let round = 0; round < rounds; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

function buttonByText(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find((button) =>
    (button.textContent ?? "").includes(text),
  );
}

async function mount(id: string): Promise<void> {
  function Harness() {
    const app = useAppState();
    return createElement(
      "div",
      null,
      createElement(Button, { onClick: () => void app.refresh(), children: "刷新" }),
      createElement(Button, {
        onClick: () => void app.launchInstance(id),
        children: "启动",
      }),
      createElement(LaunchLogSheet),
    );
  }
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  mounted.push(root);
  await act(async () => {
    root.render(createElement(AppStateProvider, null, createElement(Harness)));
  });
  await flush();
  await act(async () => {
    buttonByText("刷新")!.click();
  });
  await flush();
  await act(async () => {
    buttonByText("启动")!.click();
  });
  await flush();
}

describe("启动日志窗口", () => {
  it("启动进行中底部按钮显示取消，点击会停止启动并关闭窗口", async () => {
    const id = (await api.listInstances())[0].id;
    const stop = vi.spyOn(api, "stopLaunch");
    await mount(id);

    expect(document.body.textContent ?? "").toContain("日志 - ");
    expect(buttonByText("取消")).toBeDefined();
    expect(buttonByText("结束游戏进程")).toBeDefined();

    await act(async () => {
      buttonByText("取消")!.click();
    });
    await flush();

    expect(stop).toHaveBeenCalledWith(id);
    expect(document.body.textContent ?? "").not.toContain("日志 - ");
  });
});
