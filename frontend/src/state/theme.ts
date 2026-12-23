/**
 * 界面主题。
 *
 * **只保留夜间调色板**：界面固定 `data-theme="dark"`，没有日/夜切换入口。
 * `tokens.css` 中的浅色定义（`:root` 段）不会被应用到 `<html>`，
 * 全部颜色令牌都取自 `[data-theme="dark"]`。
 *
 * 本机缓存（`localStorage`）不记录主题偏好；首帧前删除 `miyin.theme` 键，
 * 避免残留值被读取。
 */

import { FIXED_THEME, type ThemeMode } from "../api/types";

/** 界面固定使用的主题。 */
export const APP_THEME: ThemeMode = FIXED_THEME;

/** 主题偏好键：界面不写入，只在启动时删除可能残留的值。 */
export const THEME_STORAGE_KEY = "miyin.theme";

/** 把主题贴到 <html> 上（颜色令牌挂在 `[data-theme="dark"]` 上）。 */
export function applyTheme(theme: ThemeMode = APP_THEME): void {
  if (typeof document === "undefined") return;
  document.documentElement.dataset.theme = theme;
}

/** 删除本机缓存里可能存在的主题偏好键。 */
function clearThemePreference(): void {
  try {
    localStorage.removeItem(THEME_STORAGE_KEY);
  } catch {
    /* 隐私模式等场景无法访问存储，忽略 */
  }
}

/**
 * 首屏主题。
 *
 * 必须在 render 之前调用：放在 effect 中会先按浅色令牌渲染一帧再切换，产生闪烁。
 */
export function applyInitialTheme(): ThemeMode {
  clearThemePreference();
  applyTheme(APP_THEME);
  return APP_THEME;
}
