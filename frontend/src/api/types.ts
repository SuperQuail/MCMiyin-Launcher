/**
 * 前端与 Go 后端（Wails 绑定 `window.go.main.App`）之间的数据类型。
 *
 * 字段名按 Go 侧的 json tag（**snake_case**）写死 —— 两边不是同一份 schema 文件，
 * 只能靠约定对齐；改名时两边一起改。
 */

/** 主题两档。界面**固定夜间**（`dark`），字段仍保留以对齐 Go 侧配置。 */
export type ThemeMode = "light" | "dark";

/** 界面固定使用的主题（不再有日/夜切换）。 */
export const FIXED_THEME: ThemeMode = "dark";

/** 背景标识：`random` —— 每次启动从背景池里随机挑一张。**默认值**。 */
export const BACKGROUND_RANDOM = "random";
/** 背景标识：`miyin` —— 纯 CSS 渐变 + 弥音立绘（不用图片文件）。 */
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
  /** 界面主题。**固定 `dark`**（界面没有切换入口，保存时也一直写 `dark`）。 */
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
  jvm_args: string;
  /** 选中实例的 id；没选时为空串。 */
  selected_instance: string;
  /** 选中账号的 id；没选时为空串。 */
  selected_account: string;
  network: NetworkSettings;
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
  /** `desktop` = 跑在 Wails 窗口里；`demo` = 纯浏览器 dev，用演示数据。 */
  readonly mode: "desktop" | "demo";

  getVersion(): Promise<string>;
  checkUpdate(): Promise<UpdateCheck>;
  downloadUpdate(version: string): Promise<Staged>;
  applyUpdate(): Promise<void>;

  getSettings(): Promise<Settings>;
  saveSettings(settings: Settings): Promise<void>;

  /**
   * 打开文件选择框挑一张自定义背景。
   *
   * 后端会把图片复制进数据目录、把 `background` 设成 `custom` 并落盘，
   * 然后把图片的 **data URL** 返回给前端直接显示；用户取消选择时返回空串。
   */
  pickCustomBackground(): Promise<string>;
  /** 读取已经保存的自定义背景（data URL）；没设置过或文件丢了返回空串。 */
  loadCustomBackground(): Promise<string>;

  listInstances(): Promise<Instance[]>;
  listAccounts(): Promise<Account[]>;
  addOfflineAccount(name: string): Promise<Account>;
  removeAccount(id: string): Promise<void>;
  selectAccount(id: string): Promise<void>;

  /** 订阅更新日志；返回退订函数。 */
  onUpdateLog(handler: (message: string) => void): () => void;
  /** 订阅下载进度；返回退订函数。 */
  onUpdateProgress(handler: (progress: UpdateProgress) => void): () => void;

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
    jvm_args: "",
    selected_instance: "",
    selected_account: "",
    network: {
      proxy_mode: "auto",
      proxy_url: null,
      use_mirrors: true,
      receive_prerelease_updates: false,
    },
  };
}

/** 给后端回传的松散对象补齐缺省字段（Go 侧字段没加全时界面不至于炸）。 */
export function normalizeSettings(raw: unknown): Settings {
  const base = defaultSettings();
  if (!raw || typeof raw !== "object") return base;
  const value = raw as Partial<Settings> & { network?: Partial<NetworkSettings> };
  return {
    // 界面固定夜间：后端哪怕存了 light 也拉回 dark
    theme: FIXED_THEME,
    custom_cursor: value.custom_cursor ?? base.custom_cursor,
    background: normalizeBackground(value.background),
    custom_background: value.custom_background ?? base.custom_background ?? "",
    game_dir: value.game_dir ?? base.game_dir,
    java_path: value.java_path ?? base.java_path,
    max_memory_mb: value.max_memory_mb ?? base.max_memory_mb,
    jvm_args: value.jvm_args ?? base.jvm_args,
    selected_instance: value.selected_instance ?? base.selected_instance,
    selected_account: value.selected_account ?? base.selected_account,
    network: {
      proxy_mode: normalizeProxyMode(value.network?.proxy_mode),
      proxy_url: value.network?.proxy_url ?? null,
      use_mirrors: value.network?.use_mirrors ?? base.network.use_mirrors,
      receive_prerelease_updates:
        value.network?.receive_prerelease_updates ?? base.network.receive_prerelease_updates,
    },
  };
}

function normalizeProxyMode(mode: unknown): ProxyMode {
  return mode === "off" || mode === "manual" || mode === "auto" ? mode : "auto";
}

/** `melody-<数字>`：Go 侧按前缀 + 纯数字放行，这里同样宽松。 */
const MELODY_ID = /^melody-\d+$/;

/**
 * 背景标识归一化：认不出来的值（旧版的 `backdrop`、手改坏的值等）一律回退到
 * **默认的 `random`** —— 与 Go 侧 `normalizeBackground` 的口径一致。
 */
export function normalizeBackground(id: unknown): string {
  if (typeof id !== "string") return DEFAULT_BACKGROUND;
  const value = id.trim().toLowerCase();
  if (BACKGROUND_IDS.includes(value) || MELODY_ID.test(value)) return value;
  return DEFAULT_BACKGROUND;
}
