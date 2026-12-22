/**
 * 界面主题。
 *
 * **只保留夜间调色板**：界面固定 `data-theme="dark"`，没有日/夜切换入口。
 * `tokens.css` 里的浅色定义还在（`:root` 那一段），但不会被贴到 <html> 上 ——
 * 全部颜色令牌都从 `[data-theme="dark"]` 取。
 *
 * 本机缓存（`localStorage`）里也不再记主题：早先版本可能留下 `"light"`，
 * 首帧前顺手清掉，免得下次有人读它又以为有得选。
 */

import { FIXED_THEME, type ThemeMode } from "../api/types";

/** 界面固定使用的主题。 */
export const APP_THEME: ThemeMode = FIXED_THEME;

/** 旧版本存主题偏好的键（只剩清理作用）。 */
export const LEGACY_THEME_KEY = "miyin.theme";

/** 把主题贴到 <html> 上（颜色令牌挂在 `[data-theme="dark"]` 上）。 */
export function applyTheme(theme: ThemeMode = APP_THEME): void {
  if (typeof document === "undefined") return;
  document.documentElement.dataset.theme = theme;
}

/** 清掉旧版本留下的主题偏好。 */
function clearLegacyThemePreference(): void {
  try {
    localStorage.removeItem(LEGACY_THEME_KEY);
  } catch {
    /* 隐私模式之类不让读，忽略 */
  }
}

/**
 * 首屏主题。
 *
 * 必须在 render 之前调一次：放到 effect 里会先按浅色令牌画一帧再翻，闪一下。
 */
export function applyInitialTheme(): ThemeMode {
  clearLegacyThemePreference();
  applyTheme(APP_THEME);
  return APP_THEME;
}
