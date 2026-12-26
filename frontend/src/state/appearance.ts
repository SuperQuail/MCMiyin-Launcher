import { normalizeDialogOpacity } from "../api/types";

/** 弹窗背景不透明度对应的 CSS 自定义属性。 */
export const DIALOG_OPACITY_PROPERTY = "--glass-dialog-opacity";

/**
 * 把设置里的百分比写到 `<html>` 上。
 *
 * `tokens.css` 用这个变量合成 `--glass-dialog`，所有 `.sheet__card` 弹窗随之变化；
 * 写入前按后端相同的范围归一化，避免手工编辑过的配置把弹窗变成全透明。
 */
export function applyDialogOpacity(percent: number): void {
  if (typeof document === "undefined") return;
  document.documentElement.style.setProperty(
    DIALOG_OPACITY_PROPERTY,
    String(normalizeDialogOpacity(percent) / 100),
  );
}
