import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AppStateProvider } from "../../state/AppState";
import { ContentBrowser } from "./ContentBrowser";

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

async function flush(rounds = 10): Promise<void> {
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
        createElement(ContentBrowser, { kind: "mod", icon: "mod", art: "/miyin/cry.png" }),
      ),
    );
  });
  await flush();
  mounted.push({ root, host });
}

describe("远程内容列表行", () => {
  it("每行是一个按钮，键盘可聚焦并触发详情", async () => {
    await mount();
    const rows = [...document.body.querySelectorAll<HTMLLIElement>(".cb-row")];
    expect(rows.length).toBeGreaterThan(0);

    const button = rows[0].querySelector<HTMLButtonElement>(":scope > .btn");
    expect(button).not.toBeNull();
    expect(button?.tagName).toBe("BUTTON");
    expect(button?.textContent?.trim()).not.toBe("");
  });

  it("点击整行按钮打开详情弹窗", async () => {
    await mount();
    const button = document.body.querySelector<HTMLButtonElement>(".cb-row > .btn");
    expect(button).not.toBeNull();
    const title = button!.querySelector(".cb-row__title")?.textContent ?? "";

    await act(async () => {
      button!.click();
    });
    await flush();

    const sheetTitle = document.body.querySelector(".sheet__title");
    expect(sheetTitle?.textContent).toBe(title);
  });
});
