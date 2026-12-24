import { act, createElement, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";

import { api } from "../../api/bridge";
import { AppStateProvider } from "../../state/AppState";
import { InstanceNBTPanel } from "./InstanceNBTPanel";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const mounted: Array<() => Promise<void>> = [];

afterEach(async () => {
  for (const unmount of mounted.splice(0)) await unmount();
  document.body.innerHTML = "";
});

/** 多刷几轮微任务并让出一个宏任务，等异步读取落地。 */
async function flush(): Promise<void> {
  for (let round = 0; round < 4; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
}

async function mountPanel(instanceId: string): Promise<HTMLElement> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  const node: ReactNode = createElement(InstanceNBTPanel, { instanceId });
  await act(async () => {
    root.render(createElement(AppStateProvider, null, node));
  });
  await flush();
  mounted.push(async () => {
    await act(async () => {
      root.unmount();
    });
    host.remove();
  });
  return host;
}

/** 按文本找按钮（控件层的按钮文字就是可见文案）。 */
function buttonByText(host: HTMLElement, text: string): HTMLButtonElement {
  const found = [...host.querySelectorAll("button")].find(
    (button) => (button.textContent ?? "").trim() === text,
  );
  if (!found) throw new Error("找不到按钮：" + text);
  return found as HTMLButtonElement;
}

/** 触发 React 的受控输入更新：先用原生 setter 写值，再派发 input 事件。 */
async function typeInto(input: HTMLInputElement, value: string): Promise<void> {
  const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")?.set;
  await act(async () => {
    setter?.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}

/** 按标签名找树里那一行的输入框（演示数据里的取值可能已被上一个用例改过）。 */
function inputByName(host: HTMLElement, name: string): HTMLInputElement {
  const row = [...host.querySelectorAll(".nbt-node__row")].find(
    (item) => item.querySelector(".nbt-node__name")?.textContent === name,
  );
  const input = row?.querySelector<HTMLInputElement>("input");
  if (!input) throw new Error("树里没有可编辑的节点：" + name);
  return input;
}

/** 选中存档的 level.dat 并等标签树读完。 */
async function openLevelDat(host: HTMLElement): Promise<void> {
  const button = host.querySelector<HTMLButtonElement>('button[title="saves/新的世界/level.dat"]');
  if (!button) throw new Error("文件列表里没有 level.dat");
  await act(async () => {
    button.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  });
  await flush();
}

describe("InstanceNBTPanel", () => {
  it("列出 NBT 文件并读取标签树", async () => {
    const host = await mountPanel("1.20.1-fabric");
    const files = host.querySelectorAll(".inst-nbt__file");
    expect(files.length).toBeGreaterThan(0);

    await openLevelDat(host);

    const text = host.textContent ?? "";
    expect(text).toContain("Data");
    expect(text).toContain("LevelName");
    expect(text).toContain("SpawnY");
    expect(host.querySelectorAll(".nbt-node__row").length).toBeGreaterThan(3);
  });

  it("编辑取值后保存：写回后端，重新读取得到新值", async () => {
    const host = await mountPanel("1.20.1-fabric");
    await openLevelDat(host);

    const relativePath = "saves/新的世界/level.dat";
    const spawnInput = inputByName(host, "SpawnY");
    const before = spawnInput.value;
    expect(before).toMatch(/^\d+$/);

    const next = before === "128" ? "256" : "128";
    await typeInto(spawnInput, next);

    await act(async () => {
      buttonByText(host, "保存").dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    await flush();

    const after = await api.readNBTFile("1.20.1-fabric", relativePath);
    const dataAfter = after.children?.find((item) => item.name === "Data");
    expect(dataAfter?.children?.find((item) => item.name === "SpawnY")?.value).toBe(next);
    // 未改动的节点原样写回
    expect(dataAfter?.children?.find((item) => item.name === "LevelName")?.value).toBe("新的世界");
  });

  it("取值非法时禁用保存并给出提示", async () => {
    const host = await mountPanel("1.20.1-fabric");
    await openLevelDat(host);

    await typeInto(inputByName(host, "SpawnY"), "abc");

    expect(buttonByText(host, "保存").disabled).toBe(true);
    expect(host.querySelector(".inst-nbt__error")?.textContent).toContain("不是合法的整数");
  });
});
