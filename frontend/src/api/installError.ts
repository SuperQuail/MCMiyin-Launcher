/**
 * 安装错误字符串的拆分（给「安装失败」弹窗用）。
 *
 * 后端 `install:error` 推过来的 `error` 是 Go 侧原样的 `err.Error()`，形如：
 *
 * ```
 * install: 下载依赖库 org.lwjgl:lwjgl:lwjgl-platform:2.9.1 失败: 镜像（https://…）与官方地址均下载失败（镜像: HTTP 404；官方: HTTP 404）
 * ```
 *
 * 整段原文放入弹窗既冗长又难以阅读：前半句才是面向用户的信息，冒号之后是镜像 / 官方源
 * 的技术细节。这里把它拆成两层：**摘要**（一行，去掉 `install: ` 前缀与后续细节）
 * 与**细节**（保留原文，以等宽字体显示在可滚动块中）。
 *
 * 拆分点对齐 Go 侧的错误包装写法（`fmt.Errorf("… 失败: %w", err)`）：只看
 * 「失败」/「非法」后面紧跟冒号（半角 `:` 或全角 `：`）的位置，取第一处。
 */

import { t } from "../i18n";

export interface InstallErrorParts {
  /** 给人看的一行摘要（不含冒号后的细节）。 */
  summary: string;
  /** 技术细节；没有可拆的细节时为空串。 */
  detail: string;
}

/** 后端错误前缀（`install: xxx`）；弹窗标题已经是「安装失败」，前缀属于冗余信息。 */
const PREFIX = /^install\s*[:：]\s*/i;

/** 错误包装的结尾词：`下载客户端 jar 失败: …` / `依赖库 "x" 的路径 "y" 非法: …`。 */
const MARKERS = ["失败", "非法"];

interface SplitPoint {
  /** 摘要结束的位置（含「失败」/「非法」两字）。 */
  summaryEnd: number;
  /** 细节开始的位置（冒号之后）。 */
  detailStart: number;
}

/**
 * 找第一个「标记词 + 冒号」的位置。
 *
 * 不按普通冒号切：摘要本身可能带冒号（`org.lwjgl:lwjgl:lwjgl-platform:2.9.1`），
 * 按冒号切会截出半句；`失败（镜像: …）` 中不在标记词之后的冒号同样不计入。
 */
function findSplit(text: string): SplitPoint | null {
  for (let index = 0; index < text.length; index += 1) {
    for (const marker of MARKERS) {
      if (!text.startsWith(marker, index)) continue;
      let cursor = index + marker.length;
      while (cursor < text.length && /\s/.test(text[cursor])) cursor += 1;
      if (text[cursor] !== ":" && text[cursor] !== "：") continue;
      // 标记词之前没有内容（`失败: xxx`）时只会切出「失败」这种半句，因此不拆分
      if (!text.slice(0, index).trim()) continue;
      return { summaryEnd: index + marker.length, detailStart: cursor + 1 };
    }
  }
  return null;
}

/**
 * 把安装错误拆成摘要 + 细节。
 *
 * 拆不出来（没有「失败: 」这类包装）时整段作为摘要、细节为空，与 HMCL 一致：
 * 这类错误通常本身就是一句完整说明（如 `版本清单里没有任何版本`）。
 */
export function splitInstallError(raw: string): InstallErrorParts {
  const text = String(raw ?? "").trim().replace(PREFIX, "");
  if (!text) return { summary: "", detail: "" };

  const point = findSplit(text);
  if (!point) return { summary: text, detail: "" };

  const summary = text.slice(0, point.summaryEnd).trim();
  const detail = text.slice(point.detailStart).trim();
  if (!summary || !detail) return { summary: text, detail: "" };

  return { summary, detail };
}

/** 提示条（Toast）用的短文案：`安装失败：<摘要>`；摘要为空时只留「安装失败」。 */
export function installErrorText(raw: string): string {
  const { summary } = splitInstallError(raw);
  return summary
    ? t("installError.toast", { summary })
    : t("installError.title");
}
