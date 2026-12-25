import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { AppStateProvider, useAppState } from "../../state/AppState";
import { Button } from "../../ui";
import { LaunchErrorSheet } from "./LaunchErrorSheet";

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
  vi.restoreAllMocks();
});

async function flush(rounds = 8): Promise<void> {
  for (let round = 0; round < rounds; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

/** 触发一次启动失败，再渲染弹窗。 */
function Harness() {
  const app = useAppState();
  return createElement(
    "div",
    null,
    createElement(Button, {
      onClick: () => void app.launchInstance("1.20.1-fabric"),
      children: "启动",
    }),
    createElement(LaunchErrorSheet),
  );
}

async function mountWithError(message: string): Promise<void> {
  vi.spyOn(api, "launchInstance").mockRejectedValue(new Error(message));
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(createElement(AppStateProvider, null, createElement(Harness)));
  });
  await flush();
  mounted.push({ root, host });

  const trigger = [...document.body.querySelectorAll<HTMLButtonElement>("button")].find(
    (button) => (button.textContent ?? "").trim() === "启动",
  );
  await act(async () => {
    trigger!.click();
  });
  await flush();
}

describe("LaunchErrorSheet", () => {
  it("错误文案写明需要的 Java 时给出下载入口", async () => {
    await mountWithError(
      ["未找到合适的 Java：需要 Java 25", "本机未找到任何 Java", "请在设置中指定 Java 路径"].join(
        String.fromCharCode(10),
      ),
    );
    const text = document.body.textContent ?? "";
    expect(text).toContain("需要 Java 25");
    const button = [...document.body.querySelectorAll<HTMLButtonElement>("button")].find((item) =>
      (item.textContent ?? "").includes("下载 Java 25"),
    );
    expect(button).toBeDefined();
  });

  it("点下载入口会发起对应主版本的 Java 安装", async () => {
    const install = vi.spyOn(api, "installJava").mockResolvedValue(undefined);
    await mountWithError("未找到合适的 Java：需要 Java 21");

    const button = [...document.body.querySelectorAll<HTMLButtonElement>("button")].find((item) =>
      (item.textContent ?? "").includes("下载 Java 21"),
    );
    await act(async () => {
      button!.click();
    });
    await flush();

    expect(install).toHaveBeenCalledWith({ major: 21, image_type: "jre" });
  });

  it("文案里没有 Java 要求时不给下载入口", async () => {
    await mountWithError("实例不存在");
    expect(document.body.textContent ?? "").toContain("实例不存在");
    const button = [...document.body.querySelectorAll<HTMLButtonElement>("button")].find((item) =>
      (item.textContent ?? "").includes("下载 Java"),
    );
    expect(button).toBeUndefined();
  });

  it("主版本超出可自动下载范围时不给下载入口", async () => {
    await mountWithError("未找到合适的 Java：需要 Java 7");
    const button = [...document.body.querySelectorAll<HTMLButtonElement>("button")].find((item) =>
      (item.textContent ?? "").includes("下载 Java"),
    );
    expect(button).toBeUndefined();
  });
});
