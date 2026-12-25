import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { createDemoApi } from "../../api/demo";
import type { ContentTab } from "../../api/instanceContent";
import { AppStateProvider } from "../../state/AppState";
import { InstanceContentPanel } from "./InstanceContentPanel";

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

async function mount(tab: ContentTab = "mods"): Promise<void> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(
      createElement(
        AppStateProvider,
        null,
        createElement(InstanceContentPanel, { instanceId: "1.20.1-fabric", tab }),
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

/** 文案完全一致的按钮（避免「更新」命中「检查更新」）。 */
function buttonExact(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find(
    (button) => (button.textContent ?? "").trim() === text,
  );
}

/** 弹窗里的按钮：正文与行内按钮可能同名，只在 `.sheet` 内找。 */
function sheetButtonExact(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll<HTMLButtonElement>(".sheet button")].find(
    (button) => (button.textContent ?? "").trim() === text,
  );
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

/** 打开存档行的「更多」菜单。 */
async function openWorldMenu(): Promise<void> {
  await act(async () => {
    document.body.querySelector<HTMLButtonElement>('button[title="更多"]')!.click();
  });
  await flush(2);
}

/**
 * 让全局 `api` 的每个数据方法都转发到一份全新的演示后端。
 *
 * 演示后端的状态在模块内共享，改过世界或服务器之后会影响到后面的用例；
 * 需要干净起点的用例先调它。事件订阅与窗口方法不代理。
 */
function freshDemo(): void {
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
}

describe("InstanceContentPanel 检查更新", () => {
  it("模组页签提供「检查更新」，列出可更新条目", async () => {
    await mount("mods");
    expect(buttonByText("检查更新")).toBeDefined();

    await act(async () => {
      buttonByText("检查更新")!.click();
    });
    await flush();

    const text = document.body.textContent ?? "";
    expect(text).toContain("内容更新");
    expect(buttonExact("更新")).toBeDefined();
  });

  it("点「更新」按远程版本安装，并提示更新数量", async () => {
    const install = vi.spyOn(api, "installContent").mockResolvedValue(undefined);
    await mount("mods");

    await act(async () => {
      buttonByText("检查更新")!.click();
    });
    await flush();

    await act(async () => {
      buttonExact("更新")!.click();
    });
    await flush(12);

    expect(install).toHaveBeenCalledTimes(1);
    const request = install.mock.calls[0][0];
    expect(request.kind).toBe("mod");
    expect(request.instance_id).toBe("1.20.1-fabric");
    expect(request.version_id.startsWith("upd-")).toBe(true);
    expect(document.body.textContent ?? "").toContain("没有可用更新");
  });

  it("世界页签没有「检查更新」入口", async () => {
    await mount("saves");
    expect(buttonByText("检查更新")).toBeUndefined();
    expect(buttonByText("备份列表")).toBeDefined();
  });
});

describe("InstanceContentPanel 世界管理", () => {
  it("存档行的「更多」菜单列出重命名 / 复制 / 导出 / 删除", async () => {
    freshDemo();
    await mount("saves");
    await openWorldMenu();

    const labels = [...document.body.querySelectorAll(".menu-float__label")].map(
      (node) => node.textContent,
    );
    expect(labels).toEqual(["重命名", "复制", "导出", "删除"]);
  });

  it("重命名存档：默认填当前名称，非法名称禁用确认，确认后刷新列表", async () => {
    freshDemo();
    const rename = vi.spyOn(api, "renameWorld");
    await mount("saves");
    await openWorldMenu();
    await act(async () => {
      buttonExact("重命名")!.click();
    });
    await flush(2);

    const input = document.body.querySelector<HTMLInputElement>(".sheet input")!;
    expect(input.value).toBe("新的世界");

    await typeInto(input, "a/b");
    expect(document.body.textContent ?? "").toContain("存档名称不能包含");
    expect(sheetButtonExact("确定")!.disabled).toBe(true);

    await typeInto(input, "冒险存档");
    await act(async () => {
      sheetButtonExact("确定")!.click();
    });
    await flush(10);

    expect(rename).toHaveBeenCalledWith("1.20.1-fabric", "新的世界", "冒险存档");
    expect(document.body.querySelector(".sheet")).toBeNull();
    expect(document.body.textContent ?? "").toContain("冒险存档");
  });

  it("复制存档：默认名带 -copy，确认后新增条目", async () => {
    freshDemo();
    const copy = vi.spyOn(api, "copyWorld");
    await mount("saves");
    await openWorldMenu();
    await act(async () => {
      buttonExact("复制")!.click();
    });
    await flush(2);

    const input = document.body.querySelector<HTMLInputElement>(".sheet input")!;
    expect(input.value).toBe("新的世界-copy");

    await act(async () => {
      sheetButtonExact("确定")!.click();
    });
    await flush(10);

    expect(copy).toHaveBeenCalledWith("1.20.1-fabric", "新的世界", "新的世界-copy");
    expect(document.body.textContent ?? "").toContain("新的世界-copy");
  });

  it("导出存档调用绑定", async () => {
    freshDemo();
    const exportWorld = vi.spyOn(api, "exportWorld");
    await mount("saves");
    await openWorldMenu();
    await act(async () => {
      buttonExact("导出")!.click();
    });
    await flush(6);

    expect(exportWorld).toHaveBeenCalledWith("1.20.1-fabric", "新的世界");
  });

  it("导入世界：取消时不刷新，成功时刷新列表", async () => {
    freshDemo();
    const imported = vi.spyOn(api, "importWorld").mockResolvedValueOnce("");
    await mount("saves");

    await act(async () => {
      buttonByText("导入世界")!.click();
    });
    await flush(6);
    expect(imported).toHaveBeenCalledTimes(1);
    expect(document.body.textContent ?? "").not.toContain("导入的世界");

    // 第二次走真实的演示后端：导入会往存档清单里追加条目
    await act(async () => {
      buttonByText("导入世界")!.click();
    });
    await flush(10);
    expect(imported).toHaveBeenCalledTimes(2);
    expect(document.body.textContent ?? "").toContain("导入的世界");
  });
});

describe("InstanceContentPanel 服务器列表", () => {
  it("列出服务器，添加时地址必填并提交完整列表", async () => {
    freshDemo();
    const save = vi.spyOn(api, "saveInstanceServers");
    await mount("servers");

    const text = document.body.textContent ?? "";
    expect(text).toContain("弥音服务器");
    expect(text).toContain("play.miyin.example");

    await act(async () => {
      buttonByText("添加服务器")!.click();
    });
    await flush(2);
    expect(sheetButtonExact("保存")!.disabled).toBe(true);

    const inputs = [...document.body.querySelectorAll<HTMLInputElement>(".sheet input")];
    await typeInto(inputs[0], "新服务器");
    await typeInto(inputs[1], "mc.example.net");
    await act(async () => {
      sheetButtonExact("保存")!.click();
    });
    await flush(10);

    expect(save).toHaveBeenCalledTimes(1);
    const [instanceId, list] = save.mock.calls[0];
    expect(instanceId).toBe("1.20.1-fabric");
    expect(list).toHaveLength(3);
    expect(list[2]).toMatchObject({
      name: "新服务器",
      address: "mc.example.net",
      accept_textures: false,
    });
    expect(document.body.querySelector(".sheet")).toBeNull();
    expect(document.body.textContent ?? "").toContain("mc.example.net");
  });

  it("编辑服务器预填原值，删除需要确认后提交剩余列表", async () => {
    freshDemo();
    const save = vi.spyOn(api, "saveInstanceServers");
    await mount("servers");

    await act(async () => {
      buttonExact("编辑")!.click();
    });
    await flush(2);
    const inputs = [...document.body.querySelectorAll<HTMLInputElement>(".sheet input")];
    expect(inputs[0].value).toBe("弥音服务器");
    expect(inputs[1].value).toBe("play.miyin.example");

    await typeInto(inputs[1], "play2.miyin.example");
    await act(async () => {
      sheetButtonExact("保存")!.click();
    });
    await flush(10);
    expect(save.mock.calls[0][1][0]).toMatchObject({ address: "play2.miyin.example" });
    expect(document.body.textContent ?? "").toContain("play2.miyin.example");

    await act(async () => {
      buttonExact("删除")!.click();
    });
    await flush(2);
    expect(document.body.textContent ?? "").toContain("删除服务器");
    await act(async () => {
      sheetButtonExact("删除")!.click();
    });
    await flush(10);

    expect(save.mock.calls[1][1]).toHaveLength(1);
    expect(document.body.textContent ?? "").not.toContain("play2.miyin.example");
  });
});

describe("InstanceContentPanel 截图缩略图", () => {
  it("加载缩略图并可点击预览大图", async () => {
    freshDemo();
    await mount("screenshots");

    const image = document.body.querySelector<HTMLImageElement>(".inst-shots__thumb img");
    expect(image).not.toBeNull();
    expect(image?.getAttribute("src")).toMatch(/^data:image\//);

    await act(async () => {
      document.body.querySelector<HTMLButtonElement>('button[title="截图预览"]')!.click();
    });
    await flush(2);

    expect(document.body.textContent ?? "").toContain("截图预览");
    expect(document.body.querySelector(".sheet .inst-shot-sheet__img")).not.toBeNull();
  });

  it("缩略图读取失败时显示占位文字", async () => {
    freshDemo();
    vi.spyOn(api, "getScreenshotThumbnail").mockRejectedValue(new Error("broken"));
    await mount("screenshots");

    expect(document.body.querySelector(".inst-shots__thumb img")).toBeNull();
    expect(document.body.querySelector(".inst-shots__fallback")?.textContent).toBe("缩略图不可用");
  });
});
