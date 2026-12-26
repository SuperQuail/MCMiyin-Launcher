import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import type { Settings } from "../../api/types";
import { AppStateProvider } from "../../state/AppState";
import { SettingsView } from "./SettingsView";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const mounted: Array<{ root: Root; host: HTMLElement }> = [];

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

/** 挂上设置页（演示后端），等设置与设备内存读取完成。 */
async function mount(): Promise<HTMLElement> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(createElement(AppStateProvider, null, createElement(SettingsView)));
  });
  await flush();
  mounted.push({ root, host });
  return host;
}

/** 按标题找设置行。 */
function rowByTitle(title: string): HTMLElement {
  const row = [...document.body.querySelectorAll<HTMLElement>(".set-item")].find(
    (item) => item.querySelector(".set-item__title")?.textContent === title,
  );
  if (!row) throw new Error(`找不到设置行：${title}`);
  return row;
}

/** 打开某个下拉并点中指定文案的选项。 */
async function pickOption(ariaLabel: string, optionText: string): Promise<void> {
  const trigger = [...document.body.querySelectorAll<HTMLButtonElement>(".sel__trigger")].find(
    (button) => button.getAttribute("aria-label") === ariaLabel,
  );
  if (!trigger) throw new Error(`找不到下拉：${ariaLabel}`);
  await act(async () => {
    trigger.click();
  });
  const option = [...document.body.querySelectorAll<HTMLButtonElement>(".sel__option")].find(
    (button) => (button.textContent ?? "").includes(optionText),
  );
  if (!option) throw new Error(`找不到选项：${optionText}`);
  await act(async () => {
    option.click();
  });
  await flush(2);
}

describe("SettingsView 内存分配", () => {
  it("默认自动分配：显示说明与预计容量，不出现最大内存输入", async () => {
    await mount();
    const row = rowByTitle("内存分配");
    expect(row.querySelector(".set-item__sub")?.textContent).toBe(
      "按设备可用内存自动分配（约 6144 MB）",
    );
    expect(document.body.textContent ?? "").not.toContain("最大内存");
  });

  it("切到手动选择内存：保存 auto_memory 为 false 并出现最大内存输入", async () => {
    const spy = vi.spyOn(api, "saveSettings");
    await mount();
    await pickOption("内存分配", "手动选择内存");

    const saved = spy.mock.calls.at(-1)?.[0] as Settings;
    expect(saved.auto_memory).toBe(false);

    const row = rowByTitle("最大内存");
    expect(row.querySelector('input[type="number"]')).not.toBeNull();
  });

  it("切回自动分配：保存 auto_memory 为 true 并保留最大内存值", async () => {
    const spy = vi.spyOn(api, "saveSettings");
    await mount();
    await pickOption("内存分配", "手动选择内存");
    await pickOption("内存分配", "自动分配内存");

    const saved = spy.mock.calls.at(-1)?.[0] as Settings;
    expect(saved.auto_memory).toBe(true);
    expect(saved.max_memory_mb).toBe(4096);
    expect(document.body.textContent ?? "").not.toContain("最大内存");
  });
});

describe("SettingsView 启动器硬件加速", () => {
  it("显示白屏风险提示，切换开关会保存 launcher_gpu_acceleration", async () => {
    const spy = vi.spyOn(api, "saveSettings");
    await mount();

    const row = rowByTitle("启动器硬件加速");
    expect(row.querySelector(".set-item__sub")?.textContent).toContain("白屏");

    const input = row.querySelector<HTMLInputElement>('input[type="checkbox"]');
    if (!input) throw new Error("找不到启动器硬件加速开关");
    const before = input.checked;

    await act(async () => {
      input.click();
    });
    await flush();

    const saved = spy.mock.calls.at(-1)?.[0] as Settings;
    expect(saved.launcher_gpu_acceleration).toBe(!before);
  });
});
