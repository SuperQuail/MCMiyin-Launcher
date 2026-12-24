import { describe, expect, it } from "vitest";

import {
  isAuthorizedProgress,
  MICROSOFT_PROFILE_URL,
  MICROSOFT_PURCHASE_URL,
  microsoftQrText,
  microsoftSheetStep,
  microsoftWaitText,
  shortenLink,
  type MicrosoftLoginState,
} from "./microsoftLogin";
import {
  normalizeMicrosoftLogin,
  normalizeMicrosoftLoginProgress,
  type MicrosoftLogin,
} from "./types";
import { setLanguage, DEFAULT_LANGUAGE } from "../i18n";

const deviceLogin: MicrosoftLogin = {
  flow: "device",
  url: "https://www.microsoft.com/link",
  user_code: "ABCD-1234",
  verification_uri: "https://www.microsoft.com/link",
  qr_data: "https://www.microsoft.com/link?otc=ABCD-1234",
  expires_in: 900,
  interval: 5,
};

const browserLogin: MicrosoftLogin = {
  flow: "browser",
  url: "https://login.live.com/oauth20_authorize.srf?client_id=1",
};

function stateOf(overrides: Partial<MicrosoftLoginState> = {}): MicrosoftLoginState {
  return { flow: "browser", login: null, authorized: false, error: "", ...overrides };
}

describe("微软登录展示口径", () => {
  it("按会话与状态推出当前步骤", () => {
    expect(microsoftSheetStep(stateOf())).toBe("loading");
    expect(microsoftSheetStep(stateOf({ login: browserLogin }))).toBe("browser");
    expect(microsoftSheetStep(stateOf({ flow: "device", login: deviceLogin }))).toBe("device");
    expect(microsoftSheetStep(stateOf({ flow: "device", login: deviceLogin, authorized: true }))).toBe(
      "authorized",
    );
    // 错误优先于其他状态
    expect(
      microsoftSheetStep(stateOf({ flow: "device", login: deviceLogin, authorized: true, error: "已过期" })),
    ).toBe("error");
    expect(microsoftSheetStep(stateOf({ error: "已过期" }))).toBe("error");
  });

  it("设备代码流程的二维码内容优先用 qr_data，缺省退回验证地址", () => {
    expect(microsoftQrText(deviceLogin)).toBe("https://www.microsoft.com/link?otc=ABCD-1234");
    expect(microsoftQrText({ ...deviceLogin, qr_data: undefined })).toBe("https://www.microsoft.com/link");
    expect(microsoftQrText({ flow: "device", url: "https://example.com/link" })).toBe("https://example.com/link");
  });

  it("过长链接截断显示，短链接原样返回", () => {
    const long = "https://login.live.com/oauth20_authorize.srf?client_id=1&scope=very-long-scope-value";
    const short = shortenLink(long, 24);
    expect(short.length).toBe(24);
    expect(short.endsWith("…")).toBe(true);
    expect(short.startsWith("https://login.live.com")).toBe(true);

    expect(shortenLink("https://example.com", 24)).toBe("https://example.com");
    expect(shortenLink("  https://example.com  ", 24)).toBe("https://example.com");
  });

  it("只接受本流程的授权完成进度", () => {
    expect(isAuthorizedProgress({ flow: "device", stage: "device-authorized" }, "device")).toBe(true);
    expect(isAuthorizedProgress({ flow: "browser", stage: "browser-authorized" }, "browser")).toBe(true);
    // 流程不匹配或阶段为空都不算
    expect(isAuthorizedProgress({ flow: "browser", stage: "device-authorized" }, "device")).toBe(false);
    expect(isAuthorizedProgress({ flow: "device", stage: "" }, "device")).toBe(false);
  });

  it("等待文案随流程与语言切换", () => {
    setLanguage(DEFAULT_LANGUAGE);
    expect(microsoftWaitText("browser")).toBe("等待浏览器完成登录…");
    expect(microsoftWaitText("device")).toBe("等待扫码授权…");

    setLanguage("en-US");
    expect(microsoftWaitText("browser")).toBe("Waiting for the browser to finish signing in…");
    expect(microsoftWaitText("device")).toBe("Waiting for QR code authorization…");
    setLanguage(DEFAULT_LANGUAGE);
  });

  it("外链指向账户资料页与游戏购买页", () => {
    expect(MICROSOFT_PROFILE_URL).toBe("https://account.live.com/editprof.aspx");
    expect(MICROSOFT_PURCHASE_URL).toMatch(/^https:\/\//);
  });
});

describe("微软登录载荷归一化", () => {
  it("缺字段时流程回退 browser，可选字段保持未设置", () => {
    const login = normalizeMicrosoftLogin({ url: "https://example.com" });
    expect(login).toEqual({ flow: "browser", url: "https://example.com" });
    expect(normalizeMicrosoftLogin({}).url).toBe("");
    expect(normalizeMicrosoftLogin(null).flow).toBe("browser");
  });

  it("设备代码会话保留用户码、二维码与时长字段", () => {
    const login = normalizeMicrosoftLogin(deviceLogin);
    expect(login.flow).toBe("device");
    expect(login.user_code).toBe("ABCD-1234");
    expect(login.qr_data).toContain("otc=ABCD-1234");
    expect(login.expires_in).toBe(900);
    expect(login.interval).toBe(5);
  });

  it("缺 url 时用验证地址兜底，空串归一化为未设置", () => {
    const login = normalizeMicrosoftLogin({ flow: "device", verification_uri: "https://www.microsoft.com/link" });
    expect(login.url).toBe("https://www.microsoft.com/link");
    expect(login.user_code).toBeUndefined();
    expect(login.verification_uri).toBe("https://www.microsoft.com/link");
    expect(login.expires_in).toBeUndefined();
    // 非正数与非法值都当作未设置
    expect(normalizeMicrosoftLogin({ ...deviceLogin, interval: 0, expires_in: "x" }).interval).toBeUndefined();
  });

  it("进度事件归一化未知阶段为空串，流程缺省为 browser", () => {
    expect(normalizeMicrosoftLoginProgress({ flow: "device", stage: "device-authorized" })).toEqual({
      flow: "device",
      stage: "device-authorized",
    });
    expect(normalizeMicrosoftLoginProgress({ stage: "browser-authorized" })).toEqual({
      flow: "browser",
      stage: "browser-authorized",
    });
    expect(normalizeMicrosoftLoginProgress({ flow: "device", stage: "other" })).toEqual({
      flow: "device",
      stage: "",
    });
    expect(normalizeMicrosoftLoginProgress(null)).toEqual({ flow: "browser", stage: "" });
  });
});
