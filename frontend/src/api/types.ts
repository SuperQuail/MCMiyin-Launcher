/**
 * 前端与 Go 后端（Wails 绑定 `window.go.main.App`）之间的数据类型。
 *
 * 字段名按 Go 侧的 json tag（**snake_case**）写死 —— 两边不是同一份 schema 文件，
 * 只能靠约定对齐；改名时两边一起改。
 */

/** 主题两档。界面**固定夜间**（`dark`），字段仍保留以对齐 Go 侧配置。 */
export type ThemeMode = "light" | "dark";

/** 界面固定使用的主题。 */
export const FIXED_THEME: ThemeMode = "dark";

/** 背景标识：`random` —— 每次启动从背景池中随机选取一张。**默认值**。 */
export const BACKGROUND_RANDOM = "random";
/** 背景标识：`miyin` —— 纯 CSS 渐变 + 弥音立绘（不使用图片文件）。 */
export const BACKGROUND_MIYIN = "miyin";
/** 背景标识：`custom` —— 用户自选的图片（路径记在 `custom_background`）。 */
export const BACKGROUND_CUSTOM = "custom";

/**
 * 背景池里的固定项（与 Go 侧 `internal/config/settings.go` 的取值一一对应）：
 * 3 张弥音插画 + 3 张 HMCL 壁纸 + 4 张「忘却的旋律」背景。
 */
export const BACKGROUND_POOL_IDS = [
  "miyin-snow",
  "miyin-mc",
  "miyin-smile",
  "wallpaper-2015",
  "wallpaper-2016",
  "wallpaper-2021",
  "melody-1",
  "melody-2",
  "melody-3",
  "melody-4",
] as const;

/** 一个背景池条目的标识。 */
export type BackgroundPoolId = (typeof BACKGROUND_POOL_IDS)[number];

/** `Settings.background` 允许的全部取值。 */
export const BACKGROUND_IDS: string[] = [
  BACKGROUND_RANDOM,
  BACKGROUND_MIYIN,
  BACKGROUND_CUSTOM,
  ...BACKGROUND_POOL_IDS,
];

/** 默认背景标识（与 Go 侧的默认值保持一致）。 */
export const DEFAULT_BACKGROUND = BACKGROUND_RANDOM;

/** 代理模式：自动（环境变量 / 系统代理 / 直连依次尝试）、关闭、手动。 */
export type ProxyMode = "auto" | "off" | "manual";

/** 更新包里的一个下载资源。 */
export interface ReleaseAsset {
  name: string;
  /** 字节数；后端拿不到时为 0。 */
  size: number;
  download_url: string;
  /** 十六进制 SHA-256；没提供时缺省。 */
  sha256?: string;
}

/** 一次发行的元数据（来自 GitHub Release 或镜像）。 */
export interface ReleaseInfo {
  /** 版本号，不带 `v` 前缀（如 `0.2.0`）。 */
  version: string;
  /** Git tag（如 `v0.2.0`）。 */
  tag: string;
  /** 发布时间，ISO 8601。 */
  published_at: string;
  html_url: string;
  /** Release 正文（Markdown 原文）。 */
  notes: string;
  prerelease: boolean;
  assets: ReleaseAsset[];
}

/** `CheckUpdate` 的结果。 */
export interface UpdateCheck {
  current: string;
  latest: ReleaseInfo | null;
  available: boolean;
  /** 这次检查实际走的通道（如 `github` / `mirror` / `direct`）；可选。 */
  via?: string;
  /** 检查失败时的原因；成功时不出现。 */
  error?: string;
}

/** `DownloadUpdate` 的结果：已经落在本地的更新包。 */
export interface Staged {
  version: string;
  /** 下载下来的压缩包路径。 */
  archive: string;
  /** 解压后的根目录。 */
  root: string;
  /** 根目录里要执行的那个文件。 */
  executable: string;
  /** 一起带过去的附加文件。 */
  extras: string[];
  /** 来源地址。 */
  url: string;
  /** 字节数。 */
  bytes: number;
}

/** 更新相关事件。 */
export interface UpdateProgress {
  done: number;
  total: number;
}

/** 版本类型分类（后端按 HMCL 规则计算，前端仅用于分档筛选）。 */
export type GameVersionKind = "release" | "snapshot" | "april_fools" | "old";

/** 版本类型筛选的五档（对齐 HMCL `VersionTypeFilter`）。 */
export type GameFilter = "all" | GameVersionKind;

/** 五档筛选的取值（`all` + 四种 kind）。 */
export const GAME_FILTERS: GameFilter[] = ["all", "release", "snapshot", "april_fools", "old"];

/** 版本类型筛选的默认值：**只看正式版**（与 Go 侧一致）。 */
export const DEFAULT_GAME_FILTER: GameFilter = "release";

/** 版本类型筛选归一化：缺失 / 非法值一律回退到默认的 `release`。 */
export function normalizeGameFilter(raw: unknown): GameFilter {
  return typeof raw === "string" && (GAME_FILTERS as string[]).includes(raw)
    ? (raw as GameFilter)
    : DEFAULT_GAME_FILTER;
}

/** 多线程下载器设置。 */
export interface DownloadSettings {
  /** 是否启用多线程下载。**默认开启**。 */
  enabled: boolean;
  /** 并发线程数，1–32。 */
  threads: number;
  /** 单个分片大小（字节），256 KiB–32 MiB。 */
  chunk_size: number;
  /** 每个分片的重试次数，0–10。 */
  retries: number;
  /** 下载页「游戏」的版本类型筛选。**默认 `release`**。 */
  game_filter: GameFilter;
}

/** 下载设置的默认值（与 Go 侧 `internal/config/settings.go` 一致）。 */
export const DEFAULT_DOWNLOAD_SETTINGS: DownloadSettings = {
  enabled: true,
  threads: 8,
  chunk_size: 2 * 1024 * 1024,
  retries: 3,
  game_filter: DEFAULT_GAME_FILTER,
};

/** 线程数允许范围（与 Go 侧一致）。 */
export const DOWNLOAD_THREADS_RANGE = { min: 1, max: 32 } as const;
/** 分片大小允许范围，字节（与 Go 侧一致）。 */
export const DOWNLOAD_CHUNK_RANGE = { min: 256 * 1024, max: 32 * 1024 * 1024 } as const;
/** 重试次数允许范围（与 Go 侧一致）。 */
export const DOWNLOAD_RETRIES_RANGE = { min: 0, max: 10 } as const;

/** 「分片大小」的档位（字节）：256 KB … 16 MB。 */
export const DOWNLOAD_CHUNK_SIZES: number[] = [
  256 * 1024,
  512 * 1024,
  1024 * 1024,
  2 * 1024 * 1024,
  4 * 1024 * 1024,
  8 * 1024 * 1024,
  16 * 1024 * 1024,
];

/** 一个可安装的游戏版本（`ListGameVersions` 的条目）。 */
export interface GameVersion {
  id: string;
  /** `release` / `snapshot` / `old_beta` / `old_alpha`。 */
  type: string;
  /** 版本类型分类（愚人节快照单独归 `april_fools`，其余旧版归 `old`）。 */
  kind: GameVersionKind;
  /** 发布时间，ISO 8601。 */
  release_time: string;
  url: string;
}

/** `ListGameVersions` 的结果。 */
export interface GameManifest {
  latest: { release: string; snapshot: string };
  versions: GameVersion[];
}

/** 从 `type` 推 `kind`：后端没给 `kind` 时的兜底（口径与后端一致）。 */
function kindFromType(type: string): GameVersionKind {
  if (type === "release") return "release";
  if (type === "snapshot") return "snapshot";
  return "old";
}

function isGameVersionKind(value: unknown): value is GameVersionKind {
  return value === "release" || value === "snapshot" || value === "april_fools" || value === "old";
}

/** 版本条目归一化：字段缺失时补缺省值，`kind` 缺失就按 `type` 推。 */
export function normalizeGameVersion(raw: unknown): GameVersion {
  const value = (raw ?? {}) as Partial<GameVersion>;
  const type = String(value.type ?? "");
  return {
    id: String(value.id ?? ""),
    type,
    kind: isGameVersionKind(value.kind) ? value.kind : kindFromType(type),
    release_time: String(value.release_time ?? ""),
    url: String(value.url ?? ""),
  };
}

/** 版本清单归一化（`ListGameVersions` 的载荷）。 */
export function normalizeGameManifest(raw: unknown): GameManifest {
  const value = (raw ?? {}) as { latest?: Partial<GameManifest["latest"]>; versions?: unknown };
  const versions = Array.isArray(value.versions) ? value.versions.map(normalizeGameVersion) : [];
  return {
    latest: {
      release: String(value.latest?.release ?? ""),
      snapshot: String(value.latest?.snapshot ?? ""),
    },
    versions,
  };
}

/** `install:progress` 的载荷。 */
export interface InstallProgress {
  version: string;
  /** manifest / version / client / libraries / natives / assets / done。 */
  stage: string;
  message: string;
  /** 当前阶段的已完成量；`total <= 0` 表示不确定。 */
  done: number;
  total: number;
  /** 本次安装累计下载字节。 */
  bytes_done: number;
  /** 已知的总字节；`0` 表示未知。 */
  bytes_total: number;
  /** 聚合下载速度（字节 / 秒）；后端大约每秒采样并主动推一次周期事件。 */
  speed: number;
}

/** `install:progress` 归一化：字段缺失 / 非数时补缺省值。 */
export function normalizeInstallProgress(raw: unknown): InstallProgress {
  const value = (raw ?? {}) as Partial<InstallProgress>;
  const number = (input: unknown): number => {
    const parsed = Number(input);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
  };
  return {
    version: String(value.version ?? ""),
    stage: String(value.stage ?? ""),
    message: String(value.message ?? ""),
    done: number(value.done),
    total: number(value.total),
    bytes_done: number(value.bytes_done),
    bytes_total: number(value.bytes_total),
    speed: number(value.speed),
  };
}

/** `install:done` 的载荷。 */
export interface InstallDone {
  version: string;
}

/** `install:error` 的载荷。 */
export interface InstallErrorEvent {
  version: string;
  error: string;
}

/** `install:canceled` 的载荷。 */
export interface InstallCanceled {
  version: string;
}

/** `launch:log` 的载荷：游戏进程输出的一行日志。 */
export interface LaunchLogEvent {
  instance_id: string;
  line: string;
}

/** `launch:done` 的载荷：一次启动的结果。 */
export interface LaunchDone {
  instance_id: string;
  exit_code: number;
  /** 进程是否成功启动（`false` 表示尚未进入游戏即退出）。 */
  launched: boolean;
  crashed: boolean;
  /** 用户主动结束进程（这种情况不算崩溃）。 */
  user_stopped: boolean;
  crash_report_path: string;
  crash_report: string;
  /** 崩溃原因（后端分析结果）；正常退出时为空串。 */
  reason: string;
}

/** `launch:error` 的载荷：启动过程中的错误。 */
export interface LaunchErrorEvent {
  instance_id: string;
  error: string;
}

/**
 * `launch:progress` 的载荷：启动前补全游戏文件的进度。
 *
 * 阶段取值与安装进度一致（`manifest` … `done`），只推送实际需要补全的阶段；
 * 文件完整时只推一条 `stage: "done"` 的「游戏文件完整」。
 */
export interface LaunchProgress {
  instance_id: string;
  stage: string;
  message: string;
  /** 当前阶段的已完成量；`total <= 0` 表示不确定。 */
  done: number;
  total: number;
  /** 本次补全累计下载字节。 */
  bytes_done: number;
  /** 已知的总字节；`0` 表示未知。 */
  bytes_total: number;
  /** 聚合下载速度（字节 / 秒）。 */
  speed: number;
}

/** `launch:progress` 归一化：字段缺失 / 非数时补缺省值。 */
export function normalizeLaunchProgress(raw: unknown): LaunchProgress {
  const value = (raw ?? {}) as Partial<LaunchProgress>;
  const number = (input: unknown): number => {
    const parsed = Number(input);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
  };
  return {
    instance_id: String(value.instance_id ?? ""),
    stage: String(value.stage ?? ""),
    message: String(value.message ?? ""),
    done: number(value.done),
    total: number(value.total),
    bytes_done: number(value.bytes_done),
    bytes_total: number(value.bytes_total),
    speed: number(value.speed),
  };
}

/** `launch:log` 归一化：字段缺失时补缺省值。 */
export function normalizeLaunchLog(raw: unknown): LaunchLogEvent {
  const value = (raw ?? {}) as Partial<LaunchLogEvent>;
  return {
    instance_id: String(value.instance_id ?? ""),
    line: String(value.line ?? ""),
  };
}

/** `launch:done` 归一化：字段缺失 / 非布尔时补缺省值。 */
export function normalizeLaunchDone(raw: unknown): LaunchDone {
  const value = (raw ?? {}) as Partial<LaunchDone>;
  const exitCode = Number(value.exit_code);
  return {
    instance_id: String(value.instance_id ?? ""),
    exit_code: Number.isFinite(exitCode) ? exitCode : 0,
    launched: value.launched === true,
    crashed: value.crashed === true,
    user_stopped: value.user_stopped === true,
    crash_report_path: String(value.crash_report_path ?? ""),
    crash_report: String(value.crash_report ?? ""),
    reason: String(value.reason ?? ""),
  };
}

/** `launch:error` 归一化。 */
export function normalizeLaunchError(raw: unknown): LaunchErrorEvent {
  const value = (raw ?? {}) as Partial<LaunchErrorEvent>;
  return {
    instance_id: String(value.instance_id ?? ""),
    error: String(value.error ?? ""),
  };
}

/** 一个下载任务的状态。 */
export type DownloadStatus = "pending" | "running" | "paused" | "completed" | "failed" | "canceled";

/** 多线程下载器里的一个任务（`download:update` 的载荷）。 */
export interface DownloadTask {
  id: string;
  url: string;
  /** 保存到本地的完整路径。 */
  destination: string;
  /** 文件名（界面上显示的那一行）。 */
  name: string;
  /** 任务类别，如 `custom`。 */
  kind: string;
  status: DownloadStatus;
  done: number;
  /** 总字节数；`<= 0` 表示总大小未知。 */
  total: number;
  error?: string;
  /** 创建时间（Unix 秒）。 */
  created_at: number;
}

/** 网络与更新通道设置。 */
export interface NetworkSettings {
  proxy_mode: ProxyMode;
  proxy_url: string | null;
  use_mirrors: boolean;
  /** 是否接收预发行版本（alpha / beta）。**默认关闭** —— 只收正式版。 */
  receive_prerelease_updates: boolean;
}

/** 启动器设置（持久化在 Go 侧）。 */
export interface Settings {
  /** 界面主题。固定为 `dark`，界面不提供切换入口，保存时始终写 `dark`。 */
  theme: ThemeMode;
  /** 启动器内是否使用自定义鼠标指针。**默认开启**。 */
  custom_cursor: boolean;
  /**
   * 背景标识：`random`（默认，从背景池随机）| `miyin`（CSS 渐变 + 立绘）| `custom`（自定义图片）
   * | 背景池里的具体项（`miyin-snow` / `miyin-mc` / `miyin-smile` /
   * `wallpaper-2015` / `wallpaper-2016` / `wallpaper-2021` / `melody-1`~`melody-4`）。
   */
  background: string;
  /** 自定义背景图片的本地路径（`background === "custom"` 时使用）。 */
  custom_background?: string;
  game_dir: string;
  java_path: string;
  max_memory_mb: number;
  /** 全局附加 JVM 参数（Go 侧是 `[]string`）。 */
  jvm_args: string[];
  /** 选中实例的 id；没选时为空串。 */
  selected_instance: string;
  /** 选中账号的 id；没选时为空串。 */
  selected_account: string;
  network: NetworkSettings;
  /** 多线程下载器设置。 */
  download: DownloadSettings;
}

/** 一个游戏实例。 */
export interface Instance {
  id: string;
  name: string;
  /** Minecraft 版本号（如 `1.20.1`）。 */
  version: string;
  /** 加载器：`vanilla` / `forge` / `neoforge` / `fabric` / `quilt` / `optifine` / `cleanroom` / `legacyfabric`。 */
  loader: string;
  path: string;
  /** 实例图标（图片 URL 或本地路径）；没有就退回加载器图标。 */
  icon?: string;
  /** 上次游玩时间，ISO 8601；可选。 */
  last_played?: string;
  /** 实例声明的 Java 主版本（`javaVersion.majorVersion`）；未知或缺省时为 `0`。 */
  java_major?: number;
}

/** 一个账号。 */
export interface Account {
  id: string;
  /** 账号类型：`offline` / `microsoft` / `authlib`。 */
  type: string;
  name: string;
  uuid: string;
  selected?: boolean;
}

/**
 * 前端看到的启动器接口（Wails 后端与演示后端的共同契约）。
 *
 * 页面只认这个接口，不认 `window.go`，也不认演示数据 —— 换后端不用改视图。
 */
export interface LauncherApi {
  /** `desktop` = 运行在 Wails 窗口内；`demo` = 纯浏览器 dev，使用演示数据。 */
  readonly mode: "desktop" | "demo";

  getVersion(): Promise<string>;
  checkUpdate(): Promise<UpdateCheck>;
  downloadUpdate(version: string): Promise<Staged>;
  applyUpdate(): Promise<void>;

  getSettings(): Promise<Settings>;
  saveSettings(settings: Settings): Promise<void>;

  /**
   * 打开文件选择框选择一张自定义背景。
   *
   * 后端会把图片复制进数据目录、把 `background` 设成 `custom` 并落盘，
   * 返回图片的 **data URL** 供前端显示；用户取消选择时返回空串。
   */
  pickCustomBackground(): Promise<string>;
  /** 读取已经保存的自定义背景（data URL）；未设置或文件丢失时返回空串。 */
  loadCustomBackground(): Promise<string>;

  listInstances(): Promise<Instance[]>;
  listAccounts(): Promise<Account[]>;
  addOfflineAccount(name: string): Promise<Account>;
  removeAccount(id: string): Promise<void>;
  selectAccount(id: string): Promise<void>;

  /** 可安装的原版游戏版本清单。 */
  listGameVersions(): Promise<GameManifest>;
  /** 开始安装某个版本：立即返回，后台执行，进度通过 `onInstallProgress` 推送。 */
  installVersion(versionId: string): Promise<void>;
  /** 取消正在进行的安装（会等安装 goroutine 收尾后返回）；没有任务时 reject。 */
  cancelInstall(): Promise<void>;

  /**
   * 启动实例。
   *
   * 同步 reject 只覆盖实例不存在 / 已在运行 / 未选账号这类快速校验；Java 缺失、
   * 文件补全失败等走异步的 `launch:error`，补全进度由 `onLaunchProgress` 推送。
   */
  launchInstance(instanceId: string): Promise<void>;
  /** 测试模式启动（游戏参数带 `--demo`）。 */
  testGame(instanceId: string): Promise<void>;
  /** 结束正在运行的实例进程；没有运行中的进程时 reject。 */
  stopLaunch(instanceId: string): Promise<void>;
  /** 生成启动脚本（弹保存对话框），返回保存路径；用户取消返回空串。 */
  generateLaunchScript(instanceId: string): Promise<string>;
  /** 取该实例当前会话的日志行缓冲（后挂载的日志窗口用它补齐早期日志）。 */
  getLaunchLog(instanceId: string): Promise<string[]>;

  /** 当前全部下载任务（多线程下载器）。 */
  listDownloads(): Promise<DownloadTask[]>;
  /** 打开保存对话框选择保存路径；用户取消返回空串。 */
  pickDownloadFile(defaultName: string): Promise<string>;
  /** 新建一个自定义链接下载任务。 */
  addCustomDownload(url: string, dest: string): Promise<DownloadTask>;
  pauseDownload(id: string): Promise<void>;
  resumeDownload(id: string): Promise<void>;
  redownloadDownload(id: string): Promise<void>;
  cancelDownload(id: string): Promise<void>;
  removeDownload(id: string): Promise<void>;

  /** 订阅更新日志；返回退订函数。 */
  onUpdateLog(handler: (message: string) => void): () => void;
  /** 订阅下载进度；返回退订函数。 */
  onUpdateProgress(handler: (progress: UpdateProgress) => void): () => void;
  /** 订阅游戏安装进度；返回退订函数。 */
  onInstallProgress(handler: (progress: InstallProgress) => void): () => void;
  /** 订阅游戏安装完成；返回退订函数。 */
  onInstallDone(handler: (event: InstallDone) => void): () => void;
  /** 订阅游戏安装失败；返回退订函数。 */
  onInstallError(handler: (event: InstallErrorEvent) => void): () => void;
  /** 订阅游戏安装已取消；返回退订函数。 */
  onInstallCanceled(handler: (event: InstallCanceled) => void): () => void;
  /** 订阅下载任务变化；返回退订函数。 */
  onDownloadUpdate(handler: (task: DownloadTask) => void): () => void;
  /** 订阅启动前补全游戏文件的进度；返回退订函数。 */
  onLaunchProgress(handler: (event: LaunchProgress) => void): () => void;
  /** 订阅游戏日志；返回退订函数。 */
  onLaunchLog(handler: (event: LaunchLogEvent) => void): () => void;
  /** 订阅游戏退出 / 崩溃；返回退订函数。 */
  onLaunchDone(handler: (event: LaunchDone) => void): () => void;
  /** 订阅启动失败；返回退订函数。 */
  onLaunchError(handler: (event: LaunchErrorEvent) => void): () => void;

  /** 窗口按钮（无边框窗口自己画标题栏）。演示模式下是空操作。 */
  windowMinimise(): void;
  windowToggleMaximise(): void;
  windowQuit(): void;
  windowIsMaximised(): boolean;
}

/** 设置的默认值（后端字段缺失时的兜底）。 */
export function defaultSettings(): Settings {
  return {
    theme: FIXED_THEME,
    custom_cursor: true,
    background: DEFAULT_BACKGROUND,
    custom_background: "",
    game_dir: "",
    java_path: "",
    max_memory_mb: 2048,
    jvm_args: [],
    selected_instance: "",
    selected_account: "",
    network: {
      proxy_mode: "auto",
      proxy_url: null,
      use_mirrors: true,
      receive_prerelease_updates: false,
    },
    download: { ...DEFAULT_DOWNLOAD_SETTINGS },
  };
}

/** 给后端回传的松散对象补齐缺省字段，避免 Go 侧字段缺失时界面异常。 */
export function normalizeSettings(raw: unknown): Settings {
  const base = defaultSettings();
  if (!raw || typeof raw !== "object") return base;
  const value = raw as Partial<Settings> & {
    network?: Partial<NetworkSettings>;
    download?: Partial<DownloadSettings>;
  };
  return {
    // 界面固定夜间：后端即使存了 light 也归一化为 dark
    theme: FIXED_THEME,
    custom_cursor: value.custom_cursor ?? base.custom_cursor,
    background: normalizeBackground(value.background),
    custom_background: value.custom_background ?? base.custom_background ?? "",
    game_dir: value.game_dir ?? base.game_dir,
    java_path: value.java_path ?? base.java_path,
    max_memory_mb: value.max_memory_mb ?? base.max_memory_mb,
    jvm_args: Array.isArray(value.jvm_args)
      ? value.jvm_args.filter((item): item is string => typeof item === "string")
      : base.jvm_args,
    selected_instance: value.selected_instance ?? base.selected_instance,
    selected_account: value.selected_account ?? base.selected_account,
    network: {
      proxy_mode: normalizeProxyMode(value.network?.proxy_mode),
      proxy_url: value.network?.proxy_url ?? null,
      use_mirrors: value.network?.use_mirrors ?? base.network.use_mirrors,
      receive_prerelease_updates:
        value.network?.receive_prerelease_updates ?? base.network.receive_prerelease_updates,
    },
    download: normalizeDownload(value.download),
  };
}

function normalizeProxyMode(mode: unknown): ProxyMode {
  return mode === "off" || mode === "manual" || mode === "auto" ? mode : "auto";
}

/**
 * 把「Java 虚拟机参数」输入框的文本拆成参数数组。
 *
 * 以空白分隔；双引号内的空白保留在同一个参数里（例如 `-Dname="My Game"`）。
 * 引号本身不进入结果，空串与只有空白的输入返回空数组。
 */
export function splitJvmArgs(text: string): string[] {
  const args: string[] = [];
  let current = "";
  let quoted = false;
  let started = false;
  for (const char of text) {
    if (char === '"') {
      quoted = !quoted;
      started = true;
      continue;
    }
    if (!quoted && /\s/.test(char)) {
      if (started) args.push(current);
      current = "";
      started = false;
      continue;
    }
    current += char;
    started = true;
  }
  if (started) args.push(current);
  return args;
}

/** 参数数组 → 输入框文本（`splitJvmArgs` 的逆操作，含空白的参数补上双引号）。 */
export function joinJvmArgs(args: string[]): string {
  return args
    .map((arg) => (/\s/.test(arg) ? '"' + arg.replaceAll('"', "") + '"' : arg))
    .join(" ");
}

/** 把一个可能缺失 / 非法的整数值收进 `[min, max]`；无法解析时使用缺省值。 */
function clampInt(value: unknown, fallback: number, min: number, max: number): number {
  const parsed = typeof value === "number" ? value : Number.parseInt(String(value ?? ""), 10);
  if (!Number.isFinite(parsed)) return fallback;
  return Math.min(max, Math.max(min, Math.round(parsed)));
}

/** 多线程下载器设置归一化：缺失走缺省值，越界钳制（与 Go 侧 `Normalize` 口径一致）。 */
export function normalizeDownload(raw: unknown): DownloadSettings {
  const value = (raw ?? {}) as Partial<DownloadSettings>;
  return {
    enabled: typeof value.enabled === "boolean" ? value.enabled : DEFAULT_DOWNLOAD_SETTINGS.enabled,
    threads: clampInt(
      value.threads,
      DEFAULT_DOWNLOAD_SETTINGS.threads,
      DOWNLOAD_THREADS_RANGE.min,
      DOWNLOAD_THREADS_RANGE.max,
    ),
    chunk_size: clampInt(
      value.chunk_size,
      DEFAULT_DOWNLOAD_SETTINGS.chunk_size,
      DOWNLOAD_CHUNK_RANGE.min,
      DOWNLOAD_CHUNK_RANGE.max,
    ),
    retries: clampInt(
      value.retries,
      DEFAULT_DOWNLOAD_SETTINGS.retries,
      DOWNLOAD_RETRIES_RANGE.min,
      DOWNLOAD_RETRIES_RANGE.max,
    ),
    game_filter: normalizeGameFilter(value.game_filter),
  };
}

/** `melody-<数字>`：Go 侧按前缀 + 纯数字放行，这里同样宽松。 */
const MELODY_ID = /^melody-\d+$/;

/**
 * 背景标识归一化：未知取值一律回退到默认的 `random`，
 * 与 Go 侧 `normalizeBackground` 的口径一致。
 */
export function normalizeBackground(id: unknown): string {
  if (typeof id !== "string") return DEFAULT_BACKGROUND;
  const value = id.trim().toLowerCase();
  if (BACKGROUND_IDS.includes(value) || MELODY_ID.test(value)) return value;
  return DEFAULT_BACKGROUND;
}
