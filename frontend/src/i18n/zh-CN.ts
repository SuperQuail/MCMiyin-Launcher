/** 简体中文文案（键按命名空间分组，见 `messages/zh-CN/*`）。 */

import { api } from "./messages/zh-CN/api";
import { app } from "./messages/zh-CN/app";
import { common } from "./messages/zh-CN/common";
import { demo } from "./messages/zh-CN/demo";
import { ui } from "./messages/zh-CN/ui";
import { views } from "./messages/zh-CN/views";

export const zhCN = {
  ...common,
  ...api,
  ...app,
  ...views,
  ...demo,
  ...ui,
};

/** 全部文案键。 */
export type MessageKey = keyof typeof zhCN;
