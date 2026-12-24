import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../api/bridge";
import { AppStateProvider } from "../state/AppState";
import { Sidebar } from "./Sidebar";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const mounted: { root: Root; host: HTMLElement }[] = [];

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

async function mount(): Promise<void> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(
      createElement(
        AppStateProvider,
        null,
        createElement(Sidebar, { view: "home", onNavigate: () => undefined }),
      ),
    );
  });
  await flush();
  mounted.push({ root, host });
}

describe("Sidebar 账号头像", () => {
  it("左上角账号卡显示 Minecraft 头像", async () => {
    await mount();
    const image = document.body.querySelector<HTMLImageElement>("img.nav__avatar-img");
    expect(image).not.toBeNull();
    expect(image?.getAttribute("src")).toMatch(/^data:image\//);
    expect(image?.getAttribute("draggable")).toBe("false");
  });

  it("头像读取失败时回退首字母", async () => {
    vi.spyOn(api, "getAccountAvatar").mockRejectedValue(new Error("no avatar"));
    await mount();
    expect(document.body.querySelector("img.nav__avatar-img")).toBeNull();
    expect(document.body.querySelector(".nav__avatar")?.textContent).toBe("M");
  });
});
