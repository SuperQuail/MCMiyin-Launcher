/**
 * 游戏启动会话的展示口径（对齐 HMCL `LogWindow` / `GameCrashWindow`）。
 *
 * 后端 `launch:progress` 推启动前补全游戏文件的进度、`launch:log` 一次只推一行、
 * `launch:done` 只在结束时推一条，而界面需要日志窗口的状态、准备进度行、日志缓冲
 * 与崩溃弹窗的触发判定。判定逻辑集中在此（纯函数），状态本身保存在 AppState 中
 * （切换页面或关闭窗口后仍然保留）。
 */

import { t } from "../i18n";
import { formatSpeed } from "./art";
import { installBytesText, installStageTitle, stageDetail } from "./installProgress";
import { JAVA_MAJOR_RANGE, type LaunchDone, type LaunchProgress } from "./types";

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
  /** 启动前补全游戏文件的最新进度（`launch:progress` 推送）。 */
  progress?: LaunchProgress;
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
 * 启动之后会再拉一次 `GetLaunchLog` 补齐早期日志，取较长的一份：后端缓冲是整段会话的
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
      return t("launch.status.starting");
    case "running":
      return t("launch.status.running");
    case "crashed":
      return t("launch.status.crashed");
    case "failed":
      return t("launch.status.failed");
    default:
      if (state.done?.user_stopped) return t("launch.status.stopped");
      return t("launch.status.exited", { code: state.exitCode ?? 0 });
  }
}

/**
 * 日志窗口是否显示准备进度行。
 *
 * 只在还没有任何日志、且会话仍处于启动 / 运行初期（后端补全游戏文件）时显示；
 * 一旦日志开始滚动就不再显示。
 */
export function showLaunchPrepare(state: LaunchState | null | undefined): boolean {
  if (!state || !state.progress) return false;
  if (state.lines.length > 0) return false;
  return state.status === "starting" || state.status === "running";
}

/** 日志区还没有内容时的占位文字。 */
export function launchEmptyHint(state: LaunchState | null | undefined): string {
  if (!state) return "";
  return isLaunching(state) ? t("launch.empty.starting") : t("launch.empty.none");
}

/** 准备进度行要显示的内容。 */
export interface LaunchPrepareView {
  /** 左侧一句状态（后端的 `message`；缺失时退回阶段标题）。 */
  message: string;
  /** 当前阶段百分比；`null` 表示不确定（进度条走不确定态）。 */
  percent: number | null;
  /** 右侧补充：阶段计数 / 体积、聚合速度、已下载量。 */
  meta: string;
}

/** 把 `launch:progress` 转成准备进度行要显示的字段；没有进度时返回 `null`。 */
export function launchPrepareView(
  progress: LaunchProgress | null | undefined,
): LaunchPrepareView | null {
  if (!progress) return null;
  const parts: string[] = [];
  const detail = stageDetail(progress.stage, { done: progress.done, total: progress.total });
  if (detail) parts.push(detail);
  if (progress.speed > 0) parts.push(formatSpeed(progress.speed));
  // `client` 阶段的计数本身就是字节，不再重复附已下载量
  if (progress.bytes_done > 0 && progress.stage !== "client") {
    parts.push(installBytesText(progress.bytes_done, progress.bytes_total));
  }
  return {
    message: progress.message || installStageTitle(progress.stage) || t("launch.status.starting"),
    percent:
      progress.total > 0 ? Math.min(100, Math.round((progress.done / progress.total) * 100)) : null,
    meta: parts.join(" · "),
  };
}

/**
 * 是否弹崩溃窗口（对齐 HMCL `GameCrashWindow` 的触发条件）：
 * 仅当进程崩溃且非用户主动结束进程时才算崩溃。
 */
export function shouldOpenCrash(done: LaunchDone): boolean {
  return done.crashed && !done.user_stopped;
}

/** 生成启动脚本成功后的提示（HMCL `instance.launch_script.success`）。 */
export function launchScriptToast(path: string): string {
  return t("launch.scriptToast", { path });
}

/** 崩溃窗口里「游戏信息」那几行（对齐 HMCL `game.crash.info` 的键值对）。 */
export function crashInfoRows(
  instanceName: string,
  version: string,
  exitCode: number | null,
  path?: string,
): { label: string; value: string }[] {
  const rows = [{ label: t("launch.info.instance"), value: instanceName }];
  if (version) rows.push({ label: t("launch.info.version"), value: version });
  if (exitCode !== null) rows.push({ label: t("launch.info.exitCode"), value: String(exitCode) });
  if (path) rows.push({ label: t("launch.info.path"), value: path });
  return rows;
}

/**
 * 从启动失败文案里解析出需要的 Java 主版本（没有提到就返回 0）。
 *
 * 后端的缺 Java 文案形如「未找到合适的 Java：需要 Java 25」，这里取其中的主版本号，
 * 供启动失败弹窗给出「下载 Java N」的入口。
 */
export function requiredJavaMajor(error: string): number {
  const text = String(error ?? "");
  const patterns = [/需要\s*Java\s*(\d+)/i, /requires?\s+Java\s*(\d+)/i];
  for (const pattern of patterns) {
    const match = pattern.exec(text);
    if (!match) continue;
    const major = Number.parseInt(match[1], 10);
    if (Number.isFinite(major) && major > 0) return major;
  }
  return 0;
}

/**
 * 启动失败弹窗里可下载的 Java 主版本：只有落在启动器可自动下载的范围内才返回，
 * 否则返回 0（不给下载入口）。
 */
export function downloadableJavaMajor(error: string): number {
  const major = requiredJavaMajor(error);
  return major >= JAVA_MAJOR_RANGE.min && major <= JAVA_MAJOR_RANGE.max ? major : 0;
}
