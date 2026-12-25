import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { AppStateProvider, useAppState } from "../../state/AppState";
import { Button } from "../../ui";
import { AccountsView } from "./AccountsView";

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

/** 账号页外面套一个刷新按钮，用来触发账号列表重新读取。 */
function Harness() {
  const app = useAppState();
  return createElement(
    "div",
    null,
    createElement(Button, { onClick: () => void app.refresh(), children: "刷新" }),
    createElement(AccountsView),
  );
}

async function flush(rounds = 8): Promise<void> {
  for (let round = 0; round < rounds; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

async function mount(): Promise<Mounted> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(createElement(AppStateProvider, null, createElement(Harness)));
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

describe("AccountsView 头像", () => {
  it("读到头像时渲染方形图片", async () => {
    await mount();
    const image = document.body.querySelector<HTMLImageElement>("img.account__avatar--img");
    expect(image).not.toBeNull();
    expect(image?.getAttribute("src")).toMatch(/^data:image\//);
    expect(image?.getAttribute("draggable")).toBe("false");
  });

  it("头像读取失败时回退首字母", async () => {
    const spy = vi.spyOn(api, "getAccountAvatarOrFallback").mockRejectedValue(new Error("no avatar"));
    await mount();

    expect(spy).toHaveBeenCalled();
    expect(document.body.querySelector("img.account__avatar--img")).toBeNull();
    const fallback = document.body.querySelector("span.account__avatar");
    expect(fallback?.textContent).toBe("M");
  });

  it("账号列表新增条目后补拉头像", async () => {
    const spy = vi.spyOn(api, "getAccountAvatarOrFallback");
    await mount();
    expect(spy).toHaveBeenCalledWith("offline:miyin");
    expect(spy).not.toHaveBeenCalledWith("offline:steve");

    await act(async () => {
      await api.addOfflineAccount("Steve");
    });
    await act(async () => {
      buttonByText("刷新")!.click();
    });
    await flush();

    expect(spy).toHaveBeenCalledWith("offline:steve");
  });

  it("卸载后忽略迟到的头像结果", async () => {
    let resolveAvatar: (value: string) => void = () => {};
    const spy = vi.spyOn(api, "getAccountAvatarOrFallback").mockImplementation(
      () =>
        new Promise<string>((resolve) => {
          resolveAvatar = resolve;
        }),
    );
    const { root } = await mount();
    expect(spy).toHaveBeenCalled();

    await act(async () => {
      root.unmount();
    });
    mounted.length = 0;
    await act(async () => {
      resolveAvatar("data:image/png;base64,AA");
    });
    await flush(2);

    expect(document.body.querySelector(".account")).toBeNull();
  });
});
