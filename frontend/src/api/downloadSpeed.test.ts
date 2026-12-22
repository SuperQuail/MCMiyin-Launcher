import { describe, expect, it } from "vitest";

import { IDLE_SPEED, SPEED_MIN_INTERVAL_MS, nextSpeedState, type SpeedState } from "./downloadSpeed";
import type { DownloadStatus } from "./types";

/** 速度估算只认 `done` 与 `status`。 */
function task(done: number, status: DownloadStatus = "running") {
  return { done, status };
}

describe("下载任务速度估算", () => {
  it("第一次采样只记采样点，不算速度", () => {
    const state = nextSpeedState(undefined, task(0), 10_000);
    expect(state.speed).toBe(0);
    expect(state.done).toBe(0);
    expect(state.at).toBe(10_000);
  });

  it("间隔不足 300ms 不更新速度，采样点也不推进", () => {
    const first = nextSpeedState(undefined, task(0), 10_000);
    const early = nextSpeedState(first, task(100_000), 10_000 + SPEED_MIN_INTERVAL_MS - 1);
    expect(early).toBe(first);
    expect(early.speed).toBe(0);
    expect(early.at).toBe(10_000);
  });

  it("跨过 300ms 后按增量 / 时间差算速度", () => {
    const first = nextSpeedState(undefined, task(0), 10_000);
    const next = nextSpeedState(first, task(320_000), 10_320);
    // 320 KB / 0.32 s
    expect(next.speed).toBe(1_000_000);
    expect(next.done).toBe(320_000);
    expect(next.at).toBe(10_320);
  });

  it("暂停 / 完成 / 失败 / 取消 / 等待都会清空速度与采样点", () => {
    const running: SpeedState = { done: 320_000, at: 10_320, speed: 1_000_000 };
    for (const status of ["paused", "completed", "failed", "canceled", "pending"] as DownloadStatus[]) {
      const next = nextSpeedState(running, task(320_000, status), 10_500);
      expect(next.speed).toBe(0);
      expect(next.at).toBe(0);
    }
  });

  it("继续下载后重新起算：先记点，满 300ms 才有速度", () => {
    const paused = nextSpeedState(
      { done: 320_000, at: 10_320, speed: 1_000_000 },
      task(320_000, "paused"),
      10_500,
    );
    const resumed = nextSpeedState(paused, task(320_000, "running"), 11_000);
    expect(resumed.speed).toBe(0);
    expect(resumed.at).toBe(11_000);

    const later = nextSpeedState(resumed, task(420_000), 12_000);
    expect(later.speed).toBe(100_000);
  });

  it("进度回退（重新下载）时采样重新开始", () => {
    const restarted = nextSpeedState({ done: 320_000, at: 10_320, speed: 1_000_000 }, task(0), 11_000);
    expect(restarted.speed).toBe(0);
    expect(restarted.done).toBe(0);
    expect(restarted.at).toBe(11_000);
  });

  it("初始状态也能直接接上第一次采样", () => {
    const state = nextSpeedState(IDLE_SPEED, task(1_000), 500);
    expect(state.speed).toBe(0);
    expect(state.at).toBe(500);
    expect(state.done).toBe(1_000);
  });
});
