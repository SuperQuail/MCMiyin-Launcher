/**
 * 实例内容页签的展示口径（对齐 HMCL `ModListPage` / `ResourcePackListPage` /
 * `WorldListPage` / `ScreenshotsPage` / `ServersPage`）。
 *
 * 每个页签对应 `ListInstanceContent` 的一个字段、一个后端 `kind` 与一个子目录；
 * 是否支持启用 / 禁用与删除也在这里声明，视图只按配置渲染。
 */

import { t, type MessageKey } from "../i18n";
import { formatBytes, formatDate } from "./art";
import type { ContentItem, ContentKind, InstanceContent } from "./types";

/** 实例内容页签的标识。 */
export type ContentTab =
  | "mods"
  | "resourcepacks"
  | "saves"
  | "screenshots"
  | "servers"
  | "schematics";

/** 一个内容页签的配置。 */
export interface ContentTabConfig {
  tab: ContentTab;
  /** 页面标题（HMCL 的页签名）。 */
  title: string;
  /** 单个条目的中文名（删除确认弹窗用）。 */
  itemLabel: string;
  /** `InstanceContent` 里对应的字段；没有数据源时为 `null`。 */
  field: keyof InstanceContent | null;
  /** 启用 / 禁用与删除时传给后端的 `kind`。 */
  kind: ContentKind | null;
  /** 「打开文件夹」传给后端的子目录；空串表示实例根目录。 */
  folder: string;
  /** 是否支持启用 / 禁用。 */
  toggleable: boolean;
  /** 是否支持删除。 */
  removable: boolean;
}

/** 页签的结构配置（标题与条目名另取字典）。 */
type ContentTabShape = Omit<ContentTabConfig, "title" | "itemLabel">;

const TAB_CONFIG: Record<ContentTab, ContentTabShape> = {
  mods: {
    tab: "mods",
    field: "mods",
    kind: "mods",
    folder: "mods",
    toggleable: true,
    removable: true,
  },
  resourcepacks: {
    tab: "resourcepacks",
    field: "resource_packs",
    kind: "resourcepacks",
    folder: "resourcepacks",
    toggleable: true,
    removable: true,
  },
  saves: {
    tab: "saves",
    field: "worlds",
    kind: "worlds",
    folder: "saves",
    toggleable: false,
    removable: true,
  },
  screenshots: {
    tab: "screenshots",
    field: "screenshots",
    kind: "screenshots",
    folder: "screenshots",
    toggleable: false,
    removable: true,
  },
  servers: {
    tab: "servers",
    field: "servers",
    kind: null,
    folder: "",
    toggleable: false,
    removable: false,
  },
  schematics: {
    tab: "schematics",
    field: null,
    kind: null,
    folder: "",
    toggleable: false,
    removable: false,
  },
};

/** 页签的标题与条目名文案键。 */
const TAB_LABEL_KEYS: Record<ContentTab, { title: MessageKey; item: MessageKey }> = {
  mods: { title: "instanceContent.tab.mods", item: "instanceContent.item.mods" },
  resourcepacks: {
    title: "instanceContent.tab.resourcepacks",
    item: "instanceContent.item.resourcepacks",
  },
  saves: { title: "instanceContent.tab.saves", item: "instanceContent.item.saves" },
  screenshots: {
    title: "instanceContent.tab.screenshots",
    item: "instanceContent.item.screenshots",
  },
  servers: { title: "instanceContent.tab.servers", item: "instanceContent.item.servers" },
  schematics: {
    title: "instanceContent.tab.schematics",
    item: "instanceContent.item.schematics",
  },
};

/** 某个页签的配置。 */
export function contentTabConfig(tab: ContentTab): ContentTabConfig {
  const keys = TAB_LABEL_KEYS[tab];
  return { ...TAB_CONFIG[tab], title: t(keys.title), itemLabel: t(keys.item) };
}

/** 从内容清单里取出某个页签的条目；没有数据源或未加载时返回空列表。 */
export function contentItemsOf(content: InstanceContent | null, tab: ContentTab): ContentItem[] {
  const config = TAB_CONFIG[tab];
  if (!content || !config.field) return [];
  return content[config.field] ?? [];
}

/**
 * 按名称过滤内容条目（对齐 HMCL `ModListPage` / `WorldListPage` 的搜索框）。
 *
 * 不区分大小写，同时匹配显示名与文件名；空查询返回原列表。
 */
export function filterContentItems(items: ContentItem[], query: string): ContentItem[] {
  const text = query.trim().toLowerCase();
  if (!text) return items;
  return items.filter(
    (item) =>
      item.name.toLowerCase().includes(text) || item.file_name.toLowerCase().includes(text),
  );
}

/**
 * 列表行的补充信息：`extra · 大小 · 修改时间`。
 *
 * 缺的项不显示（服务器没有大小、世界没有额外信息时只剩时间）。
 */
export function contentItemSubtitle(item: ContentItem): string {
  const parts: string[] = [];
  if (item.extra) parts.push(item.extra);
  if (item.size > 0) parts.push(formatBytes(item.size));
  if (item.modified) parts.push(formatDate(item.modified));
  return parts.join(" · ");
}

/** 启用 / 禁用之后把本地列表里对应的条目改掉（后端成功后同步界面用）。 */
export function applyContentEnabled(
  content: InstanceContent,
  kind: ContentKind,
  fileName: string,
  enabled: boolean,
): InstanceContent {
  const field = (Object.keys(TAB_CONFIG) as ContentTab[])
    .map((tab) => TAB_CONFIG[tab])
    .find((config) => config.kind === kind)?.field;
  if (!field) return content;
  return {
    ...content,
    [field]: content[field].map((item) =>
      item.file_name === fileName ? { ...item, enabled } : item,
    ),
  };
}

/** 删除之后把本地列表里对应的条目去掉（后端成功后同步界面用）。 */
export function applyContentRemoved(
  content: InstanceContent,
  kind: ContentKind,
  fileName: string,
): InstanceContent {
  const field = (Object.keys(TAB_CONFIG) as ContentTab[])
    .map((tab) => TAB_CONFIG[tab])
    .find((config) => config.kind === kind)?.field;
  if (!field) return content;
  return {
    ...content,
    [field]: content[field].filter((item) => item.file_name !== fileName),
  };
}
