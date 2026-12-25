import { act, createElement, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../api/bridge";
import { AppStateProvider, type ViewId } from "../state/AppState";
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
    vi.spyOn(api, "getAccountAvatarOrFallback").mockRejectedValue(new Error("no avatar"));
    await mount();
    expect(document.body.querySelector("img.nav__avatar-img")).toBeNull();
    expect(document.body.querySelector(".nav__avatar")?.textContent).toBe("M");
  });
});

/** 带视图状态的侧栏：旁边放一个探针显示当前视图，便于断言跳转结果。 */
async function mountNav(
  initial: ViewId,
): Promise<{ current: () => string; calls: ViewId[] }> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  const calls: ViewId[] = [];

  function Harness() {
    const [view, setView] = useState<ViewId>(initial);
    return createElement(
      "div",
      null,
      createElement(Sidebar, {
        view,
        onNavigate: (next: ViewId) => {
          calls.push(next);
          setView(next);
        },
      }),
      createElement("span", { id: "view-probe" }, view),
    );
  }

  await act(async () => {
    root.render(createElement(AppStateProvider, null, createElement(Harness)));
  });
  await flush();
  mounted.push({ root, host });
  return { current: () => host.querySelector("#view-probe")?.textContent ?? "", calls };
}

/** 点击侧栏里的入口按钮：`scope` 为 `.nav__item` 或 `.nav__card`。 */
async function clickEntry(scope: ".nav__item" | ".nav__card", index: number, text?: string): Promise<void> {
  const entries = [...document.body.querySelectorAll<HTMLButtonElement>(`${scope} .btn`)];
  const button =
    text === undefined
      ? entries[index]
      : entries.find((item) => (item.textContent ?? "").includes(text));
  if (!button) throw new Error(`找不到侧栏入口：${scope} ${text ?? index}`);
  await act(async () => {
    button.click();
  });
  await flush(2);
}

describe("Sidebar 入口再次点击", () => {
  it("当前页面的导航项再次点击回到主界面", async () => {
    const nav = await mountNav("instances");
    await clickEntry(".nav__item", 0, "实例管理");
    expect(nav.calls).toEqual(["home"]);
    expect(nav.current()).toBe("home");
  });

  it("不在当前页面的导航项正常跳到目标页面", async () => {
    const nav = await mountNav("home");
    await clickEntry(".nav__item", 0, "下载");
    expect(nav.calls).toEqual(["download"]);
    expect(nav.current()).toBe("download");
  });

  it("账号卡在账号页再次点击回到主界面，在别处点击进入账号页", async () => {
    const nav = await mountNav("accounts");
    await clickEntry(".nav__card", 0);
    expect(nav.current()).toBe("home");

    await clickEntry(".nav__card", 0);
    expect(nav.current()).toBe("accounts");
  });

  it("实例卡在实例页再次点击回到主界面", async () => {
    const nav = await mountNav("instance");
    await clickEntry(".nav__card", 1);
    expect(nav.current()).toBe("home");

    await clickEntry(".nav__card", 1);
    expect(nav.current()).toBe("instance");
  });

  it("启动器设置入口再次点击回到主界面", async () => {
    const nav = await mountNav("settings");
    await clickEntry(".nav__item", 0, "启动器设置");
    expect(nav.current()).toBe("home");
  });
});

describe("Sidebar 当前页标记", () => {
  it("当前页面的入口按钮带 aria-current，其余不带", async () => {
    await mountNav("download");
    const marked = [...document.body.querySelectorAll<HTMLButtonElement>('button[aria-current="page"]')];
    expect(marked).toHaveLength(1);
    expect(marked[0].textContent).toContain("下载");

    // 标记挂在按钮本身：读屏在焦点落到按钮上时才会播报当前页
    expect(document.body.querySelector(".nav__item[aria-current]")).toBeNull();
  });

  it("账号卡在账号页时按钮带 aria-current", async () => {
    await mountNav("accounts");
    const card = document.body.querySelector<HTMLButtonElement>(".nav__card .btn[aria-current='page']");
    expect(card).not.toBeNull();
  });
});
