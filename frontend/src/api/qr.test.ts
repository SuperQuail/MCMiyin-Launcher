import { describe, expect, it } from "vitest";

import { qrCodeOf } from "./qr";

describe("二维码路径", () => {
  it("空串不生成二维码", () => {
    expect(qrCodeOf("")).toBeNull();
  });

  it("模块数不少于最小版本，路径由深色模块组成", () => {
    const code = qrCodeOf("https://www.microsoft.com/link?otc=MIYIN-DEMO");
    expect(code).not.toBeNull();
    // 版本 1 是 21×21，自动选版不会更小
    expect(code?.size).toBeGreaterThanOrEqual(21);
    expect(code?.path.startsWith("M")).toBe(true);

    const segments = code!.path.split("M").length - 1;
    expect(segments).toBeGreaterThan(0);
    expect(segments).toBeLessThan(code!.size * code!.size);
  });

  it("同一输入结果稳定", () => {
    const first = qrCodeOf("MIYIN-DEMO");
    const second = qrCodeOf("MIYIN-DEMO");
    expect(second).toEqual(first);
  });

  it("文本更长时模块数不会变少", () => {
    const short = qrCodeOf("abcdef")!;
    const long = qrCodeOf("https://www.microsoft.com/link?otc=" + "X".repeat(120))!;
    expect(long.size).toBeGreaterThanOrEqual(short.size);
  });
});
