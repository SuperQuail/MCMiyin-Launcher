/** English messages；键集合与 `zh-CN.ts` 一致（缺键在编译期报错）。 */

import type { MessageKey } from "./zh-CN";
import { api } from "./messages/en-US/api";
import { app } from "./messages/en-US/app";
import { common } from "./messages/en-US/common";
import { demo } from "./messages/en-US/demo";
import { ui } from "./messages/en-US/ui";
import { views } from "./messages/en-US/views";

export const enUS: Record<MessageKey, string> = {
  ...common,
  ...api,
  ...app,
  ...views,
  ...demo,
  ...ui,
};
