/**
 * 原版安装的进度状态与展示口径（对齐 HMCL `TaskListPane` 的 `StageNode`）。
 *
 * 后端 `install:progress` 一次只推**当前阶段**的量（`stage / message / done / total`
 * 加上累计的 `bytes_done / bytes_total / speed`），而界面要画的是 7 个阶段各自的状态：
 * 已经走完的阶段视为成功，当前阶段进行中，后续阶段等待中。推导逻辑集中在此（纯函数），
 * 视图只负责渲染；状态本身保存在 AppState 中（切换页面或重新打开弹窗后仍然保留）。
 */

import { formatBytes, formatSpeed } from "./art";

/** 安装阶段的固定顺序（与后端 `stage` 取值一致）。 */
export const INSTALL_STAGES: { stage: string; title: string }[] = [
  { stage: "manifest", title: "获取版本信息" },
  { stage: "version", title: "下载版本描述文件" },
  { stage: "client", title: "下载客户端" },
  { stage: "libraries", title: "下载依赖库" },
  { stage: "natives", title: "解压本地库" },
  { stage: "assets", title: "下载资源文件" },
  { stage: "done", title: "安装完成" },
];

/** 阶段在列表里的下标；无法识别的阶段返回 `-1`。 */
function stageIndex(stage: string): number {
  return INSTALL_STAGES.findIndex((item) => item.stage === stage);
}

/** 阶段标题；无法识别时返回空串。 */
export function installStageTitle(stage: string): string {
  return INSTALL_STAGES.find((item) => item.stage === stage)?.title ?? "";
}

/** 一个阶段的完成量（`total <= 0` 表示不确定）。 */
export interface StageCount {
  done: number;
  total: number;
}

/** 一次安装任务的状态（AppState 里只保留一条）。 */
export interface InstallState {
  /** 后端事件里的 `version`：原版安装是版本号，带加载器的安装是实例 id。 */
  version: string;
  /** 发起这次安装的游戏版本号；安装弹窗按它匹配任务。 */
  versionId: string;
  /** 当前阶段（`manifest` … `done`）；还没收到进度时是空串。 */
  stage: string;
  message: string;
  /** 当前阶段的量；`client` 阶段单位是字节，其余是文件数。 */
  done: number;
  total: number;
  /** 本次安装累计下载字节 / 已知总字节（0 = 未知）。 */
  bytesDone: number;
  bytesTotal: number;
  /** 聚合下载速度（字节 / 秒）。 */
  speed: number;
  /** 各阶段最后一次的 `done/total`（阶段行的 ` - n/total` 用）。 */
  stageProgress: Record<string, StageCount>;
  status: "running" | "completed" | "failed" | "canceled";
  /** 失败原因（`status === "failed"` 时才有）。 */
  error?: string;
}

/** 阶段行的状态（对齐 HMCL `StageNode.Status`）。 */
export type InstallStageStatus = "waiting" | "running" | "success" | "failed";

/** 阶段列表里的一行。 */
export interface InstallStageRow {
  stage: string;
  title: string;
  status: InstallStageStatus;
  /** ` - ` 后面的那一段（`123/345` / `12.3 MB / 25.0 MB`）；没有就空串。 */
  detail: string;
}

/** 字节数 → 文本；0 写成 `0 B`（`formatBytes` 对 0 返回 `—`，在进度里不适用）。 */
function bytesText(bytes: number): string {
  return bytes > 0 ? formatBytes(bytes) : "0 B";
}

/** 已下载 / 总大小；总大小未知时只写已下载。 */
export function installBytesText(done: number, total: number): string {
  const head = bytesText(done);
  return total > 0 ? head + " / " + bytesText(total) : head;
}

/**
 * 某个阶段的量 → 文本。
 *
 * `client` 阶段的量本身就是字节（客户端 jar 的体积），格式化成 `12.3 MB / 25.0 MB`；
 * 其余阶段是文件数，写作 `123/345`。`done` 阶段不显示数字。
 */
export function stageDetail(stage: string, count: StageCount | undefined): string {
  if (!count || count.total <= 0 || stage === "done") return "";
  if (stage === "client") return installBytesText(count.done, count.total);
  return count.done + "/" + count.total;
}

/** 7 个阶段各自的状态 + 计数（对齐 HMCL `TaskListPane` 的阶段行）。 */
export function deriveInstallStages(task: InstallState | null): InstallStageRow[] {
  const current = task ? stageIndex(task.stage) : -1;
  const status = task?.status ?? "running";

  return INSTALL_STAGES.map((item, index) => {
    let state: InstallStageStatus = "waiting";
    if (task) {
      if (status === "completed") {
        state = "success";
      } else if (current >= 0) {
        // 取消后当前阶段不再计为进行中，与后续阶段同为「等待（未完成）」
        if (index < current) state = "success";
        else if (index === current) {
          if (status === "failed") state = "failed";
          else if (status !== "canceled") state = "running";
        }
      }
    }
    return {
      stage: item.stage,
      title: item.title,
      status: state,
      // 还没走到的阶段不显示数字
      detail: state === "waiting" ? "" : stageDetail(item.stage, task?.stageProgress[item.stage]),
    };
  });
}

/** 安装进度弹窗需要显示的字段。 */
export interface InstallProgressView {
  /** 顶部那一句当前状态（「正在下载依赖库」/「安装完成」）。 */
  headline: string;
  /** 当前阶段进度百分比；`null` 表示不确定（进度条走不确定态）。 */
  percent: number | null;
  /** 进度条右上角的补充说明（`123/345` / `12.3 MB / 25.0 MB`）。 */
  detail: string;
  rows: InstallStageRow[];
  /** 聚合速度（`3.2 MiB/s`）；不在下载中时是空串。 */
  speed: string;
  /** 已下载量（`12.3 MB / 163.0 MB`，总量未知时只写已下载）。 */
  bytes: string;
}

/** 把安装任务转换为弹窗需要显示的字段。 */
export function installProgressView(task: InstallState): InstallProgressView {
  const title = installStageTitle(task.stage);
  const done = task.status === "completed" || task.stage === "done";
  const canceled = task.status === "canceled";
  return {
    headline: done
      ? "安装完成"
      : canceled
        ? "已取消安装"
        : title
          ? "正在" + title
          : task.message || task.version,
    percent:
      task.total > 0 ? Math.min(100, (task.done / task.total) * 100) : null,
    detail: stageDetail(task.stage, { done: task.done, total: task.total }),
    rows: deriveInstallStages(task),
    speed: task.status === "running" ? formatSpeed(task.speed) : "",
    bytes: installBytesText(task.bytesDone, task.bytesTotal),
  };
}
