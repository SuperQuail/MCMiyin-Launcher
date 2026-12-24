import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { demoJavaRuntimes } from "../../api/demo";
import type { InstanceSettings } from "../../api/types";
import { AppStateProvider } from "../../state/AppState";
import { InstanceSettingsPanel } from "./InstanceSettingsPanel";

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

/** 挂上实例设置面板（演示后端），等设置、内存与 Java 列表读取完成。 */
async function mount(instanceId = "1.20.1-fabric"): Promise<Mounted> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(
      createElement(
        AppStateProvider,
        null,
        createElement(InstanceSettingsPanel, { instanceId, onSaved: () => {} }),
      ),
    );
  });
  await flush();
  const item = { root, host };
  mounted.push(item);
  return item;
}

function triggerByLabel(label: string): HTMLButtonElement {
  const trigger = [...document.body.querySelectorAll<HTMLButtonElement>(".sel__trigger")].find(
    (button) => button.getAttribute("aria-label") === label,
  );
  if (!trigger) throw new Error(`找不到下拉：${label}`);
  return trigger;
}

/** 打开下拉并点中指定文案的选项。 */
async function pickOption(label: string, optionText: string): Promise<void> {
  await act(async () => {
    triggerByLabel(label).click();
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

/** 修改受控输入框的值（走原生 setter，React 才会感知）。 */
async function typeInto(input: HTMLInputElement, value: string): Promise<void> {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set;
  await act(async () => {
    setter?.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await flush(2);
}

function percentInput(host: HTMLElement): HTMLInputElement {
  const input = host.querySelector<HTMLInputElement>('.inst-mem input[type="number"]');
  if (!input) throw new Error("找不到内存占比输入框");
  return input;
}

function saveButton(): HTMLButtonElement {
  const button = [...document.body.querySelectorAll<HTMLButtonElement>("button")].find(
    (item) => (item.textContent ?? "").trim() === "保存",
  );
  if (!button) throw new Error("找不到保存按钮");
  return button;
}

describe("InstanceSettingsPanel 内存", () => {
  it("默认沿用全局：按全局自动分配展示，不出现滑块", async () => {
    const { host } = await mount();
    const text = host.textContent ?? "";
    expect(text).toContain("使用全局设置（自动分配）");
    expect(text).toContain("已使用 6.0 GiB / 总内存 16.0 GiB");
    expect(text).toContain("游戏分配 6.0 GiB");
    expect(host.querySelector('input[type="range"]')).toBeNull();
    expect(host.querySelector('.inst-mem input[type="number"]')).toBeNull();
  });

  it("切到自动分配：分配量取自动建议，仍不出现滑块", async () => {
    const { host } = await mount();
    await pickOption("游戏内存", "自动分配内存");
    const text = host.textContent ?? "";
    expect(text).toContain("游戏分配 6.0 GiB");
    expect(text).toContain("根据当前设备可用内存自动分配");
    expect(host.querySelector('input[type="range"]')).toBeNull();
  });

  it("手动模式：滑块右侧显示容量，百分比输入与滑块同步，超过可用内存时给出提示", async () => {
    const { host } = await mount();
    await pickOption("游戏内存", "手动选择内存");

    const range = host.querySelector<HTMLInputElement>('input[type="range"]');
    expect(range).not.toBeNull();
    // 初始值取全局设置 4096 MB → 16384 MB 的 25%
    expect(Number(range?.value)).toBeCloseTo(0.25, 3);
    expect(host.querySelector(".inst-mem__size")?.textContent).toBe("4096 MB");
    expect(percentInput(host).value).toBe("25");

    await typeInto(percentInput(host), "75");
    expect(Number(range?.value)).toBeCloseTo(0.75, 3);
    expect(host.querySelector(".inst-mem__size")?.textContent).toBe("12288 MB");
    expect(host.textContent ?? "").toContain("游戏分配 12.0 GiB（设备仅 10.0 GiB 可用）");

    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set;
      setter?.call(range, "0.5");
      range?.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await flush(2);
    expect(percentInput(host).value).toBe("50");
    expect(host.querySelector(".inst-mem__size")?.textContent).toBe("8192 MB");
    expect(host.textContent ?? "").toContain("游戏分配 8.0 GiB");
  });

  it("百分比越界或留空时禁用保存并提示范围", async () => {
    const { host } = await mount();
    await pickOption("游戏内存", "手动选择内存");
    await typeInto(percentInput(host), "150");
    expect(host.textContent ?? "").toContain("取值范围 0–100");
    expect(saveButton().disabled).toBe(true);

    await typeInto(percentInput(host), "");
    expect(saveButton().disabled).toBe(true);
  });

  it("保存时按模式回填 auto_memory 与 max_memory_mb", async () => {
    const spy = vi.spyOn(api, "saveInstanceSettings");
    const { host } = await mount();

    await act(async () => {
      saveButton().click();
    });
    await flush(2);
    let saved = spy.mock.calls.at(-1)?.[1] as InstanceSettings;
    expect(saved.auto_memory).toBeNull();
    expect(saved.max_memory_mb).toBe(0);

    await pickOption("游戏内存", "自动分配内存");
    await act(async () => {
      saveButton().click();
    });
    await flush(2);
    saved = spy.mock.calls.at(-1)?.[1] as InstanceSettings;
    expect(saved.auto_memory).toBe(true);
    expect(saved.max_memory_mb).toBe(0);

    await pickOption("游戏内存", "手动选择内存");
    await typeInto(percentInput(host), "50");
    await act(async () => {
      saveButton().click();
    });
    await flush(2);
    saved = spy.mock.calls.at(-1)?.[1] as InstanceSettings;
    expect(saved.auto_memory).toBe(false);
    expect(saved.max_memory_mb).toBe(8192);
  });

  it("恢复全局默认把内存与 Java 复位为继承", async () => {
    const spy = vi.spyOn(api, "saveInstanceSettings");
    const { host } = await mount();
    await pickOption("游戏内存", "手动选择内存");
    await typeInto(percentInput(host), "50");
    await pickOption("游戏 Java", "跟随全局设置");

    const reset = [...document.body.querySelectorAll<HTMLButtonElement>("button")].find(
      (item) => (item.textContent ?? "").includes("恢复全局默认"),
    );
    await act(async () => {
      reset?.click();
    });
    await flush(2);

    expect(host.querySelector('input[type="range"]')).toBeNull();
    expect(host.textContent ?? "").toContain("游戏分配 6.0 GiB");
    await act(async () => {
      saveButton().click();
    });
    await flush(2);
    const saved = spy.mock.calls.at(-1)?.[1] as InstanceSettings;
    expect(saved.auto_memory).toBeNull();
    expect(saved.max_memory_mb).toBe(0);
    expect(saved.java_path).toBe("");
  });
});

describe("InstanceSettingsPanel Java 选择", () => {
  it("列出运行时并可切换，选中运行时后保存对应路径", async () => {
    const spy = vi.spyOn(api, "saveInstanceSettings");
    const { host } = await mount();
    const runtimes = demoJavaRuntimes().filter((item) => item.path !== "");
    expect(host.textContent ?? "").toContain("跟随全局设置");

    const target = runtimes[0];
    await pickOption("游戏 Java", target.label);
    // 选中运行时后不再显示自定义路径输入框
    expect(host.querySelector('input[placeholder="输入 Java 可执行文件路径"]')).toBeNull();

    await act(async () => {
      saveButton().click();
    });
    await flush(2);
    expect((spy.mock.calls.at(-1)?.[1] as InstanceSettings).java_path).toBe(target.path);
  });

  it("切到自定义路径时出现路径输入框，保存输入的路径", async () => {
    const spy = vi.spyOn(api, "saveInstanceSettings");
    const { host } = await mount();
    await pickOption("游戏 Java", "自定义路径");
    const input = host.querySelector<HTMLInputElement>('input[placeholder="输入 Java 可执行文件路径"]');
    expect(input).not.toBeNull();
    await typeInto(input!, "D:\\jdk-8\\bin\\java.exe");
    await act(async () => {
      saveButton().click();
    });
    await flush(2);
    expect((spy.mock.calls.at(-1)?.[1] as InstanceSettings).java_path).toBe(
      "D:\\jdk-8\\bin\\java.exe",
    );
  });
});
