/**
 * 下载任务的速度估算。
 *
 * 后端的 `download:update` 只带 `done`（累计字节）与 `status`，没有速度字段 ——
 * 速度在前端按两次采样的增量 / 时间差算出来。规则对齐 HMCL 的采样口径：
 *
 * - 只有 `running` 的任务有速度；暂停 / 完成 / 失败 / 取消立刻清空；
 * - 两次采样间隔不足 {@link SPEED_MIN_INTERVAL_MS} 时不更新（也不推进采样点），
 *   避免后端推送频率高于 300ms 时速度数值剧烈抖动；
 * - `done` 变小表示任务重新开始（重新下载或断点续传回退），采样重新计时。
 */

import type { DownloadTask } from "./types";

/** 两次采样之间至少要隔这么久才重新算速度（毫秒）。 */
export const SPEED_MIN_INTERVAL_MS = 300;

/** 一次采样的结果：上次的累计字节、采样时刻、算出来的速度（字节 / 秒）。 */
export interface SpeedState {
  /** 上次采样时的 `done`。 */
  done: number;
  /** 上次采样的时刻（毫秒时间戳）；`0` 表示还没有采样点。 */
  at: number;
  /** 估算出来的速度（字节 / 秒）；没有就是 `0`。 */
  speed: number;
}

/** 没有采样时的初始状态。 */
export const IDLE_SPEED: SpeedState = { done: 0, at: 0, speed: 0 };

/** 一个任务当前速度的估算结果（纯函数，便于测试）。 */
export function nextSpeedState(
  prev: SpeedState | undefined,
  task: Pick<DownloadTask, "done" | "status">,
  now: number,
): SpeedState {
  // 不在下载中：速度清掉，采样点也丢掉（继续时要重新起算）
  if (task.status !== "running") return { done: task.done, at: 0, speed: 0 };

  const current = prev ?? IDLE_SPEED;
  // 还没采样过：先记一个点，速度留给下一次
  if (current.at <= 0) return { done: task.done, at: now, speed: 0 };

  const elapsed = now - current.at;
  // 间隔不够：保持原样（采样点也不推进，等下一次跨过 300ms）
  if (elapsed < SPEED_MIN_INTERVAL_MS) return current;

  // 进度回退（重新下载）：采样重新开始
  if (task.done < current.done) return { done: task.done, at: now, speed: 0 };

  const speed = Math.round(((task.done - current.done) * 1000) / elapsed);
  return { done: task.done, at: now, speed: speed > 0 ? speed : 0 };
}
