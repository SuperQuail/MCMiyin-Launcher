import { useEffect, useState } from "react";

import { DIALOG_OPACITY_RANGE } from "../../api/types";
import { useI18n } from "../../i18n";
import { applyDialogOpacity } from "../../state/appearance";
import { useAppState } from "../../state/AppState";
import { SettingRow } from "./rows";

/**
 * 「弹窗不透明度」设置行：拖动时先直接改 CSS 变量做预览，松手 / 失焦 / 按键抬起时
 * 再写回设置，避免每一格拖动都触发一次落盘。
 */
export function DialogOpacityRow() {
  const app = useAppState();
  const { t } = useI18n();
  const stored = app.settings.dialog_opacity;
  const [value, setValue] = useState(stored);

  useEffect(() => {
    setValue(stored);
  }, [stored]);

  function commit(next: number): void {
    if (next === stored) return;
    void app.patchSettings({ dialog_opacity: next });
  }

  return (
    <SettingRow title={t("settings.appearance.dialogOpacity")} sub={t("settings.appearance.dialogOpacityHint")}>
      <div className="set-slider">
        <input
          type="range"
          min={DIALOG_OPACITY_RANGE.min}
          max={DIALOG_OPACITY_RANGE.max}
          step={1}
          value={value}
          aria-label={t("settings.appearance.dialogOpacity")}
          onChange={(event) => {
            const next = Number(event.target.value);
            setValue(next);
            applyDialogOpacity(next);
          }}
          onPointerUp={(event) => commit(Number(event.currentTarget.value))}
          onKeyUp={(event) => commit(Number(event.currentTarget.value))}
          onBlur={(event) => commit(Number(event.currentTarget.value))}
        />
        <span className="set-slider__value">{value}%</span>
      </div>
    </SettingRow>
  );
}
