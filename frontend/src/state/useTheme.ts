import { useCallback, useEffect, useState } from "react";

import type { ThemeMode } from "../api/types";

/** 主题两档：日间 / 夜间。**默认夜间**，不跟随系统。 */
export type Theme = ThemeMode;

/** 本机偏好（`localStorage`）：`"light"` 才算浅色，其余一律深色。 */
export const THEME_KEY = "miyin.theme";

/** 读本机偏好。 */
export function readStoredTheme(): ThemeMode {
  try {
    return localStorage.getItem(THEME_KEY) === "light" ? "light" : "dark";
  } catch {
    // 隐私模式之类不让读，仍按默认夜间
    return "dark";
  }
}

/** 写本机偏好；写不进去就只在当次生效。 */
export function writeStoredTheme(mode: ThemeMode): void {
  try {
    localStorage.setItem(THEME_KEY, mode);
  } catch {
    /* 存不了就算了 */
  }
}

/** 把主题贴到 <html> 上（全部颜色令牌都挂在 `[data-theme="dark"]` 上）。 */
export function applyTheme(theme: ThemeMode): void {
  document.documentElement.dataset.theme = theme;
}

/**
 * 首屏主题。
 *
 * 必须在 render 之前调一次：放到 effect 里会先按默认色画一帧再翻，闪一下。
 */
export function applyInitialTheme(): ThemeMode {
  const theme = readStoredTheme();
  applyTheme(theme);
  return theme;
}

export interface ThemeApi {
  mode: ThemeMode;
  theme: Theme;
  setTheme: (mode: ThemeMode) => void;
  cycleTheme: () => void;
}

/** 主题的当前值与切换（写本机偏好 + 立刻贴到 <html>）。 */
export function useTheme(initial?: ThemeMode): ThemeApi {
  const [mode, setMode] = useState<ThemeMode>(() => initial ?? readStoredTheme());
  const theme = mode;

  useEffect(() => {
    applyTheme(theme);
    writeStoredTheme(mode);
  }, [theme, mode]);

  const setTheme = useCallback((next: ThemeMode) => setMode(next), []);
  const cycleTheme = useCallback(() => {
    setMode((current) => (current === "light" ? "dark" : "light"));
  }, []);

  return { mode, theme, setTheme, cycleTheme };
}
