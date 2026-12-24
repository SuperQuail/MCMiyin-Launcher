/**
 * 账号头像的加载口径。
 *
 * 头像只是列表装饰：读取失败或返回空串时保留首字母兜底，不提示错误；
 * 账号从列表里移除后，缓存条目与在途标记一并清理。
 */

import type { Account } from "./types";

/** 还需要请求头像的账号 id：既没有已加载的头像，也没有在途请求。 */
export function pendingAvatarIds(
  accounts: Account[],
  loaded: Record<string, string>,
  requested: ReadonlySet<string>,
): string[] {
  const ids: string[] = [];
  for (const account of accounts) {
    if (loaded[account.id] !== undefined || requested.has(account.id)) continue;
    ids.push(account.id);
  }
  return ids;
}

/** 丢弃已不在列表里的账号的头像；没有变化时返回原对象，避免多余渲染。 */
export function pruneAvatars(
  loaded: Record<string, string>,
  accounts: Account[],
): Record<string, string> {
  const keep = new Set(accounts.map((account) => account.id));
  const entries = Object.entries(loaded);
  if (entries.every(([id]) => keep.has(id))) return loaded;
  const next: Record<string, string> = {};
  for (const [id, value] of entries) {
    if (keep.has(id)) next[id] = value;
  }
  return next;
}
