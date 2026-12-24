import { t, type MessageKey } from "../i18n";
import type { ViewId } from "../state/AppState";

/** 页面 id → 标题文案键。 */
const VIEW_TITLE_KEYS: Record<ViewId, MessageKey> = {
  home: "app.view.home",
  instance: "app.view.instance",
  instances: "app.view.instances",
  download: "app.view.download",
  accounts: "app.view.accounts",
  settings: "app.view.settings",
};

/** 页面标题（标题栏右侧那一段）。 */
export function viewTitle(view: ViewId): string {
  return t(VIEW_TITLE_KEYS[view]);
}
