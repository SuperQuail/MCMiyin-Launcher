/**
 * 前端与 Go 后端（Wails 绑定 `window.go.main.App`）之间的数据类型。
 *
 * 字段名按 Go 侧的 json tag（**snake_case**）写死 —— 两边不是同一份 schema 文件，
 * 只能靠约定对齐；改名时两边一起改。
 */

import { t, type MessageKey } from "../i18n";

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

/** 弹窗背景不透明度的允许范围（百分比，与 Go 侧一致）。 */
export const DIALOG_OPACITY_RANGE = { min: 50, max: 100 } as const;

/** 弹窗背景不透明度的默认值（百分比，与 Go 侧一致）。 */
export const DEFAULT_DIALOG_OPACITY = 80;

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

/** 界面语言的取值（与 Go 侧 `config.Settings.Language` 一致）。 */
export type Language = "zh-CN" | "en-US";

/** 界面语言的选项（下拉框用）。 */
export const LANGUAGE_OPTIONS: { value: Language; label: string }[] = [
  { value: "zh-CN", label: "简体中文" },
  { value: "en-US", label: "English" },
];

/** 界面语言的正规取值；未知取值回退到简体中文。 */
export function normalizeLanguage(raw: unknown): Language {
  return raw === "en-US" ? "en-US" : "zh-CN";
}

/** 进程优先级（对齐 HMCL `ProcessPriority` 的常用四档）。 */
export type ProcessPriority = "normal" | "below_normal" | "low" | "high";

/** 进程优先级的选项与说明（文案取自 HMCL `settings.advanced.process_priority.*`）。 */
export function processPriorityOptions(): { value: ProcessPriority; label: string; hint: string }[] {
  const keys: { value: ProcessPriority; label: MessageKey; hint: MessageKey }[] = [
    { value: "normal", label: "api.processPriority.normal.label", hint: "api.processPriority.normal.hint" },
    {
      value: "below_normal",
      label: "api.processPriority.below_normal.label",
      hint: "api.processPriority.below_normal.hint",
    },
    { value: "low", label: "api.processPriority.low.label", hint: "api.processPriority.low.hint" },
    { value: "high", label: "api.processPriority.high.label", hint: "api.processPriority.high.hint" },
  ];
  return keys.map((item) => ({ value: item.value, label: t(item.label), hint: t(item.hint) }));
}

/** `settings.launch` 的数值范围（与 Go 侧 `internal/config/settings.go` 一致）。 */
export const LAUNCH_MIN_MEMORY_RANGE = { min: 128, max: 65536 } as const;
export const LAUNCH_METASPACE_RANGE = { min: 16, max: 4096 } as const;

/** 全局启动设置（对应 `settings.json` 的 `launch` 段）。 */
export interface LaunchSettings {
  /** 是否追加 JVM 调优参数（G1GC、JIT 等）。**默认开启**。 */
  tuning: boolean;
  /** 初始内存下限（`-Xms`，MB）；`0` 表示不设置。 */
  min_memory_mb: number;
  /** 元空间大小（MB）；`0` 表示不设置。 */
  metaspace_mb: number;
  /** 启动前执行的命令；空串表示不执行。 */
  pre_command: string;
  /** 游戏退出后执行的命令；空串表示不执行。 */
  post_command: string;
  /** 进程优先级。 */
  process_priority: ProcessPriority;
  /** Windows 上优先使用 javaw.exe 启动。**默认开启**。 */
  use_javaw: boolean;
}

/** 启动设置的默认值（与 Go 侧一致）。 */
export function defaultLaunchSettings(): LaunchSettings {
  return {
    tuning: true,
    min_memory_mb: 0,
    metaspace_mb: 0,
    pre_command: "",
    post_command: "",
    process_priority: "normal",
    use_javaw: true,
  };
}

/** 非负整数（越界或非法按 0 处理）。 */
function nonNegativeInt(raw: unknown): number {
  const parsed = Number(raw);
  return Number.isFinite(parsed) && parsed > 0 ? Math.round(parsed) : 0;
}

/** 进程优先级归一化：未知取值回退到 `normal`。 */
export function normalizeProcessPriority(raw: unknown): ProcessPriority {
  return raw === "below_normal" || raw === "low" || raw === "high" ? raw : "normal";
}

/** 启动设置归一化：缺失字段走缺省值。 */
export function normalizeLaunchSettings(raw: unknown): LaunchSettings {
  const base = defaultLaunchSettings();
  const value = (raw ?? {}) as Partial<LaunchSettings>;
  return {
    tuning: typeof value.tuning === "boolean" ? value.tuning : base.tuning,
    min_memory_mb: nonNegativeInt(value.min_memory_mb),
    metaspace_mb: nonNegativeInt(value.metaspace_mb),
    pre_command: String(value.pre_command ?? ""),
    post_command: String(value.post_command ?? ""),
    process_priority: normalizeProcessPriority(value.process_priority),
    use_javaw: typeof value.use_javaw === "boolean" ? value.use_javaw : base.use_javaw,
  };
}

/** Java 运行时的来源：自动探测 / 启动器下载 / 用户手动添加。 */
export type JavaSource = "detected" | "downloaded" | "custom";

/** Java 来源的显示名。 */
export function javaSourceLabel(source: JavaSource): string {
  const keys: Record<JavaSource, MessageKey> = {
    detected: "api.java.source.detected",
    downloaded: "api.java.source.downloaded",
    custom: "api.java.source.custom",
  };
  return t(keys[source]);
}

/** 一个可用的 Java 运行时（`ListJavaRuntimes` 的条目）。 */
export interface JavaRuntime {
  /** java 可执行文件的绝对路径。 */
  path: string;
  version: string;
  major: number;
  vendor: string;
  arch: string;
  source: JavaSource;
  /** 用于展示的简短描述，如 `Java 17（17.0.11）`。 */
  label: string;
}

/** Java 运行时来源归一化。 */
function normalizeJavaSource(raw: unknown): JavaSource {
  return raw === "downloaded" || raw === "custom" ? raw : "detected";
}

/** Java 运行时列表归一化。 */
export function normalizeJavaRuntimes(raw: unknown): JavaRuntime[] {
  if (!Array.isArray(raw)) return [];
  return raw
    .map((item) => {
      const value = (item ?? {}) as Partial<JavaRuntime>;
      const label = String(value.label ?? "");
      const version = String(value.version ?? "");
      return {
        path: String(value.path ?? ""),
        version,
        major: nonNegativeInt(value.major),
        vendor: String(value.vendor ?? ""),
        arch: String(value.arch ?? ""),
        source: normalizeJavaSource(value.source),
        label: label || (version ? "Java " + version : ""),
      };
    })
    .filter((item) => item.path !== "");
}

/** 物理内存信息（`GetSystemMemory` 的结果，版本设置的内存条与自动分配使用）。 */
export interface SystemMemory {
  /** 物理内存总量（字节）。 */
  total_bytes: number;
  /** 可用内存（字节）；`-1` 表示未知。 */
  available_bytes: number;
  /** 已用内存（字节）；未知时为 0。 */
  used_bytes: number;
  /** 64 位自动分配建议（MiB）；无法计算时为 0。 */
  auto_allocate_mb: number;
}

/** 内存信息归一化：数字字段缺失或非法时补 0，`available_bytes` 缺省按未知（-1）处理。 */
export function normalizeSystemMemory(raw: unknown): SystemMemory {
  const value = (raw ?? {}) as Partial<SystemMemory>;
  const number = (input: unknown, fallback: number): number => {
    if (input === undefined || input === null || input === "") return fallback;
    const parsed = Number(input);
    return Number.isFinite(parsed) ? Math.round(parsed) : fallback;
  };
  return {
    total_bytes: Math.max(0, number(value.total_bytes, 0)),
    available_bytes: number(value.available_bytes, -1),
    used_bytes: Math.max(0, number(value.used_bytes, 0)),
    auto_allocate_mb: Math.max(0, number(value.auto_allocate_mb, 0)),
  };
}

/** 自动下载 Java 的镜像类型。 */
export type JavaImageType = "jre" | "jdk";

/** Java 镜像类型的选项。 */
export const JAVA_IMAGE_OPTIONS: { value: JavaImageType; label: string }[] = [
  { value: "jre", label: "JRE" },
  { value: "jdk", label: "JDK" },
];

/** 可自动下载的 Java 主版本范围（与 Go 侧 `java.MinManagedMajor` / `MaxManagedMajor` 一致）。 */
export const JAVA_MAJOR_RANGE = { min: 8, max: 30 } as const;

/** `InstallJava` 的请求体。 */
export interface JavaInstallRequest {
  major: number;
  image_type?: JavaImageType;
}

/** 自动下载 Java 的阶段取值与显示名。 */
export function javaPhaseLabel(phase: string): string {
  const keys: Record<string, MessageKey> = {
    query: "api.java.phase.query",
    download: "api.java.phase.download",
    extract: "api.java.phase.extract",
    verify: "api.java.phase.verify",
  };
  return keys[phase] ? t(keys[phase]) : t("api.java.phase.download");
}

/** `java:progress` 的载荷。 */
export interface JavaProgress {
  major: number;
  /** `query` / `download` / `extract` / `verify`。 */
  phase: string;
  done: number;
  /** `<= 0` 表示不确定。 */
  total: number;
  message: string;
}

/** `java:progress` 归一化。 */
export function normalizeJavaProgress(raw: unknown): JavaProgress {
  const value = (raw ?? {}) as Partial<JavaProgress>;
  return {
    major: nonNegativeInt(value.major),
    phase: String(value.phase ?? ""),
    done: nonNegativeInt(value.done),
    total: nonNegativeInt(value.total),
    message: String(value.message ?? ""),
  };
}

/** `java:done` 的载荷。 */
export interface JavaDone {
  major: number;
  runtime: JavaRuntime;
}

/** `java:done` 归一化。 */
export function normalizeJavaDone(raw: unknown): JavaDone {
  const value = (raw ?? {}) as { major?: unknown; runtime?: unknown };
  const list = normalizeJavaRuntimes([value.runtime]);
  return {
    major: nonNegativeInt(value.major),
    runtime: list[0] ?? {
      path: "",
      version: "",
      major: nonNegativeInt(value.major),
      vendor: "",
      arch: "",
      source: "downloaded",
      label: "",
    },
  };
}

/** `java:error` 的载荷。 */
export interface JavaErrorEvent {
  major: number;
  error: string;
}

/** `java:error` 归一化。 */
export function normalizeJavaError(raw: unknown): JavaErrorEvent {
  const value = (raw ?? {}) as Partial<JavaErrorEvent>;
  return {
    major: nonNegativeInt(value.major),
    error: String(value.error ?? ""),
  };
}

/** 一个存档备份（`ListWorldBackups` 的条目）。 */
export interface WorldBackup {
  /** 备份文件的完整路径（恢复 / 删除都用它）。 */
  path: string;
  /** 被备份的存档目录名。 */
  world: string;
  size: number;
  /** 创建时间，ISO 8601。 */
  created: string;
}

/** 存档备份列表归一化。 */
export function normalizeWorldBackups(raw: unknown): WorldBackup[] {
  if (!Array.isArray(raw)) return [];
  return raw
    .map((item) => {
      const value = (item ?? {}) as Partial<WorldBackup>;
      return {
        path: String(value.path ?? ""),
        world: String(value.world ?? ""),
        size: nonNegativeInt(value.size),
        created: String(value.created ?? ""),
      };
    })
    .filter((item) => item.path !== "");
}

/** 实例服务器列表（`servers.dat`）里的一台服务器。 */
export interface InstanceServer {
  /** 服务器名称（展示名）。 */
  name: string;
  /** 服务器地址（`主机` 或 `主机:端口`）。 */
  address: string;
  /** 服务器图标（base64 的 PNG 数据）；没有图标时缺省。 */
  icon?: string;
  /** 是否接受服务器资源包。 */
  accept_textures: boolean;
}

/** 服务器列表归一化：缺字段补默认值，地址为空的条目丢弃。 */
export function normalizeInstanceServers(raw: unknown): InstanceServer[] {
  if (!Array.isArray(raw)) return [];
  const list: InstanceServer[] = [];
  for (const item of raw) {
    const value = (item ?? {}) as Partial<InstanceServer>;
    const address = String(value.address ?? "").trim();
    if (!address) continue;
    const icon = String(value.icon ?? "").trim();
    list.push({
      name: String(value.name ?? "").trim() || address,
      address,
      icon: icon === "" ? undefined : icon,
      accept_textures: value.accept_textures === true,
    });
  }
  return list;
}

/** NBT 文件的分类。 */
export type NBTFileKind = "world" | "player" | "server";

/** NBT 文件分类的显示名。 */
export function nbtKindLabel(kind: string): string {
  const keys: Record<string, MessageKey> = {
    world: "api.nbt.kind.world",
    player: "api.nbt.kind.player",
    server: "api.nbt.kind.server",
  };
  return keys[kind] ? t(keys[kind]) : kind;
}

/** 实例工作目录里的一个 NBT 文件（`ListNBTFiles` 的条目）。 */
export interface NBTFileEntry {
  /** 相对实例工作目录的路径（以 `/` 分隔）。 */
  path: string;
  name: string;
  kind: string;
  size: number;
  /** 最后修改时间，ISO 8601。 */
  modified: string;
}

/** NBT 文件列表归一化。 */
export function normalizeNBTFiles(raw: unknown): NBTFileEntry[] {
  if (!Array.isArray(raw)) return [];
  return raw
    .map((item) => {
      const value = (item ?? {}) as Partial<NBTFileEntry>;
      const path = String(value.path ?? "");
      return {
        path,
        name: String(value.name ?? path),
        kind: String(value.kind ?? "world"),
        size: nonNegativeInt(value.size),
        modified: String(value.modified ?? ""),
      };
    })
    .filter((item) => item.path !== "");
}

/**
 * NBT 标签树的一个节点（`ReadNBTFile` / `WriteNBTFile` 的形态）。
 *
 * 标量与数组把值放在 `value`（数字是十进制文本、数组是逗号分隔的整数），
 * compound 与 list 的子项在 `children`（list 的子项 `name` 为空，`element_type`
 * 标明元素类型）。
 */
export interface NBTNode {
  name: string;
  /** `compound` / `list` / `string` / `byte` / `short` / `int` / `long` / `float` / `double` / `byte_array` / `int_array` / `long_array`。 */
  type: string;
  value?: string;
  children?: NBTNode[];
  element_type?: string;
}

/** NBT 节点归一化：递归补齐子项，缺省值与原样保持一致。 */
export function normalizeNBTNode(raw: unknown): NBTNode {
  const value = (raw ?? {}) as Partial<NBTNode>;
  const node: NBTNode = {
    name: String(value.name ?? ""),
    type: String(value.type ?? "compound"),
  };
  if (value.value !== undefined) node.value = String(value.value);
  if (value.element_type !== undefined) node.element_type = String(value.element_type);
  if (Array.isArray(value.children)) node.children = value.children.map(normalizeNBTNode);
  return node;
}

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

/** 可安装的加载器种类（`ListLoaders` 的 `kind` 与 `InstallGameRequest.loader`）。 */
export type LoaderKind =
  | "vanilla"
  | "fabric"
  | "quilt"
  | "legacyfabric"
  | "forge"
  | "neoforge"
  | "optifine";

/** `ListLoaders` 的一个条目：某加载器对指定游戏版本可用的版本列表。 */
export interface LoaderOption {
  kind: string;
  /** 该加载器是否支持这个游戏版本；不可用的不进入安装向导的下拉选项。 */
  available: boolean;
  /** 加载器版本号，最新在前。 */
  versions: string[];
}

/** 加载器选项归一化：字段缺失时补缺省值。 */
export function normalizeLoaderOption(raw: unknown): LoaderOption {
  const value = (raw ?? {}) as Partial<LoaderOption>;
  return {
    kind: String(value.kind ?? ""),
    available: value.available === true,
    versions: Array.isArray(value.versions)
      ? value.versions.map((item) => String(item ?? "")).filter(Boolean)
      : [],
  };
}

/** 加载器选项列表归一化。 */
export function normalizeLoaders(raw: unknown): LoaderOption[] {
  return Array.isArray(raw) ? raw.map(normalizeLoaderOption).filter((item) => item.kind !== "") : [];
}

/** `InstallGame` 的请求体：版本 + 加载器 + 加载器版本 + 实例名称。 */
export interface InstallGameRequest {
  version: string;
  /** `vanilla` 表示只装原版。 */
  loader: string;
  /** 加载器版本号；`vanilla` 时不传。 */
  loader_version?: string;
  /** 实例名称（同时是实例目录名）；不传时由后端按版本与加载器生成。 */
  instance_name?: string;
  /** 与主加载器一起安装的 OptiFine 版本；空串表示不安装。 */
  optifine_version?: string;
}

/** 实例里已安装的一个加载器。 */
export interface InstalledLoader {
  kind: string;
  version: string;
  /** 识别出该加载器的版本 id（可选）。 */
  id?: string;
}

/** 快速进入的类型（对齐 HMCL `settings.game.quick_play.*`）。 */
export type QuickPlayType = "" | "singleplayer" | "multiplayer";

/** 快速进入类型的选项。 */
export function quickPlayOptions(): { value: QuickPlayType; label: string }[] {
  return [
    { value: "", label: t("api.quickPlay.none") },
    { value: "singleplayer", label: t("api.quickPlay.singleplayer") },
    { value: "multiplayer", label: t("api.quickPlay.multiplayer") },
  ];
}

/** 实例独立设置（`GetInstanceSettings` / `SaveInstanceSettings`）。 */
export interface InstanceSettings {
  /** Java 路径；空串表示沿用全局设置。 */
  java_path: string;
  /** 最大内存（MB）；`0` 表示沿用全局设置。 */
  max_memory_mb: number;
  /**
   * 内存分配方式：`null` 表示沿用旧语义（`max_memory_mb > 0` 手动，否则沿用全局），
   * `true` 表示自动分配，`false` 表示手动使用 `max_memory_mb`。
   */
  auto_memory?: boolean | null;
  /** 附加 JVM 参数；`null` 表示沿用全局设置，`[]` 表示显式清空。 */
  jvm_args: string[] | null;
  /** 附加游戏参数；`null` 表示沿用全局设置，`[]` 表示显式清空。 */
  game_args: string[] | null;
  /** 游戏窗口宽度；`0` 表示使用默认值。 */
  window_width: number;
  window_height: number;
  /** 版本隔离：启用后存档与模组使用实例目录。**默认开启**。 */
  version_isolation: boolean;
  /** 快速进入类型：空串表示不启用。 */
  quick_play_type: QuickPlayType;
  /** 快速进入目标：存档目录名（单人）或 `主机:端口`（多人）。 */
  quick_play_target: string;
}

/** 实例独立设置的默认值（与 Go 侧一致）。 */
export const DEFAULT_INSTANCE_SETTINGS: InstanceSettings = {
  java_path: "",
  max_memory_mb: 0,
  auto_memory: null,
  jvm_args: null,
  game_args: null,
  window_width: 0,
  window_height: 0,
  version_isolation: true,
  quick_play_type: "",
  quick_play_target: "",
};

/** 快速进入类型归一化：未知取值回退到不启用。 */
export function normalizeQuickPlayType(raw: unknown): QuickPlayType {
  return raw === "singleplayer" || raw === "multiplayer" ? raw : "";
}

/** 字符串数组或 `null`（`null` 与空数组含义不同，需要区分）。 */
function normalizeNullableArgs(raw: unknown): string[] | null {
  if (!Array.isArray(raw)) return null;
  return raw.filter((item): item is string => typeof item === "string");
}

/** 实例独立设置归一化。 */
export function normalizeInstanceSettings(raw: unknown): InstanceSettings {
  const value = (raw ?? {}) as Partial<InstanceSettings>;
  return {
    java_path: String(value.java_path ?? ""),
    max_memory_mb: nonNegativeInt(value.max_memory_mb),
    auto_memory: typeof value.auto_memory === "boolean" ? value.auto_memory : null,
    jvm_args: normalizeNullableArgs(value.jvm_args),
    game_args: normalizeNullableArgs(value.game_args),
    window_width: nonNegativeInt(value.window_width),
    window_height: nonNegativeInt(value.window_height),
    version_isolation:
      typeof value.version_isolation === "boolean"
        ? value.version_isolation
        : DEFAULT_INSTANCE_SETTINGS.version_isolation,
    quick_play_type: normalizeQuickPlayType(value.quick_play_type),
    quick_play_target: String(value.quick_play_target ?? ""),
  };
}

/** `GetInstanceDetail` 的结果。 */
export interface InstanceDetail {
  instance: Instance;
  /** 版本描述文件要求的 Java 主版本（0 表示未写明）。 */
  java_major: number;
  /** 按游戏版本号推断的 Java 主版本（0 表示无法推断）。 */
  java_requirement_major: number;
  settings: InstanceSettings;
  loaders: InstalledLoader[];
  /** 各类内容的数量（键与 `InstanceContent` 的字段同名）。 */
  content_counts: Record<string, number>;
  /** 实例目录占用的字节数。 */
  size_bytes: number;
}

/** 实例详情归一化：`instance` 缺失时补一份空实例，其余字段给缺省值。 */
export function normalizeInstanceDetail(raw: unknown): InstanceDetail {
  const value = (raw ?? {}) as Partial<InstanceDetail>;
  const instance = (value.instance ?? {}) as Partial<Instance>;
  const counts = (value.content_counts ?? {}) as Record<string, unknown>;
  const contentCounts: Record<string, number> = {};
  for (const [key, item] of Object.entries(counts)) {
    const parsed = Number(item);
    if (Number.isFinite(parsed) && parsed >= 0) contentCounts[key] = Math.round(parsed);
  }
  return {
    instance: {
      id: String(instance.id ?? ""),
      name: String(instance.name ?? ""),
      version: String(instance.version ?? ""),
      loader: String(instance.loader ?? ""),
      path: String(instance.path ?? ""),
      icon: instance.icon,
      last_played: instance.last_played,
      java_major: instance.java_major,
      optifine: instance.optifine ? String(instance.optifine) : undefined,
      loader_version: instance.loader_version ? String(instance.loader_version) : undefined,
      modpack: instance.modpack === true ? true : undefined,
    },
    java_major: nonNegativeInt(value.java_major),
    java_requirement_major: nonNegativeInt(value.java_requirement_major),
    settings: normalizeInstanceSettings(value.settings),
    loaders: Array.isArray(value.loaders)
      ? value.loaders.map((item) => ({
          kind: String((item as Partial<InstalledLoader>)?.kind ?? ""),
          version: String((item as Partial<InstalledLoader>)?.version ?? ""),
          id: (item as Partial<InstalledLoader>)?.id
            ? String((item as Partial<InstalledLoader>)?.id)
            : undefined,
        }))
      : [],
    content_counts: contentCounts,
    size_bytes: nonNegativeInt(value.size_bytes),
  };
}

/** 实例内容里的一个条目（模组 / 资源包 / 世界 / 截图 / 服务器）。 */
export interface ContentItem {
  /** 显示名。 */
  name: string;
  /** 磁盘上的文件名（启用 / 禁用 / 删除都用它）。 */
  file_name: string;
  /** 去掉扩展名后的名字。 */
  base_name: string;
  /** 是否启用（模组 / 资源包 / 光影包）。 */
  enabled: boolean;
  /** 字节数。 */
  size: number;
  /** 修改时间（ISO 8601）。 */
  modified: string;
  /** 补充信息（模组的版本与加载器、服务器地址等）。 */
  extra: string;
}

/** `ListInstanceContent` 的结果。 */
export interface InstanceContent {
  mods: ContentItem[];
  resource_packs: ContentItem[];
  shader_packs: ContentItem[];
  worlds: ContentItem[];
  screenshots: ContentItem[];
  servers: ContentItem[];
}

/** 可启用 / 禁用或删除的内容种类（与后端 `kind` 参数一致）。 */
export type ContentKind = "mods" | "resourcepacks" | "shaderpacks" | "screenshots" | "worlds";

/** 时间字段归一化：数字按 Unix 秒或毫秒转成 ISO，字符串原样保留。 */
function normalizeTime(raw: unknown): string {
  if (typeof raw === "number" && Number.isFinite(raw) && raw > 0) {
    const ms = raw < 1e12 ? raw * 1000 : raw;
    return new Date(ms).toISOString();
  }
  return String(raw ?? "");
}

function normalizeContentItem(raw: unknown): ContentItem {
  const value = (raw ?? {}) as Partial<ContentItem>;
  const fileName = String(value.file_name ?? "");
  return {
    name: String(value.name ?? fileName),
    file_name: fileName,
    base_name: String(value.base_name ?? ""),
    enabled: value.enabled === true,
    size: nonNegativeInt(value.size),
    modified: normalizeTime(value.modified),
    extra: String(value.extra ?? ""),
  };
}

function normalizeContentList(raw: unknown): ContentItem[] {
  return Array.isArray(raw) ? raw.map(normalizeContentItem) : [];
}

/** 实例内容归一化：缺失的分类给空列表。 */
export function normalizeInstanceContent(raw: unknown): InstanceContent {
  const value = (raw ?? {}) as Partial<InstanceContent>;
  return {
    mods: normalizeContentList(value.mods),
    resource_packs: normalizeContentList(value.resource_packs),
    shader_packs: normalizeContentList(value.shader_packs),
    worlds: normalizeContentList(value.worlds),
    screenshots: normalizeContentList(value.screenshots),
    servers: normalizeContentList(value.servers),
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

/** 下载缓存目录的信息（`GetDownloadCacheInfo` 的结果）。 */
export interface DownloadCacheInfo {
  /** 缓存目录的绝对路径。 */
  dir: string;
  size_bytes: number;
  files: number;
}

/** 下载缓存信息归一化：缺失字段补 0。 */
export function normalizeDownloadCacheInfo(raw: unknown): DownloadCacheInfo {
  const value = (raw ?? {}) as Partial<DownloadCacheInfo>;
  return {
    dir: String(value.dir ?? ""),
    size_bytes: nonNegativeInt(value.size_bytes),
    files: nonNegativeInt(value.files),
  };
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
  /** 界面语言。 */
  language: Language;
  /** 全局启动设置（调优、内存上下限、前后置命令、优先级、javaw）。 */
  launch: LaunchSettings;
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
  /** 弹窗背景的不透明度，百分比 50–100。**默认 80**。 */
  dialog_opacity: number;
  game_dir: string;
  java_path: string;
  max_memory_mb: number;
  /** 全局内存是否按设备可用内存自动分配；`false` 时使用 `max_memory_mb`。 */
  auto_memory: boolean;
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
  /**
   * 实例自定义图标的标记（后端为 `icon.png` 时才有值），不能直接当图片地址用。
   *
   * 图片内容由 `getInstanceIcon` 返回 data URI；没有自定义图标时退回加载器图标。
   */
  icon?: string;
  /** 上次游玩时间，ISO 8601；可选。 */
  last_played?: string;
  /** 实例声明的 Java 主版本（`javaVersion.majorVersion`）；未知或缺省时为 `0`。 */
  java_major?: number;
  /** 与主加载器同时安装的 OptiFine 版本；可选，只用于展示。 */
  optifine?: string;
  /** 主加载器的版本号（如 Forge 的 `47.2.0`）；后端未给出时缺省。 */
  loader_version?: string;
  /** 该实例是否由整合包导入生成；「更新整合包」只对这类实例可用。 */
  modpack?: boolean;
}

/** 一个账号。 */
export interface Account {
  id: string;
  /** 账号类型：`offline` / `microsoft` / `authlib`。 */
  type: string;
  name: string;
  uuid: string;
  selected?: boolean;
  /** 微软 / 外置账号的访问令牌；仅后端使用，界面不展示。 */
  access_token?: string;
  refresh_token?: string;
  /** 访问令牌的过期时间（Unix 秒）。 */
  expires_at?: number;
  /** 外置登录使用的认证服务器地址。 */
  auth_server?: string;
  /** 微软登录使用的设备标识。 */
  client_token?: string;
  /** 登录时使用的用户名（与外置登录选中的角色名可能不同）；仅后端使用。 */
  login_name?: string;
  /** 认证服务器返回的角色属性（如 textures）；仅后端使用。 */
  user_properties?: Record<string, string>;
}

/** 微软登录流程：`browser` 在系统浏览器完成授权，`device` 用二维码与用户码。 */
export type MicrosoftLoginFlow = "browser" | "device";

/** 一次微软登录会话（`StartMicrosoftLogin` 的结果）。 */
export interface MicrosoftLogin {
  /** 本次会话使用的流程。 */
  flow: MicrosoftLoginFlow;
  /** 授权页地址（`browser`）或验证页地址（`device`）。 */
  url: string;
  /** 用户在验证页填写的用户码（`device`）。 */
  user_code?: string;
  /** 验证页地址（`device`）。 */
  verification_uri?: string;
  /** 二维码内容（`device`）。 */
  qr_data?: string;
  /** 会话有效期（秒，`device`）。 */
  expires_in?: number;
  /** 后端轮询间隔（秒，`device`）。 */
  interval?: number;
}

/** 微软登录会话归一化。 */
export function normalizeMicrosoftLogin(raw: unknown): MicrosoftLogin {
  const value = (raw ?? {}) as Partial<MicrosoftLogin>;
  const number = (input: unknown): number | undefined => {
    const parsed = Number(input);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
  };
  const text = (input: unknown): string | undefined => {
    const result = String(input ?? "");
    return result === "" ? undefined : result;
  };
  const verificationUri = text(value.verification_uri);
  return {
    flow: value.flow === "device" ? "device" : "browser",
    url: String(value.url ?? verificationUri ?? ""),
    user_code: text(value.user_code),
    verification_uri: verificationUri,
    qr_data: text(value.qr_data),
    expires_in: number(value.expires_in),
    interval: number(value.interval),
  };
}

/** `auth:microsoft-progress` 的阶段：授权已完成，后端正在换取账号。 */
export type MicrosoftLoginStage = "device-authorized" | "browser-authorized";

/** `auth:microsoft-progress` 的载荷：登录流程的中间进度。 */
export interface MicrosoftLoginProgress {
  flow: MicrosoftLoginFlow;
  /** 未知阶段归一化为空串。 */
  stage: MicrosoftLoginStage | "";
}

/** 微软登录进度归一化。 */
export function normalizeMicrosoftLoginProgress(raw: unknown): MicrosoftLoginProgress {
  const value = (raw ?? {}) as { flow?: unknown; stage?: unknown };
  const stage = value.stage === "device-authorized" || value.stage === "browser-authorized" ? value.stage : "";
  return {
    flow: value.flow === "device" ? "device" : "browser",
    stage,
  };
}

/** `auth:microsoft-login` 的载荷：一次微软登录的最终结果。 */
export interface MicrosoftLoginEvent {
  ok: boolean;
  /** 登录成功时后端已经保存并选中的账号。 */
  account: Account | null;
  error: string;
}

/** 微软登录结果归一化。 */
export function normalizeMicrosoftLoginEvent(raw: unknown): MicrosoftLoginEvent {
  const value = (raw ?? {}) as { ok?: unknown; account?: unknown; error?: unknown };
  return {
    ok: value.ok === true,
    account: normalizeAccountValue(value.account, "microsoft"),
    error: String(value.error ?? ""),
  };
}

/** 一个外置登录认证服务器（`ListAuthServers` 的条目）。 */
export interface AuthServer {
  url: string;
  name: string;
  register_url: string;
}

/** 认证服务器列表归一化。 */
export function normalizeAuthServers(raw: unknown): AuthServer[] {
  if (!Array.isArray(raw)) return [];
  return raw
    .map((item) => {
      const value = (item ?? {}) as Partial<AuthServer>;
      return {
        url: String(value.url ?? ""),
        name: String(value.name ?? ""),
        register_url: String(value.register_url ?? ""),
      };
    })
    .filter((item) => item.url !== "");
}

/** 认证服务器上的一个可选角色（`id` 是带连字符的 UUID）。 */
export interface AuthProfile {
  id: string;
  name: string;
}

/**
 * `BeginAuthlibLogin` 的结果。
 *
 * `account` 有值表示登录已完成；否则 `ticket` 与 `profiles` 表示需要先选一个角色，
 * 再用 `CompleteAuthlibLogin` 收尾。
 */
export interface AuthlibLoginResult {
  account?: Account | null;
  profiles: AuthProfile[];
  ticket?: string;
}

/** 账号值归一化：缺少 `id` 时返回 `null`。 */
export function normalizeAccountValue(raw: unknown, fallbackType: string): Account | null {
  const account = (raw ?? null) as Partial<Account> | null;
  if (!account || typeof account !== "object" || !account.id) return null;
  const loginName = String(account.login_name ?? "");
  const authServer = String(account.auth_server ?? "");
  const properties =
    account.user_properties && typeof account.user_properties === "object"
      ? Object.fromEntries(
          Object.entries(account.user_properties).map(([key, value]) => [key, String(value ?? "")]),
        )
      : undefined;
  return {
    id: String(account.id),
    type: String(account.type ?? fallbackType),
    name: String(account.name ?? ""),
    uuid: String(account.uuid ?? ""),
    selected: account.selected === true,
    ...(loginName === "" ? {} : { login_name: loginName }),
    ...(authServer === "" ? {} : { auth_server: authServer }),
    ...(properties === undefined ? {} : { user_properties: properties }),
  };
}

/** 外置登录结果归一化：角色列表逐项 trim，空 id 的角色丢弃。 */
export function normalizeAuthlibLoginResult(raw: unknown): AuthlibLoginResult {
  const value = (raw ?? {}) as { account?: unknown; profiles?: unknown; ticket?: unknown };
  const profiles: AuthProfile[] = Array.isArray(value.profiles)
    ? value.profiles
        .map((item) => {
          const entry = (item ?? {}) as Partial<AuthProfile>;
          return { id: String(entry.id ?? "").trim(), name: String(entry.name ?? "").trim() };
        })
        .filter((profile) => profile.id !== "")
    : [];
  const ticket = String(value.ticket ?? "").trim();
  return {
    account: normalizeAccountValue(value.account, "authlib"),
    profiles,
    ticket: ticket === "" ? undefined : ticket,
  };
}

/** 离线账号的皮肤来源（对齐 Go 侧 `auth.SkinSource*`）。 */
export type OfflineSkinSource =
  | "default"
  | "steve"
  | "alex"
  | "local"
  | "little_skin"
  | "custom_skin_loader_api";

/** 离线账号的皮肤设置（`SetOfflineSkin` 的请求体）。 */
export interface OfflineSkin {
  source: OfflineSkinSource;
  /** `wide` / `slim`；空串表示交给皮肤站决定。 */
  model?: string;
  /** CustomSkinAPI 的服务地址（只有 `custom_skin_loader_api` 使用）。 */
  csl_api?: string;
  /** 本地皮肤图片路径（只有 `local` 使用）。 */
  skin_path?: string;
  cape_path?: string;
}

/** 皮肤模型：宽型或纤细。 */
export type SkinModel = "wide" | "slim";

/** 账号皮肤信息（`GetAccountSkin` 的结果，皮肤面板的预览用）。 */
export interface AccountSkin {
  model: string;
  /** `sessionserver` / `local` / `little_skin` / `custom_skin_loader_api` / `default`。 */
  source: string;
  /** 皮肤原图 PNG 的 data URI；没有具体皮肤文件时为空串。 */
  data_uri: string;
  /** 是否是离线账号的自定义皮肤设置。 */
  offline: boolean;
}

/** 账号皮肤信息归一化。 */
export function normalizeAccountSkin(raw: unknown): AccountSkin {
  const value = (raw ?? {}) as Partial<AccountSkin>;
  return {
    model: value.model === "slim" ? "slim" : "wide",
    source: String(value.source ?? "default"),
    data_uri: String(value.data_uri ?? ""),
    offline: value.offline === true,
  };
}

/** 离线皮肤来源的显示名。 */
export function offlineSkinSourceLabel(source: string): string {
  const keys: Record<string, MessageKey> = {
    default: "api.skin.source.default",
    steve: "api.skin.source.steve",
    alex: "api.skin.source.alex",
    local: "api.skin.source.local",
    little_skin: "api.skin.source.littleSkin",
    custom_skin_loader_api: "api.skin.source.customApi",
  };
  return keys[source] ? t(keys[source]) : source;
}

/** 离线皮肤来源的可选项（对齐 HMCL 离线账号皮肤面板）。 */
export function offlineSkinSourceOptions(): { value: OfflineSkinSource; label: string }[] {
  const order: OfflineSkinSource[] = [
    "default",
    "steve",
    "alex",
    "local",
    "little_skin",
    "custom_skin_loader_api",
  ];
  return order.map((source) => ({ value: source, label: offlineSkinSourceLabel(source) }));
}

/** 皮肤模型的可选项（上传皮肤时用）。 */
export function skinModelOptions(): { value: string; label: string }[] {
  return [
    { value: "", label: t("api.skin.model.auto") },
    { value: "wide", label: t("api.skin.model.wide") },
    { value: "slim", label: t("api.skin.model.slim") },
  ];
}

/** 皮肤模型归一化：只认 `wide` / `slim`，其余按宽型。 */
export function normalizeSkinModel(raw: unknown): SkinModel {
  return raw === "slim" ? "slim" : "wide";
}

/** 整合包格式。 */
export type ModpackFormat = "mrpack" | "curseforge" | "multimc";

/** `PreviewModpack` 的结果：导入前展示的整合包信息。 */
export interface ModpackPreview {
  name: string;
  version: string;
  format: ModpackFormat;
  minecraft_version: string;
  loader: string;
  loader_version: string;
  /** 整合包里需要安装的文件数量。 */
  file_count: number;
  description: string;
}

/** 整合包预览归一化：字段缺失时补缺省值。 */
export function normalizeModpackPreview(raw: unknown): ModpackPreview {
  const value = (raw ?? {}) as Partial<ModpackPreview>;
  const format = value.format === "curseforge" || value.format === "multimc" ? value.format : "mrpack";
  const count = Number(value.file_count);
  return {
    name: String(value.name ?? ""),
    version: String(value.version ?? ""),
    format,
    minecraft_version: String(value.minecraft_version ?? ""),
    loader: String(value.loader ?? ""),
    loader_version: String(value.loader_version ?? ""),
    file_count: Number.isFinite(count) && count > 0 ? Math.round(count) : 0,
    description: String(value.description ?? ""),
  };
}

/** 远程内容源。 */
export type ContentSource = "modrinth" | "curseforge";

/** 远程内容的分类。 */
export type ContentKindRemote = "mod" | "resourcepack" | "shader" | "world" | "modpack";

/** 搜索结果的排序方式。 */
export type ContentSort = "relevance" | "downloads" | "updated";

/** `SearchContent` 的请求。 */
export interface ContentSearchRequest {
  source: ContentSource;
  kind: ContentKindRemote;
  query: string;
  /** 游戏版本；空串表示不限制。 */
  game_version: string;
  /** 加载器；空串表示不限制。 */
  loader: string;
  offset: number;
  limit: number;
  sort: ContentSort;
  /** 分类 / 标签筛选，取值来自 `ListContentCategories`；空串表示不限制。 */
  category?: string;
}

/** 远程内容浏览器里的一个项目。 */
export interface ContentProject {
  id: string;
  source: string;
  kind: string;
  slug: string;
  title: string;
  description: string;
  author: string;
  icon_url: string;
  downloads: number;
  /** 最近更新时间，ISO 8601。 */
  updated: string;
  categories: string[];
}

/** `SearchContent` 的结果。 */
export interface ContentSearchResult {
  items: ContentProject[];
  total: number;
  has_more: boolean;
}

function normalizeContentProject(raw: unknown): ContentProject {
  const value = (raw ?? {}) as Partial<ContentProject>;
  const downloads = Number(value.downloads);
  return {
    id: String(value.id ?? ""),
    source: String(value.source ?? ""),
    kind: String(value.kind ?? ""),
    slug: String(value.slug ?? ""),
    title: String(value.title ?? ""),
    description: String(value.description ?? ""),
    author: String(value.author ?? ""),
    icon_url: String(value.icon_url ?? ""),
    downloads: Number.isFinite(downloads) && downloads > 0 ? Math.round(downloads) : 0,
    updated: String(value.updated ?? ""),
    categories: Array.isArray(value.categories)
      ? value.categories.map((item) => String(item ?? "")).filter(Boolean)
      : [],
  };
}

/** 搜索结果归一化。 */
export function normalizeContentSearchResult(raw: unknown): ContentSearchResult {
  const value = (raw ?? {}) as { items?: unknown; total?: unknown; has_more?: unknown };
  const items = Array.isArray(value.items) ? value.items.map(normalizeContentProject) : [];
  const total = Number(value.total);
  return {
    items,
    total: Number.isFinite(total) && total > 0 ? Math.round(total) : items.length,
    has_more: value.has_more === true,
  };
}

/** 一个筛选分类（`ListContentCategories` 的条目；CurseForge 有两级 `children`）。 */
export interface ContentCategory {
  id: string;
  name: string;
  kind: string;
  children: ContentCategory[];
}

/** `ListContentCategories` 的请求。 */
export interface ContentCategoriesRequest {
  source: ContentSource;
  kind: ContentKindRemote;
}

function normalizeContentCategory(raw: unknown): ContentCategory {
  const value = (raw ?? {}) as Partial<ContentCategory>;
  return {
    id: String(value.id ?? ""),
    name: String(value.name ?? ""),
    kind: String(value.kind ?? ""),
    children: Array.isArray(value.children)
      ? value.children.map(normalizeContentCategory).filter((item) => item.id !== "")
      : [],
  };
}

/** 分类列表归一化：丢空 id 的条目。 */
export function normalizeContentCategories(raw: unknown): ContentCategory[] {
  if (!Array.isArray(raw)) return [];
  return raw.map(normalizeContentCategory).filter((item) => item.id !== "");
}

/** 项目详情（`GetContentProject` 的结果：项目信息 + 正文与支持的版本 / 加载器）。 */
export interface ContentProjectDetail extends ContentProject {
  /** 项目正文（Modrinth 的 markdown 说明）。 */
  body: string;
  game_versions: string[];
  loaders: string[];
}

/** 项目详情归一化。 */
export function normalizeContentProjectDetail(raw: unknown): ContentProjectDetail {
  const value = (raw ?? {}) as Partial<ContentProjectDetail>;
  const base = normalizeContentProject(value);
  return {
    ...base,
    updated: String(value.updated ?? base.updated),
    body: String(value.body ?? ""),
    game_versions: Array.isArray(value.game_versions)
      ? value.game_versions.map((item) => String(item ?? "")).filter(Boolean)
      : [],
    loaders: Array.isArray(value.loaders)
      ? value.loaders.map((item) => String(item ?? "")).filter(Boolean)
      : [],
  };
}

/** 一个本地内容文件的可用更新（`CheckInstanceContentUpdates` 的条目）。 */
export interface LocalFileUpdate {
  file_name: string;
  base_name: string;
  /** 查到的来源：modrinth / curseforge；缺省按 modrinth 处理。 */
  source?: string;
  /** 本地文件对应的远程项目 id（CurseForge 更新安装时回填）。 */
  current_project_id?: string;
  current_version_id?: string;
  current_version_name?: string;
  /** 可更新的版本 id；没有更新时为空串。 */
  new_version_id: string;
  new_version_name: string;
  /** 可更新版本的类型：`release` / `beta` / `alpha`。 */
  new_version_type: string;
  new_date_published: string;
}

/** 更新检查结果归一化：丢空 `file_name` 的条目。 */
export function normalizeLocalFileUpdates(raw: unknown): LocalFileUpdate[] {
  if (!Array.isArray(raw)) return [];
  return raw
    .map((item) => {
      const value = (item ?? {}) as Partial<LocalFileUpdate>;
      const fileName = String(value.file_name ?? "");
      return {
        file_name: fileName,
        base_name: String(value.base_name ?? fileName),
        source: value.source ? String(value.source) : undefined,
        current_project_id: value.current_project_id
          ? String(value.current_project_id)
          : undefined,
        current_version_id: value.current_version_id
          ? String(value.current_version_id)
          : undefined,
        current_version_name: value.current_version_name
          ? String(value.current_version_name)
          : undefined,
        new_version_id: String(value.new_version_id ?? ""),
        new_version_name: String(value.new_version_name ?? ""),
        new_version_type: String(value.new_version_type ?? "release"),
        new_date_published: String(value.new_date_published ?? ""),
      };
    })
    .filter((item) => item.file_name !== "");
}

/** `ListContentVersions` 的请求。 */
export interface ContentVersionRequest {
  source: ContentSource;
  kind: ContentKindRemote;
  project_id: string;
  game_version: string;
  loader: string;
}

/** 一个可安装的远程文件。 */
export interface ContentFile {
  url: string;
  file_name: string;
  size: number;
  sha1: string;
  /** 是否为该版本的主文件。 */
  primary: boolean;
}

/** 远程项目的一个版本。 */
export interface ContentVersion {
  id: string;
  name: string;
  version_number: string;
  game_versions: string[];
  loaders: string[];
  files: ContentFile[];
  date_published: string;
  downloads: number;
  /** 版本类型：`release` / `beta` / `alpha`。 */
  version_type: string;
}

/** 版本列表归一化。 */
export function normalizeContentVersions(raw: unknown): ContentVersion[] {
  if (!Array.isArray(raw)) return [];
  return raw.map((item) => {
    const value = (item ?? {}) as Partial<ContentVersion>;
    const downloads = Number(value.downloads);
    return {
      id: String(value.id ?? ""),
      name: String(value.name ?? ""),
      version_number: String(value.version_number ?? ""),
      game_versions: Array.isArray(value.game_versions)
        ? value.game_versions.map((entry) => String(entry ?? "")).filter(Boolean)
        : [],
      loaders: Array.isArray(value.loaders)
        ? value.loaders.map((entry) => String(entry ?? "")).filter(Boolean)
        : [],
      files: Array.isArray(value.files)
        ? value.files.map((entry) => {
            const file = (entry ?? {}) as Partial<ContentFile>;
            const size = Number(file.size);
            return {
              url: String(file.url ?? ""),
              file_name: String(file.file_name ?? ""),
              size: Number.isFinite(size) && size > 0 ? Math.round(size) : 0,
              sha1: String(file.sha1 ?? ""),
              primary: file.primary === true,
            };
          })
        : [],
      date_published: String(value.date_published ?? ""),
      downloads: Number.isFinite(downloads) && downloads > 0 ? Math.round(downloads) : 0,
      version_type: String(value.version_type ?? "release"),
    };
  });
}

/** `InstallContent` 的请求：把某个远程版本装进指定实例。 */
export interface InstallContentRequest {
  source: ContentSource;
  kind: ContentKindRemote;
  project_id: string;
  version_id: string;
  instance_id: string;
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
  /**
   * 读取账号的 Minecraft 头像（64×64 的 PNG data URL）。
   *
   * 离线账号或读取失败时后端返回错误，调用方保留首字母兜底；非字符串结果归一化为空串。
   */
  getAccountAvatar(accountId: string): Promise<string>;
  /**
   * 读取账号头像，取不到时由后端返回按 UUID 选的默认头像（对齐 HMCL 的 `uuidFallback`）。
   *
   * 仍然失败时 reject，调用方保留首字母兜底。
   */
  getAccountAvatarOrFallback(accountId: string): Promise<string>;

  /** 读取账号皮肤原图（皮肤面板的预览）。 */
  getAccountSkin(accountId: string): Promise<AccountSkin>;
  /** 设置离线账号的皮肤，返回更新后的账号。 */
  setOfflineSkin(accountId: string, skin: OfflineSkin): Promise<Account>;
  /** 清除离线账号的自定义皮肤，返回更新后的账号。 */
  clearOfflineSkin(accountId: string): Promise<Account>;
  /** 把皮肤 PNG 上传到账号所在服务器（微软 / 外置账号）。 */
  uploadAccountSkin(accountId: string, skinPath: string, model: string): Promise<void>;
  /** 该账号能否上传皮肤（离线账号不能）。 */
  canUploadAccountSkin(accountId: string): Promise<boolean>;
  /** 打开文件选择框选择皮肤图片；用户取消返回空串。 */
  pickSkinFile(): Promise<string>;
  /** 刷新账号的访问令牌并保存（离线账号报错）。 */
  refreshAccount(accountId: string): Promise<Account>;

  /**
   * 开始微软登录：`browser` 返回授权页地址，`device` 返回用户码与二维码内容。
   *
   * 后端在后台完成授权与换取账号，中途推送 `auth:microsoft-progress`，
   * 最终推送 `auth:microsoft-login` 并保存、选中账号。会话启动失败会 reject。
   */
  startMicrosoftLogin(flow: MicrosoftLoginFlow): Promise<MicrosoftLogin>;
  /** 取消正在等待的微软登录会话。 */
  cancelMicrosoftLogin(): Promise<void>;
  /** 用系统浏览器打开外部链接（只接受 http / https）。 */
  openUrl(url: string): Promise<void>;
  /** 已保存的外置登录认证服务器。 */
  listAuthServers(): Promise<AuthServer[]>;
  /** 添加一个外置登录认证服务器。 */
  addAuthServer(url: string): Promise<AuthServer>;
  /** 移除一个外置登录认证服务器（后端同时清理该服务器上的外置账号）。 */
  removeAuthServer(url: string): Promise<void>;
  /** 用认证服务器、用户名与密码登录外置账号。 */
  addAuthlibAccount(serverUrl: string, username: string, password: string): Promise<Account>;
  /**
   * 外置登录第一步：返回已完成的账号，或返回 `ticket` 与候选角色等待选择。
   *
   * 认证服务器上的账号没有直接绑定角色时（多个角色或未选中角色），需要再用
   * `completeAuthlibLogin` 收尾。
   */
  beginAuthlibLogin(
    serverUrl: string,
    username: string,
    password: string,
  ): Promise<AuthlibLoginResult>;
  /** 外置登录第二步：用 `ticket` 与选中的角色 id 完成登录。 */
  completeAuthlibLogin(ticket: string, profileId: string): Promise<Account>;

  /** 打开文件选择框选择整合包文件；用户取消返回空串。 */
  pickModpackFile(): Promise<string>;
  /** 读取整合包信息（名称、格式、游戏版本、加载器等）。 */
  previewModpack(path: string): Promise<ModpackPreview>;
  /**
   * 导入整合包：同步校验错误 reject，之后走与安装相同的 `install:*` 事件，
   * 事件里的 `version` 是新实例的 id。
   */
  importModpack(path: string, instanceName: string): Promise<void>;
  /** 导出实例为整合包（弹保存对话框），返回保存路径；用户取消返回空串。 */
  exportModpack(instanceId: string): Promise<string>;

  /** 搜索远程内容（模组 / 资源包 / 光影 / 世界 / 整合包）。 */
  searchContent(request: ContentSearchRequest): Promise<ContentSearchResult>;
  /** 读取某个来源某个内容类型的筛选分类（两级的来源会带 `children`）。 */
  listContentCategories(request: ContentCategoriesRequest): Promise<ContentCategory[]>;
  /** 查询一个远程项目的详情（正文与支持的版本 / 加载器）。 */
  getContentProject(source: string, kind: string, projectId: string): Promise<ContentProjectDetail>;
  /** 读取某个远程项目的可安装版本。 */
  listContentVersions(request: ContentVersionRequest): Promise<ContentVersion[]>;
  /** 把某个远程版本安装到指定实例。 */
  installContent(request: InstallContentRequest): Promise<void>;
  /**
   * 检查实例内容目录里的本地文件有没有可用更新。
   *
   * `kind` 与 `ListInstanceContent` 的字段同名（`mods` / `resourcepacks` / `shaderpacks`）；
   * `releaseOnly` 只看正式版。返回的条目都带可更新的版本 id。
   */
  checkInstanceContentUpdates(
    instanceId: string,
    kind: string,
    releaseOnly: boolean,
  ): Promise<LocalFileUpdate[]>;
  /** 打开或关闭远程内容的国内镜像。 */
  setContentMirrors(enabled: boolean): Promise<void>;

  /** 可安装的原版游戏版本清单。 */
  listGameVersions(): Promise<GameManifest>;
  /** 开始安装某个版本：立即返回，后台执行，进度通过 `onInstallProgress` 推送。 */
  installVersion(versionId: string): Promise<void>;
  /** 取消正在进行的安装（会等安装 goroutine 收尾后返回）；没有任务时 reject。 */
  cancelInstall(): Promise<void>;

  /** 某个游戏版本可用的加载器与各自的版本列表。 */
  listLoaders(mcVersion: string): Promise<LoaderOption[]>;
  /**
   * 安装游戏（原版或带加载器）：立即返回，后台执行。
   *
   * 进度与结果走与 `installVersion` 相同的事件，事件里的 `version` 是**实例 id**。
   */
  installGame(request: InstallGameRequest): Promise<void>;

  /** 重命名实例（实例目录名随之改变）。 */
  renameInstance(id: string, newName: string): Promise<void>;
  /** 复制实例目录，生成一个新实例。 */
  duplicateInstance(id: string, newName: string): Promise<void>;
  /** 删除实例及其目录。 */
  deleteInstance(id: string): Promise<void>;
  /** 在系统文件管理器里打开实例目录（可指定子目录）。 */
  openInstanceFolder(id: string, sub?: string): Promise<void>;
  /** 在系统文件管理器里打开游戏目录。 */
  openGameDir(): Promise<void>;
  /** 移除实例上已安装的加载器。 */
  removeLoader(instanceId: string): Promise<void>;

  /** 实例详情：加载器列表、Java 版本、占用体积与独立设置。 */
  getInstanceDetail(id: string): Promise<InstanceDetail>;
  /** 读取实例独立设置。 */
  getInstanceSettings(id: string): Promise<InstanceSettings>;
  /** 保存实例独立设置。 */
  saveInstanceSettings(id: string, settings: InstanceSettings): Promise<void>;
  /** 读取实例内容（模组 / 资源包 / 世界 / 截图 / 服务器）。 */
  listInstanceContent(id: string): Promise<InstanceContent>;
  /** 启用或禁用某个内容文件（模组 / 资源包 / 光影包）。 */
  setContentEnabled(
    instanceId: string,
    kind: ContentKind,
    fileName: string,
    enabled: boolean,
  ): Promise<void>;
  /** 删除某个内容文件。 */
  deleteContent(instanceId: string, kind: ContentKind, fileName: string): Promise<void>;

  /** 把一个存档打包备份，返回备份文件路径。 */
  backupWorld(instanceId: string, world: string): Promise<string>;
  /** 列出实例的全部存档备份（最新的在前）。 */
  listWorldBackups(instanceId: string): Promise<WorldBackup[]>;
  /** 把备份恢复回实例的存档目录，返回恢复的存档名。 */
  restoreWorldBackup(instanceId: string, backupPath: string): Promise<string>;
  /** 删除一个存档备份。 */
  deleteWorldBackup(instanceId: string, backupPath: string): Promise<void>;

  /** 把存档复制为新存档，返回规范化后的新存档名。 */
  copyWorld(instanceId: string, world: string, newName: string): Promise<string>;
  /** 重命名存档，返回规范化后的新存档名。 */
  renameWorld(instanceId: string, world: string, newName: string): Promise<string>;
  /** 把存档导出成 zip（弹保存对话框），返回保存路径；用户取消返回空串。 */
  exportWorld(instanceId: string, world: string): Promise<string>;
  /** 从 zip 导入存档（弹打开文件对话框），返回新存档名；用户取消返回空串。 */
  importWorld(instanceId: string): Promise<string>;

  /** 读取实例的服务器列表（`servers.dat`）。 */
  listInstanceServers(instanceId: string): Promise<InstanceServer[]>;
  /** 保存实例的服务器列表（提交完整列表）。 */
  saveInstanceServers(instanceId: string, servers: InstanceServer[]): Promise<void>;

  /** 读取一张截图的缩略图 data URI。 */
  getScreenshotThumbnail(instanceId: string, fileName: string): Promise<string>;

  /** 打开文件选择框选择实例图标（PNG）；用户取消返回空串。 */
  pickInstanceIconFile(): Promise<string>;
  /** 把选中的 PNG 设为实例图标。 */
  setInstanceIcon(instanceId: string, imagePath: string): Promise<void>;
  /** 清除实例的自定义图标。 */
  clearInstanceIcon(instanceId: string): Promise<void>;
  /** 读取实例自定义图标的 data URI；没有自定义图标时返回空串。 */
  getInstanceIcon(instanceId: string): Promise<string>;

  /**
   * 按导入时记录的整合包更新实例内容。
   *
   * 同步校验错误 reject；之后走与安装相同的 `install:*` 事件，
   * 事件里的 `version` 是实例 id。
   */
  updateModpack(instanceId: string): Promise<void>;

  /** 列出实例工作目录里的 NBT 文件（存档、玩家数据与服务器列表）。 */
  listNBTFiles(instanceId: string): Promise<NBTFileEntry[]>;
  /** 读取一个 NBT 文件，返回根节点（compound）。 */
  readNBTFile(instanceId: string, relativePath: string): Promise<NBTNode>;
  /** 把根节点写回一个 NBT 文件。 */
  writeNBTFile(instanceId: string, relativePath: string, root: NBTNode): Promise<void>;

  /** 物理内存信息（版本设置的内存条与自动分配使用）。 */
  getSystemMemory(): Promise<SystemMemory>;

  /** 可用的 Java 运行时（用户指定 / 启动器下载 / 系统探测）。 */
  listJavaRuntimes(): Promise<JavaRuntime[]>;
  /**
   * 后台下载并安装指定主版本的 Java：立即返回，进度走 `java:progress`，
   * 完成与失败走 `java:done` / `java:error`。
   */
  installJava(request: JavaInstallRequest): Promise<void>;
  /** 取消某个主版本的 Java 下载。 */
  cancelJavaInstall(major: number): Promise<void>;
  /** 把手动选择的 java 可执行文件加入可用列表。 */
  addJavaPath(path: string): Promise<void>;
  /** 移除一个 Java 条目（系统探测到的无法移除）。 */
  removeJava(path: string): Promise<void>;
  /** 打开 Java 管理目录。 */
  openJavaFolder(): Promise<void>;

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

  /** 下载缓存目录的路径、占用与文件数。 */
  getDownloadCacheInfo(): Promise<DownloadCacheInfo>;
  /** 清空下载缓存。 */
  clearDownloadCache(): Promise<void>;
  /** 在系统文件管理器里打开数据目录。 */
  openDataDir(): Promise<void>;
  /** 在系统文件管理器里打开日志目录。 */
  openLogsDir(): Promise<void>;
  /** 导出启动器日志（弹保存对话框），返回保存路径；用户取消返回空串。 */
  exportLauncherLog(): Promise<string>;
  /** 把一段文本导出到用户选择的文件，返回保存路径；用户取消返回空串。 */
  exportTextFile(content: string, suggestedName: string): Promise<string>;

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
  /** 订阅微软登录结果；返回退订函数。 */
  onMicrosoftLogin(handler: (event: MicrosoftLoginEvent) => void): () => void;
  /** 订阅微软登录进度（授权已完成）；返回退订函数。 */
  onMicrosoftProgress(handler: (event: MicrosoftLoginProgress) => void): () => void;
  /** 订阅启动前补全游戏文件的进度；返回退订函数。 */
  onLaunchProgress(handler: (event: LaunchProgress) => void): () => void;
  /** 订阅游戏日志；返回退订函数。 */
  onLaunchLog(handler: (event: LaunchLogEvent) => void): () => void;
  /** 订阅游戏退出 / 崩溃；返回退订函数。 */
  onLaunchDone(handler: (event: LaunchDone) => void): () => void;
  /** 订阅启动失败；返回退订函数。 */
  onLaunchError(handler: (event: LaunchErrorEvent) => void): () => void;
  /** 订阅 Java 下载进度；返回退订函数。 */
  onJavaProgress(handler: (event: JavaProgress) => void): () => void;
  /** 订阅 Java 下载完成；返回退订函数。 */
  onJavaDone(handler: (event: JavaDone) => void): () => void;
  /** 订阅 Java 下载失败；返回退订函数。 */
  onJavaError(handler: (event: JavaErrorEvent) => void): () => void;

  /** 窗口按钮（无边框窗口自己画标题栏）。演示模式下是空操作。 */
  windowMinimise(): void;
  windowToggleMaximise(): void;
  windowQuit(): void;
  windowIsMaximised(): boolean;
}

/**
 * 默认游戏目录的取值：后端在没有明确设置路径时返回 `".minecraft"`，
 * 表示使用启动器目录下的默认目录；保存空串或该值都会恢复默认。
 */
export const DEFAULT_GAME_DIR = ".minecraft";

/** 判断设置里的游戏目录是否为默认目录（空串与 `".minecraft"` 同义）。 */
export function isDefaultGameDir(value: string): boolean {
  const trimmed = value.trim();
  return trimmed === "" || trimmed.toLowerCase() === DEFAULT_GAME_DIR;
}

/**
 * 游戏目录输入框要显示的文本：默认目录显示为空串（由 placeholder 提示），
 * 自定义路径显示原路径。
 */
export function gameDirInputValue(value: string): string {
  return isDefaultGameDir(value) ? "" : value.trim();
}

/**
 * 游戏目录输入框提交后的取值：留空时回传空串（后端恢复默认），
 * 否则回传去除首尾空白的路径。
 */
export function normalizeGameDirInput(value: string): string {
  return isDefaultGameDir(value) ? "" : value.trim();
}

/** 设置的默认值（后端字段缺失时的兜底）。 */
export function defaultSettings(): Settings {
  return {
    theme: FIXED_THEME,
    language: "zh-CN",
    launch: defaultLaunchSettings(),
    custom_cursor: true,
    background: DEFAULT_BACKGROUND,
    custom_background: "",
    dialog_opacity: DEFAULT_DIALOG_OPACITY,
    game_dir: DEFAULT_GAME_DIR,
    java_path: "",
    max_memory_mb: 2048,
    auto_memory: true,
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
    launch?: unknown;
  };
  return {
    // 界面固定夜间：后端即使存了 light 也归一化为 dark
    theme: FIXED_THEME,
    language: normalizeLanguage(value.language),
    launch: normalizeLaunchSettings(value.launch),
    custom_cursor: value.custom_cursor ?? base.custom_cursor,
    background: normalizeBackground(value.background),
    custom_background: value.custom_background ?? base.custom_background ?? "",
    dialog_opacity: normalizeDialogOpacity(value.dialog_opacity),
    game_dir: value.game_dir ?? base.game_dir,
    java_path: value.java_path ?? base.java_path,
    max_memory_mb: value.max_memory_mb ?? base.max_memory_mb,
    auto_memory: typeof value.auto_memory === "boolean" ? value.auto_memory : base.auto_memory,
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

/**
 * 弹窗背景不透明度归一化：缺失 / 非正数回退默认值，越界钳制到允许范围，
 * 与 Go 侧 `Settings.Normalize` 的口径一致。
 */
export function normalizeDialogOpacity(raw: unknown): number {
  const parsed =
    typeof raw === "number" ? raw : Number.parseInt(String(raw ?? ""), 10);
  if (!Number.isFinite(parsed) || parsed <= 0) return DEFAULT_DIALOG_OPACITY;
  return Math.min(
    DIALOG_OPACITY_RANGE.max,
    Math.max(DIALOG_OPACITY_RANGE.min, Math.round(parsed)),
  );
}
