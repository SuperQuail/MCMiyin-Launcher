import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import type { Account } from "../../api/types";
import { AppStateProvider } from "../../state/AppState";
import { AccountSkinSheet } from "./AccountSkinSheet";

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

const OFFLINE: Account = {
  id: "offline:miyin",
  type: "offline",
  name: "Miyin",
  uuid: "00000000-0000-3000-8000-000000000000",
};

const MICROSOFT: Account = {
  id: "microsoft:miyin",
  type: "microsoft",
  name: "MiyinMC",
  uuid: "11111111-1111-3111-8111-111111111111",
};

async function mount(
  account: Account,
  onChanged: () => void = () => {},
): Promise<{ host: HTMLElement }> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => {
    root.render(
      createElement(
        AppStateProvider,
        null,
        createElement(AccountSkinSheet, { account, onClose: () => {}, onChanged }),
      ),
    );
  });
  await flush();
  mounted.push({ root, host });
  return { host };
}

function buttonByText(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find((button) =>
    (button.textContent ?? "").includes(text),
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

describe("AccountSkinSheet", () => {
  it("离线账号默认没有皮肤图片：给出占位文字与来源下拉", async () => {
    await mount(OFFLINE);
    const text = document.body.textContent ?? "";
    expect(text).toContain("没有可预览的皮肤图片");
    expect(text).toContain("皮肤来源");
    expect(document.body.querySelector('button[aria-label="皮肤来源"]')).not.toBeNull();
    // 默认来源不需要模型选择，也没有本地图片输入
    expect(document.body.querySelector(".skin-form input")).toBeNull();
  });

  it("恢复默认会调用 ClearOfflineSkin 并通知外层刷新头像", async () => {
    const onChanged = vi.fn();
    const spy = vi.spyOn(api, "clearOfflineSkin");
    await mount(OFFLINE, onChanged);

    await act(async () => {
      buttonByText("恢复默认")!.click();
    });
    await flush();

    expect(spy).toHaveBeenCalledWith("offline:miyin");
    expect(onChanged).toHaveBeenCalled();
  });

  it("微软账号不能上传皮肤时给出说明，不显示上传按钮", async () => {
    vi.spyOn(api, "canUploadAccountSkin").mockResolvedValue(false);
    await mount(MICROSOFT);
    expect(document.body.textContent ?? "").toContain("该账号所在服务器不支持上传皮肤");
    expect(buttonByText("上传皮肤")).toBeUndefined();
  });

  it("可以上传皮肤时按所选模型调用 UploadAccountSkin", async () => {
    vi.spyOn(api, "canUploadAccountSkin").mockResolvedValue(true);
    const upload = vi.spyOn(api, "uploadAccountSkin").mockResolvedValue(undefined);
    vi.spyOn(api, "getAccountSkin").mockResolvedValue({
      model: "wide",
      source: "sessionserver",
      data_uri: "",
      offline: false,
    });
    vi.spyOn(api, "pickSkinFile").mockResolvedValue("C:/Pictures/steve.png");
    const onChanged = vi.fn();
    await mount(MICROSOFT, onChanged);

    await act(async () => {
      buttonByText("选择图片")!.click();
    });
    await flush();
    expect(document.body.querySelector<HTMLInputElement>(".skin-form input")?.value).toBe(
      "C:/Pictures/steve.png",
    );

    await act(async () => {
      buttonByText("上传皮肤")!.click();
    });
    await flush();

    expect(upload).toHaveBeenCalledWith("microsoft:miyin", "C:/Pictures/steve.png", "");
    expect(onChanged).toHaveBeenCalled();
  });

  it("选择自定义图片路径后按本地皮肤保存", async () => {
    const setSkin = vi.spyOn(api, "setOfflineSkin");
    await mount(OFFLINE);

    // 打开来源下拉，选「本地图片」
    await act(async () => {
      document.body.querySelector<HTMLButtonElement>('button[aria-label="皮肤来源"]')!.click();
    });
    const option = [...document.body.querySelectorAll<HTMLButtonElement>(".sel__option")].find(
      (button) => (button.textContent ?? "").includes("本地图片"),
    );
    await act(async () => {
      option!.click();
    });
    await flush(2);

    const input = document.body.querySelector<HTMLInputElement>(".skin-row input");
    expect(input).not.toBeNull();
    await typeInto(input!, "C:/Pictures/skin.png");

    await act(async () => {
      buttonByText("应用皮肤")!.click();
    });
    await flush();

    expect(setSkin).toHaveBeenCalledWith(
      "offline:miyin",
      expect.objectContaining({ source: "local", skin_path: "C:/Pictures/skin.png" }),
    );
  });
});
