import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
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

async function mount(tab: "mods" | "saves" | "servers" = "mods"): Promise<void> {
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
