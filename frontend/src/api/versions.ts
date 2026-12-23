/**
 * 下载页「游戏」tab 的版本类型筛选与展示（对齐 HMCL `VersionsPage` 的
 * `VersionTypeFilter` 与 `RemoteVersionListCell`）。
 *
 * 过滤与标签都是纯函数，视图与测试共用同一份实现，避免两处口径不一致。
 */

import { DECOR } from "./art";
import type { GameFilter, GameVersion, GameVersionKind } from "./types";

/** 「版本类型」下拉的五档（顺序与 HMCL 一致）。 */
export const GAME_FILTER_OPTIONS: { value: GameFilter; label: string }[] = [
  { value: "all", label: "全部" },
  { value: "release", label: "正式版" },
  { value: "snapshot", label: "快照" },
  { value: "april_fools", label: "愚人节" },
  { value: "old", label: "远古版" },
];

/** 版本类型的中文名（列表行上的胶囊标签）。 */
export const GAME_KIND_LABEL: Record<GameVersionKind, string> = {
  release: "正式版",
  snapshot: "快照",
  april_fools: "愚人节",
  old: "远古版",
};

/**
 * 版本类型的图标（对齐 HMCL `GameInstanceIconType` 的像素图）：
 * 正式版用草方块，快照 / 愚人节用命令方块，远古版用工作台。
 */
export function gameKindIcon(kind: GameVersionKind): string {
  if (kind === "release") return DECOR.grass;
  if (kind === "old") return DECOR.craftTable;
  return DECOR.command;
}

/** 版本类型的显示名。 */
export function gameKindLabel(kind: GameVersionKind): string {
  return GAME_KIND_LABEL[kind] ?? kind;
}

/** 某个类型在不在筛选档里（`all` 全放行，其余一一对应）。 */
export function matchesGameFilter(kind: GameVersionKind, filter: GameFilter): boolean {
  return filter === "all" || kind === filter;
}

/**
 * 先按版本类型筛选，再按名称搜索（不区分大小写，按版本 id 子串）。
 *
 * 顺序与 HMCL `VersionsPageSkin.updateList` 一致：类型过滤在前，搜索在后。
 */
export function filterGameVersions(
  versions: GameVersion[],
  filter: GameFilter,
  query: string,
): GameVersion[] {
  const keyword = query.trim().toLowerCase();
  return versions.filter((version) => {
    if (!matchesGameFilter(version.kind, filter)) return false;
    if (!keyword) return true;
    return version.id.toLowerCase().includes(keyword);
  });
}
