/**
 * 演示后端（纯浏览器 `pnpm dev` 用）。
 *
 * 没有 Wails 运行时（`window.go.main.App` 不存在）时，`bridge.ts` 会退回这里：
 * 全部数据在内存中，更新下载与进度用本地定时器模拟。目的是在没有 Go 后端时也能运行界面，
 * 因此这里不访问网络、不写磁盘。
 */

import { fileNameFromPath, fileNameFromUrl } from "./download";
import {
  BACKGROUND_CUSTOM,
  defaultSettings,
  normalizeGameManifest,
  type Account,
  type DownloadTask,
  type GameManifest,
  type GameVersion,
  type InstallCanceled,
  type InstallDone,
  type InstallErrorEvent,
  type InstallProgress,
  type Instance,
  type LauncherApi,
  type LaunchDone,
  type LaunchErrorEvent,
  type LaunchLogEvent,
  type LaunchProgress,
  type ReleaseInfo,
  type Settings,
  type Staged,
  type UpdateCheck,
  type UpdateProgress,
} from "./types";

/** 演示用的当前版本号，低于演示中的发行版本，便于展示更新流程。 */
export const DEMO_VERSION = "0.1.0";

/**
 * 演示模式没有系统文件选择框，也没有 data URL 可用：
 * 选择自定义背景时返回**内置图片地址**，形态与真实后端一致
 * （一个可直接用于 `background-image` 的字符串）。
 */
export const DEMO_CUSTOM_BACKGROUND = "/backgrounds/miyin-smile.jpg";

/** 演示用的假路径；真实后端保存的是数据目录下的文件。 */
const DEMO_CUSTOM_BACKGROUND_PATH = "C:\\Users\\demo\\AppData\\Roaming\\miyin\\data\\backgrounds\\custom.jpg";

/** 演示用的发行列表：一个正式版 + 一个预发行版，用来验证「默认只收正式版」。 */
export const DEMO_RELEASES: ReleaseInfo[] = [
  {
    version: "0.2.0",
    tag: "v0.2.0",
    published_at: "2026-08-26T10:00:00Z",
    html_url: "https://github.com/SuperQuail/MCMiyin-Launcher/releases/tag/v0.2.0",
    notes: "## 新增\n- 实例管理与下载页\n- 更新检查与自动更新\n\n## 修复\n- 自定义指针在标题栏按钮上的热点偏移",
    prerelease: false,
    assets: [
      {
        name: "MCMiyin-Launcher-0.2.0-windows-amd64.zip",
        size: 12 * 1024 * 1024,
        download_url: "https://example.invalid/MCMiyin-Launcher-0.2.0-windows-amd64.zip",
      },
    ],
  },
  {
    version: "0.3.0-beta.1",
    tag: "v0.3.0-beta.1",
    published_at: "2026-09-30T10:00:00Z",
    html_url: "https://github.com/SuperQuail/MCMiyin-Launcher/releases/tag/v0.3.0-beta.1",
    notes: "## 预览\n- 下载与安装引擎（原版）\n- 启动流程（实验）",
    prerelease: true,
    assets: [
      {
        name: "MCMiyin-Launcher-0.3.0-beta.1-windows-amd64.zip",
        size: 13 * 1024 * 1024,
        download_url: "https://example.invalid/MCMiyin-Launcher-0.3.0-beta.1-windows-amd64.zip",
      },
    ],
  },
];

/** 演示用的实例列表。 */
const DEMO_INSTANCES: Instance[] = [
  {
    id: "1.20.1-fabric",
    name: "1.20.1 · 弥音生存",
    version: "1.20.1",
    loader: "fabric",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.20.1-fabric",
    last_played: "2026-12-20T20:11:00Z",
    java_major: 17,
  },
  {
    id: "1.19.2-forge",
    name: "1.19.2 · 暮色森林",
    version: "1.19.2",
    loader: "forge",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.19.2-forge",
    last_played: "2026-12-11T21:30:00Z",
    java_major: 17,
  },
  {
    id: "1.21-neoforge",
    name: "1.21 · 机械动力",
    version: "1.21",
    loader: "neoforge",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.21-neoforge",
    java_major: 21,
  },
  {
    id: "1.20.4-vanilla",
    name: "1.20.4 · 原版",
    version: "1.20.4",
    loader: "vanilla",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.20.4",
    last_played: "2026-09-02T18:05:00Z",
    java_major: 17,
  },
];

/**
 * 演示用的版本清单：正式版 / 快照 / 愚人节 / 旧版（beta、alpha）都有。
 *
 * `kind` 是后端按 HMCL 规则算好的分类（愚人节快照单独归 `april_fools`）。
 */
export const DEMO_GAME_VERSIONS: GameVersion[] = [
  {
    id: "1.21.4",
    type: "release",
    kind: "release",
    release_time: "2024-12-03T10:00:00Z",
    url: "https://example.invalid/versions/1.21.4.json",
  },
  {
    id: "1.21.3",
    type: "release",
    kind: "release",
    release_time: "2024-10-23T10:00:00Z",
    url: "https://example.invalid/versions/1.21.3.json",
  },
  {
    id: "24w46a",
    type: "snapshot",
    kind: "snapshot",
    release_time: "2024-11-13T10:00:00Z",
    url: "https://example.invalid/versions/24w46a.json",
  },
  {
    id: "25w14craftmine",
    type: "snapshot",
    kind: "april_fools",
    release_time: "2025-04-01T10:00:00Z",
    url: "https://example.invalid/versions/25w14craftmine.json",
  },
  {
    id: "1.20.1",
    type: "release",
    kind: "release",
    release_time: "2023-06-12T10:00:00Z",
    url: "https://example.invalid/versions/1.20.1.json",
  },
  {
    id: "b1.7.3",
    type: "old_beta",
    kind: "old",
    release_time: "2011-07-08T10:00:00Z",
    url: "https://example.invalid/versions/b1.7.3.json",
  },
  {
    id: "a1.2.6",
    type: "old_alpha",
    kind: "old",
    release_time: "2010-12-02T10:00:00Z",
    url: "https://example.invalid/versions/a1.2.6.json",
  },
];

/** 演示里的版本清单头：最新正式版与最新快照。 */
export const DEMO_GAME_MANIFEST: GameManifest = {
  latest: { release: "1.21.4", snapshot: "24w46a" },
  versions: DEMO_GAME_VERSIONS,
};

/**
 * 演示安装走过的阶段。
 *
 * `total` 是后端 `done/total` 里的那个量：`client` 阶段单位是**字节**（客户端 jar 的体积），
 * 其余阶段是**文件数**；`total` 为 0 表示该阶段没有确定的量（进度条走不确定态）。
 * `bytes` 只用于聚合的 `bytes_done / bytes_total`（`natives` 是解压、不下载）。
 */
export const DEMO_INSTALL_STAGES: {
  stage: string;
  message: string;
  total: number;
  bytes: number;
}[] = [
  { stage: "manifest", message: "获取版本信息", total: 0, bytes: 0 },
  { stage: "version", message: "下载版本描述文件", total: 0, bytes: 0 },
  { stage: "client", message: "下载客户端", total: 25 * 1024 * 1024, bytes: 25 * 1024 * 1024 },
  { stage: "libraries", message: "下载依赖库", total: 42, bytes: 42 * 1024 * 1024 },
  { stage: "natives", message: "解压本地库", total: 8, bytes: 0 },
  { stage: "assets", message: "下载资源文件", total: 320, bytes: 96 * 1024 * 1024 },
];

/** 每个阶段切成几帧推给前端。 */
const INSTALL_STEPS_PER_STAGE = 4;
/** 演示启动：每行日志之间的间隔（毫秒）。 */
const DEMO_LAUNCH_TICK_MS = 180;
/**
 * 演示启动：准备阶段（启动前补全游戏文件）推的进度事件。
 *
 * 第一条在 `launchInstance` 里同步推送，其余按 {@link DEMO_LAUNCH_TICK_MS} 的间隔
 * 逐条推出，之后才进入日志行；`stage` 取值与安装阶段一致。
 */
export const DEMO_LAUNCH_PREPARE: {
  stage: string;
  message: string;
  done: number;
  total: number;
  bytes_done: number;
  bytes_total: number;
}[] = [
  {
    stage: "libraries",
    message: "补全依赖库 1/2",
    done: 1,
    total: 2,
    bytes_done: 4 * 1024 * 1024,
    bytes_total: 12 * 1024 * 1024,
  },
  {
    stage: "libraries",
    message: "补全依赖库 2/2",
    done: 2,
    total: 2,
    bytes_done: 9 * 1024 * 1024,
    bytes_total: 12 * 1024 * 1024,
  },
  {
    stage: "done",
    message: "游戏文件完整",
    done: 1,
    total: 1,
    bytes_done: 12 * 1024 * 1024,
    bytes_total: 12 * 1024 * 1024,
  },
];
/** 演示启动：正常启动会依次吐出来的日志行。 */
export const DEMO_LAUNCH_LINES: string[] = [
  "[MCMiyin-Launcher] 检测 Java 版本…",
  "Java 版本 17.0.9",
  "[MCMiyin-Launcher] 校验游戏文件…",
  "LWJGL version 3.3.2",
  "Setting user: {name}",
  "Backend library: LWJGL version 3.3.2",
  "Sound engine started",
  "Created: 1024x512 textures-atlas",
  "Started rendering",
];
/** 演示启动：以 `crash` 开头的实例会推的崩溃报告（方便看崩溃窗口）。 */
export const DEMO_CRASH_REPORT = `---- Minecraft Crash Report ----
// 弥音启动器演示数据

Description: Rendering overlay

java.lang.IllegalStateException: 演示崩溃（MCMiyin-Launcher demo）
\tat net.minecraft.client.renderer.GameRenderer.render(GameRenderer.java:1024)
\tat net.minecraft.client.Minecraft.runTick(Minecraft.java:1145)

-- System Details --
Details:
\tMinecraft Version: 1.21.4
\tJava Version: 17.0.9, Microsoft
\tOperating System: Windows 11, amd64
`;
/** 安装 / 下载的模拟速度（毫秒 / 帧）。 */
const DEMO_INSTALL_TICK_MS = 90;
const DEMO_DOWNLOAD_TICK_MS = 140;
/** 演示里的聚合下载速度（约 3.2 MiB/s），按帧带点起伏。 */
const DEMO_INSTALL_SPEED = Math.round(3.2 * 1024 * 1024);

/** 把版本号切成 `核心号 + 预发行标识`；无法解析的部分按 0 处理。 */
function parseVersion(version: string): { core: [number, number, number]; pre: string[] } {
  const cleaned = version.trim().replace(/^v/i, "");
  const [core = "", ...rest] = cleaned.split("-");
  const parts = core.split(".");
  const numbers: [number, number, number] = [
    Number.parseInt(parts[0] ?? "0", 10) || 0,
    Number.parseInt(parts[1] ?? "0", 10) || 0,
    Number.parseInt(parts[2] ?? "0", 10) || 0,
  ];
  const pre = rest.join("-").split(".");
  return { core: numbers, pre: cleaned.includes("-") ? pre : [] };
}

/**
 * 比较两个版本号：`a > b` 返回 1，相等返回 0，`a < b` 返回 -1。
 *
 * 预发行（`0.2.0-beta.1`）小于同号的正式版（`0.2.0`）—— 和 semver 一致。
 */
export function compareVersions(a: string, b: string): number {
  const left = parseVersion(a);
  const right = parseVersion(b);
  for (let index = 0; index < 3; index += 1) {
    if (left.core[index] !== right.core[index]) return left.core[index] > right.core[index] ? 1 : -1;
  }
  if (left.pre.length === 0 && right.pre.length === 0) return 0;
  if (left.pre.length === 0) return 1;
  if (right.pre.length === 0) return -1;
  for (let index = 0; index < Math.max(left.pre.length, right.pre.length); index += 1) {
    const one = left.pre[index];
    const two = right.pre[index];
    if (one === undefined) return -1;
    if (two === undefined) return 1;
    const oneNumber = /^\d+$/.test(one);
    const twoNumber = /^\d+$/.test(two);
    if (oneNumber && twoNumber) {
      const delta = Number(one) - Number(two);
      if (delta !== 0) return delta > 0 ? 1 : -1;
      continue;
    }
    if (one !== two) return one > two ? 1 : -1;
  }
  return 0;
}

/**
 * 在发行列表中选出应当采用的一项。
 *
 * **默认只取正式版**：`includePrerelease` 为 `false` 时过滤掉 `prerelease: true` 的条目，
 * 对应设置页「接收预发行版本」默认关闭的行为。
 */
export function selectLatestRelease(
  releases: ReleaseInfo[],
  includePrerelease: boolean,
): ReleaseInfo | null {
  let best: ReleaseInfo | null = null;
  for (const release of releases) {
    if (release.prerelease && !includePrerelease) continue;
    if (!best || compareVersions(release.version, best.version) > 0) best = release;
  }
  return best;
}

/** 演示用的离线 UUID（真实 UUID 由 Go 侧 `MD5("OfflinePlayer:" + name)` 计算）。 */
function demoUuid(name: string): string {
  let hash = 0x811c9dc5;
  const hex: string[] = [];
  for (let round = 0; round < 4; round += 1) {
    for (let index = 0; index < name.length; index += 1) {
      hash = (hash ^ (name.charCodeAt(index) + round)) >>> 0;
      hash = Math.imul(hash, 0x01000193) >>> 0;
    }
    hex.push(hash.toString(16).padStart(8, "0"));
  }
  const digits = hex.join("");
  return [
    digits.slice(0, 8),
    digits.slice(8, 12),
    "3" + digits.slice(13, 16),
    "9" + digits.slice(17, 20),
    digits.slice(20, 32),
  ].join("-");
}

/** 演示后端：数据全在内存，定时器模拟下载进度。 */
export function createDemoApi(): LauncherApi {
  let version = DEMO_VERSION;
  let settings: Settings = {
    ...defaultSettings(),
    game_dir: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft",
    java_path: "C:\\Program Files\\Java\\jdk-21\\bin\\javaw.exe",
    max_memory_mb: 4096,
    selected_instance: DEMO_INSTANCES[0].id,
    selected_account: "offline:miyin",
  };

  let instances: Instance[] = DEMO_INSTANCES.map((item) => ({ ...item }));
  let accounts: Account[] = [
    {
      id: "offline:miyin",
      type: "offline",
      name: "Miyin",
      uuid: demoUuid("Miyin"),
      selected: true,
    },
  ];

  /** 演示中的自定义背景（图片地址）；未选择时为空串。 */
  let customBackground = "";

  const logHandlers = new Set<(message: string) => void>();
  const progressHandlers = new Set<(progress: UpdateProgress) => void>();
  const installProgressHandlers = new Set<(progress: InstallProgress) => void>();
  const installDoneHandlers = new Set<(event: InstallDone) => void>();
  const installErrorHandlers = new Set<(event: InstallErrorEvent) => void>();
  const installCanceledHandlers = new Set<(event: InstallCanceled) => void>();
  const downloadHandlers = new Set<(task: DownloadTask) => void>();
  const launchProgressHandlers = new Set<(event: LaunchProgress) => void>();
  const launchLogHandlers = new Set<(event: LaunchLogEvent) => void>();
  const launchDoneHandlers = new Set<(event: LaunchDone) => void>();
  const launchErrorHandlers = new Set<(event: LaunchErrorEvent) => void>();

  function emitLog(message: string): void {
    for (const handler of logHandlers) handler(message);
  }

  function emitProgress(progress: UpdateProgress): void {
    for (const handler of progressHandlers) handler(progress);
  }

  function emitInstallProgress(progress: InstallProgress): void {
    for (const handler of installProgressHandlers) handler(progress);
  }

  function isSelected(account: Account): boolean {
    return account.id === settings.selected_account;
  }

  // ---------- 原版安装：定时器分阶段推进 ----------

  /** 当前安装任务的定时器；为 `null` 表示没有任务运行（同一时间只允许一个）。 */
  let installTimer: ReturnType<typeof setInterval> | null = null;
  /** 正在安装的版本号（取消时要用它推 `install:canceled`）；没有任务时是空串。 */
  let installingVersion = "";

  /** 整个安装的已知总字节（各阶段 `bytes` 之和）。 */
  const installBytesTotal = DEMO_INSTALL_STAGES.reduce((sum, stage) => sum + stage.bytes, 0);

  function buildInstallTicks(): Omit<InstallProgress, "version">[] {
    const ticks: Omit<InstallProgress, "version">[] = [];
    // 已走过的阶段累计的字节
    let passedBytes = 0;
    for (const stage of DEMO_INSTALL_STAGES) {
      for (let step = 1; step <= INSTALL_STEPS_PER_STAGE; step += 1) {
        const ratio = step / INSTALL_STEPS_PER_STAGE;
        // 0 → 1：让速度在 0.88×–1.12× 之间波动，避免固定值
        const drift = (step - 1) / (INSTALL_STEPS_PER_STAGE - 1);
        ticks.push({
          stage: stage.stage,
          message: stage.message,
          done: stage.total > 0 ? Math.round(stage.total * ratio) : 0,
          total: stage.total,
          bytes_done: passedBytes + Math.round(stage.bytes * ratio),
          bytes_total: installBytesTotal,
          // 不下载的阶段（获取版本信息 / 解压本地库）速度就是 0
          speed: stage.bytes > 0 ? Math.round(DEMO_INSTALL_SPEED * (0.88 + 0.24 * drift)) : 0,
        });
      }
      passedBytes += stage.bytes;
    }
    return ticks;
  }

  /** 安装收尾：写入实例列表并推送 `install:done`（真实后端安装完成后同样可在实例页看到）。 */
  function finishInstall(versionId: string): void {
    const id = "vanilla-" + versionId;
    if (!instances.some((item) => item.id === id)) {
      instances = [
        ...instances,
        {
          id,
          name: versionId,
          version: versionId,
          loader: "vanilla",
          path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\" + versionId,
        },
      ];
    }
    emitInstallProgress({
      version: versionId,
      stage: "done",
      message: "安装完成",
      done: 0,
      total: 0,
      bytes_done: installBytesTotal,
      bytes_total: installBytesTotal,
      speed: 0,
    });
    emitLog("（演示模式）安装完成 " + versionId);
    const event: InstallDone = { version: versionId };
    for (const handler of installDoneHandlers) handler(event);
  }

  function startInstall(versionId: string): void {
    const ticks = buildInstallTicks();
    let index = 0;
    installingVersion = versionId;
    const emit = () => {
      const tick = ticks[index];
      emitInstallProgress({ version: versionId, ...tick });
    };
    // 先推第一帧：界面立刻有反馈，不用等第一个定时器周期
    emit();
    installTimer = setInterval(() => {
      index += 1;
      if (index >= ticks.length) {
        if (installTimer !== null) clearInterval(installTimer);
        installTimer = null;
        installingVersion = "";
        finishInstall(versionId);
        return;
      }
      emit();
    }, DEMO_INSTALL_TICK_MS);
  }

  /** 取消正在进行的安装：停止定时器并推送 `install:canceled`（之后可以开始新的安装）。 */
  function cancelInstall(): void {
    if (installTimer === null) throw new Error("没有进行中的安装任务");
    clearInterval(installTimer);
    installTimer = null;
    const version = installingVersion;
    installingVersion = "";
    emitLog("（演示模式）已取消安装 " + version);
    const event: InstallCanceled = { version };
    for (const handler of installCanceledHandlers) handler(event);
  }

  // ---------- 启动游戏：定时器输出补全进度、日志与结束事件 ----------

  /** 正在启动的实例（同一实例同时只允许一次启动）。 */
  const launchTimers = new Map<string, ReturnType<typeof setInterval>>();
  /** 每个实例当前会话的日志行缓冲（`GetLaunchLog` 与后挂载的日志窗口用）。 */
  const launchLogs = new Map<string, string[]>();
  /** 已经进入日志阶段的实例（还不在里面说明仍在准备阶段，进程尚未启动）。 */
  const launchStarted = new Set<string>();

  function emitLaunchProgress(event: LaunchProgress): void {
    for (const handler of launchProgressHandlers) handler(event);
  }

  function emitLaunchLog(event: LaunchLogEvent): void {
    for (const handler of launchLogHandlers) handler(event);
  }

  function pushLaunchLine(instanceId: string, line: string): void {
    const lines = launchLogs.get(instanceId) ?? [];
    lines.push(line);
    launchLogs.set(instanceId, lines);
    emitLaunchLog({ instance_id: instanceId, line });
  }

  /** 演示里的崩溃判定：实例 id 或名字以 `crash` 开头（不区分大小写）。 */
  function shouldCrash(instance: Instance): boolean {
    return (
      instance.id.toLowerCase().startsWith("crash") || instance.name.toLowerCase().startsWith("crash")
    );
  }

  function stopLaunchTimer(instanceId: string): void {
    const timer = launchTimers.get(instanceId);
    if (timer !== undefined) {
      clearInterval(timer);
      launchTimers.delete(instanceId);
    }
  }

  function emitLaunchDone(event: LaunchDone): void {
    for (const handler of launchDoneHandlers) handler(event);
  }

  /** 启动收尾：正常退出 / 用户结束进程 / 崩溃三种结果。 */
  function finishLaunch(instanceId: string, outcome: "normal" | "stopped" | "crashed"): void {
    stopLaunchTimer(instanceId);
    const started = launchStarted.has(instanceId);
    launchStarted.delete(instanceId);
    if (outcome === "crashed") {
      emitLaunchDone({
        instance_id: instanceId,
        exit_code: 1,
        launched: true,
        crashed: true,
        user_stopped: false,
        crash_report_path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\crash-reports\\crash-demo.txt",
        crash_report: DEMO_CRASH_REPORT,
        reason: "游戏异常退出（退出码 1）",
      });
      return;
    }
    emitLaunchDone({
      instance_id: instanceId,
      // 准备阶段被结束的会话还没启动过进程：没有退出码（对齐后端 Result 的取值）
      exit_code: started ? 0 : -1,
      launched: started,
      crashed: false,
      user_stopped: outcome === "stopped",
      crash_report_path: "",
      crash_report: "",
      reason: "",
    });
  }

  function startLaunch(instanceId: string, test: boolean): void {
    const instance = instances.find((item) => item.id === instanceId);
    if (!instance) throw new Error("找不到实例：" + instanceId);
    if (launchTimers.has(instanceId)) throw new Error("该实例已经在运行中");

    const name = accounts.find((account) => isSelected(account))?.name ?? "Player";
    const output = [
      test ? "（演示模式）测试模式启动（--demo）" : "（演示模式）启动 " + instance.name,
      ...DEMO_LAUNCH_LINES.map((line) => line.replace("{name}", name)),
    ];
    const crash = shouldCrash(instance);
    launchLogs.set(instanceId, []);
    launchStarted.delete(instanceId);

    // 准备阶段：先推补全游戏文件的进度（对齐后端 launch:progress），再进入日志行
    let prepareIndex = 0;
    const emitPrepare = () => {
      const step = DEMO_LAUNCH_PREPARE[prepareIndex];
      prepareIndex += 1;
      emitLaunchProgress({
        instance_id: instanceId,
        ...step,
        // 文件已经完整时不再下载，速度归零
        speed: step.stage === "done" ? 0 : DEMO_INSTALL_SPEED,
      });
    };
    // 第一条进度立即推送：日志窗口打开即显示准备状态
    emitPrepare();

    let index = 0;
    const tick = () => {
      if (prepareIndex < DEMO_LAUNCH_PREPARE.length) {
        emitPrepare();
        return;
      }
      if (index < output.length) {
        launchStarted.add(instanceId);
        pushLaunchLine(instanceId, output[index]);
        index += 1;
        return;
      }
      if (crash) {
        pushLaunchLine(instanceId, "java.lang.IllegalStateException: 演示崩溃（MCMiyin-Launcher demo）");
        pushLaunchLine(instanceId, "---- Minecraft Crash Report ----");
        finishLaunch(instanceId, "crashed");
        return;
      }
      finishLaunch(instanceId, "normal");
    };

    launchTimers.set(instanceId, setInterval(tick, DEMO_LAUNCH_TICK_MS));
  }

  // ---------- 多线程下载器：内存里的任务表 + 定时器推进 ----------

  interface DemoDownload {
    task: DownloadTask;
    timer: ReturnType<typeof setInterval> | null;
  }

  let downloads: DemoDownload[] = [];
  let downloadSeq = 0;

  function emitDownload(task: DownloadTask): void {
    const payload: DownloadTask = { ...task };
    for (const handler of downloadHandlers) handler(payload);
  }

  /** 按链接计算一个稳定的总大小（4–12 MB），便于展示进度。 */
  function demoDownloadTotal(url: string): number {
    let hash = 0;
    for (let index = 0; index < url.length; index += 1) {
      hash = (Math.imul(hash, 31) + url.charCodeAt(index)) >>> 0;
    }
    return 4 * 1024 * 1024 + (hash % 9) * 1024 * 1024;
  }

  function stopDownloadTimer(entry: DemoDownload): void {
    if (entry.timer !== null) {
      clearInterval(entry.timer);
      entry.timer = null;
    }
  }

  function stepDownload(entry: DemoDownload): void {
    const task = entry.task;
    const total = task.total > 0 ? task.total : 1;
    const step = Math.max(1, Math.round(total / 16));
    task.done = Math.min(total, task.done + step);
    if (task.done >= total) {
      task.status = "completed";
      stopDownloadTimer(entry);
      emitLog("（演示模式）下载完成 " + task.name);
    }
    emitDownload(task);
  }

  function startDownloadTimer(entry: DemoDownload): void {
    stopDownloadTimer(entry);
    entry.timer = setInterval(() => stepDownload(entry), DEMO_DOWNLOAD_TICK_MS);
  }

  function findDownload(id: string): DemoDownload {
    const entry = downloads.find((item) => item.task.id === id);
    if (!entry) throw new Error("下载任务不存在");
    return entry;
  }

  return {
    mode: "demo",

    async getVersion() {
      return version;
    },

    async checkUpdate(): Promise<UpdateCheck> {
      emitLog("（演示模式）检查更新…");
      const latest = selectLatestRelease(DEMO_RELEASES, settings.network.receive_prerelease_updates);
      const available = latest ? compareVersions(latest.version, version) > 0 : false;
      emitLog(
        latest
          ? "（演示模式）发现 " + latest.version + (available ? "，可更新" : "，已是最新")
          : "（演示模式）没有可用的版本",
      );
      return { current: version, latest, available, via: "demo" };
    },

    downloadUpdate(target: string): Promise<Staged> {
      const release = DEMO_RELEASES.find((item) => item.version === target) ?? DEMO_RELEASES[0];
      const total = release.assets[0]?.size ?? 8 * 1024 * 1024;
      const steps = 12;

      return new Promise((resolve) => {
        let step = 0;
        emitLog("（演示模式）开始下载 " + release.version);
        emitProgress({ done: 0, total });
        const timer = setInterval(() => {
          step += 1;
          const done = Math.min(total, Math.round((total * step) / steps));
          emitProgress({ done, total });
          if (step >= steps) {
            clearInterval(timer);
            emitLog("（演示模式）下载完成");
            resolve({
              version: release.version,
              archive: "C:\\Users\\demo\\AppData\\Local\\Temp\\Miyin\\update.zip",
              root: "C:\\Users\\demo\\AppData\\Local\\Temp\\Miyin\\staged",
              executable: "MCMiyin-Launcher.exe",
              extras: ["README.md"],
              url: release.assets[0]?.download_url ?? "",
              bytes: total,
            });
          }
        }, 120);
      });
    },

    async applyUpdate() {
      emitLog("（演示模式）重启并安装更新");
    },

    async getSettings() {
      return { ...settings, network: { ...settings.network }, download: { ...settings.download } };
    },

    async saveSettings(next: Settings) {
      settings = { ...next, network: { ...next.network }, download: { ...next.download } };
      accounts = accounts.map((account) => ({ ...account, selected: isSelected(account) }));
    },

    async pickCustomBackground() {
      emitLog("（演示模式）已选择自定义背景");
      customBackground = DEMO_CUSTOM_BACKGROUND;
      // 真实后端在这一步会把 background 设成 custom 并把复制后的路径写进配置
      settings = {
        ...settings,
        background: BACKGROUND_CUSTOM,
        custom_background: DEMO_CUSTOM_BACKGROUND_PATH,
      };
      return customBackground;
    },

    async loadCustomBackground() {
      return customBackground;
    },

    async listInstances() {
      return instances.map((item) => ({ ...item }));
    },

    async listAccounts() {
      return accounts.map((account) => ({ ...account, selected: isSelected(account) }));
    },

    async addOfflineAccount(name) {
      const trimmed = name.trim();
      if (!trimmed) throw new Error("账号名不能为空");
      if (accounts.some((account) => account.type === "offline" && account.name === trimmed)) {
        throw new Error("账号名已存在");
      }
      const account: Account = {
        id: "offline:" + trimmed.toLowerCase(),
        type: "offline",
        name: trimmed,
        uuid: demoUuid(trimmed),
      };
      accounts = [...accounts, account];
      if (!settings.selected_account) settings = { ...settings, selected_account: account.id };
      return { ...account, selected: isSelected(account) };
    },

    async removeAccount(id) {
      accounts = accounts.filter((account) => account.id !== id);
      if (settings.selected_account === id) {
        settings = { ...settings, selected_account: accounts[0]?.id ?? "" };
      }
    },

    async selectAccount(id) {
      if (!accounts.some((account) => account.id === id)) throw new Error("账号不存在");
      settings = { ...settings, selected_account: id };
      accounts = accounts.map((account) => ({ ...account, selected: isSelected(account) }));
    },

    async listGameVersions(): Promise<GameManifest> {
      emitLog("（演示模式）读取版本清单");
      return normalizeGameManifest(DEMO_GAME_MANIFEST);
    },

    async installVersion(versionId: string) {
      if (installTimer !== null) throw new Error("已有安装任务进行中");
      emitLog("（演示模式）开始安装 " + versionId);
      startInstall(versionId);
    },

    async cancelInstall() {
      cancelInstall();
    },

    async launchInstance(instanceId: string) {
      emitLog("（演示模式）启动 " + instanceId);
      startLaunch(instanceId, false);
    },

    async testGame(instanceId: string) {
      emitLog("（演示模式）测试启动 " + instanceId);
      startLaunch(instanceId, true);
    },

    async stopLaunch(instanceId: string) {
      if (!launchTimers.has(instanceId)) throw new Error("该实例没有在运行");
      emitLog("（演示模式）已结束游戏进程 " + instanceId);
      finishLaunch(instanceId, "stopped");
    },

    async generateLaunchScript(instanceId: string) {
      const instance = instances.find((item) => item.id === instanceId);
      if (!instance) throw new Error("找不到实例：" + instanceId);
      emitLog("（演示模式）已生成启动脚本 " + instanceId);
      return settings.game_dir + "\\启动脚本-" + instanceId + ".bat";
    },

    async getLaunchLog(instanceId: string) {
      return [...(launchLogs.get(instanceId) ?? [])];
    },

    async listDownloads() {
      return downloads.map((entry) => ({ ...entry.task }));
    },

    async pickDownloadFile(defaultName: string) {
      const name = defaultName.trim() || "download.bin";
      emitLog("（演示模式）已选择保存位置");
      return "C:\\Users\\demo\\Downloads\\" + name;
    },

    async addCustomDownload(url: string, dest: string) {
      downloadSeq += 1;
      const task: DownloadTask = {
        id: "download-" + downloadSeq,
        url,
        destination: dest,
        name: fileNameFromUrl(url, fileNameFromPath(dest) || "download.bin"),
        kind: "custom",
        status: "pending",
        done: 0,
        total: demoDownloadTotal(url),
        created_at: Math.floor(Date.now() / 1000),
      };
      const entry: DemoDownload = { task, timer: null };
      downloads = [...downloads, entry];
      emitDownload(task);
      task.status = "running";
      emitDownload(task);
      startDownloadTimer(entry);
      emitLog("（演示模式）已添加下载任务 " + task.name);
      return { ...task };
    },

    async pauseDownload(id: string) {
      const entry = findDownload(id);
      if (entry.task.status !== "running") return;
      stopDownloadTimer(entry);
      entry.task.status = "paused";
      emitDownload(entry.task);
    },

    async resumeDownload(id: string) {
      const entry = findDownload(id);
      if (entry.task.status !== "paused") return;
      entry.task.status = "running";
      emitDownload(entry.task);
      startDownloadTimer(entry);
    },

    async redownloadDownload(id: string) {
      const entry = findDownload(id);
      stopDownloadTimer(entry);
      entry.task.done = 0;
      entry.task.error = undefined;
      entry.task.status = "running";
      emitDownload(entry.task);
      startDownloadTimer(entry);
    },

    async cancelDownload(id: string) {
      const entry = findDownload(id);
      if (entry.task.status === "completed") return;
      stopDownloadTimer(entry);
      entry.task.status = "canceled";
      emitDownload(entry.task);
    },

    async removeDownload(id: string) {
      const entry = findDownload(id);
      stopDownloadTimer(entry);
      downloads = downloads.filter((item) => item.task.id !== id);
    },

    onUpdateLog(handler) {
      logHandlers.add(handler);
      return () => logHandlers.delete(handler);
    },

    onUpdateProgress(handler) {
      progressHandlers.add(handler);
      return () => progressHandlers.delete(handler);
    },

    onInstallProgress(handler) {
      installProgressHandlers.add(handler);
      return () => installProgressHandlers.delete(handler);
    },

    onInstallDone(handler) {
      installDoneHandlers.add(handler);
      return () => installDoneHandlers.delete(handler);
    },

    onInstallError(handler) {
      installErrorHandlers.add(handler);
      return () => installErrorHandlers.delete(handler);
    },

    onInstallCanceled(handler) {
      installCanceledHandlers.add(handler);
      return () => installCanceledHandlers.delete(handler);
    },

    onDownloadUpdate(handler) {
      downloadHandlers.add(handler);
      return () => downloadHandlers.delete(handler);
    },

    onLaunchProgress(handler) {
      launchProgressHandlers.add(handler);
      return () => launchProgressHandlers.delete(handler);
    },

    onLaunchLog(handler) {
      launchLogHandlers.add(handler);
      return () => launchLogHandlers.delete(handler);
    },

    onLaunchDone(handler) {
      launchDoneHandlers.add(handler);
      return () => launchDoneHandlers.delete(handler);
    },

    onLaunchError(handler) {
      launchErrorHandlers.add(handler);
      return () => launchErrorHandlers.delete(handler);
    },

    // 演示模式没有窗口可管理：这些方法为空操作，界面仍正常显示按钮。
    windowMinimise() {},
    windowToggleMaximise() {},
    windowQuit() {},
    windowIsMaximised() {
      return false;
    },
  };
}
