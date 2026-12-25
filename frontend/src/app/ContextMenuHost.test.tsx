import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AppStateProvider } from "../state/AppState";
import { ContextMenu } from "./ContextMenuHost";
import { applyEdit, editableContextActions, setFieldValue } from "./contextMenu";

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

async function flush(rounds = 6): Promise<void> {
  for (let round = 0; round < rounds; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

/** 挂上外壳的右键菜单宿主，旁边放一个输入框与一块普通区域作为右键落点。 */
async function mount(onOpenSettings: () => void = () => undefined): Promise<{
  input: HTMLInputElement;
  plain: HTMLDivElement;
  handled: HTMLElement;
}> {
  const probe = document.createElement("div");
  probe.innerHTML = '<input id="probe-input" type="text" value="abc" /><div id="probe-plain">文字</div>';
  document.body.appendChild(probe);
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(
      createElement(
        AppStateProvider,
        null,
        createElement(ContextMenu, { onOpenSettings }),
        // 模拟实例行 / 启动区：组件自己在 onContextMenu 里 preventDefault
        createElement(
          "div",
          {
            id: "probe-handled",
            onContextMenu: (event: { preventDefault: () => void }) => event.preventDefault(),
          },
          "组件处理",
        ),
      ),
    );
  });
  await flush();
  mounted.push({ root, host });
  return {
    input: probe.querySelector<HTMLInputElement>("#probe-input")!,
    plain: probe.querySelector<HTMLDivElement>("#probe-plain")!,
    handled: host.querySelector<HTMLElement>("#probe-handled")!,
  };
}

async function rightClick(target: Element): Promise<MouseEvent> {
  const event = new MouseEvent("contextmenu", {
    bubbles: true,
    cancelable: true,
    clientX: 120,
    clientY: 80,
  });
  await act(async () => {
    target.dispatchEvent(event);
  });
  await flush(2);
  return event;
}

function menuLabels(): string[] {
  return [...document.body.querySelectorAll<HTMLButtonElement>(".menu-float .btn")].map(
    (button) => button.textContent ?? "",
  );
}

describe("右键菜单的编辑动作", () => {
  it("普通输入框给四项，密码框不给剪切与复制", () => {
    expect(editableContextActions("text")).toEqual(["cut", "copy", "paste", "selectAll"]);
    expect(editableContextActions("PASSWORD")).toEqual(["paste", "selectAll"]);
  });

  it("写入新值会派发 input 事件，受控输入才能收到变更", () => {
    const field = document.createElement("input");
    const onInput = vi.fn();
    field.addEventListener("input", onInput);
    setFieldValue(field, "新内容");
    expect(field.value).toBe("新内容");
    expect(onInput).toHaveBeenCalledTimes(1);
  });

  it("全选动作选中输入框里的全部文本", async () => {
    const field = document.createElement("input");
    field.value = "hello";
    document.body.appendChild(field);
    await applyEdit(field, "selectAll");
    expect(field.selectionStart).toBe(0);
    expect(field.selectionEnd).toBe(5);
  });
});

describe("右键菜单宿主", () => {
  it("输入框上弹出编辑菜单", async () => {
    const { input } = await mount();
    await rightClick(input);
    expect(menuLabels()).toEqual(["剪切", "复制", "粘贴", "全选"]);
  });

  it("其余区域弹出刷新数据、打开数据目录与设置", async () => {
    const { plain } = await mount();
    await rightClick(plain);
    expect(menuLabels()).toEqual(["刷新数据", "打开数据目录", "启动器设置"]);
  });

  it("点「启动器设置」进入设置页", async () => {
    const onOpenSettings = vi.fn();
    const { plain } = await mount(onOpenSettings);
    await rightClick(plain);

    const settings = [...document.body.querySelectorAll<HTMLButtonElement>(".menu-float .btn")].find(
      (button) => (button.textContent ?? "").includes("启动器设置"),
    );
    await act(async () => {
      settings!.click();
    });
    await flush(2);
    expect(onOpenSettings).toHaveBeenCalledTimes(1);
    expect(document.body.querySelector(".menu-float")).toBeNull();
  });

  it("组件已自行处理右键时不再弹出通用菜单", async () => {
    const { plain, handled } = await mount();
    plain.addEventListener("contextmenu", (event) => event.preventDefault());
    await rightClick(plain);
    expect(document.body.querySelector(".menu-float")).toBeNull();

    // React 的 onContextMenu 里 preventDefault 同样能拦住通用菜单
    const event = await rightClick(handled);
    expect(event.defaultPrevented).toBe(true);
    expect(document.body.querySelector(".menu-float")).toBeNull();
  });

  it("Esc 关闭菜单", async () => {
    const { plain } = await mount();
    await rightClick(plain);
    expect(document.body.querySelector(".menu-float")).not.toBeNull();

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    });
    await flush(2);
    expect(document.body.querySelector(".menu-float")).toBeNull();
  });
});
