import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "./bridge";
import type { Instance } from "./types";
import { useInstanceIcons } from "./useInstanceIcons";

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

function makeInstance(id: string, icon?: string): Instance {
  return {
    id,
    name: id,
    version: "1.20.1",
    loader: "fabric",
    path: "C:\\Users\\demo\\.minecraft\\versions\\" + id,
    icon,
  };
}

/** 把 hook 的结果摊到 DOM 上，方便断言。 */
function Probe({ instances }: { instances: Instance[] }) {
  const icons = useInstanceIcons(instances);
  return createElement(
    "ul",
    null,
    Object.entries(icons).map(([id, src]) =>
      createElement("li", { key: id, "data-id": id, "data-src": src }),
    ),
  );
}

async function mount(instances: Instance[]): Promise<Root> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(createElement(Probe, { instances }));
  });
  await flush();
  mounted.push({ root, host });
  return root;
}

function entries(): Record<string, string> {
  const out: Record<string, string> = {};
  for (const node of document.body.querySelectorAll<HTMLLIElement>("li")) {
    out[node.dataset.id ?? ""] = node.dataset.src ?? "";
  }
  return out;
}

describe("useInstanceIcons", () => {
  it("带图标标记的实例读取 data URI，没有标记的不请求", async () => {
    const spy = vi.spyOn(api, "getInstanceIcon").mockResolvedValue("data:image/png;base64,AAA");
    await mount([makeInstance("a", "icon.png"), makeInstance("b")]);

    expect(spy).toHaveBeenCalledTimes(1);
    expect(spy).toHaveBeenCalledWith("a");
    expect(entries()).toEqual({ a: "data:image/png;base64,AAA" });
  });

  it("标记去掉后清掉缓存，重新设置图标会重新请求", async () => {
    const spy = vi.spyOn(api, "getInstanceIcon").mockResolvedValue("data:image/png;base64,AAA");
    const root = await mount([makeInstance("a", "icon.png")]);
    expect(entries()).toEqual({ a: "data:image/png;base64,AAA" });

    await act(async () => {
      root.render(createElement(Probe, { instances: [makeInstance("a")] }));
    });
    await flush();
    expect(entries()).toEqual({});

    await act(async () => {
      root.render(createElement(Probe, { instances: [makeInstance("a", "icon.png")] }));
    });
    await flush();
    expect(spy).toHaveBeenCalledTimes(2);
    expect(entries()).toEqual({ a: "data:image/png;base64,AAA" });
  });

  it("读取失败时静默保留空结果", async () => {
    const spy = vi.spyOn(api, "getInstanceIcon").mockRejectedValue(new Error("no icon"));
    await mount([makeInstance("a", "icon.png")]);
    expect(spy).toHaveBeenCalledTimes(1);
    expect(entries()).toEqual({});
  });

  it("实例从列表移除后清掉对应缓存", async () => {
    vi.spyOn(api, "getInstanceIcon").mockResolvedValue("data:image/png;base64,AAA");
    const root = await mount([makeInstance("a", "icon.png"), makeInstance("b", "icon.png")]);
    expect(Object.keys(entries())).toHaveLength(2);

    await act(async () => {
      root.render(createElement(Probe, { instances: [makeInstance("b", "icon.png")] }));
    });
    await flush();
    expect(Object.keys(entries())).toEqual(["b"]);
  });
});
