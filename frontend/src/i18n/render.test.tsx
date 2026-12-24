import { act, createElement, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";

import { AppStateProvider, useAppState } from "../state/AppState";
import { JavaSection } from "../views/settings/JavaSection";
import { DEFAULT_LANGUAGE, setLanguage, useI18n } from "./index";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const CJK = /[\u4e00-\u9fff\u3000-\u303f\uff00-\uffef]/;

const mounted: Array<() => Promise<void>> = [];

afterEach(async () => {
  for (const unmount of mounted.splice(0)) await unmount();
  document.body.innerHTML = "";
  setLanguage(DEFAULT_LANGUAGE);
});

/** 挂上 AppState（演示后端）并多刷几轮微任务，等首屏读取落地。 */
async function mount(node: ReactNode): Promise<HTMLElement> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(createElement(AppStateProvider, null, node));
  });
  for (let round = 0; round < 4; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
  mounted.push(async () => {
    await act(async () => {
      root.unmount();
    });
    host.remove();
  });
  return host;
}

/** 探针：显示一条文案，并带一个把界面语言切成英文的按钮。 */
function Probe() {
  const app = useAppState();
  const { t } = useI18n();
  return createElement(
    "div",
    null,
    createElement("span", { id: "probe-text" }, t("common.cancel")),
    createElement(
      "button",
      { id: "probe-switch", onClick: () => void app.patchSettings({ language: "en-US" }) },
      "switch",
    ),
  );
}

describe("语言切换后的渲染", () => {
  it("设置里的语言变化后组件立即取到英文文案", async () => {
    const host = await mount(createElement(Probe));
    expect(host.querySelector("#probe-text")?.textContent).toBe("取消");

    await act(async () => {
      host.querySelector<HTMLButtonElement>("#probe-switch")?.click();
    });
    for (let round = 0; round < 4; round += 1) {
      await act(async () => {
        await Promise.resolve();
      });
    }

    expect(host.querySelector("#probe-text")?.textContent).toBe("Cancel");
    expect(document.documentElement.lang).toBe("en-US");
  });

  it("英文模式下设置页的 Java 分区没有残留中文", async () => {
    // 先用探针把界面语言切成英文（设置会写回演示后端），再挂 Java 分区
    const probe = await mount(createElement(Probe));
    await act(async () => {
      probe.querySelector<HTMLButtonElement>("#probe-switch")?.click();
    });
    for (let round = 0; round < 4; round += 1) {
      await act(async () => {
        await Promise.resolve();
      });
    }

    const host = await mount(createElement(JavaSection));
    const text = host.textContent ?? "";
    expect(text).toContain("Installed Java");
    expect(text).toContain("Added manually");
    expect(text).toContain("Downloaded");
    // 列出残留的中文片段，便于定位
    const leftover = text.match(/[\u4e00-\u9fff\u3000-\u303f\uff00-\uffef]+/g) ?? [];
    expect(leftover).toEqual([]);
    expect(CJK.test(text)).toBe(false);
  });
});
