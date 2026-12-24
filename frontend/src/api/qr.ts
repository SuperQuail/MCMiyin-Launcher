/**
 * 二维码生成：把文本编码成一段 SVG path。
 *
 * 编码交给 `qrcode-generator`（纯 JS，无网络请求），这里只把模块矩阵拼成
 * `M{x} {y}h1v1h-1z` 的路径，视图用一个 `<path>` 画出来。
 */

import qrcode from "qrcode-generator";

/** 纠错级别：`M` 与 HMCL 的二维码一致，兼顾密度与识别率。 */
export type QrErrorLevel = "L" | "M" | "Q" | "H";

export interface QrCode {
  /** 模块数（含定位图案，不含静区）。 */
  size: number;
  /** 深色模块的 SVG 路径，坐标以模块为单位。 */
  path: string;
}

/** 生成二维码路径；空串返回 `null`，由调用方决定如何展示。 */
export function qrCodeOf(text: string, level: QrErrorLevel = "M"): QrCode | null {
  if (text === "") return null;
  const code = qrcode(0, level);
  code.addData(text);
  code.make();
  const size = code.getModuleCount();
  let path = "";
  for (let row = 0; row < size; row += 1) {
    for (let column = 0; column < size; column += 1) {
      if (code.isDark(row, column)) path += `M${column} ${row}h1v1h-1z`;
    }
  }
  return { size, path };
}
