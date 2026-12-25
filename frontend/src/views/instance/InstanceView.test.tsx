import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { AppStateProvider } from "../../state/AppState";
import { InstanceView } from "./InstanceView";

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

/** 挂上实例设置页（演示后端里已选中第一个实例）。 */
async function mount(): Promise<Mounted> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(
      createElement(
        AppStateProvider,
        null,
        createElement(InstanceView, { onNavigate: () => {} }),
      ),
    );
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

/** 点击头部按钮并等浮层菜单渲染出来。 */
async function openMenu(text: string): Promise<void> {
  await act(async () => {
    buttonByText(text)!.click();
  });
  await flush(2);
}

describe("实例设置页的浏览与管理菜单", () => {
  it("浏览菜单列出实例目录与子目录，点条目调用打开目录", async () => {
    const open = vi.spyOn(api, "openInstanceFolder").mockResolvedValue(undefined);
    await mount();
    await openMenu("浏览");

    const labels = [...document.body.querySelectorAll(".menu-float__label")].map(
      (node) => node.textContent,
    );
    expect(labels).toEqual([
      "实例运行文件夹",
      "模组文件夹",
      "资源包文件夹",
      "光影包文件夹",
      "世界文件夹",
      "截图文件夹",
      "日志文件夹",
      "崩溃报告文件夹",
    ]);

    await act(async () => {
      buttonByText("光影包文件夹")!.click();
    });
    await flush(2);

    expect(open).toHaveBeenCalledWith("1.20.1-fabric", "shaderpacks");
    expect(document.body.querySelector(".menu-float")).toBeNull();
  });

  it("管理菜单对齐 HMCL 条目，截图项切到截图页签", async () => {
    await mount();
    await openMenu("管理");

    const labels = [...document.body.querySelectorAll(".menu-float__label")].map(
      (node) => node.textContent,
    );
    expect(labels).toEqual([
      "测试游戏",
      "生成启动脚本",
      "重命名该实例",
      "复制游戏实例",
      "删除该实例",
      "导出整合包",
      "更新整合包",
      "更换图标",
      "截图",
      "服务器",
    ]);

    await act(async () => {
      buttonByText("截图")!.click();
    });
    await flush();

    const checked = document.body.querySelector<HTMLInputElement>(".tabs input:checked");
    expect(checked?.value).toBe("screenshots");
  });

  it("管理菜单的重命名打开命名弹窗", async () => {
    await mount();
    await openMenu("管理");

    await act(async () => {
      buttonByText("重命名该实例")!.click();
    });
    await flush(2);

    expect(document.body.textContent).toContain("重命名实例");
    const input = document.body.querySelector<HTMLInputElement>(".sheet input");
    expect(input?.value).toBe("1.20.1-fabric");
  });
});
