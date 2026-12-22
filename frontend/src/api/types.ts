/**
 * 前端与 Go 后端（Wails 绑定 `window.go.main.App`）之间的数据类型。
 *
 * 字段名按 Go 侧的 json tag（**snake_case**）写死 —— 两边不是同一份 schema 文件，
 * 只能靠约定对齐；改名时两边一起改。
 */

/** 主题两档。 */
export type ThemeMode = "light" | "dark";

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
  theme: ThemeMode;
  /** 启动器内是否使用自定义鼠标指针。**默认开启**。 */
  custom_cursor: boolean;
  /** 背景标识（`backdrop` 或壁纸文件名）。 */
  background: string;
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
    theme: "dark",
    custom_cursor: true,
    background: "backdrop",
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
    theme: value.theme === "light" ? "light" : "dark",
    custom_cursor: value.custom_cursor ?? base.custom_cursor,
    background: value.background ?? base.background,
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
