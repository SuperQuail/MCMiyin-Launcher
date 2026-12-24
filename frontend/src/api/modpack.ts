/**
 * 整合包导入的展示口径（对齐 HMCL 的整合包导入流程）。
 *
 * 纯函数，视图与测试共用：格式的中文名、默认实例名称、预览里的信息行。
 */

import { t } from "../i18n";
import { loaderLabel } from "./art";
import { validateInstanceName } from "./instances";
import type { ModpackPreview } from "./types";

/** 整合包格式 → 显示名（文案取自 HMCL 的整合包类型名称）。 */
export function modpackFormatLabel(format: string): string {
  switch (format.trim().toLowerCase()) {
    case "mrpack":
      return t("modpack.format.mrpack");
    case "curseforge":
      return t("modpack.format.curseforge");
    case "multimc":
      return t("modpack.format.multimc");
    default:
      return format || t("modpack.format.unknown");
  }
}

/**
 * 导入时的默认实例名称：取整合包名里合法的字符，其余换成 `-`。
 *
 * 名称同时是实例目录名，规则与实例 id 一致；清洗后为空时退回 `modpack`。
 */
export function modpackInstanceName(preview: Pick<ModpackPreview, "name">): string {
  const cleaned = preview.name
    .trim()
    .replace(/[^A-Za-z0-9._-]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return cleaned || "modpack";
}

/** 预览里的信息行：标签 + 值（空值不显示）。 */
export function modpackInfoRows(preview: ModpackPreview): { label: string; value: string }[] {
  const loader = preview.loader.trim();
  const loaderText = loader
    ? [loaderLabel(loader), preview.loader_version.trim()].filter(Boolean).join(" ")
    : "";
  const rows: { label: string; value: string }[] = [
    { label: t("modpack.info.name"), value: preview.name },
    { label: t("modpack.info.version"), value: preview.version },
    { label: t("modpack.info.format"), value: modpackFormatLabel(preview.format) },
    { label: t("modpack.info.gameVersion"), value: preview.minecraft_version },
    { label: t("modpack.info.loader"), value: loaderText },
    { label: t("modpack.info.fileCount"), value: preview.file_count > 0 ? String(preview.file_count) : "" },
  ];
  return rows.filter((row) => row.value !== "");
}

/** 导入前的实例名称校验：合法返回空串，否则返回提示文字。 */
export function validateModpackInstanceName(name: string): string {
  return validateInstanceName(name);
}
