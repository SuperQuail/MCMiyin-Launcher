import { describe, expect, it } from "vitest";

import { formatSpeed } from "./art";
import {
  deriveInstallStages,
  installBytesText,
  installProgressView,
  installStageTitle,
  installStages,
  stageDetail,
  type InstallState,
} from "./installProgress";

const MB = 1024 * 1024;

/** 造一份「装到下载依赖库」的安装状态（`patch` 覆盖其中几项）。 */
function makeState(patch: Partial<InstallState> = {}): InstallState {
  return {
    version: "1.21.4",
    versionId: "1.21.4",
    stage: "libraries",
    message: "下载依赖库",
    done: 21,
    total: 42,
    bytesDone: 12 * MB,
    bytesTotal: 163 * MB,
    speed: 3.2 * MB,
    stageProgress: {
      manifest: { done: 0, total: 0 },
      version: { done: 0, total: 0 },
      client: { done: 25 * MB, total: 25 * MB },
      libraries: { done: 21, total: 42 },
    },
    status: "running",
    ...patch,
  };
}

describe("速度格式化（对齐 HMCL download.speed.*）", () => {
  it("B/s：小于 1 KiB 用整数", () => {
    expect(formatSpeed(0)).toBe("0 B/s");
    expect(formatSpeed(512)).toBe("512 B/s");
    expect(formatSpeed(1023.4)).toBe("1023 B/s");
  });

  it("KiB/s 与 MiB/s：一位小数", () => {
    expect(formatSpeed(1024)).toBe("1.0 KiB/s");
    expect(formatSpeed(532.4 * 1024)).toBe("532.4 KiB/s");
    expect(formatSpeed(1024 * 1024)).toBe("1.0 MiB/s");
    expect(formatSpeed(3.2 * MB)).toBe("3.2 MiB/s");
    expect(formatSpeed(120 * MB)).toBe("120.0 MiB/s");
  });

  it("负数与非数按 0 处理", () => {
    expect(formatSpeed(-1)).toBe("0 B/s");
    expect(formatSpeed(-1024 * 1024)).toBe("0 B/s");
    expect(formatSpeed(Number.NaN)).toBe("0 B/s");
    expect(formatSpeed(Number.POSITIVE_INFINITY)).toBe("0 B/s");
  });
});

describe("安装阶段列表", () => {
  it("固定 7 个阶段，顺序与标题对齐后端 stage", () => {
    expect(installStages().map((item) => item.stage)).toEqual([
      "manifest",
      "version",
      "client",
      "libraries",
      "natives",
      "assets",
      "done",
    ]);
    expect(installStages().map((item) => item.title)).toEqual([
      "获取版本信息",
      "下载版本描述文件",
      "下载客户端",
      "下载依赖库",
      "解压本地库",
      "下载资源文件",
      "安装完成",
    ]);
    expect(installStageTitle("libraries")).toBe("下载依赖库");
    expect(installStageTitle("nope")).toBe("");
  });

  it("进行中：前面已完成、当前进行中、后面等待", () => {
    const rows = deriveInstallStages(makeState());
    expect(rows.map((row) => row.status)).toEqual([
      "success",
      "success",
      "success",
      "running",
      "waiting",
      "waiting",
      "waiting",
    ]);
    // client 阶段的量是字节 → 格式化体积；计数阶段写 n/total
    expect(rows[2].detail).toBe("25.0 MB / 25.0 MB");
    expect(rows[3].detail).toBe("21/42");
    // 还没走到的阶段不带数字
    expect(rows[4].detail).toBe("");
  });

  it("完成：全部成功，done 阶段不显示数字", () => {
    const rows = deriveInstallStages(
      makeState({
        status: "completed",
        stage: "done",
        done: 0,
        total: 0,
        speed: 0,
        stageProgress: {
          ...makeState().stageProgress,
          natives: { done: 8, total: 8 },
          assets: { done: 320, total: 320 },
        },
      }),
    );
    expect(rows.every((row) => row.status === "success")).toBe(true);
    expect(rows[6].detail).toBe("");
    expect(rows[5].detail).toBe("320/320");
  });

  it("失败：当前阶段失败、其后仍是等待", () => {
    const rows = deriveInstallStages(makeState({ status: "failed", error: "boom" }));
    expect(rows.map((row) => row.status)).toEqual([
      "success",
      "success",
      "success",
      "failed",
      "waiting",
      "waiting",
      "waiting",
    ]);
  });

  it("取消：已完成的阶段视为成功，当前阶段与后续阶段均为等待", () => {
    const rows = deriveInstallStages(makeState({ status: "canceled", speed: 0 }));
    expect(rows.map((row) => row.status)).toEqual([
      "success",
      "success",
      "success",
      "waiting",
      "waiting",
      "waiting",
      "waiting",
    ]);
    // 取消后当前阶段按「等待」处理：不显示 n/total（与尚未到达的阶段一致）
    expect(rows[3].detail).toBe("");
  });

  it("还没收到进度（stage 为空）或没有任务时全部等待", () => {
    expect(deriveInstallStages(null).every((row) => row.status === "waiting")).toBe(true);
    expect(deriveInstallStages(makeState({ stage: "" })).every((row) => row.status === "waiting")).toBe(
      true,
    );
  });

  it("stageDetail：总量未知 / done 阶段都不写数字", () => {
    expect(stageDetail("libraries", { done: 0, total: 0 })).toBe("");
    expect(stageDetail("libraries", undefined)).toBe("");
    expect(stageDetail("done", { done: 1, total: 1 })).toBe("");
    expect(stageDetail("client", { done: 12 * MB, total: 25 * MB })).toBe("12.0 MB / 25.0 MB");
  });
});

describe("安装进度视图", () => {
  it("进行中：当前阶段文案 + 百分比 + 速度 + 已下载量", () => {
    const view = installProgressView(makeState());
    expect(view.headline).toBe("正在下载依赖库");
    expect(view.percent).toBe(50);
    expect(view.detail).toBe("21/42");
    expect(view.speed).toBe("3.2 MiB/s");
    expect(view.bytes).toBe("12.0 MB / 163.0 MB");
    expect(view.rows).toHaveLength(7);
  });

  it("总量未知时进度条走不确定态", () => {
    const view = installProgressView(
      makeState({ stage: "manifest", done: 0, total: 0, bytesDone: 0, bytesTotal: 0 }),
    );
    expect(view.headline).toBe("正在获取版本信息");
    expect(view.percent).toBeNull();
    expect(view.detail).toBe("");
    expect(view.bytes).toBe("0 B");
  });

  it("完成时不再显示速度", () => {
    const view = installProgressView(
      makeState({ status: "completed", stage: "done", done: 0, total: 0, speed: 0 }),
    );
    expect(view.headline).toBe("安装完成");
    expect(view.percent).toBeNull();
    expect(view.speed).toBe("");
  });

  it("取消后不再显示速度，标题写「已取消安装」", () => {
    const view = installProgressView(makeState({ status: "canceled", speed: 0 }));
    expect(view.headline).toBe("已取消安装");
    expect(view.speed).toBe("");
    // 进度条仍停在取消前的位置
    expect(view.percent).toBe(50);
  });

  it("已下载量：总大小未知时只写已下载", () => {
    expect(installBytesText(0, 0)).toBe("0 B");
    expect(installBytesText(12 * MB, 0)).toBe("12.0 MB");
    expect(installBytesText(0, 163 * MB)).toBe("0 B / 163.0 MB");
  });
});
