import { describe, expect, it } from "vitest";

import {
  appendLaunchLine,
  crashInfoRows,
  isLaunching,
  LAUNCH_LOG_LIMIT,
  launchScriptToast,
  launchStatusLabel,
  mergeLaunchLog,
  shouldOpenCrash,
  type LaunchState,
} from "./launch";
import { normalizeLaunchDone, normalizeLaunchLog, type LaunchDone } from "./types";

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

  it("状态文字：启动中 / 运行中 / 已退出（退出码 N）/ 已结束进程 / 已崩溃 / 启动失败", () => {
    expect(launchStatusLabel(session({ status: "starting" }))).toBe("启动中");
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
});
