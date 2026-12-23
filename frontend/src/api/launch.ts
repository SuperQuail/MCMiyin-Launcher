/**
 * 游戏启动会话的展示口径（对齐 HMCL `LogWindow` / `GameCrashWindow`）。
 *
 * 后端 `launch:log` 一次只推一行、`launch:done` 只在结束时推一条，而界面要画的是
 * 「日志窗口的状态 + 日志缓冲 + 崩溃弹窗要不要弹」。判定都放这里（纯函数），
 * 状态本身在 AppState 里（切页 / 关窗都还在）。
 */

import type { LaunchDone } from "./types";

/** 每个实例的日志缓冲上限：超过就丢最前面的行（对齐 HMCL `Log.getLogLines()` 的裁剪）。 */
export const LAUNCH_LOG_LIMIT = 2000;

/** 一次启动会话的状态。 */
export type LaunchStatus = "starting" | "running" | "exited" | "crashed" | "failed";

/** 一个实例当前（或最近一次）启动会话。 */
export interface LaunchState {
  instanceId: string;
  /** 日志行（最多 {@link LAUNCH_LOG_LIMIT} 行）。 */
  lines: string[];
  status: LaunchStatus;
  /** 退出码；还没退出时是 `null`。 */
  exitCode: number | null;
  /** 结束事件（`status` 是 `exited` / `crashed` 时才有）。 */
  done?: LaunchDone;
  /** 启动失败的原因（`status === "failed"` 时才有）。 */
  error?: string;
}

/** 追加一行日志，超过上限时丢掉最前面的（返回新数组）。 */
export function appendLaunchLine(
  lines: string[],
  line: string,
  limit: number = LAUNCH_LOG_LIMIT,
): string[] {
  const next = [...lines, line];
  return next.length > limit ? next.slice(next.length - limit) : next;
}

/**
 * 合并「本地收到的日志」与「后端缓冲的日志」。
 *
 * 启动之后会再拉一次 `GetLaunchLog` 补齐早期日志：谁长听谁的 —— 后端缓冲是整段会话的
 * 权威副本，本地事件流是同一段内容的增量。
 */
export function mergeLaunchLog(local: string[], remote: string[]): string[] {
  if (remote.length >= local.length) return remote.slice(-LAUNCH_LOG_LIMIT);
  return local;
}

/** 该实例是否正在启动 / 运行（启动区与实例行的 loading 判定）。 */
export function isLaunching(state: LaunchState | null | undefined): boolean {
  return state?.status === "starting" || state?.status === "running";
}

/** 日志窗口里的状态文字。 */
export function launchStatusLabel(state: LaunchState | null | undefined): string {
  if (!state) return "";
  switch (state.status) {
    case "starting":
      return "启动中";
    case "running":
      return "运行中";
    case "crashed":
      return "已崩溃";
    case "failed":
      return "启动失败";
    default:
      if (state.done?.user_stopped) return "已结束进程";
      return "已退出（退出码 " + (state.exitCode ?? 0) + "）";
  }
}

/**
 * 是否弹崩溃窗口（对齐 HMCL `GameCrashWindow` 的触发条件）：
 * 只有「崩了」且「不是用户自己结束进程」才算崩溃。
 */
export function shouldOpenCrash(done: LaunchDone): boolean {
  return done.crashed && !done.user_stopped;
}

/** 生成启动脚本成功后的提示（HMCL `instance.launch_script.success`）。 */
export function launchScriptToast(path: string): string {
  return "启动脚本已生成完毕：" + path;
}

/** 崩溃窗口里「游戏信息」那几行（对齐 HMCL `game.crash.info` 的键值对）。 */
export function crashInfoRows(
  instanceName: string,
  version: string,
  exitCode: number | null,
): { label: string; value: string }[] {
  const rows = [{ label: "实例", value: instanceName }];
  if (version) rows.push({ label: "游戏版本", value: version });
  if (exitCode !== null) rows.push({ label: "退出码", value: String(exitCode) });
  return rows;
}
