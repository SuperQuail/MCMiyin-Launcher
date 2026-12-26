import { afterEach, describe, expect, it } from "vitest";

import { DIALOG_OPACITY_PROPERTY, applyDialogOpacity } from "./appearance";

afterEach(() => {
  document.documentElement.style.removeProperty(DIALOG_OPACITY_PROPERTY);
});

describe("弹窗不透明度", () => {
  it("把百分比写到根元素上供 --glass-dialog 使用", () => {
    applyDialogOpacity(72);
    expect(document.documentElement.style.getPropertyValue(DIALOG_OPACITY_PROPERTY)).toBe("0.72");
  });

  it("越界值按允许范围钳制，非正数回退默认值", () => {
    applyDialogOpacity(10);
    expect(document.documentElement.style.getPropertyValue(DIALOG_OPACITY_PROPERTY)).toBe("0.5");

    applyDialogOpacity(300);
    expect(document.documentElement.style.getPropertyValue(DIALOG_OPACITY_PROPERTY)).toBe("1");

    applyDialogOpacity(0);
    expect(document.documentElement.style.getPropertyValue(DIALOG_OPACITY_PROPERTY)).toBe("0.8");
  });
});
