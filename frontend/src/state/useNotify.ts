import { useCallback, useEffect, useRef, useState } from "react";

import type { ToastAction, ToastItem, ToastKind } from "../ui/Toast";

/** 提示入口：其他组件只依赖该函数，不依赖外壳实现。 */
export type Notify = (kind: ToastKind, message: string) => void;

/** 单条提示的显示时长。 */
export const TOAST_MS = 4200;
/** 同时显示的最大条数：超出时移除最旧的一条（最新的提示优先）。 */
export const TOAST_MAX = 3;
/** 退场动画时长，与 `ui/toast.css` 里的 toast-out 对齐。 */
const LEAVE_MS = 200;
/**
 * 计时精度。每条提示单独挂 `setTimeout` 也可实现，但悬停暂停时需要逐个清除并重排；
 * 采用**绝对时刻 + 单个定时器扫描**只需平移时刻，暂停时冻结当前时刻即可。
 */
const TICK_MS = 100;

/** 队列里的条目：在 `ToastItem` 之上增加两个绝对时刻。 */
interface Entry extends ToastItem {
  /** 开始退场的时间；`null` 表示不自动消失（带动作按钮的提示）。 */
  expiresAt: number | null;
  /** 真正卸载的时间。 */
  removeAt: number | null;
}

export interface NotifyApi {
  /** 提示队列，**最新的在前**（最靠近屏幕右下角）。 */
  toasts: ToastItem[];
  notify: Notify;
  /** 带动作按钮的提示：不自动消失，需点击按钮或关闭按钮。 */
  notifyAction: (kind: ToastKind, message: string, action: ToastAction) => void;
  /** 关闭指定提示（关闭按钮使用）；按 id 精确匹配。 */
  dismiss: (id: number) => void;
  /** 鼠标悬停在提示区域上：整组暂停倒计时。 */
  pause: () => void;
  /** 鼠标移开：继续倒计时，保留剩余时间。 */
  resume: () => void;
}

/**
 * 右下角的提示队列。
 *
 * 状态由外壳持有（不放在模块级变量中）：提示只由外壳渲染，其他组件通过 `notify` 触发。
 * 挂载点在 `AppShell`，**不在 `.view` 内**，切换页面不会丢失尚未读完的提示。
 */
export function useNotify(): NotifyApi {
  const [entries, setEntries] = useState<Entry[]>([]);
  const nextId = useRef(1);
  /** 暂停的时刻；`null` 表示未暂停。 */
  const pausedAt = useRef<number | null>(null);

  const push = useCallback((entry: Omit<Entry, "expiresAt" | "removeAt">, sticky: boolean) => {
    const item: Entry = {
      ...entry,
      expiresAt: sticky ? null : Date.now() + TOAST_MS,
      removeAt: null,
    };
    setEntries((current) => [item, ...current].slice(0, TOAST_MAX));
  }, []);

  const notify = useCallback<Notify>(
    (kind, message) => push({ id: nextId.current++, kind, message, leaving: false }, false),
    [push],
  );

  const notifyAction = useCallback(
    (kind: ToastKind, message: string, action: ToastAction) =>
      push({ id: nextId.current++, kind, message, leaving: false, action }, true),
    [push],
  );

  const dismiss = useCallback((id: number) => {
    setEntries((current) =>
      current.map((entry) =>
        entry.id === id && !entry.leaving
          ? { ...entry, leaving: true, expiresAt: null, removeAt: Date.now() + LEAVE_MS }
          : entry,
      ),
    );
  }, []);

  // 连续触发两次 enter 事件时不覆盖暂停起点，否则会额外延长显示时间
  const pause = useCallback(() => {
    pausedAt.current ??= Date.now();
  }, []);

  const resume = useCallback(() => {
    const at = pausedAt.current;
    if (at === null) return;
    pausedAt.current = null;
    const delta = Date.now() - at;
    setEntries((current) =>
      current.map((entry) => ({
        ...entry,
        expiresAt: entry.expiresAt === null ? null : entry.expiresAt + delta,
        removeAt: entry.removeAt === null ? null : entry.removeAt + delta,
      })),
    );
  }, []);

  useEffect(() => {
    if (entries.length === 0) return;
    const timer = setInterval(() => {
      if (pausedAt.current !== null) return;
      const now = Date.now();
      setEntries((current) => {
        let changed = false;
        const next: Entry[] = [];
        for (const entry of current) {
          if (entry.removeAt !== null && now >= entry.removeAt) {
            changed = true;
            continue;
          }
          if (!entry.leaving && entry.expiresAt !== null && now >= entry.expiresAt) {
            changed = true;
            next.push({ ...entry, leaving: true, removeAt: entry.expiresAt + LEAVE_MS });
            continue;
          }
          next.push(entry);
        }
        return changed ? next : current;
      });
    }, TICK_MS);
    return () => clearInterval(timer);
  }, [entries.length]);

  return { toasts: entries, notify, notifyAction, dismiss, pause, resume };
}
