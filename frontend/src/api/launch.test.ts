import { describe, expect, it } from "vitest";

import {
  appendLaunchLine,
  crashInfoRows,
  isLaunching,
  LAUNCH_LOG_LIMIT,
  launchEmptyHint,
  launchPrepareView,
  launchScriptToast,
  launchStatusLabel,
  mergeLaunchLog,
  downloadableJavaMajor,
  requiredJavaMajor,
  shouldOpenCrash,
  showLaunchPrepare,
  type LaunchState,
} from "./launch";
import {
  normalizeLaunchDone,
  normalizeLaunchLog,
  normalizeLaunchProgress,
  type LaunchDone,
  type LaunchProgress,
} from "./types";

/** 造一份启动会话，字段按需覆盖。 */
function session(patch: Partial<LaunchState> = {}): LaunchState {
  return {
    instanceId: "1.20.1-fabric",
    lines: [],
    status: "starting",
    exitCode: null,
    ...patch,
  };
}

function done(patch: Partial<LaunchDone> = {}): LaunchDone {
  return {
    instance_id: "1.20.1-fabric",
    exit_code: 0,
    launched: true,
    crashed: false,
    user_stopped: false,
    crash_report_path: "",
    crash_report: "",
    reason: "",
    ...patch,
  };
}

describe("日志缓冲", () => {
  it("追加一行返回新数组，不改原数组", () => {
    const before = ["a"];
    const after = appendLaunchLine(before, "b");
    expect(after).toEqual(["a", "b"]);
    expect(before).toEqual(["a"]);
  });

  it("超过上限时丢掉最前面的行", () => {
    let lines: string[] = [];
    for (let index = 0; index < LAUNCH_LOG_LIMIT + 5; index += 1) {
      lines = appendLaunchLine(lines, "line-" + index);
    }
    expect(lines).toHaveLength(LAUNCH_LOG_LIMIT);
    expect(lines[0]).toBe("line-5");
    expect(lines[lines.length - 1]).toBe("line-" + (LAUNCH_LOG_LIMIT + 4));
  });

  it("自定义上限也生效", () => {
    expect(appendLaunchLine(["a", "b", "c"], "d", 2)).toEqual(["c", "d"]);
  });
});

describe("合并本地与后端缓冲的日志", () => {
  it("后端缓冲更长时以后端为准", () => {
    expect(mergeLaunchLog(["a"], ["a", "b", "c"])).toEqual(["a", "b", "c"]);
  });

  it("本地已经收全时保留本地（不倒退）", () => {
    expect(mergeLaunchLog(["a", "b", "c"], ["a"])).toEqual(["a", "b", "c"]);
  });

  it("两边一样长时用后端那份（权威副本）", () => {
    expect(mergeLaunchLog(["a", "b"], ["a", "b"])).toEqual(["a", "b"]);
  });

  it("后端缓冲超过上限时同样截断", () => {
    const remote = Array.from({ length: LAUNCH_LOG_LIMIT + 10 }, (_, index) => "r" + index);
    const merged = mergeLaunchLog([], remote);
    expect(merged).toHaveLength(LAUNCH_LOG_LIMIT);
    expect(merged[merged.length - 1]).toBe("r" + (LAUNCH_LOG_LIMIT + 9));
  });
});

describe("会话状态", () => {
  it("启动中 / 运行中视为「正在运行」", () => {
    expect(isLaunching(session({ status: "starting" }))).toBe(true);
    expect(isLaunching(session({ status: "running" }))).toBe(true);
    expect(isLaunching(session({ status: "exited", exitCode: 0 }))).toBe(false);
    expect(isLaunching(session({ status: "crashed", exitCode: 1 }))).toBe(false);
    expect(isLaunching(session({ status: "failed" }))).toBe(false);
    expect(isLaunching(null)).toBe(false);
    expect(isLaunching(undefined)).toBe(false);
  });

  it("状态文字：准备启动 / 运行中 / 已退出（退出码 N）/ 已结束进程 / 已崩溃 / 启动失败", () => {
    expect(launchStatusLabel(session({ status: "starting" }))).toBe("准备启动");
    expect(launchStatusLabel(session({ status: "running" }))).toBe("运行中");
    expect(
      launchStatusLabel(session({ status: "exited", exitCode: 0, done: done() })),
    ).toBe("已退出（退出码 0）");
    expect(
      launchStatusLabel(
        session({ status: "exited", exitCode: 0, done: done({ user_stopped: true }) }),
      ),
    ).toBe("已结束进程");
    expect(launchStatusLabel(session({ status: "crashed", exitCode: 1 }))).toBe("已崩溃");
    expect(launchStatusLabel(session({ status: "failed", error: "缺 Java" }))).toBe("启动失败");
    expect(launchStatusLabel(null)).toBe("");
  });

  it("仅当进程崩溃且非用户结束进程时弹出崩溃窗口", () => {
    expect(shouldOpenCrash(done({ crashed: true }))).toBe(true);
    expect(shouldOpenCrash(done({ crashed: true, user_stopped: true }))).toBe(false);
    expect(shouldOpenCrash(done())).toBe(false);
    expect(shouldOpenCrash(done({ user_stopped: true }))).toBe(false);
  });
});

describe("启动脚本与崩溃信息", () => {
  it("脚本生成成功的提示用 HMCL 的文案", () => {
    expect(launchScriptToast("C:\\game\\启动脚本-1.20.1.bat")).toBe(
      "启动脚本已生成完毕：C:\\game\\启动脚本-1.20.1.bat",
    );
  });

  it("游戏信息：实例 / 版本 / 退出码", () => {
    expect(crashInfoRows("1.20.1 · 弥音生存", "1.20.1, Fabric", 1)).toEqual([
      { label: "实例", value: "1.20.1 · 弥音生存" },
      { label: "游戏版本", value: "1.20.1, Fabric" },
      { label: "退出码", value: "1" },
    ]);
    // 没有版本 / 退出码时就不写那几行
    expect(crashInfoRows("实例", "", null)).toEqual([{ label: "实例", value: "实例" }]);
  });

  it("给了实例路径就补上「实例路径」一行", () => {
    const rows = crashInfoRows("实例", "1.20.1", 1, "C:\\game\\versions\\1.20.1");
    expect(rows.map((row) => row.label)).toEqual(["实例", "游戏版本", "退出码", "实例路径"]);
    expect(rows[3].value).toBe("C:\\game\\versions\\1.20.1");
  });
});

describe("启动准备进度", () => {
  /** 造一条 `launch:progress` 载荷，字段按需覆盖。 */
  function progress(patch: Partial<LaunchProgress> = {}): LaunchProgress {
    return {
      instance_id: "1.20.1-fabric",
      stage: "libraries",
      message: "补全依赖库 2/2",
      done: 2,
      total: 2,
      bytes_done: 8 * 1024 * 1024,
      bytes_total: 12 * 1024 * 1024,
      speed: 3 * 1024 * 1024,
      ...patch,
    };
  }

  it("只有还没产生日志的启动 / 运行初期才显示准备进度行", () => {
    const withProgress = session({ status: "starting", progress: progress() });
    expect(showLaunchPrepare(withProgress)).toBe(true);
    // 第一条日志到达之前，即使状态已是 running 也仍然显示
    expect(showLaunchPrepare(session({ status: "running", progress: progress() }))).toBe(true);
    // 没有进度事件时不显示
    expect(showLaunchPrepare(session({ status: "starting" }))).toBe(false);
    // 日志开始滚动后不再显示
    expect(showLaunchPrepare(session({ lines: ["a"], status: "running", progress: progress() }))).toBe(
      false,
    );
    // 已结束的会话不显示
    expect(showLaunchPrepare(session({ status: "exited", progress: progress() }))).toBe(false);
    expect(showLaunchPrepare(session({ status: "failed", progress: progress() }))).toBe(false);
    expect(showLaunchPrepare(null)).toBe(false);
  });

  it("日志区占位文字：启动 / 运行中是「正在启动…」，结束之后是「暂无日志」", () => {
    expect(launchEmptyHint(session({ status: "starting" }))).toBe("正在启动…");
    expect(launchEmptyHint(session({ status: "running" }))).toBe("正在启动…");
    expect(launchEmptyHint(session({ status: "exited", exitCode: 0, done: done() }))).toBe("暂无日志");
    expect(launchEmptyHint(session({ status: "crashed", exitCode: 1 }))).toBe("暂无日志");
    expect(launchEmptyHint(null)).toBe("");
  });

  it("准备进度行：消息 + 阶段计数 + 速度 + 已下载量", () => {
    expect(launchPrepareView(progress())).toEqual({
      message: "补全依赖库 2/2",
      percent: 100,
      meta: "2/2 · 3.0 MiB/s · 8.0 MB / 12.0 MB",
    });
    // 总数为 0 时百分比为 null（进度条走不确定态），速度与字节都缺省时 meta 只剩计数
    expect(
      launchPrepareView(progress({ stage: "manifest", done: 0, total: 0, speed: 0, bytes_done: 0 })),
    ).toEqual({ message: "补全依赖库 2/2", percent: null, meta: "" });
    // client 阶段的计数本身就是字节，不重复附已下载量
    expect(
      launchPrepareView(
        progress({
          stage: "client",
          message: "补全客户端",
          done: 5 * 1024 * 1024,
          total: 20 * 1024 * 1024,
          speed: 512,
        }),
      ),
    ).toEqual({ message: "补全客户端", percent: 25, meta: "5.0 MB / 20.0 MB · 512 B/s" });
    // 没有消息时退回阶段标题；没有进度时返回 null
    expect(launchPrepareView(progress({ message: "", stage: "assets" }))?.message).toBe(
      "下载资源文件",
    );
    expect(launchPrepareView(progress({ message: "", stage: "" }))?.message).toBe("准备启动");
    expect(launchPrepareView(undefined)).toBeNull();
  });
});

describe("启动事件的字段兜底", () => {
  it("launch:done 缺字段时补缺省值", () => {
    expect(normalizeLaunchDone({ instance_id: "a" })).toEqual({
      instance_id: "a",
      exit_code: 0,
      launched: false,
      crashed: false,
      user_stopped: false,
      crash_report_path: "",
      crash_report: "",
      reason: "",
    });
    expect(normalizeLaunchDone({ instance_id: "a", exit_code: 1, crashed: true }).crashed).toBe(
      true,
    );
  });

  it("launch:log 缺字段时补空串", () => {
    expect(normalizeLaunchLog({ instance_id: "a", line: "hello" })).toEqual({
      instance_id: "a",
      line: "hello",
    });
    expect(normalizeLaunchLog(null)).toEqual({ instance_id: "", line: "" });
  });

  it("launch:progress 缺字段 / 非数时补 0", () => {
    expect(normalizeLaunchProgress({ instance_id: "a", stage: "client" })).toEqual({
      instance_id: "a",
      stage: "client",
      message: "",
      done: 0,
      total: 0,
      bytes_done: 0,
      bytes_total: 0,
      speed: 0,
    });
    // 负数与 NaN 一律按 0 处理
    expect(
      normalizeLaunchProgress({
        instance_id: "a",
        stage: "assets",
        message: "补全资源文件",
        done: -3,
        total: Number.NaN,
        bytes_done: "1024",
        bytes_total: null,
        speed: 2048,
      }),
    ).toEqual({
      instance_id: "a",
      stage: "assets",
      message: "补全资源文件",
      done: 0,
      total: 0,
      bytes_done: 1024,
      bytes_total: 0,
      speed: 2048,
    });
    expect(normalizeLaunchProgress(null)).toEqual({
      instance_id: "",
      stage: "",
      message: "",
      done: 0,
      total: 0,
      bytes_done: 0,
      bytes_total: 0,
      speed: 0,
    });
  });
});

describe("启动失败文案里的 Java 主版本", () => {
  it("从多行缺 Java 文案里取出主版本", () => {
    const text = [
      "未找到合适的 Java：需要 Java 25",
      "已找到：",
      "- Java 21（21.0.6）：C:/Program Files/Java/bin/java.exe",
      "请在设置中指定 Java 路径",
    ].join(String.fromCharCode(10));
    expect(requiredJavaMajor(text)).toBe(25);
  });

  it("识别英文文案，没有提到 Java 时返回 0", () => {
    expect(requiredJavaMajor("This instance requires Java 17 to run")).toBe(17);
    expect(requiredJavaMajor("实例不存在")).toBe(0);
    expect(requiredJavaMajor("")).toBe(0);
  });

  it("只有落在可下载范围内才给下载入口", () => {
    expect(downloadableJavaMajor("需要 Java 21")).toBe(21);
    expect(downloadableJavaMajor("需要 Java 8")).toBe(8);
    expect(downloadableJavaMajor("需要 Java 7")).toBe(0);
    expect(downloadableJavaMajor("需要 Java 31")).toBe(0);
    expect(downloadableJavaMajor("实例不存在")).toBe(0);
  });
});
