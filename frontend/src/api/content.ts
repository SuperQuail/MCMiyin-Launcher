/**
 * 远程内容浏览的展示口径（对齐 HMCL 的下载页内容分类）。
 *
 * 纯函数，视图与测试共用：来源与排序的可选项、分类的中文名、下载量与日期的展示。
 */

import { getLanguage, t } from "../i18n";
import { formatDate, loaderLabel } from "./art";
import type {
  ContentCategory,
  ContentKindRemote,
  ContentProject,
  ContentSearchRequest,
  ContentSource,
  ContentSort,
  ContentVersion,
} from "./types";

/** 内容分类 → 显示名（对齐 HMCL 下载页的分类名）。 */
export function contentKindLabel(kind: string): string {
  switch (kind) {
    case "mod":
      return t("content.kind.mod");
    case "resourcepack":
      return t("content.kind.resourcepack");
    case "shader":
      return t("content.kind.shader");
    case "world":
      return t("content.kind.world");
    case "modpack":
      return t("content.kind.modpack");
    default:
      return kind;
  }
}

/** 一个分类可用的内容源：Modrinth 不支持世界搜索，世界只列 CurseForge。 */
export function contentSourcesFor(kind: ContentKindRemote): ContentSource[] {
  return kind === "world" ? ["curseforge"] : ["modrinth", "curseforge"];
}

/** 内容源 → 中文名。 */
export function contentSourceLabel(source: string): string {
  switch (source) {
    case "modrinth":
      return "Modrinth";
    case "curseforge":
      return "CurseForge";
    default:
      return source;
  }
}

/** 来源下拉的可选项。 */
export function contentSourceOptions(kind: ContentKindRemote): { value: string; label: string }[] {
  return contentSourcesFor(kind).map((source) => ({ value: source, label: contentSourceLabel(source) }));
}

/** 排序方式的可选项（对齐 HMCL 搜索页的排序）。 */
export function contentSortOptions(): { value: ContentSort; label: string }[] {
  return [
    { value: "relevance", label: t("content.sort.relevance") },
    { value: "downloads", label: t("content.sort.downloads") },
    { value: "updated", label: t("content.sort.updated") },
  ];
}

/** 加载器下拉的可选项；空串表示不限制。 */
export function contentLoaderOptions(): { value: string; label: string }[] {
  return [
    { value: "", label: t("content.loader.any") },
    { value: "fabric", label: loaderLabel("fabric") },
    { value: "quilt", label: loaderLabel("quilt") },
    { value: "forge", label: loaderLabel("forge") },
    { value: "neoforge", label: loaderLabel("neoforge") },
  ];
}

/** 一页的条数。 */
export const CONTENT_PAGE_SIZE = 12;

/**
 * 下载量的简写。
 *
 * 中文按「亿 / 万」，英文按 `B / M / K`；小数位末尾的 `.0` 会去掉（`2 万` 而不是 `2.0 万`）。
 */
export function formatDownloads(count: number): string {
  if (!Number.isFinite(count) || count <= 0) return "0";
  const short = (value: number, unit: string): string => {
    const text = value.toFixed(1).replace(/\.0$/, "");
    return text + " " + unit;
  };
  if (getLanguage() === "en-US") {
    if (count >= 1_000_000_000) return short(count / 1_000_000_000, "B");
    if (count >= 1_000_000) return short(count / 1_000_000, "M");
    if (count >= 1_000) return short(count / 1_000, "K");
    return String(Math.round(count));
  }
  if (count >= 100_000_000) return short(count / 100_000_000, t("content.unit.yi"));
  if (count >= 10_000) return short(count / 10_000, t("content.unit.wan"));
  return String(Math.round(count));
}

/** 版本的主文件（没有 `primary` 时取第一个文件）。 */
export function contentVersionFile(version: ContentVersion) {
  return version.files.find((file) => file.primary) ?? version.files[0] ?? null;
}

/** 版本的次要信息：游戏版本与加载器（用 ` · ` 连接）。 */
export function contentVersionMeta(version: ContentVersion): string {
  const games = version.game_versions.join(" / ");
  const loaders = version.loaders.map((item) => loaderLabel(item)).join(" / ");
  return [games, loaders].filter(Boolean).join(" · ");
}

/** 项目行的次要信息：作者 · 下载量 · 更新时间。 */
export function contentProjectMeta(project: ContentProject): string {
  return [
    project.author,
    t("content.downloads", { count: formatDownloads(project.downloads) }),
    formatDate(project.updated),
  ]
    .filter(Boolean)
    .join(" · ");
}

/** 项目的分类标签（最多取前三个）。 */
export function contentProjectTags(project: ContentProject): string[] {
  return project.categories.slice(0, 3);
}

/** 组装一次搜索请求：把界面上的筛选补成完整的请求体。 */
export function buildContentSearch(
  request: Partial<ContentSearchRequest> & {
    source: ContentSource;
    kind: ContentKindRemote;
  },
): ContentSearchRequest {
  return {
    source: request.source,
    kind: request.kind,
    query: request.query?.trim() ?? "",
    game_version: request.game_version?.trim() ?? "",
    loader: request.loader?.trim() ?? "",
    offset: Math.max(0, Math.floor(request.offset ?? 0)),
    limit: Math.max(1, Math.floor(request.limit ?? CONTENT_PAGE_SIZE)),
    sort: request.sort ?? "relevance",
    category: request.category?.trim() ?? "",
  };
}

/**
 * 分类下拉的可选项：首项「全部」（空串），其余按分类树展开，
 * 有子分类的条目用 `父 / 子` 拼成一项（对齐 HMCL 的分类筛选）。
 */
export function contentCategoryOptions(categories: ContentCategory[]): { value: string; label: string }[] {
  const options: { value: string; label: string }[] = [
    { value: "", label: t("content.category.all") },
  ];
  const push = (category: ContentCategory, prefix: string): void => {
    const label = prefix ? prefix + " / " + category.name : category.name;
    if (category.children.length === 0) {
      options.push({ value: category.id, label });
      return;
    }
    options.push({ value: category.id, label });
    for (const child of category.children) push(child, label);
  };
  for (const category of categories) push(category, "");
  return options;
}
