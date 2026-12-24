import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "../../api/bridge";
import { DEMO_AUTHLIB_PROFILES } from "../../api/demo";
import { AppStateProvider, useAppState } from "../../state/AppState";
import { AuthlibLoginSheet } from "./AuthlibLoginSheet";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

interface Mounted {
  root: Root;
  host: HTMLElement;
  onClose: ReturnType<typeof vi.fn>;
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

/** 让异步回调（服务器列表读取、登录请求）跑完。 */
async function flush(rounds = 8): Promise<void> {
  for (let round = 0; round < rounds; round += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

/** 把提示条文案摊到 DOM 上，方便断言 toast 是否弹出。 */
function ToastProbe() {
  const app = useAppState();
  return createElement(
    "div",
    { id: "toast-probe" },
    app.toasts.map((item) => item.message).join("|"),
  );
}

/** 把 AppState 里的账号与选中项摊到 DOM 上，方便断言删除服务器后的刷新。 */
function AccountProbe() {
  const app = useAppState();
  const names = app.accounts.map((item) => item.name).join(",");
  return createElement("div", { id: "account-probe" }, `${app.settings.selected_account}|${names}`);
}

/** 挂上演示后端里的外置登录弹窗；弹窗通过 portal 渲染到 document.body。 */
async function mountSheet(): Promise<Mounted> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  const onClose = vi.fn();
  await act(async () => {
    root.render(
      createElement(
        AppStateProvider,
        null,
        createElement(AuthlibLoginSheet, { onClose }),
        createElement(ToastProbe),
        createElement(AccountProbe),
      ),
    );
  });
  await flush();
  const item = { root, host, onClose };
  mounted.push(item);
  return item;
}

function buttonByText(text: string): HTMLButtonElement | undefined {
  return [...document.body.querySelectorAll("button")].find((button) =>
    (button.textContent ?? "").includes(text),
  );
}

function bodyText(): string {
  return document.body.textContent ?? "";
}

/** 按 `Field` 的标签文案找到里面的输入框。 */
function fieldInput(label: string): HTMLInputElement {
  const field = [...document.body.querySelectorAll<HTMLElement>(".field")].find(
    (item) => (item.querySelector(".field__label")?.textContent ?? "") === label,
  );
  const input = field?.querySelector<HTMLInputElement>("input");
  if (!input) throw new Error(`找不到输入框：${label}`);
  return input;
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

async function click(button: HTMLButtonElement): Promise<void> {
  await act(async () => {
    button.click();
  });
  await flush();
}

/** 填好用户名与密码并提交。 */
async function login(username: string, password = "secret"): Promise<void> {
  await typeInto(fieldInput("用户名"), username);
  await typeInto(fieldInput("密码"), password);
  await click(buttonByText("登录")!);
}

describe("AuthlibLoginSheet", () => {
  it("认证服务器直接返回账号时关闭弹窗并选中账号", async () => {
    const { onClose } = await mountSheet();
    const begin = vi.spyOn(api, "beginAuthlibLogin");

    await login("Alex");

    expect(begin).toHaveBeenCalledWith(expect.any(String), "Alex", "secret");
    expect(onClose).toHaveBeenCalled();
    expect(document.getElementById("toast-probe")?.textContent).toContain("已添加外置账号：Alex");
    expect((await api.getSettings()).selected_account).toBe("authlib:alex");
  });

  it("返回 ticket 与候选角色时列出角色，选中第二个后完成登录", async () => {
    const { onClose } = await mountSheet();
    const complete = vi.spyOn(api, "completeAuthlibLogin");

    await login("Multi");
    expect(onClose).not.toHaveBeenCalled();

    const text = bodyText();
    expect(text).toContain("选择角色");
    for (const name of DEMO_AUTHLIB_PROFILES) expect(text).toContain(name);
    expect(buttonByText("确认选择")).toBeDefined();
    expect(buttonByText("返回")).toBeDefined();
    // 选角阶段不再显示用户名与密码表单
    expect(document.body.querySelector(".field__label")).toBeNull();

    await click(buttonByText(DEMO_AUTHLIB_PROFILES[1])!);
    await click(buttonByText("确认选择")!);

    expect(complete).toHaveBeenCalledTimes(1);
    const [ticket, profileId] = complete.mock.calls[0];
    expect(ticket).toBe("demo-ticket");
    const bob = (await api.listAccounts()).find((item) => item.name === DEMO_AUTHLIB_PROFILES[1]);
    expect(profileId).toBe(bob?.uuid);
    expect(onClose).toHaveBeenCalled();
    expect((await api.getSettings()).selected_account).toBe("authlib:bob");
  });

  it("完成登录失败时显示错误并留在角色选择", async () => {
    const { onClose } = await mountSheet();
    vi.spyOn(api, "completeAuthlibLogin").mockRejectedValueOnce(new Error("角色已被占用"));

    await login("Multi");
    await click(buttonByText("确认选择")!);

    expect(bodyText()).toContain("角色已被占用");
    expect(onClose).not.toHaveBeenCalled();
    expect(buttonByText("确认选择")).toBeDefined();
    expect(buttonByText("返回")).toBeDefined();
  });

  it("点返回回到账号密码表单", async () => {
    const { onClose } = await mountSheet();

    await login("Multi");
    expect(bodyText()).toContain("选择角色");

    await click(buttonByText("返回")!);

    expect(bodyText()).toContain("外置登录");
    expect(bodyText()).not.toContain("选择角色");
    expect(fieldInput("用户名")).toBeDefined();
    expect(buttonByText("登录")).toBeDefined();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("所选服务器带 register_url 时打开注册链接", async () => {
    const { onClose } = await mountSheet();
    const openUrl = vi.spyOn(api, "openUrl");

    const register = buttonByText("注册账号");
    expect(register).toBeDefined();
    await click(register!);

    expect(openUrl).toHaveBeenCalledWith("https://littleskin.example/register");
    expect(onClose).not.toHaveBeenCalled();
  });

  it("服务器没有 register_url 时不显示注册按钮", async () => {
    vi.spyOn(api, "listAuthServers").mockResolvedValue([
      { url: "https://plain.example/api/yggdrasil", name: "plain.example", register_url: "" },
    ]);
    await mountSheet();

    expect(bodyText()).toContain("外置登录");
    expect(buttonByText("注册账号")).toBeUndefined();
  });

  it("删除认证服务器后清理该服账号并同步选中项", async () => {
    await mountSheet();
    await login("Alex");
    const before = document.getElementById("account-probe")?.textContent ?? "";
    expect(before.startsWith("authlib:alex|")).toBe(true);
    expect(before).toContain("Alex");

    await click(buttonByText("删除")!);

    // 该服务器上的外置账号被移除，选中项回落到剩下的账号
    const after = document.getElementById("account-probe")?.textContent ?? "";
    expect(after.startsWith("offline:miyin|")).toBe(true);
    expect(after).not.toContain("Alex");
    // 服务器列表重新读取，弹窗仍停留在账号密码表单
    expect(buttonByText("登录")).toBeDefined();
  });
});
