/**
 * 微软登录弹窗的展示口径（对齐 HMCL `MicrosoftAccountLoginPane`）。
 *
 * 弹窗按当前步骤渲染：读取会话、浏览器登录、设备代码（二维码）、授权已完成、错误。
 * 这里只放纯函数，视图与测试共用。
 */

import type { MicrosoftLogin, MicrosoftLoginFlow, MicrosoftLoginProgress } from "./types";
import { t } from "../i18n";

/** 微软账户资料页（HMCL `account.methods.microsoft.profile` 的外链）。 */
export const MICROSOFT_PROFILE_URL = "https://account.live.com/editprof.aspx";

/** Minecraft 购买页（HMCL `YggdrasilService.PURCHASE_URL`）。 */
export const MICROSOFT_PURCHASE_URL =
  "https://www.xbox.com/games/store/minecraft-java-bedrock-edition-for-pc/9nxp44l49shj";

/** 弹窗当前展示的步骤。 */
export type MicrosoftSheetStep = "loading" | "browser" | "device" | "authorized" | "error";

export interface MicrosoftLoginState {
  /** 当前选定的流程：错误后重试按它重新开始。 */
  flow: MicrosoftLoginFlow;
  /** 已经拿到的会话；尚未返回时为 `null`。 */
  login: MicrosoftLogin | null;
  /** 已收到授权完成进度。 */
  authorized: boolean;
  /** 登录失败的原因；为空表示没有错误。 */
  error: string;
}

/** 由弹窗状态推出当前步骤。 */
export function microsoftSheetStep(state: MicrosoftLoginState): MicrosoftSheetStep {
  if (state.error !== "") return "error";
  if (state.authorized) return "authorized";
  if (!state.login) return "loading";
  return state.login.flow === "device" ? "device" : "browser";
}

/** 二维码内容：优先后端给的 `qr_data`，缺省时退回会话地址。 */
export function microsoftQrText(login: MicrosoftLogin): string {
  return login.qr_data || login.verification_uri || login.url;
}

/** 浏览器流程展示用的授权链接：过长时保留域名与路径开头，末尾用省略号。 */
export function shortenLink(url: string, max = 46): string {
  const value = url.trim();
  if (value.length <= max) return value;
  return value.slice(0, max - 1) + "…";
}

/** 事件是否表示「本次会话的授权已完成」。 */
export function isAuthorizedProgress(event: MicrosoftLoginProgress, flow: MicrosoftLoginFlow): boolean {
  if (event.flow !== flow) return false;
  return flow === "device" ? event.stage === "device-authorized" : event.stage === "browser-authorized";
}

/** 等待中的状态文案：浏览器与设备代码流程各自一句。 */
export function microsoftWaitText(flow: MicrosoftLoginFlow): string {
  return flow === "device" ? t("accounts.microsoft.waitingDevice") : t("accounts.microsoft.waiting");
}
