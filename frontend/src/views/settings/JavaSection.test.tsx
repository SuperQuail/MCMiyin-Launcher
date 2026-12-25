import { act, createElement, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";

import { demoJavaRuntimes } from "../../api/demo";
import { AppStateProvider } from "../../state/AppState";
import { JavaSection } from "./JavaSection";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const mounted: Array<() => Promise<void>> = [];

afterEach(async () => {
  for (const unmount of mounted.splice(0)) await unmount();
  document.body.innerHTML = "";
});

/** 挂上 AppState（演示后端），等运行时列表读取完成。 */
async function mountJavaSection(): Promise<HTMLElement> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  const node: ReactNode = createElement(JavaSection);
  await act(async () => {
    root.render(createElement(AppStateProvider, null, node));
  });
  // 列表与设置都是异步读取：多刷几轮微任务让它们落地
  for (let round = 0; round < 4; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
  mounted.push(async () => {
    await act(async () => {
      root.unmount();
    });
    host.remove();
  });
  return host;
}

describe("JavaSection", () => {
  it("列出全部运行时：来源标签、路径与移除按钮", async () => {
    const host = await mountJavaSection();
    const rows = host.querySelectorAll(".java-row");
    expect(rows.length).toBe(demoJavaRuntimes().length);

    const text = host.textContent ?? "";
    expect(text).toContain("手动添加");
    expect(text).toContain("已下载");
    expect(text).toContain("已探测");
    for (const runtime of demoJavaRuntimes()) {
      expect(text).toContain(runtime.path);
    }
  });

  it("系统探测到的 Java 不能移除，其余条目的移除按钮可用", async () => {
    const host = await mountJavaSection();
    const rows = [...host.querySelectorAll(".java-row")];
    const byPath = (path: string) => rows.find((row) => (row.textContent ?? "").includes(path))!;
    const removeButton = (row: Element) =>
      [...row.querySelectorAll("button")].find((button) =>
        (button.textContent ?? "").includes("移除"),
      )!;

    const detected = demoJavaRuntimes().find((item) => item.source === "detected")!;
    const detectedButton = removeButton(byPath(detected.path));
    expect(detectedButton.disabled).toBe(true);
    expect(detectedButton.title).toBe("系统探测到的 Java 无法移除");

    const custom = demoJavaRuntimes().find((item) => item.source === "custom")!;
    expect(removeButton(byPath(custom.path)).disabled).toBe(false);
  });

  it("每个运行时可以把全局 Java 设为它", async () => {
    const host = await mountJavaSection();
    const rows = [...host.querySelectorAll(".java-row")];
    const useButton = (row: Element) =>
      [...row.querySelectorAll("button")].find((button) =>
        (button.textContent ?? "").includes("使用"),
      )!;

    const custom = demoJavaRuntimes().find((item) => item.source === "custom")!;
    const row = rows.find((item) => (item.textContent ?? "").includes(custom.path))!;
    await act(async () => {
      useButton(row).click();
    });
    for (let round = 0; round < 4; round += 1) {
      await act(async () => {
        await Promise.resolve();
      });
    }

    // 选中后按钮变成「当前使用」并禁用
    expect(useButton(row).textContent).toContain("当前使用");
    expect(useButton(row).disabled).toBe(true);
  });

  it("下载区包含主版本、包类型与下载按钮", async () => {
    const host = await mountJavaSection();
    const download = host.querySelector(".java-download")!;
    expect(download.querySelector("input")?.value).toBe("21");
    expect(download.textContent).toContain("JRE");
    expect(download.textContent).toContain("下载");
  });
});
