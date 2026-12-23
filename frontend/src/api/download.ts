/**
 * 下载相关的纯函数（链接校验与文件名推断）。
 *
 * 设置页的「自定义链接下载」与演示后端共用这一份实现，避免两边规则不一致。
 */

/** 是否是合法的 http / https 链接。 */
export function isHttpUrl(value: string): boolean {
  const trimmed = value.trim();
  if (!/^https?:\/\//i.test(trimmed)) return false;
  try {
    const parsed = new URL(trimmed);
    return (
      (parsed.protocol === "http:" || parsed.protocol === "https:") && parsed.hostname.length > 0
    );
  } catch {
    return false;
  }
}

/**
 * 从链接里推断文件名（拿最后一段路径）。
 *
 * 无法推断时（链接以 `/` 结尾、带查询串但路径为空、不是合法链接）使用 `fallback`。
 */
export function fileNameFromUrl(url: string, fallback = "download.bin"): string {
  try {
    const parsed = new URL(url.trim());
    // 结尾是 `/` 说明指向目录，不算文件名
    const segments = parsed.pathname.split("/");
    const last = segments[segments.length - 1];
    if (!last) return fallback;
    let decoded = last;
    try {
      decoded = decodeURIComponent(last);
    } catch {
      decoded = last;
    }
    return decoded.trim() || fallback;
  } catch {
    return fallback;
  }
}

/** 从本地路径里取文件名（`\` 与 `/` 均识别）；空路径返回空串。 */
export function fileNameFromPath(path: string): string {
  const trimmed = path.trim();
  if (!trimmed) return "";
  const parts = trimmed.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] ?? "";
}
