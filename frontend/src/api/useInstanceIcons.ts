import { useEffect, useRef, useState } from "react";

import { api } from "./bridge";
import type { Instance } from "./types";

/**
 * 读取实例自定义图标的 data URI 并维护缓存。
 *
 * `Instance.icon` 只是「有没有 `icon.png`」的标记（值为 `icon.png`），不能直接当图片
 * 地址用；图片内容由 `GetInstanceIcon` 返回。这里按实例 id 记录已请求的标记值：
 * 标记变化（更换或清除图标后刷新实例列表）时重新拉取，没有标记的实例直接从缓存里去掉。
 * 请求失败或返回空串时静默回退到加载器图标，不提示错误。
 */
export function useInstanceIcons(instances: Instance[]): Record<string, string> {
  const [icons, setIcons] = useState<Record<string, string>>({});
  /** 已发出请求的实例 id → 当时的 `icon` 标记值。 */
  const requested = useRef(new Map<string, string>());
  /** 组件是否仍然挂载：卸载后忽略迟到的结果。 */
  const alive = useRef(true);

  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  useEffect(() => {
    const present = new Set(instances.map((instance) => instance.id));
    for (const id of [...requested.current.keys()]) {
      if (!present.has(id)) requested.current.delete(id);
    }
    setIcons((current) => {
      const stale = Object.keys(current).filter((id) => !present.has(id));
      if (stale.length === 0) return current;
      const next = { ...current };
      for (const id of stale) delete next[id];
      return next;
    });

    for (const instance of instances) {
      const marker = instance.icon ?? "";
      if (!marker) {
        if (requested.current.has(instance.id)) {
          requested.current.delete(instance.id);
          setIcons((current) => {
            if (!(instance.id in current)) return current;
            const next = { ...current };
            delete next[instance.id];
            return next;
          });
        }
        continue;
      }
      if (requested.current.get(instance.id) === marker) continue;
      requested.current.set(instance.id, marker);
      void api
        .getInstanceIcon(instance.id)
        .then((src) => {
          if (!alive.current || !src) return;
          setIcons((current) => ({ ...current, [instance.id]: src }));
        })
        .catch(() => {
          // 读取失败时回退加载器图标，不提示错误
        });
    }
  }, [instances]);

  return icons;
}
