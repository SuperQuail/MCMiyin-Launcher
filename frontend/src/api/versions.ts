/**
 * 下载页「游戏」tab 的版本类型筛选与展示（对齐 HMCL `VersionsPage` 的
 * `VersionTypeFilter` 与 `RemoteVersionListCell`）。
 *
 * 过滤与标签都是纯函数，视图与测试共用同一份实现，避免两处口径不一致。
 */

import { t, type MessageKey } from "../i18n";
import { DECOR } from "./art";
import type { GameFilter, GameVersion, GameVersionKind } from "./types";

/** 搜索框里的正则前缀（对齐 HMCL `VersionsPageSkin.updateList`）。 */
const REGEX_QUERY_PREFIX = "regex:";

/** 「版本类型」下拉的五档（顺序与 HMCL 一致）。 */
export function gameFilterOptions(): { value: GameFilter; label: string }[] {
  return [
    { value: "all", label: t("versions.filter.all") },
    { value: "release", label: t("versions.kind.release") },
    { value: "snapshot", label: t("versions.kind.snapshot") },
    { value: "april_fools", label: t("versions.kind.april_fools") },
    { value: "old", label: t("versions.kind.old") },
  ];
}

/** 版本类型的文案键（列表行上的胶囊标签）。 */
const GAME_KIND_KEYS: Record<GameVersionKind, MessageKey> = {
  release: "versions.kind.release",
  snapshot: "versions.kind.snapshot",
  april_fools: "versions.kind.april_fools",
  old: "versions.kind.old",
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
  const key = GAME_KIND_KEYS[kind];
  return key ? t(key) : kind;
}

/** 某个类型在不在筛选档里（`all` 全放行，其余一一对应）。 */
export function matchesGameFilter(kind: GameVersionKind, filter: GameFilter): boolean {
  return filter === "all" || kind === filter;
}

/**
 * 先按版本类型筛选，再按名称搜索（不区分大小写，按版本 id 子串）。
 *
 * 顺序与 HMCL `VersionsPageSkin.updateList` 一致：类型过滤在前，搜索在后。
 * 搜索词以 `regex:` 开头时按正则匹配；正则非法时忽略搜索条件（HMCL 只记日志，
 * 不把列表清空）。
 */
export function filterGameVersions(
  versions: GameVersion[],
  filter: GameFilter,
  query: string,
): GameVersion[] {
  const text = query.trim();
  const typed = versions.filter((version) => matchesGameFilter(version.kind, filter));
  if (!text) return typed;
  if (text.startsWith(REGEX_QUERY_PREFIX)) {
    let pattern: RegExp;
    try {
      pattern = new RegExp(text.slice(REGEX_QUERY_PREFIX.length), "i");
    } catch {
      return typed;
    }
    return typed.filter((version) => pattern.test(version.id));
  }
  const keyword = text.toLowerCase();
  return typed.filter((version) => version.id.toLowerCase().includes(keyword));
}
