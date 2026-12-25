import { useEffect, useRef, useState } from "react";

import { pendingAvatarIds, pruneAvatars } from "./accountAvatar";
import { api } from "./bridge";
import type { Account } from "./types";

/**
 * 加载账号头像并维护缓存：账号列表变化时为缺失的账号请求头像，
 * 失败或返回空串时静默保留首字母兜底，账号移除后清理缓存与在途标记。
 *
 * `resetKey` 变化（例如刚换过皮肤）时清空缓存与在途标记，重新拉取全部头像。
 */
export function useAccountAvatars(accounts: Account[], resetKey = 0): Record<string, string> {
  const [avatars, setAvatars] = useState<Record<string, string>>({});
  /** 已发出请求的账号 id（含在途与已完成），避免重复拉取。 */
  const requested = useRef(new Set<string>());
  /** 组件是否仍然挂载：卸载后忽略迟到的头像结果。 */
  const alive = useRef(true);
  const lastReset = useRef(resetKey);

  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  useEffect(() => {
    if (lastReset.current !== resetKey) {
      lastReset.current = resetKey;
      requested.current = new Set<string>();
      setAvatars({});
      return;
    }

    const present = new Set(accounts.map((account) => account.id));
    for (const id of [...requested.current]) {
      if (!present.has(id)) requested.current.delete(id);
    }
    setAvatars((current) => pruneAvatars(current, accounts));

    for (const id of pendingAvatarIds(accounts, avatars, requested.current)) {
      requested.current.add(id);
      void api
        .getAccountAvatarOrFallback(id)
        .then((src) => {
          if (!alive.current || !src) return;
          setAvatars((current) => ({ ...current, [id]: src }));
        })
        .catch(() => {
          // 读取失败时保留首字母兜底，不提示错误
        });
    }
  }, [accounts, avatars, resetKey]);

  return avatars;
}
