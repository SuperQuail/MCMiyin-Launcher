/**
 * 演示后端（纯浏览器 `pnpm dev` 用）。
 *
 * 没有 Wails 运行时（`window.go.main.App` 不存在）时，`bridge.ts` 会退回这里：
 * 全部数据在内存中，更新下载与进度用本地定时器模拟。目的是在没有 Go 后端时也能运行界面，
 * 因此这里不访问网络、不写磁盘。
 */

import { t, type MessageKey } from "../i18n";
import { fileNameFromPath, fileNameFromUrl } from "./download";
import { installStageTitle } from "./installProgress";
import { defaultInstallName, supportsOptifine } from "./installers";
import { validateInstanceName } from "./instances";
import {
  BACKGROUND_CUSTOM,
  DEFAULT_GAME_DIR,
  DEFAULT_INSTANCE_SETTINGS,
  JAVA_MAJOR_RANGE,
  defaultSettings,
  isDefaultGameDir,
  javaPhaseLabel,
  normalizeGameManifest,
  type Account,
  type AccountSkin,
  type AuthProfile,
  type AuthServer,
  type ContentItem,
  type ContentKind,
  type ContentCategoriesRequest,
  type ContentCategory,
  type ContentProject,
  type ContentProjectDetail,
  type ContentSearchRequest,
  type ContentSearchResult,
  type ContentVersion,
  type ContentVersionRequest,
  type DownloadCacheInfo,
  type DownloadTask,
  type GameManifest,
  type GameVersion,
  type InstallCanceled,
  type InstallContentRequest,
  type InstallDone,
  type InstallErrorEvent,
  type InstallGameRequest,
  type InstallProgress,
  type Instance,
  type InstalledLoader,
  type InstanceContent,
  type InstanceDetail,
  type InstanceServer,
  type InstanceSettings,
  type JavaDone,
  type JavaErrorEvent,
  type JavaProgress,
  type JavaRuntime,
  type LauncherApi,
  type LaunchDone,
  type LaunchErrorEvent,
  type LaunchLogEvent,
  type LaunchProgress,
  type LoaderOption,
  type LocalFileUpdate,
  type MicrosoftLogin,
  type MicrosoftLoginEvent,
  type MicrosoftLoginFlow,
  type MicrosoftLoginProgress,
  type ModpackPreview,
  type NBTFileEntry,
  type NBTNode,
  type OfflineSkin,
  type ReleaseInfo,
  type Settings,
  type Staged,
  type SystemMemory,
  type UpdateCheck,
  type UpdateProgress,
  type WorldBackup,
} from "./types";

/** 演示用的当前版本号，低于演示中的发行版本，便于展示更新流程。 */
export const DEMO_VERSION = "0.1.0";

/** 「检查更新」给出的可更新版本 id 前缀（后面接本地文件的 `base_name`）。 */
const DEMO_UPDATE_VERSION_PREFIX = "upd-";

/** 演示项目详情里列出的支持游戏版本。 */
const DEMO_CONTENT_GAME_VERSIONS = ["1.21.4", "1.20.1", "1.19.2"];

/** 演示导出文件名：去掉路径分隔符与空白。 */
function sanitizeDemoName(name: string): string {
  return name.replace(/[\/:*?"<>|]/g, "").trim();
}

/**
 * 演示模式没有系统文件选择框，也没有 data URL 可用：
 * 选择自定义背景时返回**内置图片地址**，形态与真实后端一致
 * （一个可直接用于 `background-image` 的字符串）。
 */
export const DEMO_CUSTOM_BACKGROUND = "/backgrounds/miyin-smile.jpg";

/** 演示用的假路径；真实后端保存的是数据目录下的文件。 */
const DEMO_CUSTOM_BACKGROUND_PATH = "C:\\Users\\demo\\AppData\\Roaming\\miyin\\data\\backgrounds\\custom.jpg";

/**
 * 演示模式里默认游戏目录解析后的绝对路径。
 *
 * 设置里的 `game_dir` 在默认状态下是 `".minecraft"`（与真实后端一致），
 * 拼接演示用的绝对路径（versions、脚本、整合包等）时改用这个前缀。
 */
const DEMO_GAME_DIR_ABS = "C:\\Users\\demo\\AppData\\Roaming\\.minecraft";

/** 演示设备的物理内存信息（16 GiB 总量，自动分配建议 6 GiB）。 */
export function demoSystemMemory(): SystemMemory {
  const gib = 1024 * 1024 * 1024;
  return {
    total_bytes: 16 * gib,
    available_bytes: 10 * gib,
    used_bytes: 6 * gib,
    auto_allocate_mb: 6144,
  };
}

/** 演示用的发行列表：一个正式版 + 一个预发行版，用来验证「默认只收正式版」。 */
export function demoReleases(): ReleaseInfo[] {
  return [
    {
      version: "0.2.0",
      tag: "v0.2.0",
      published_at: "2026-08-26T10:00:00Z",
      html_url: "https://github.com/SuperQuail/MCMiyin-Launcher/releases/tag/v0.2.0",
      notes: t("demo.release.notes"),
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
      notes: t("demo.release.previewNotes"),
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
}

/** 演示用的实例列表（`name` 由 {@link localizeInstance} 按当前语言覆盖）。 */
const DEMO_INSTANCES: Instance[] = [
  {
    id: "1.20.1-fabric",
    name: "1.20.1 · Miyin Survival",
    version: "1.20.1",
    loader: "fabric",
    loader_version: "0.16.10",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.20.1-fabric",
    last_played: "2026-12-20T20:11:00Z",
    java_major: 17,
  },
  {
    id: "1.19.2-forge",
    name: "1.19.2 · Twilight Forest",
    version: "1.19.2",
    loader: "forge",
    loader_version: "47.3.0",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.19.2-forge",
    last_played: "2026-12-11T21:30:00Z",
    java_major: 17,
  },
  {
    id: "1.21-neoforge",
    name: "1.21 · Create",
    version: "1.21",
    loader: "neoforge",
    loader_version: "21.1.80",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.21-neoforge",
    java_major: 21,
  },
  {
    id: "1.20.4-vanilla",
    name: "1.20.4 · Vanilla",
    version: "1.20.4",
    loader: "vanilla",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.20.4",
    last_played: "2026-09-02T18:05:00Z",
    java_major: 17,
  },
];

/** 演示实例的显示名文案键（重命名后的实例 id 不在表里，保留用户填写的名字）。 */
const DEMO_INSTANCE_NAME_KEYS: Record<string, MessageKey> = {
  "1.20.1-fabric": "demo.instance.survival",
  "1.19.2-forge": "demo.instance.twilight",
  "1.21-neoforge": "demo.instance.create",
  "1.20.4-vanilla": "demo.instance.vanilla",
};

/** 按当前语言取演示实例的显示名。 */
function localizeInstance(item: Instance): Instance {
  const key = DEMO_INSTANCE_NAME_KEYS[item.id];
  return key ? { ...item, name: t(key) } : item;
}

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
 * 演示用的加载器选项（`ListLoaders`）。
 *
 * `optifine` 可用的版本是 OptiFine 自版本号，在安装向导里走单独的「OptiFine 版本」下拉。
 */
export const DEMO_LOADERS: LoaderOption[] = [
  { kind: "vanilla", available: true, versions: [] },
  {
    kind: "fabric",
    available: true,
    versions: ["0.16.10", "0.16.9", "0.16.8", "0.16.7", "0.16.5", "0.15.11"],
  },
  { kind: "quilt", available: true, versions: ["0.27.0", "0.26.4", "0.26.0"] },
  { kind: "legacyfabric", available: true, versions: ["0.14.4", "0.14.2"] },
  { kind: "forge", available: true, versions: ["47.3.0", "47.2.20", "47.2.0", "47.1.3"] },
  { kind: "neoforge", available: true, versions: ["21.1.80", "21.1.72", "21.1.65"] },
  { kind: "optifine", available: true, versions: ["HD_U_I6", "HD_U_I5", "HD_U_G8", "HD_U_G5"] },
];

/** 演示里各加载器默认安装的版本号（生成实例详情时用）。 */
const DEMO_LOADER_VERSION: Record<string, string> = {
  fabric: "0.16.10",
  quilt: "0.27.0",
  legacyfabric: "0.14.4",
  forge: "47.3.0",
  neoforge: "21.1.80",
  optifine: "HD_U_J1",
  cleanroom: "0.3.4",
};

/** 演示用的外置登录认证服务器（`ListAuthServers`）。 */
export function demoAuthServers(): AuthServer[] {
  return [
    {
      url: "https://littleskin.example/api/yggdrasil",
      name: t("demo.auth.littleskin"),
      register_url: "https://littleskin.example/register",
    },
    {
      url: "https://auth.example.org/api/yggdrasil",
      name: t("demo.auth.community"),
      register_url: "https://auth.example.org/register",
    },
  ];
}

/** 演示认证服务器的显示名文案键（用户添加的服务器保留主机名，不翻译）。 */
const DEMO_AUTH_SERVER_KEYS: Record<string, MessageKey> = {
  "https://littleskin.example/api/yggdrasil": "demo.auth.littleskin",
  "https://auth.example.org/api/yggdrasil": "demo.auth.community",
};

/** 按当前语言取认证服务器的显示名。 */
function localizeAuthServer(item: AuthServer): AuthServer {
  const key = DEMO_AUTH_SERVER_KEYS[item.url];
  return key ? { ...item, name: t(key) } : { ...item };
}

/** 演示用的微软浏览器登录会话（`StartMicrosoftLogin("browser")`）。 */
export const DEMO_MICROSOFT_BROWSER_LOGIN: MicrosoftLogin = {
  flow: "browser",
  url: "https://login.live.com/oauth20_authorize.srf?client_id=00000000-0000-0000-0000-000000000000&response_type=code&scope=XboxLive.signin%20offline_access",
};

/** 演示用的微软设备码登录会话（`StartMicrosoftLogin("device")`）。 */
export const DEMO_MICROSOFT_DEVICE_LOGIN: MicrosoftLogin = {
  flow: "device",
  url: "https://www.microsoft.com/link",
  user_code: "MIYIN-DEMO",
  verification_uri: "https://www.microsoft.com/link",
  qr_data: "https://www.microsoft.com/link?otc=MIYIN-DEMO",
  interval: 5,
  expires_in: 900,
};

/** 演示里的微软登录在多久之后推送「授权已完成」进度（毫秒）。 */
export const DEMO_MICROSOFT_PROGRESS_MS = 1200;

/** 演示里的微软登录在多久之后完成（毫秒，从会话开始算）。 */
export const DEMO_MICROSOFT_LOGIN_MS = 1800;

/** 演示里登录成功后新增的微软账号名。 */
export const DEMO_MICROSOFT_ACCOUNT_NAME = "MiyinMC";

/** 演示里外置登录选择角色时使用的 `ticket`。 */
export const DEMO_AUTHLIB_TICKET = "demo-ticket";

/** 演示里触发多角色选择的用户名（不区分大小写）。 */
export const DEMO_AUTHLIB_MULTI_USER = "multi";

/** 演示里多角色账号的候选角色名。 */
export const DEMO_AUTHLIB_PROFILES = ["Alice", "Bob"];

/** 演示用的整合包预览（`PreviewModpack`）。 */
export function demoModpackPreview(): ModpackPreview {
  return {
    name: t("demo.modpack.name"),
    version: "1.2.0",
    format: "mrpack",
    minecraft_version: "1.20.1",
    loader: "fabric",
    loader_version: "0.16.10",
    file_count: 24,
    description: t("demo.modpack.description"),
  };
}

/** 演示里选中的整合包文件路径。 */
export const DEMO_MODPACK_PATH = "C:\\Users\\demo\\Downloads\\miyin-pack.mrpack";

/**
 * 演示用的 Java 运行时（`ListJavaRuntimes`）。
 *
 * 来源三种各一条：手动添加的不可下载目录、启动器下载的管理目录、系统探测到的。
 * 系统探测到的条目在界面上不能移除（与 Go 侧 `RemoveJava` 的规则一致）。
 */
export function demoJavaRuntimes(): JavaRuntime[] {
  const entries: Omit<JavaRuntime, "label">[] = [
    {
      path: "C:\\Program Files\\Java\\jdk-21\\bin\\javaw.exe",
      version: "21.0.4",
      major: 21,
      vendor: "Oracle",
      arch: "x86_64",
      source: "custom",
    },
    {
      path: "C:\\Users\\demo\\AppData\\Roaming\\miyin\\data\\java\\17\\bin\\javaw.exe",
      version: "17.0.11",
      major: 17,
      vendor: "Eclipse Temurin",
      arch: "x86_64",
      source: "downloaded",
    },
    {
      path: "C:\\Program Files\\Java\\jre1.8.0_392\\bin\\javaw.exe",
      version: "1.8.0_392",
      major: 8,
      vendor: "Oracle",
      arch: "x86",
      source: "detected",
    },
  ];
  return entries.map((item) => ({
    ...item,
    label: t("demo.java.label", { major: item.major, version: item.version }),
  }));
}

/** 演示里自动下载 Java 走过的阶段；`total` 为 0 的阶段走不确定态。 */
export function demoJavaPhases(): { phase: string; message: string; total: number }[] {
  return [
    { phase: "query", message: javaPhaseLabel("query"), total: 0 },
    { phase: "download", message: javaPhaseLabel("download"), total: 45 * 1024 * 1024 },
    { phase: "extract", message: javaPhaseLabel("extract"), total: 180 },
    { phase: "verify", message: javaPhaseLabel("verify"), total: 12 },
  ];
}

/** 演示里每个 Java 下载阶段切成几帧。 */
const JAVA_STEPS_PER_PHASE = 3;
/** 演示里 Java 下载每帧的间隔（毫秒）。 */
const DEMO_JAVA_TICK_MS = 120;
/** 演示里提供下载的 Java 主版本上限；更高的版本用 `java:error` 演示失败提示。 */
export const DEMO_JAVA_MAX_AVAILABLE = 25;

/** 演示用的存档备份条目（按实例生成，恢复与删除都只改内存）。 */
export function demoWorldBackups(instanceId: string, world: string): WorldBackup {
  return {
    path:
      "C:\\Users\\demo\\AppData\\Roaming\\miyin\\data\\backups\\" +
      instanceId +
      "\\" +
      world +
      "-20261220-201100.zip",
    world,
    size: 24 * 1024 * 1024,
    created: "2026-12-20T20:11:00Z",
  };
}

/**
 * 演示用的远程内容项目（`SearchContent` 的数据源）。
 *
 * `source` 与 `kind` 决定它出现在哪个分类下：「世界」只有 CurseForge 的条目。
 * 演示数据不按游戏版本与加载器过滤（同一批项目对所有版本都可见）。
 */
export function demoContentProjects(): ContentProject[] {
  return [
    {
      id: "sodium",
      source: "modrinth",
      kind: "mod",
      slug: "sodium",
      title: "Sodium",
      description: t("demo.content.sodiumDesc"),
      author: "CaffeineMC",
      icon_url: "",
      downloads: 42_000_000,
      updated: "2026-11-02T12:00:00Z",
      categories: [t("demo.category.optimize"), t("demo.category.render")],
    },
    {
      id: "lithium",
      source: "modrinth",
      kind: "mod",
      slug: "lithium",
      title: "Lithium",
      description: t("demo.content.lithiumDesc"),
      author: "CaffeineMC",
      icon_url: "",
      downloads: 28_500_000,
      updated: "2026-10-21T08:30:00Z",
      categories: [t("demo.category.optimize")],
    },
    {
      id: "iris",
      source: "modrinth",
      kind: "mod",
      slug: "iris",
      title: "Iris Shaders",
      description: t("demo.content.irisDesc"),
      author: "CaffeineMC",
      icon_url: "",
      downloads: 21_300_000,
      updated: "2026-09-18T16:10:00Z",
      categories: [t("demo.category.shader")],
    },
    {
      id: "jei",
      source: "curseforge",
      kind: "mod",
      slug: "jei",
      title: "Just Enough Items",
      description: t("demo.content.jeiDesc"),
      author: "mezz",
      icon_url: "",
      downloads: 210_000_000,
      updated: "2026-11-08T10:20:00Z",
      categories: [t("demo.category.tool")],
    },
    {
      id: "twilight",
      source: "curseforge",
      kind: "mod",
      slug: "twilight",
      title: t("demo.content.twilightTitle"),
      description: t("demo.content.twilightDesc"),
      author: "Benimatic",
      icon_url: "",
      downloads: 38_000_000,
      updated: "2026-08-30T14:00:00Z",
      categories: [t("demo.category.adventure")],
    },
    {
      id: "fresh-animations",
      source: "modrinth",
      kind: "resourcepack",
      slug: "fresh-animations",
      title: "Fresh Animations",
      description: t("demo.content.freshDesc"),
      author: "FreshLX",
      icon_url: "",
      downloads: 18_000_000,
      updated: "2026-10-05T09:15:00Z",
      categories: [t("demo.category.animation")],
    },
    {
      id: "miyin-pack",
      source: "modrinth",
      kind: "resourcepack",
      slug: "miyin-pack",
      title: t("demo.content.miyinPackTitle"),
      description: t("demo.content.miyinPackDesc"),
      author: "Miyin",
      icon_url: "",
      downloads: 96_000,
      updated: "2026-09-21T15:20:00Z",
      categories: [t("demo.category.theme")],
    },
    {
      id: "faithful",
      source: "curseforge",
      kind: "resourcepack",
      slug: "faithful",
      title: "Faithful 32x",
      description: t("demo.content.faithfulDesc"),
      author: "Faithful Team",
      icon_url: "",
      downloads: 54_000_000,
      updated: "2026-07-12T11:00:00Z",
      categories: [t("demo.category.hd")],
    },
    {
      id: "complementary",
      source: "modrinth",
      kind: "shader",
      slug: "complementary",
      title: "Complementary Shaders",
      description: t("demo.content.complementaryDesc"),
      author: "EminGT",
      icon_url: "",
      downloads: 16_000_000,
      updated: "2026-09-01T08:00:00Z",
      categories: [t("demo.category.shader")],
    },
    {
      id: "bsl",
      source: "modrinth",
      kind: "shader",
      slug: "bsl",
      title: "BSL Shaders",
      description: t("demo.content.bslDesc"),
      author: "capttatsu",
      icon_url: "",
      downloads: 11_000_000,
      updated: "2026-06-24T19:40:00Z",
      categories: [t("demo.category.shader")],
    },
    {
      id: "skyblock",
      source: "curseforge",
      kind: "world",
      slug: "skyblock",
      title: t("demo.content.skyblockTitle"),
      description: t("demo.content.skyblockDesc"),
      author: "DemoStudio",
      icon_url: "",
      downloads: 2_400_000,
      updated: "2026-05-16T13:00:00Z",
      categories: [t("demo.category.skyblock")],
    },
    {
      id: "lucky-block",
      source: "curseforge",
      kind: "world",
      slug: "lucky-block",
      title: t("demo.content.luckyTitle"),
      description: t("demo.content.luckyDesc"),
      author: "DemoStudio",
      icon_url: "",
      downloads: 860_000,
      updated: "2026-04-02T17:30:00Z",
      categories: [t("demo.category.adventure")],
    },
    {
      id: "better-mc",
      source: "modrinth",
      kind: "modpack",
      slug: "better-mc",
      title: "Better MC",
      description: t("demo.content.betterDesc"),
      author: "LunaPixel",
      icon_url: "",
      downloads: 3_200_000,
      updated: "2026-10-28T07:45:00Z",
      categories: [t("demo.category.modpack")],
    },
  ];
}

/** 演示里每个项目给出的版本数量。 */
const DEMO_CONTENT_VERSION_COUNT = 4;

/** 演示里各实例的默认独立设置。 */
function demoInstanceSettings(): InstanceSettings {
  return { ...DEFAULT_INSTANCE_SETTINGS };
}

/** 一条演示内容条目。 */
function demoItem(
  name: string,
  fileName: string,
  size: number,
  modified: string,
  extra: string,
  enabled = true,
): ContentItem {
  return {
    name,
    file_name: fileName,
    base_name: fileName.replace(/\.[^.]+$/, ""),
    enabled,
    size,
    modified,
    extra,
  };
}

/** 演示内容的显示文案键（按稳定的 `file_name` 取，切换语言后仍取当前语言）。 */
const DEMO_CONTENT_TEXT: Record<string, { name?: MessageKey; extra?: MessageKey }> = {
  "miyin-pack.zip": { name: "demo.content.miyinPackTitle", extra: "demo.category.resourcePack" },
  "vanilla-hd.zip": { name: "demo.content.vanillaHd", extra: "demo.category.resourcePack" },
  "complementary.zip": { extra: "demo.category.shaderPack" },
  新的世界: { name: "demo.content.newWorld", extra: "demo.category.survival" },
  创造测试: { name: "demo.content.creativeTest", extra: "demo.category.creative" },
  弥音服务器: { name: "demo.content.miyinServer" },
  原版生存: { name: "demo.content.vanillaSurvival" },
};

/** 按当前语言取一条演示内容的显示名与补充信息。 */
function localizeContentItem(item: ContentItem): ContentItem {
  const keys = DEMO_CONTENT_TEXT[item.file_name];
  if (!keys) return { ...item };
  return {
    ...item,
    name: keys.name ? t(keys.name) : item.name,
    extra: keys.extra ? t(keys.extra) : item.extra,
  };
}

/** 演示里的实例内容：按加载器给几条例目，便于查看启禁用与删除。 */
function demoContent(instance: Instance): InstanceContent {
  const modded = instance.loader !== "vanilla";
  const loader = instance.loader;
  return {
    mods: modded
      ? [
          demoItem("Sodium", "sodium-fabric-0.6.5.jar", 1_254_400, "2026-11-02T12:00:00Z", instance.version + " · " + loader),
          demoItem("Lithium", "lithium-fabric-0.14.3.jar", 642_100, "2026-11-02T12:05:00Z", instance.version + " · " + loader),
          demoItem("Iris", "iris-fabric-1.7.6.jar", 2_310_000, "2026-10-18T09:30:00Z", instance.version + " · " + loader, false),
        ]
      : [],
    resource_packs: [
      demoItem(t("demo.content.miyinPackTitle"), "miyin-pack.zip", 8_400_000, "2026-09-21T15:20:00Z", t("demo.category.resourcePack")),
      demoItem(t("demo.content.vanillaHd"), "vanilla-hd.zip", 12_800_000, "2026-08-30T10:10:00Z", t("demo.category.resourcePack"), false),
    ],
    shader_packs: [
      demoItem("Complementary", "complementary.zip", 4_200_000, "2026-09-01T08:00:00Z", t("demo.category.shaderPack")),
    ],
    worlds: [
      demoItem(t("demo.content.newWorld"), "新的世界", 48_200_000, "2026-12-20T20:10:00Z", t("demo.category.survival")),
      demoItem(t("demo.content.creativeTest"), "创造测试", 12_400_000, "2026-11-11T19:40:00Z", t("demo.category.creative")),
    ],
    screenshots: [
      demoItem("2026-12-20_20.11.03.png", "2026-12-20_20.11.03.png", 1_820_000, "2026-12-20T20:11:03Z", "1920×1080"),
      demoItem("2026-12-18_21.02.44.png", "2026-12-18_21.02.44.png", 1_640_000, "2026-12-18T21:02:44Z", "1920×1080"),
    ],
    servers: [
      demoItem(t("demo.content.miyinServer"), "弥音服务器", 0, "2026-11-20T13:00:00Z", "play.miyin.example"),
      demoItem(t("demo.content.vanillaSurvival"), "原版生存", 0, "2026-10-05T18:00:00Z", "mc.example.org:25565"),
    ],
  };
}

/**
 * 演示安装走过的阶段。
 *
 * `total` 是后端 `done/total` 里的那个量：`client` 阶段单位是**字节**（客户端 jar 的体积），
 * 其余阶段是**文件数**；`total` 为 0 表示该阶段没有确定的量（进度条走不确定态）。
 * `bytes` 只用于聚合的 `bytes_done / bytes_total`（`natives` 是解压、不下载）。
 */
export const DEMO_INSTALL_STAGES: {
  stage: string;
  total: number;
  bytes: number;
}[] = [
  { stage: "manifest", total: 0, bytes: 0 },
  { stage: "version", total: 0, bytes: 0 },
  { stage: "client", total: 25 * 1024 * 1024, bytes: 25 * 1024 * 1024 },
  { stage: "libraries", total: 42, bytes: 42 * 1024 * 1024 },
  { stage: "natives", total: 8, bytes: 0 },
  { stage: "assets", total: 320, bytes: 96 * 1024 * 1024 },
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
export function demoLaunchPrepare(): {
  stage: string;
  message: string;
  done: number;
  total: number;
  bytes_done: number;
  bytes_total: number;
}[] {
  return [
    {
      stage: "libraries",
      message: t("demo.launch.completing", { done: 1, total: 2 }),
      done: 1,
      total: 2,
      bytes_done: 4 * 1024 * 1024,
      bytes_total: 12 * 1024 * 1024,
    },
    {
      stage: "libraries",
      message: t("demo.launch.completing", { done: 2, total: 2 }),
      done: 2,
      total: 2,
      bytes_done: 9 * 1024 * 1024,
      bytes_total: 12 * 1024 * 1024,
    },
    {
      stage: "done",
      message: t("demo.launch.complete"),
      done: 1,
      total: 1,
      bytes_done: 12 * 1024 * 1024,
      bytes_total: 12 * 1024 * 1024,
    },
  ];
}
/** 演示启动：正常启动会依次吐出来的日志行。 */
export function demoLaunchLines(): string[] {
  return [
    t("demo.launch.lineJava"),
    t("demo.launch.lineJavaVersion"),
    t("demo.launch.lineVerify"),
    "LWJGL version 3.3.2",
    "Setting user: {name}",
    "Backend library: LWJGL version 3.3.2",
    "Sound engine started",
    "Created: 1024x512 textures-atlas",
    "Started rendering",
  ];
}
/** 演示启动：以 `crash` 开头的实例会推的崩溃报告（方便看崩溃窗口）。 */
export function demoCrashReport(): string {
  return [
    "---- Minecraft Crash Report ----",
    t("demo.crash.comment"),
    "",
    "Description: Rendering overlay",
    "",
    t("demo.crash.exception"),
    "\tat net.minecraft.client.renderer.GameRenderer.render(GameRenderer.java:1024)",
    "\tat net.minecraft.client.Minecraft.runTick(Minecraft.java:1145)",
    "",
    "-- System Details --",
    "Details:",
    "\tMinecraft Version: 1.21.4",
    "\tJava Version: 17.0.9, Microsoft",
    "\tOperating System: Windows 11, amd64",
    "",
  ].join("\n");
}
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

/** 演示账号头像的配色：皮肤 / 头发 / 眼睛 / 底色。 */
const DEMO_AVATAR_PALETTES: ReadonlyArray<readonly [string, string, string, string]> = [
  ["#f0c8a0", "#4a3728", "#2b2b2b", "#3b5bdb"],
  ["#e8b98a", "#1f1f1f", "#26292e", "#2f9e44"],
  ["#d8a06a", "#b5651d", "#2b2b2b", "#9c36b5"],
  ["#f6d3b0", "#8b5a2b", "#26292e", "#e8590c"],
];

/**
 * 演示账号头像：64×64 像素脸，编码成 SVG data URI。
 *
 * 纯字符串生成，不请求网络；配色与五官由种子散列决定，同一账号结果稳定。
 */
function demoAvatar(seed: string): string {
  let hash = 0x811c9dc5;
  for (let index = 0; index < seed.length; index += 1) {
    hash = (hash ^ seed.charCodeAt(index)) >>> 0;
    hash = Math.imul(hash, 0x01000193) >>> 0;
  }
  const [skin, hair, eye, background] = DEMO_AVATAR_PALETTES[hash % DEMO_AVATAR_PALETTES.length];
  const eyeY = 32 + (((hash >>> 4) & 1) === 0 ? 0 : 8);
  const mouthWidth = [8, 16, 24][(hash >>> 5) % 3];
  const hairHeight = 8 + (((hash >>> 7) & 1) === 0 ? 8 : 16);
  const svg =
    '<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64" shape-rendering="crispEdges">' +
    `<rect width="64" height="64" fill="${background}"/>` +
    `<rect x="8" y="8" width="48" height="48" fill="${skin}"/>` +
    `<rect x="8" y="8" width="48" height="${hairHeight}" fill="${hair}"/>` +
    `<rect x="16" y="${eyeY}" width="8" height="8" fill="${eye}"/>` +
    `<rect x="40" y="${eyeY}" width="8" height="8" fill="${eye}"/>` +
    `<rect x="${32 - mouthWidth / 2}" y="48" width="${mouthWidth}" height="8" fill="${eye}"/>` +
    "</svg>";
  return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
}

/** 演示截图缩略图的配色：天空 / 地面 / 太阳。 */
const DEMO_THUMBNAIL_PALETTES: ReadonlyArray<readonly [string, string, string]> = [
  ["#4dabf7", "#2b8a3e", "#ffd43b"],
  ["#748ffc", "#5c940d", "#fff3bf"],
  ["#66d9e8", "#37b24d", "#ffa94d"],
  ["#a5d8ff", "#2f9e44", "#ffec99"],
];

/**
 * 演示截图缩略图：160×90 的方块风景，编码成 SVG data URI。
 *
 * 纯字符串生成，不请求网络；同一文件名结果稳定。
 */
function demoThumbnail(seed: string): string {
  let hash = 0x811c9dc5;
  for (let index = 0; index < seed.length; index += 1) {
    hash = (hash ^ seed.charCodeAt(index)) >>> 0;
    hash = Math.imul(hash, 0x01000193) >>> 0;
  }
  const [sky, ground, sun] = DEMO_THUMBNAIL_PALETTES[hash % DEMO_THUMBNAIL_PALETTES.length];
  const sunX = 16 + (hash % 5) * 28;
  const groundY = 54 + ((hash >>> 3) % 3) * 8;
  const svg =
    '<svg xmlns="http://www.w3.org/2000/svg" width="160" height="90" viewBox="0 0 160 90" shape-rendering="crispEdges">' +
    `<rect width="160" height="90" fill="${sky}"/>` +
    `<rect x="${sunX}" y="12" width="16" height="16" fill="${sun}"/>` +
    `<rect x="0" y="${groundY}" width="160" height="${90 - groundY}" fill="${ground}"/>` +
    `<rect x="0" y="${groundY}" width="160" height="4" fill="${sun}" opacity="0.35"/>` +
    "</svg>";
  return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
}

/** 演示后端：数据全在内存，定时器模拟下载进度。 */
export function createDemoApi(): LauncherApi {
  let version = DEMO_VERSION;
  let settings: Settings = {
    ...defaultSettings(),
    java_path: "C:\\Program Files\\Java\\jdk-21\\bin\\javaw.exe",
    max_memory_mb: 4096,
    selected_instance: DEMO_INSTANCES[0].id,
    selected_account: "offline:miyin",
  };

  /**
   * 拼接演示路径用的游戏目录：默认（`".minecraft"` 或空串）解析成演示绝对目录，
   * 自定义路径直接使用设置值。
   */
  function demoGameDir(): string {
    return isDefaultGameDir(settings.game_dir) ? DEMO_GAME_DIR_ABS : settings.game_dir.trim();
  }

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

  /** 各实例的独立设置（未保存过的按缺省值处理）。 */
  const instanceSettingsStore = new Map<string, InstanceSettings>();
  /** 各实例的内容条目（首次读取时按加载器生成）。 */
  const instanceContentStore = new Map<string, InstanceContent>();
  /** 各实例已安装的加载器（原版实例没有条目）。 */
  const instanceLoaders = new Map<string, InstalledLoader[]>();

  /** 可用的 Java 运行时（下载完成会往里追加）。 */
  let javaRuntimes: JavaRuntime[] = demoJavaRuntimes();
  /** 正在下载的 Java（按主版本记）；取消时用来停计时器。 */
  const javaTimers = new Map<number, ReturnType<typeof setInterval>>();

  /** 各实例的存档备份（按实例 id 记，最新的在前）。 */
  const worldBackupStore = new Map<string, WorldBackup[]>();
  /** 各实例的服务器列表（`servers.dat`）；首次读取时按演示内容生成。 */
  const instanceServersStore = new Map<string, InstanceServer[]>();
  /** 各实例自定义图标的 data URI（设置后写入）。 */
  const instanceIconStore = new Map<string, string>();
  /** 由整合包导入生成的实例（可以「更新整合包」）。 */
  const modpackInstances = new Set<string>();
  /** NBT 文件内容（按 `实例 id|相对路径` 记）；写回后覆盖这里。 */
  const nbtStore = new Map<string, NBTNode>();
  /** 离线账号的皮肤设置（按账号 id 记）。 */
  const offlineSkins = new Map<string, OfflineSkin>();
  /** 下载缓存的大小与文件数（清空后归零）。 */
  let downloadCacheBytes = 12 * 1024 * 1024;
  let downloadCacheFiles = 42;

  function demoInstance(id: string): Instance {
    const found = instances.find((item) => item.id === id);
    if (!found) throw new Error(t("demo.error.instanceMissing", { id }));
    return found;
  }

  function demoAccount(id: string): Account {
    const found = accounts.find((item) => item.id === id);
    if (!found) throw new Error(t("demo.error.accountMissing"));
    return found;
  }

  /** 给由整合包导入的实例带上 `modpack` 标记。 */
  function withModpack(instance: Instance): Instance {
    return modpackInstances.has(instance.id) ? { ...instance, modpack: true } : instance;
  }

  /** 演示里没有真实皮肤文件：按种子生成一张预览图（data URI）。 */
  function demoSkinDataUri(seed: string): string {
    return demoAvatar(seed);
  }

  /** 演示里实例已安装的加载器：非原版实例按加载器默认版本生成一条，装了 OptiFine 时再补一条。 */
  function loaderListOf(instance: Instance): InstalledLoader[] {
    const installed: InstalledLoader[] = [];
    const loader = instance.loader.trim().toLowerCase();
    if (loader && loader !== "vanilla") {
      installed.push({ kind: loader, version: DEMO_LOADER_VERSION[loader] ?? "" });
    }
    const optifine = (instance.optifine ?? "").trim();
    if (optifine) installed.push({ kind: "optifine", version: optifine });
    return installed;
  }

  function contentOf(id: string): InstanceContent {
    const cached = instanceContentStore.get(id);
    if (cached) return cached;
    const content = demoContent(demoInstance(id));
    instanceContentStore.set(id, content);
    return content;
  }

  /** 内容分类 → 对应的存储字段（`ListInstanceContent` 的键名）。 */
  const CONTENT_FIELD: Record<string, keyof InstanceContent> = {
    mods: "mods",
    resourcepacks: "resource_packs",
    shaderpacks: "shader_packs",
    worlds: "worlds",
    screenshots: "screenshots",
  };

  function contentList(id: string, kind: ContentKind): ContentItem[] {
    const field = CONTENT_FIELD[kind];
    if (!field) throw new Error(t("demo.error.contentKind", { kind }));
    return contentOf(id)[field];
  }

  /** 演示里的服务器列表：默认取内容清单里的示例服务器。 */
  function serversOf(id: string): InstanceServer[] {
    const cached = instanceServersStore.get(id);
    if (cached) return cached;
    const list = contentOf(id).servers.map((item) => ({
      name: item.name,
      address: item.extra,
      accept_textures: false,
    }));
    instanceServersStore.set(id, list);
    return list;
  }

  /** 校验并返回演示里的新世界名（对齐后端的 `checkWorldName`）。 */
  function demoWorldName(raw: string, existing: string[]): string {
    const name = raw.trim();
    if (!name) throw new Error(t("demo.error.worldNameRequired"));
    if (name.length > 64 || /[\\/:]/.test(name) || name.includes("..")) {
      throw new Error(t("demo.error.worldNameCharset"));
    }
    const lower = name.toLowerCase();
    if (existing.some((item) => item.toLowerCase() === lower)) {
      throw new Error(t("demo.error.worldExists", { name }));
    }
    return name;
  }

  /** 把服务器列表写回内容清单，让 `ListInstanceContent` 的计数与条目跟着变。 */
  function syncServerContent(id: string, servers: InstanceServer[]): void {
    const content = contentOf(id);
    content.servers = servers.map((server) =>
      demoItem(server.name, server.address, 0, "", server.address),
    );
  }

  /** 「检查更新」的安装：把同名的旧文件换成新版本（演示里只改名称与修改时间）。 */
  async function updateDemoContent(instance: Instance, request: InstallContentRequest): Promise<void> {
    await delay(DEMO_INSTALL_CONTENT_MS);
    const base = request.version_id.slice(DEMO_UPDATE_VERSION_PREFIX.length);
    const content = contentOf(instance.id);
    const lists: ContentItem[][] = [content.mods, content.resource_packs, content.shader_packs];
    const list = lists.find((items) => items.some((item) => item.base_name === base));
    const existing = list?.find((item) => item.base_name === base);
    if (!existing) throw new Error(t("demo.error.contentMissing", { name: base }));
    const updated: ContentItem = {
      ...existing,
      name: t("demo.content.updatedName", { name: existing.name, version: "2.2.0" }),
      modified: new Date().toISOString(),
    };
    const replace = (items: ContentItem[]): ContentItem[] =>
      items.map((item) => (item === existing ? updated : item));
    content.mods = replace(content.mods);
    content.resource_packs = replace(content.resource_packs);
    content.shader_packs = replace(content.shader_packs);
    emitLog(t("demo.log.contentUpdated", { name: updated.name }));
  }

  // ---------- Java 运行时：下载模拟与手动添加 ----------

  function emitJavaProgress(event: JavaProgress): void {
    for (const handler of javaProgressHandlers) handler(event);
  }

  function emitJavaDone(event: JavaDone): void {
    for (const handler of javaDoneHandlers) handler(event);
  }

  function emitJavaError(event: JavaErrorEvent): void {
    for (const handler of javaErrorHandlers) handler(event);
  }

  /** 一次 Java 下载的完整进度帧（阶段顺序与 Go 侧的阶段名一致）。 */
  function buildJavaTicks(major: number): Omit<JavaProgress, "major">[] {
    const ticks: Omit<JavaProgress, "major">[] = [];
    for (const phase of demoJavaPhases()) {
      for (let step = 1; step <= JAVA_STEPS_PER_PHASE; step += 1) {
        const ratio = step / JAVA_STEPS_PER_PHASE;
        ticks.push({
          phase: phase.phase,
          message: phase.message + " Java " + major,
          done: phase.total > 0 ? Math.round(phase.total * ratio) : 0,
          total: phase.total,
        });
      }
    }
    return ticks;
  }

  /** Java 下载收尾：把新运行时加入列表并推送 `java:done`。 */
  function finishJavaInstall(major: number): void {
    javaTimers.delete(major);
    const runtime: JavaRuntime = {
      path: demoGameDir().replace(/\\[^\\]*$/, "") + "\\miyin\\data\\java\\" + major + "\\bin\\javaw.exe",
      version: major + ".0.4",
      major,
      vendor: "Eclipse Temurin",
      arch: "x86_64",
      source: "downloaded",
      label: t("demo.java.label", { major, version: major + ".0.4" }),
    };
    javaRuntimes = [...javaRuntimes.filter((item) => item.path !== runtime.path), runtime];
    emitLog(t("demo.log.javaInstalled", { major }));
    emitJavaDone({ major, runtime: { ...runtime } });
  }

  // ---------- NBT 文件：演示数据与读写 ----------

  /** 演示里的 NBT 文件清单：每个存档的 level.dat、首个存档的玩家数据与 servers.dat。 */
  function demoNbtEntries(instanceId: string): NBTFileEntry[] {
    const instance = demoInstance(instanceId);
    const content = contentOf(instanceId);
    const entries: NBTFileEntry[] = [];
    content.worlds.forEach((world, index) => {
      entries.push({
        path: "saves/" + world.file_name + "/level.dat",
        name: world.file_name + "/level.dat",
        kind: "world",
        size: 4_096,
        modified: world.modified,
      });
      if (index === 0) {
        entries.push({
          path: "saves/" + world.file_name + "/playerdata/00000000-0000-3000-8000-000000000000.dat",
          name: world.file_name + "/playerdata/00000000-0000-3000-8000-000000000000.dat",
          kind: "player",
          size: 1_536,
          modified: world.modified,
        });
      }
    });
    entries.push({
      path: "servers.dat",
      name: "servers.dat",
      kind: "server",
      size: 512,
      modified: instance.last_played ?? "2026-11-20T13:00:00Z",
    });
    return entries;
  }

  /** 演示里的 NBT 内容：按文件类别给出示例树。 */
  function defaultNbtTree(instanceId: string, entry: NBTFileEntry): NBTNode {
    const worldName = entry.name.includes("/")
      ? entry.name.split("/")[0]
      : t("demo.content.newWorld");
    if (entry.kind === "server") {
      const content = contentOf(instanceId);
      return {
        name: "",
        type: "compound",
        children: [
          {
            name: "servers",
            type: "list",
            element_type: "compound",
            children: content.servers.map((server) => ({
              name: "",
              type: "compound",
              children: [
                { name: "name", type: "string", value: server.name },
                { name: "ip", type: "string", value: server.extra },
              ],
            })),
          },
        ],
      };
    }
    if (entry.kind === "player") {
      return {
        name: "",
        type: "compound",
        children: [
          { name: "Health", type: "float", value: "20.0" },
          { name: "foodLevel", type: "int", value: "20" },
          { name: "XpLevel", type: "int", value: "30" },
          { name: "playerGameType", type: "int", value: "0" },
          { name: "OnGround", type: "byte", value: "1" },
          {
            name: "Pos",
            type: "list",
            element_type: "double",
            children: [
              { name: "", type: "double", value: "128.5" },
              { name: "", type: "double", value: "64.0" },
              { name: "", type: "double", value: "-256.5" },
            ],
          },
        ],
      };
    }
    return {
      name: "",
      type: "compound",
      children: [
        {
          name: "Data",
          type: "compound",
          children: [
            { name: "LevelName", type: "string", value: worldName },
            { name: "GameType", type: "int", value: "0" },
            { name: "hardcore", type: "byte", value: "0" },
            { name: "Difficulty", type: "byte", value: "2" },
            { name: "allowCommands", type: "byte", value: "1" },
            { name: "SpawnX", type: "int", value: "0" },
            { name: "SpawnY", type: "int", value: "64" },
            { name: "SpawnZ", type: "int", value: "0" },
            { name: "DayTime", type: "long", value: "1200" },
            { name: "RandomSeed", type: "long", value: "0" },
            {
              name: "GameRules",
              type: "compound",
              children: [{ name: "doDaylightCycle", type: "string", value: "true" }],
            },
            { name: "BiomeRange", type: "int_array", value: "-1,0,1" },
          ],
        },
      ],
    };
  }

  function nbtKey(instanceId: string, relativePath: string): string {
    return instanceId + "|" + relativePath;
  }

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
  const javaProgressHandlers = new Set<(event: JavaProgress) => void>();
  const javaDoneHandlers = new Set<(event: JavaDone) => void>();
  const javaErrorHandlers = new Set<(event: JavaErrorEvent) => void>();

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

  /** 一次安装要生成的实例；事件里的 `version` 用 {@link DemoInstallTarget.eventVersion}。 */
  interface DemoInstallTarget {
    eventVersion: string;
    id: string;
    name: string;
    version: string;
    loader: string;
    loaderVersion?: string;
    /** 与主加载器一起安装的 OptiFine 版本；空串表示不安装。 */
    optifineVersion?: string;
    /** 更新既有实例内容：实例条目与加载器保持不变。 */
    preserve?: boolean;
  }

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
          message: installStageTitle(stage.stage),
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
  function finishInstall(target: DemoInstallTarget): void {
    const id = target.id;
    const optifine = (target.optifineVersion ?? "").trim();
    if (!target.preserve && !instances.some((item) => item.id === id)) {
      instances = [
        ...instances,
        {
          id,
          name: target.name,
          version: target.version,
          loader: target.loader,
          path: demoGameDir() + "\\versions\\" + id,
          ...(optifine ? { optifine } : {}),
        },
      ];
    }
    const installed: InstalledLoader[] = [];
    if (target.loader !== "vanilla") {
      installed.push({
        kind: target.loader,
        version: target.loaderVersion || DEMO_LOADER_VERSION[target.loader] || "",
      });
    }
    if (optifine) installed.push({ kind: "optifine", version: optifine });
    if (!target.preserve && installed.length > 0) instanceLoaders.set(id, installed);
    emitInstallProgress({
      version: target.eventVersion,
      stage: "done",
      message: t("install.completed"),
      done: 0,
      total: 0,
      bytes_done: installBytesTotal,
      bytes_total: installBytesTotal,
      speed: 0,
    });
    emitLog(t("demo.log.installDone", { name: id }));
    const event: InstallDone = { version: target.eventVersion };
    for (const handler of installDoneHandlers) handler(event);
  }

  function startInstall(target: DemoInstallTarget): void {
    const ticks = buildInstallTicks();
    let index = 0;
    installingVersion = target.eventVersion;
    const emit = () => {
      const tick = ticks[index];
      emitInstallProgress({ version: target.eventVersion, ...tick });
    };
    // 先推第一帧：界面立刻有反馈，不用等第一个定时器周期
    emit();
    installTimer = setInterval(() => {
      index += 1;
      if (index >= ticks.length) {
        if (installTimer !== null) clearInterval(installTimer);
        installTimer = null;
        installingVersion = "";
        finishInstall(target);
        return;
      }
      emit();
    }, DEMO_INSTALL_TICK_MS);
  }

  /** 取消正在进行的安装：停止定时器并推送 `install:canceled`（之后可以开始新的安装）。 */
  function cancelInstall(): void {
    if (installTimer === null) throw new Error(t("demo.log.noInstall"));
    clearInterval(installTimer);
    installTimer = null;
    const version = installingVersion;
    installingVersion = "";
    emitLog(t("demo.log.installCanceled", { version }));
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
        crash_report: demoCrashReport(),
        reason: t("demo.crash.reason"),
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
    if (!instance) throw new Error(t("demo.error.instanceMissing", { id: instanceId }));
    if (launchTimers.has(instanceId)) throw new Error(t("demo.log.alreadyRunning"));

    const name = accounts.find((account) => isSelected(account))?.name ?? "Player";
    const output = [
      test
        ? t("demo.log.testLaunch")
        : t("demo.log.launch", { name: localizeInstance(instance).name }),
      ...demoLaunchLines().map((line) => line.replace("{name}", name)),
    ];
    const crash = shouldCrash(instance);
    launchLogs.set(instanceId, []);
    launchStarted.delete(instanceId);

    // 准备阶段：先推补全游戏文件的进度（对齐后端 launch:progress），再进入日志行
    let prepareIndex = 0;
    const emitPrepare = () => {
      const step = demoLaunchPrepare()[prepareIndex];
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
      if (prepareIndex < demoLaunchPrepare().length) {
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
        pushLaunchLine(instanceId, t("demo.crash.exception"));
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
      emitLog(t("demo.log.downloadDone", { name: task.name }));
    }
    emitDownload(task);
  }

  function startDownloadTimer(entry: DemoDownload): void {
    stopDownloadTimer(entry);
    entry.timer = setInterval(() => stepDownload(entry), DEMO_DOWNLOAD_TICK_MS);
  }

  function findDownload(id: string): DemoDownload {
    const entry = downloads.find((item) => item.task.id === id);
    if (!entry) throw new Error(t("demo.log.downloadMissing"));
    return entry;
  }

  // ---------- 账号：微软登录与外置登录 ----------

  const microsoftLoginHandlers = new Set<(event: MicrosoftLoginEvent) => void>();
  const microsoftProgressHandlers = new Set<(event: MicrosoftLoginProgress) => void>();
  /** 等待中的微软登录定时器；`null` 表示没有会话。 */
  let microsoftLoginTimer: ReturnType<typeof setTimeout> | null = null;
  let microsoftProgressTimer: ReturnType<typeof setTimeout> | null = null;
  let authServers: AuthServer[] = demoAuthServers();

  /** 等待选角色的外置登录会话（`ticket` → 服务器与候选角色）。 */
  const authlibTickets = new Map<string, { serverUrl: string; profiles: AuthProfile[] }>();

  /** 演示用外置登录凭据校验：服务器存在、用户名与密码非空。 */
  function demoAuthlibServer(serverUrl: string): AuthServer {
    const server = authServers.find((item) => item.url === serverUrl);
    if (!server) throw new Error(t("demo.error.authServerRequired"));
    return server;
  }

  /** 新建或更新外置账号；`uuid` 缺省时按离线规则生成。 */
  function saveAuthlibAccount(
    server: AuthServer,
    name: string,
    uuid: string = demoUuid(name),
  ): Account {
    const account: Account = {
      id: "authlib:" + name.toLowerCase(),
      type: "authlib",
      name,
      uuid,
      access_token: "demo-access-token",
      auth_server: server.url,
    };
    accounts = [...accounts.filter((item) => item.id !== account.id), account];
    return account;
  }

  function emitMicrosoftLogin(event: MicrosoftLoginEvent): void {
    for (const handler of microsoftLoginHandlers) handler(event);
  }

  function emitMicrosoftProgress(event: MicrosoftLoginProgress): void {
    for (const handler of microsoftProgressHandlers) handler(event);
  }

  function stopMicrosoftLogin(): void {
    if (microsoftLoginTimer !== null) {
      clearTimeout(microsoftLoginTimer);
      microsoftLoginTimer = null;
    }
    if (microsoftProgressTimer !== null) {
      clearTimeout(microsoftProgressTimer);
      microsoftProgressTimer = null;
    }
  }

  /** 演示里的微软登录：固定延时之后新增并选中一个微软账号。 */
  function finishMicrosoftLogin(): void {
    microsoftLoginTimer = null;
    const name = DEMO_MICROSOFT_ACCOUNT_NAME;
    const account: Account = {
      id: "microsoft:" + name.toLowerCase(),
      type: "microsoft",
      name,
      uuid: demoUuid(name),
      access_token: "demo-access-token",
      refresh_token: "demo-refresh-token",
      expires_at: Math.floor(Date.now() / 1000) + 3600,
      client_token: "demo-client-token",
    };
    accounts = [...accounts.filter((item) => item.id !== account.id), account];
    settings = { ...settings, selected_account: account.id };
    emitLog(t("demo.log.microsoftOk", { name }));
    emitMicrosoftLogin({ ok: true, account: { ...account, selected: true }, error: "" });
  }

  // ---------- 远程内容浏览 ----------

  /** 演示里一个项目给出的版本列表（最新在前）。 */
  function contentVersionsOf(
    project: ContentProject,
    gameVersion: string,
    loader: string,
  ): ContentVersion[] {
    const game = gameVersion.trim() || demoModpackPreview().minecraft_version;
    const loaders =
      project.kind === "mod"
        ? loader
          ? [loader]
          : ["fabric", "forge"]
        : project.kind === "shader"
          ? ["iris", "optifine"]
          : [];
    const extension = project.kind === "mod" ? ".jar" : ".zip";
    const base = Date.parse(project.updated) || Date.now();
    return Array.from({ length: DEMO_CONTENT_VERSION_COUNT }, (_, index) => {
      const minor = DEMO_CONTENT_VERSION_COUNT - index;
      const versionNumber = minor + ".0";
      const fileName = project.slug + "-" + versionNumber + extension;
      return {
        id: project.id + "-" + versionNumber,
        name: project.title + " " + versionNumber,
        version_number: versionNumber,
        game_versions: [game],
        loaders,
        files: [
          {
            url: "https://example.invalid/content/" + fileName,
            file_name: fileName,
            size: (2 + index) * 512 * 1024,
            sha1: "",
            primary: true,
          },
        ],
        date_published: new Date(base - index * 20 * 24 * 3600 * 1000).toISOString(),
        downloads: Math.max(1000, Math.round(project.downloads / (index + 2))),
        version_type: index < 2 ? "release" : "beta",
      };
    });
  }

  /** 演示里的安装延迟（毫秒）。 */
  const DEMO_INSTALL_CONTENT_MS = 400;

  function delay(ms: number): Promise<void> {
    return new Promise((resolve) => setTimeout(resolve, ms));
  }

  return {
    mode: "demo",

    async getVersion() {
      return version;
    },

    async checkUpdate(): Promise<UpdateCheck> {
      emitLog(t("demo.log.checkUpdate"));
      const latest = selectLatestRelease(demoReleases(), settings.network.receive_prerelease_updates);
      const available = latest ? compareVersions(latest.version, version) > 0 : false;
      emitLog(
        latest
          ? t(available ? "demo.log.updateFound" : "demo.log.updateLatest", {
              version: latest.version,
            })
          : t("demo.log.noVersion"),
      );
      return { current: version, latest, available, via: "demo" };
    },

    downloadUpdate(target: string): Promise<Staged> {
      const releases = demoReleases();
      const release = releases.find((item) => item.version === target) ?? releases[0];
      const total = release.assets[0]?.size ?? 8 * 1024 * 1024;
      const steps = 12;

      return new Promise((resolve) => {
        let step = 0;
        emitLog(t("demo.log.startDownload", { version: release.version }));
        emitProgress({ done: 0, total });
        const timer = setInterval(() => {
          step += 1;
          const done = Math.min(total, Math.round((total * step) / steps));
          emitProgress({ done, total });
          if (step >= steps) {
            clearInterval(timer);
            emitLog(t("demo.log.downloaded"));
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
      emitLog(t("demo.log.applying"));
    },

    async getSettings() {
      return { ...settings, network: { ...settings.network }, download: { ...settings.download } };
    },

    async saveSettings(next: Settings) {
      // 后端把空串、`.minecraft` 与启动器目录下的默认目录视为同一状态，保存后统一回 `.minecraft`
      const dir = next.game_dir.trim();
      const gameDir =
        isDefaultGameDir(dir) || dir.toLowerCase() === DEMO_GAME_DIR_ABS.toLowerCase()
          ? DEFAULT_GAME_DIR
          : dir;
      settings = {
        ...next,
        game_dir: gameDir,
        network: { ...next.network },
        download: { ...next.download },
      };
      accounts = accounts.map((account) => ({ ...account, selected: isSelected(account) }));
    },

    async getSystemMemory(): Promise<SystemMemory> {
      return demoSystemMemory();
    },

    async pickCustomBackground() {
      emitLog(t("demo.log.customBackground"));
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
      // 对齐后端：没有有效选中项时按实际实例列表选第一个，列表为空时清空选中。
      const selected = settings.selected_instance;
      const valid = instances.some((item) => item.id === selected);
      const nextSelected = valid ? selected : (instances[0]?.id ?? "");
      if (nextSelected !== selected) settings = { ...settings, selected_instance: nextSelected };
      return instances.map((item) => withModpack(localizeInstance(item)));
    },

    async listAccounts() {
      return accounts.map((account) => ({ ...account, selected: isSelected(account) }));
    },

    async addOfflineAccount(name) {
      const trimmed = name.trim();
      if (!trimmed) throw new Error(t("demo.error.accountEmpty"));
      if (accounts.some((account) => account.type === "offline" && account.name === trimmed)) {
        throw new Error(t("demo.error.accountExists"));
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
      if (!accounts.some((account) => account.id === id)) {
        throw new Error(t("demo.error.accountMissing"));
      }
      settings = { ...settings, selected_account: id };
      accounts = accounts.map((account) => ({ ...account, selected: isSelected(account) }));
    },

    async getAccountAvatar(id) {
      const account = accounts.find((item) => item.id === id);
      if (!account) throw new Error(t("demo.error.accountMissing"));
      return demoAvatar(account.id);
    },

    async getAccountAvatarOrFallback(id) {
      const account = demoAccount(id);
      return demoAvatar(account.id);
    },

    async getAccountSkin(id): Promise<AccountSkin> {
      const account = demoAccount(id);
      if (account.type !== "offline") {
        return {
          model: "wide",
          source: "sessionserver",
          data_uri: demoSkinDataUri(account.id),
          offline: false,
        };
      }
      const skin = offlineSkins.get(account.id);
      if (!skin || skin.source === "default") {
        return { model: "wide", source: "default", data_uri: "", offline: true };
      }
      return {
        model: skin.model === "slim" ? "slim" : "wide",
        source: skin.source,
        data_uri: demoSkinDataUri(account.id + ":" + skin.source),
        offline: true,
      };
    },

    async setOfflineSkin(id, skin): Promise<Account> {
      const account = demoAccount(id);
      if (account.type !== "offline") throw new Error(t("demo.error.offlineOnly"));
      const source = skin.source;
      if (source === "local" && !String(skin.skin_path ?? "").trim()) {
        throw new Error(t("demo.error.skinPathMissing"));
      }
      if (source === "custom_skin_loader_api" && !String(skin.csl_api ?? "").trim()) {
        throw new Error(t("demo.error.cslApiMissing"));
      }
      const normalized: OfflineSkin = {
        source,
        model: skin.model === "slim" ? "slim" : skin.model === "wide" ? "wide" : "",
        ...(source === "custom_skin_loader_api"
          ? { csl_api: String(skin.csl_api ?? "").trim() }
          : {}),
        ...(source === "local" ? { skin_path: String(skin.skin_path ?? "").trim() } : {}),
      };
      offlineSkins.set(account.id, normalized);
      emitLog(t("demo.log.skinUpdated", { name: account.name }));
      return { ...account, selected: isSelected(account) };
    },

    async clearOfflineSkin(id): Promise<Account> {
      const account = demoAccount(id);
      if (account.type !== "offline") throw new Error(t("demo.error.offlineOnly"));
      offlineSkins.delete(account.id);
      emitLog(t("demo.log.skinCleared", { name: account.name }));
      return { ...account, selected: isSelected(account) };
    },

    async uploadAccountSkin(id, skinPath, model) {
      const account = demoAccount(id);
      if (account.type === "offline") throw new Error(t("demo.error.skinUploadOffline"));
      if (!String(skinPath ?? "").trim()) throw new Error(t("demo.error.skinFileMissing"));
      emitLog(t("demo.log.skinUploaded", { path: skinPath }));
      void model;
    },

    async canUploadAccountSkin(id): Promise<boolean> {
      const account = demoAccount(id);
      return account.type !== "offline";
    },

    async pickSkinFile(): Promise<string> {
      return "C:\\Users\\demo\\Pictures\\skin.png";
    },

    async refreshAccount(id): Promise<Account> {
      const account = demoAccount(id);
      if (account.type === "offline") throw new Error(t("demo.error.refreshOffline"));
      emitLog(t("demo.log.accountRefreshed", { name: account.name }));
      return { ...account, selected: isSelected(account) };
    },

    async startMicrosoftLogin(flow: MicrosoftLoginFlow): Promise<MicrosoftLogin> {
      stopMicrosoftLogin();
      emitLog(t("demo.log.microsoftStart"));
      const session = flow === "device" ? DEMO_MICROSOFT_DEVICE_LOGIN : DEMO_MICROSOFT_BROWSER_LOGIN;
      microsoftProgressTimer = setTimeout(() => {
        microsoftProgressTimer = null;
        emitMicrosoftProgress({
          flow: session.flow,
          stage: session.flow === "device" ? "device-authorized" : "browser-authorized",
        });
      }, DEMO_MICROSOFT_PROGRESS_MS);
      microsoftLoginTimer = setTimeout(finishMicrosoftLogin, DEMO_MICROSOFT_LOGIN_MS);
      return { ...session };
    },

    async cancelMicrosoftLogin() {
      if (microsoftLoginTimer === null && microsoftProgressTimer === null) return;
      stopMicrosoftLogin();
      emitLog(t("demo.log.microsoftCancel"));
    },

    async openUrl(url: string) {
      if (!/^https?:\/\//i.test(url)) throw new Error(t("demo.error.linkScheme"));
      emitLog(t("demo.log.openUrl", { url }));
    },

    async listAuthServers(): Promise<AuthServer[]> {
      return authServers.map(localizeAuthServer);
    },

    async addAuthServer(url: string): Promise<AuthServer> {
      const target = url.trim();
      if (!/^https?:\/\//i.test(target)) throw new Error(t("demo.error.urlScheme"));
      const existing = authServers.find((item) => item.url === target);
      if (existing) throw new Error(t("demo.error.authServerExists"));
      const host = target.replace(/^https?:\/\//i, "").split("/")[0];
      const server: AuthServer = {
        url: target,
        name: host,
        register_url: target.replace(/\/api\/yggdrasil\/?$/i, "") + "/register",
      };
      authServers = [...authServers, server];
      emitLog(t("demo.log.authServerAdded", { name: server.name }));
      return { ...server };
    },

    async removeAuthServer(url: string) {
      const next = authServers.filter((item) => item.url !== url);
      if (next.length === authServers.length) throw new Error(t("demo.error.authServerMissing"));
      authServers = next;
      for (const [ticket, pending] of [...authlibTickets]) {
        if (pending.serverUrl === url) authlibTickets.delete(ticket);
      }
      accounts = accounts.filter(
        (account) => !(account.type === "authlib" && account.auth_server === url),
      );
      if (!accounts.some((account) => account.id === settings.selected_account)) {
        settings = { ...settings, selected_account: accounts[0]?.id ?? "" };
      }
      accounts = accounts.map((account) => ({ ...account, selected: isSelected(account) }));
      emitLog(t("demo.log.authServerRemoved", { url }));
    },

    async addAuthlibAccount(serverUrl: string, username: string, password: string) {
      const server = demoAuthlibServer(serverUrl);
      const name = username.trim();
      if (!name) throw new Error(t("demo.error.usernameRequired"));
      if (!password) throw new Error(t("demo.error.passwordRequired"));
      const account = saveAuthlibAccount(server, name);
      emitLog(t("demo.log.authlibOk", { name }));
      return { ...account, selected: isSelected(account) };
    },

    async beginAuthlibLogin(serverUrl: string, username: string, password: string) {
      const server = demoAuthlibServer(serverUrl);
      const name = username.trim();
      if (!name) throw new Error(t("demo.error.usernameRequired"));
      if (!password) throw new Error(t("demo.error.passwordRequired"));
      // 演示用的多角色账号：返回选角会话，由 CompleteAuthlibLogin 收尾
      if (name.toLowerCase() === DEMO_AUTHLIB_MULTI_USER) {
        const profiles: AuthProfile[] = DEMO_AUTHLIB_PROFILES.map((profile) => ({
          id: demoUuid(profile),
          name: profile,
        }));
        authlibTickets.set(DEMO_AUTHLIB_TICKET, { serverUrl: server.url, profiles });
        emitLog(t("demo.log.authlibSelect", { count: profiles.length }));
        return { profiles: profiles.map((item) => ({ ...item })), ticket: DEMO_AUTHLIB_TICKET };
      }
      const account = saveAuthlibAccount(server, name);
      emitLog(t("demo.log.authlibOk", { name }));
      return { account: { ...account, selected: isSelected(account) }, profiles: [], ticket: undefined };
    },

    async completeAuthlibLogin(ticket: string, profileId: string) {
      const pending = authlibTickets.get(ticket);
      if (!pending) throw new Error(t("demo.error.authlibTicket"));
      const profile = pending.profiles.find((item) => item.id === profileId);
      if (!profile) throw new Error(t("demo.error.authlibProfile"));
      const server = demoAuthlibServer(pending.serverUrl);
      authlibTickets.delete(ticket);
      const account = saveAuthlibAccount(server, profile.name, profile.id);
      emitLog(t("demo.log.authlibOk", { name: account.name }));
      return { ...account, selected: isSelected(account) };
    },

    async pickModpackFile(): Promise<string> {
      emitLog(t("demo.log.modpackPicked"));
      return DEMO_MODPACK_PATH;
    },

    async previewModpack(path: string): Promise<ModpackPreview> {
      if (!path.trim()) throw new Error(t("demo.error.modpackNotPicked"));
      emitLog(t("demo.log.modpackPreview"));
      return demoModpackPreview();
    },

    async importModpack(path: string, instanceName: string) {
      if (installTimer !== null) throw new Error(t("demo.error.installBusy"));
      if (!path.trim()) throw new Error(t("demo.error.modpackNotPicked"));
      const preview = demoModpackPreview();
      const name = instanceName.trim() || preview.name;
      const invalid = validateInstanceName(name);
      if (invalid) throw new Error(invalid);
      if (instances.some((item) => item.id === name)) {
        throw new Error(t("demo.error.instanceExists", { name }));
      }
      emitLog(t("demo.log.modpackImport", { name }));
      modpackInstances.add(name);
      startInstall({
        eventVersion: name,
        id: name,
        name,
        version: preview.minecraft_version,
        loader: preview.loader,
        loaderVersion: preview.loader_version,
      });
    },

    async exportModpack(instanceId: string): Promise<string> {
      demoInstance(instanceId);
      const path = demoGameDir() + "\\整合包-" + instanceId + ".mrpack";
      emitLog(t("demo.log.modpackExported", { path }));
      return path;
    },

    async searchContent(request: ContentSearchRequest): Promise<ContentSearchResult> {
      const needle = request.query.trim().toLowerCase();
      const matched = demoContentProjects().filter((item) => {
        if (item.source !== request.source || item.kind !== request.kind) return false;
        const category = String(request.category ?? "").trim();
        if (category && !item.categories.includes(category)) return false;
        if (!needle) return true;
        return [item.title, item.slug, item.description, item.author].some((field) =>
          field.toLowerCase().includes(needle),
        );
      });
      const sorted = [...matched];
      if (request.sort === "downloads") sorted.sort((a, b) => b.downloads - a.downloads);
      else if (request.sort === "updated") sorted.sort((a, b) => b.updated.localeCompare(a.updated));
      const offset = Math.max(0, Math.floor(request.offset || 0));
      const limit = Math.max(1, Math.floor(request.limit || 20));
      const page = sorted.slice(offset, offset + limit);
      emitLog(t("demo.log.searchContent", { kind: request.kind, count: page.length }));
      return {
        items: page.map((item) => ({ ...item, categories: [...item.categories] })),
        total: sorted.length,
        has_more: offset + page.length < sorted.length,
      };
    },

    async listContentVersions(request: ContentVersionRequest): Promise<ContentVersion[]> {
      const project = demoContentProjects().find((item) => item.id === request.project_id);
      if (!project) throw new Error(t("demo.error.contentMissing", { name: request.project_id }));
      return contentVersionsOf(project, request.game_version, request.loader);
    },

    async installContent(request: InstallContentRequest): Promise<void> {
      const instance = demoInstance(request.instance_id);
      if (!request.version_id) throw new Error(t("demo.error.versionMissing"));
      // 「检查更新」给出的版本 id 形如 upd-<文件名>：按替换本地文件处理
      if (request.version_id.startsWith(DEMO_UPDATE_VERSION_PREFIX)) {
        await updateDemoContent(instance, request);
        return;
      }
      const project = demoContentProjects().find((item) => item.id === request.project_id);
      if (!project) throw new Error(t("demo.error.contentMissing", { name: request.project_id }));
      await delay(DEMO_INSTALL_CONTENT_MS);
      const extension = request.kind === "mod" ? ".jar" : ".zip";
      const fileName = project.slug + "-" + request.version_id.split("-").pop() + extension;
      const item = demoItem(
        project.title,
        fileName,
        (2 + DEMO_CONTENT_VERSION_COUNT) * 512 * 1024,
        new Date().toISOString(),
        project.author,
      );
      const content = contentOf(instance.id);
      if (request.kind === "mod") content.mods = [...content.mods, item];
      else if (request.kind === "resourcepack") content.resource_packs = [...content.resource_packs, item];
      else if (request.kind === "shader") content.shader_packs = [...content.shader_packs, item];
      else if (request.kind === "world") content.worlds = [...content.worlds, item];
      else throw new Error(t("demo.error.contentKind", { kind: request.kind }));
      emitLog(
        t("demo.log.contentInstalled", {
          title: project.title,
          instance: localizeInstance(instance).name,
        }),
      );
    },

    async listContentCategories(request: ContentCategoriesRequest): Promise<ContentCategory[]> {
      const seen = new Set<string>();
      const out: ContentCategory[] = [];
      for (const project of demoContentProjects()) {
        if (project.source !== request.source || project.kind !== request.kind) continue;
        for (const name of project.categories) {
          if (seen.has(name)) continue;
          seen.add(name);
          out.push({ id: name, name, kind: request.kind, children: [] });
        }
      }
      return out;
    },

    async getContentProject(
      source: string,
      kind: string,
      projectId: string,
    ): Promise<ContentProjectDetail> {
      const project = demoContentProjects().find(
        (item) => item.id === projectId && item.source === source && item.kind === kind,
      );
      if (!project) throw new Error(t("demo.error.contentMissing", { name: projectId }));
      return {
        ...project,
        categories: [...project.categories],
        body: project.description + "\n\n" + t("demo.content.body"),
        game_versions: [...DEMO_CONTENT_GAME_VERSIONS],
        loaders:
          kind === "mod" ? ["fabric", "quilt", "forge", "neoforge"] : kind === "shader" ? ["iris", "optifine"] : [],
      };
    },

    async checkInstanceContentUpdates(
      instanceId: string,
      kind: string,
      releaseOnly: boolean,
    ): Promise<LocalFileUpdate[]> {
      demoInstance(instanceId);
      const field = CONTENT_FIELD[kind];
      if (!field) throw new Error(t("demo.error.contentKind", { kind }));
      const items = contentOf(instanceId)[field];
      const first = items.find((item) => item.enabled) ?? items[0];
      if (!first) return [];
      const current = "2.0";
      const next = releaseOnly ? "2.1.0" : "2.2.0";
      return [
        {
          file_name: first.file_name,
          base_name: first.base_name,
          current_version_name: current,
          new_version_id: DEMO_UPDATE_VERSION_PREFIX + first.base_name,
          new_version_name: next,
          new_version_type: "release",
          new_date_published: "2026-12-01T00:00:00Z",
        },
      ];
    },

    async setContentMirrors(_enabled: boolean) {
      emitLog(t("demo.log.contentMirrors"));
    },

    async listGameVersions(): Promise<GameManifest> {
      emitLog(t("demo.log.loadManifest"));
      return normalizeGameManifest(DEMO_GAME_MANIFEST);
    },

    async installVersion(versionId: string) {
      if (installTimer !== null) throw new Error(t("demo.error.installBusy"));
      emitLog(t("demo.log.installStart", { name: versionId }));
      startInstall({
        eventVersion: versionId,
        id: "vanilla-" + versionId,
        name: versionId,
        version: versionId,
        loader: "vanilla",
      });
    },

    async cancelInstall() {
      cancelInstall();
    },

    async listLoaders(mcVersion: string): Promise<LoaderOption[]> {
      emitLog(t("demo.log.loadLoaders", { version: mcVersion }));
      return DEMO_LOADERS.map((item) => ({ ...item, versions: [...item.versions] }));
    },

    async installGame(request: InstallGameRequest) {
      if (installTimer !== null) throw new Error(t("demo.error.installBusy"));
      const version = request.version.trim();
      if (!version) throw new Error(t("demo.error.gameVersionMissing"));
      const loader = request.loader || "vanilla";
      const optifine = (request.optifine_version ?? "").trim();
      if (optifine && !supportsOptifine(loader)) {
        throw new Error(t("demo.error.optifineCombo"));
      }
      const instanceName =
        (request.instance_name ?? "").trim() || defaultInstallName(version, loader, optifine);
      if (instances.some((item) => item.id === instanceName)) {
        throw new Error(t("demo.error.instanceExists", { name: instanceName }));
      }
      emitLog(
        t("demo.log.installStartLoader", {
          version,
          loader: loader + (optifine ? " + OptiFine " + optifine : ""),
        }),
      );
      startInstall({
        eventVersion: instanceName,
        id: instanceName,
        name: instanceName,
        version,
        loader,
        loaderVersion: request.loader_version,
        optifineVersion: optifine,
      });
    },

    async renameInstance(id: string, newName: string) {
      demoInstance(id);
      const name = newName.trim();
      if (!name) throw new Error(t("demo.error.instanceNameRequired"));
      if (name !== id && instances.some((item) => item.id === name)) {
        throw new Error(t("demo.error.instanceExists", { name }));
      }
      instances = instances.map((item) =>
        item.id === id ? { ...item, id: name, name, path: demoGameDir() + "\\versions\\" + name } : item,
      );
      // 以实例 id 为键的缓存一并迁移
      const movedSettings = instanceSettingsStore.get(id);
      if (movedSettings) {
        instanceSettingsStore.delete(id);
        instanceSettingsStore.set(name, movedSettings);
      }
      const movedContent = instanceContentStore.get(id);
      if (movedContent) {
        instanceContentStore.delete(id);
        instanceContentStore.set(name, movedContent);
      }
      const movedLoaders = instanceLoaders.get(id);
      if (movedLoaders) {
        instanceLoaders.delete(id);
        instanceLoaders.set(name, movedLoaders);
      }
      if (modpackInstances.has(id)) {
        modpackInstances.delete(id);
        modpackInstances.add(name);
      }
      const movedBackups = worldBackupStore.get(id);
      if (movedBackups) {
        worldBackupStore.delete(id);
        worldBackupStore.set(name, movedBackups);
      }
      const movedServers = instanceServersStore.get(id);
      if (movedServers) {
        instanceServersStore.delete(id);
        instanceServersStore.set(name, movedServers);
      }
      const movedIcon = instanceIconStore.get(id);
      if (movedIcon) {
        instanceIconStore.delete(id);
        instanceIconStore.set(name, movedIcon);
      }
      if (settings.selected_instance === id) settings = { ...settings, selected_instance: name };
      emitLog(t("demo.log.instanceRenamed", { from: id, to: name }));
    },

    async duplicateInstance(id: string, newName: string) {
      const source = demoInstance(id);
      const name = newName.trim();
      if (!name) throw new Error(t("demo.error.instanceNameRequired"));
      if (instances.some((item) => item.id === name)) {
        throw new Error(t("demo.error.instanceExists", { name }));
      }
      instances = [
        ...instances,
        { ...source, id: name, name, path: demoGameDir() + "\\versions\\" + name },
      ];
      const sourceSettings = instanceSettingsStore.get(id);
      if (sourceSettings) instanceSettingsStore.set(name, { ...sourceSettings });
      instanceContentStore.set(name, JSON.parse(JSON.stringify(contentOf(id))) as InstanceContent);
      const sourceLoaders = instanceLoaders.get(id);
      if (sourceLoaders) instanceLoaders.set(name, sourceLoaders.map((item) => ({ ...item })));
      const sourceIcon = instanceIconStore.get(id);
      if (sourceIcon) instanceIconStore.set(name, sourceIcon);
      emitLog(t("demo.log.instanceCopied", { from: id, to: name }));
    },

    async deleteInstance(id: string) {
      demoInstance(id);
      instances = instances.filter((item) => item.id !== id);
      instanceSettingsStore.delete(id);
      instanceContentStore.delete(id);
      instanceLoaders.delete(id);
      modpackInstances.delete(id);
      worldBackupStore.delete(id);
      instanceServersStore.delete(id);
      instanceIconStore.delete(id);
      if (settings.selected_instance === id) {
        settings = { ...settings, selected_instance: instances[0]?.id ?? "" };
      }
      emitLog(t("demo.log.instanceDeleted", { name: id }));
    },

    async openInstanceFolder(id: string, sub?: string) {
      demoInstance(id);
      emitLog(t("demo.log.openInstanceFolder", { path: id + (sub ? "\\" + sub : "") }));
    },

    async openGameDir() {
      emitLog(t("demo.log.openGameDir"));
    },

    async removeLoader(instanceId: string) {
      const target = demoInstance(instanceId);
      const installed = instanceLoaders.get(instanceId) ?? loaderListOf(target);
      if (installed.length === 0) throw new Error(t("demo.error.noLoader"));
      instanceLoaders.delete(instanceId);
      instances = instances.map((item) =>
        item.id === instanceId ? { ...item, loader: "vanilla", optifine: undefined } : item,
      );
      emitLog(t("demo.log.loaderRemoved", { kind: target.loader }));
    },

    async getInstanceDetail(id: string): Promise<InstanceDetail> {
      const instance = demoInstance(id);
      const content = contentOf(id);
      return {
        instance: withModpack(localizeInstance(instance)),
        java_major: instance.java_major ?? 17,
        java_requirement_major: 17,
        settings: { ...(instanceSettingsStore.get(id) ?? demoInstanceSettings()) },
        loaders: (instanceLoaders.get(id) ?? loaderListOf(instance)).map((item) => ({ ...item })),
        content_counts: {
          mods: content.mods.length,
          resource_packs: content.resource_packs.length,
          shader_packs: content.shader_packs.length,
          worlds: content.worlds.length,
          screenshots: content.screenshots.length,
          servers: content.servers.length,
        },
        size_bytes: 512 * 1024 * 1024,
      };
    },

    async getInstanceSettings(id: string): Promise<InstanceSettings> {
      demoInstance(id);
      return { ...(instanceSettingsStore.get(id) ?? demoInstanceSettings()) };
    },

    async saveInstanceSettings(id: string, next: InstanceSettings) {
      demoInstance(id);
      instanceSettingsStore.set(id, {
        ...next,
        jvm_args: next.jvm_args ? [...next.jvm_args] : next.jvm_args,
        game_args: next.game_args ? [...next.game_args] : next.game_args,
      });
    },

    async listInstanceContent(id: string): Promise<InstanceContent> {
      demoInstance(id);
      const content = contentOf(id);
      return {
        mods: content.mods.map((item) => ({ ...item })),
        resource_packs: content.resource_packs.map(localizeContentItem),
        shader_packs: content.shader_packs.map(localizeContentItem),
        worlds: content.worlds.map(localizeContentItem),
        screenshots: content.screenshots.map((item) => ({ ...item })),
        servers: content.servers.map(localizeContentItem),
      };
    },

    async setContentEnabled(instanceId, kind, fileName, enabled) {
      demoInstance(instanceId);
      const item = contentList(instanceId, kind).find((entry) => entry.file_name === fileName);
      if (!item) throw new Error(t("demo.error.contentMissing", { name: fileName }));
      item.enabled = enabled;
    },

    async deleteContent(instanceId, kind, fileName) {
      demoInstance(instanceId);
      const field = CONTENT_FIELD[kind];
      if (!field) throw new Error(t("demo.error.contentKind", { kind }));
      const content = contentOf(instanceId);
      const next = content[field].filter((entry) => entry.file_name !== fileName);
      if (next.length === content[field].length) {
        throw new Error(t("demo.error.contentMissing", { name: fileName }));
      }
      content[field] = next;
    },

    async backupWorld(instanceId: string, world: string): Promise<string> {
      demoInstance(instanceId);
      const content = contentOf(instanceId);
      const target = content.worlds.find((item) => item.file_name === world || item.name === world);
      if (!target) throw new Error(t("demo.error.worldMissing", { name: world }));
      const backup = demoWorldBackups(instanceId, target.file_name);
      if (target.size > 0) backup.size = target.size;
      worldBackupStore.set(instanceId, [backup, ...(worldBackupStore.get(instanceId) ?? [])]);
      emitLog(t("demo.log.worldBackedUp", { path: backup.world }));
      return backup.path;
    },

    async listWorldBackups(instanceId: string): Promise<WorldBackup[]> {
      demoInstance(instanceId);
      return (worldBackupStore.get(instanceId) ?? []).map((item) => ({ ...item }));
    },

    async restoreWorldBackup(instanceId: string, backupPath: string): Promise<string> {
      demoInstance(instanceId);
      const backup = (worldBackupStore.get(instanceId) ?? []).find((item) => item.path === backupPath);
      if (!backup) throw new Error(t("demo.error.backupMissing"));
      emitLog(t("demo.log.worldRestored", { name: backup.world }));
      return backup.world;
    },

    async deleteWorldBackup(instanceId: string, backupPath: string) {
      demoInstance(instanceId);
      const list = worldBackupStore.get(instanceId) ?? [];
      const next = list.filter((item) => item.path !== backupPath);
      if (next.length === list.length) throw new Error(t("demo.error.backupMissing"));
      worldBackupStore.set(instanceId, next);
      emitLog(t("demo.log.backupDeleted", { path: fileNameFromPath(backupPath) }));
    },

    async copyWorld(instanceId: string, world: string, newName: string): Promise<string> {
      demoInstance(instanceId);
      const content = contentOf(instanceId);
      const source = content.worlds.find((item) => item.file_name === world || item.name === world);
      if (!source) throw new Error(t("demo.error.worldMissing", { name: world }));
      const name = demoWorldName(
        newName,
        content.worlds.map((item) => item.file_name),
      );
      content.worlds = [...content.worlds, { ...source, name, file_name: name, base_name: name }];
      emitLog(t("demo.log.worldCopied", { from: source.file_name, to: name }));
      return name;
    },

    async renameWorld(instanceId: string, world: string, newName: string): Promise<string> {
      demoInstance(instanceId);
      const content = contentOf(instanceId);
      const target = content.worlds.find((item) => item.file_name === world || item.name === world);
      if (!target) throw new Error(t("demo.error.worldMissing", { name: world }));
      const name = demoWorldName(
        newName,
        content.worlds.filter((item) => item !== target).map((item) => item.file_name),
      );
      content.worlds = content.worlds.map((item) =>
        item === target ? { ...item, name, file_name: name, base_name: name } : item,
      );
      emitLog(t("demo.log.worldRenamed", { from: target.file_name, to: name }));
      return name;
    },

    async exportWorld(instanceId: string, world: string): Promise<string> {
      demoInstance(instanceId);
      const content = contentOf(instanceId);
      const target = content.worlds.find((item) => item.file_name === world || item.name === world);
      if (!target) throw new Error(t("demo.error.worldMissing", { name: world }));
      const path = demoGameDir() + "\\存档-" + target.file_name + ".zip";
      emitLog(t("demo.log.worldExported", { path }));
      return path;
    },

    async importWorld(instanceId: string): Promise<string> {
      demoInstance(instanceId);
      const content = contentOf(instanceId);
      const base = t("demo.content.importedWorld");
      const taken = new Set(content.worlds.map((item) => item.file_name.toLowerCase()));
      let name = base;
      for (let seq = 2; taken.has(name.toLowerCase()); seq += 1) name = base + "-" + seq;
      content.worlds = [
        ...content.worlds,
        demoItem(name, name, 18_400_000, new Date().toISOString(), t("demo.category.survival")),
      ];
      emitLog(t("demo.log.worldImported", { name }));
      return name;
    },

    async listInstanceServers(instanceId: string): Promise<InstanceServer[]> {
      demoInstance(instanceId);
      return serversOf(instanceId).map((item) => ({ ...item }));
    },

    async saveInstanceServers(instanceId: string, servers: InstanceServer[]) {
      demoInstance(instanceId);
      const next: InstanceServer[] = [];
      for (const item of servers) {
        const address = String(item.address ?? "").trim();
        if (!address) throw new Error(t("demo.error.serverAddressRequired"));
        next.push({
          name: String(item.name ?? "").trim() || address,
          address,
          icon: item.icon ? String(item.icon) : undefined,
          accept_textures: item.accept_textures === true,
        });
      }
      instanceServersStore.set(instanceId, next);
      syncServerContent(instanceId, next);
      emitLog(t("demo.log.serversSaved", { count: next.length }));
    },

    async getScreenshotThumbnail(instanceId: string, fileName: string): Promise<string> {
      demoInstance(instanceId);
      const shot = contentOf(instanceId).screenshots.find((item) => item.file_name === fileName);
      if (!shot) throw new Error(t("demo.error.screenshotMissing", { name: fileName }));
      return demoThumbnail(fileName);
    },

    async pickInstanceIconFile(): Promise<string> {
      return "C:\\Users\\demo\\Pictures\\icon.png";
    },

    async setInstanceIcon(instanceId: string, imagePath: string) {
      demoInstance(instanceId);
      const path = imagePath.trim();
      if (!path) throw new Error(t("demo.error.iconPathMissing"));
      instanceIconStore.set(instanceId, demoAvatar("instance-icon:" + instanceId));
      instances = instances.map((item) =>
        item.id === instanceId ? { ...item, icon: "icon.png" } : item,
      );
      emitLog(t("demo.log.iconSet"));
    },

    async clearInstanceIcon(instanceId: string) {
      demoInstance(instanceId);
      instanceIconStore.delete(instanceId);
      instances = instances.map((item) =>
        item.id === instanceId ? { ...item, icon: undefined } : item,
      );
      emitLog(t("demo.log.iconCleared"));
    },

    async getInstanceIcon(instanceId: string): Promise<string> {
      demoInstance(instanceId);
      return instanceIconStore.get(instanceId) ?? "";
    },

    async updateModpack(instanceId: string) {
      const instance = demoInstance(instanceId);
      if (installTimer !== null) throw new Error(t("demo.error.installBusy"));
      if (!modpackInstances.has(instanceId)) {
        throw new Error(t("demo.error.modpackRecordMissing"));
      }
      emitLog(t("demo.log.modpackUpdate", { name: instanceId }));
      startInstall({
        eventVersion: instanceId,
        id: instanceId,
        name: localizeInstance(instance).name,
        version: instance.version,
        loader: instance.loader,
        preserve: true,
      });
    },

    async listNBTFiles(instanceId: string): Promise<NBTFileEntry[]> {
      return demoNbtEntries(instanceId);
    },

    async readNBTFile(instanceId: string, relativePath: string): Promise<NBTNode> {
      demoInstance(instanceId);
      const entry = demoNbtEntries(instanceId).find((item) => item.path === relativePath);
      if (!entry) throw new Error(t("demo.error.fileMissing", { path: relativePath }));
      const stored = nbtStore.get(nbtKey(instanceId, relativePath));
      if (stored) return JSON.parse(JSON.stringify(stored)) as NBTNode;
      return defaultNbtTree(instanceId, entry);
    },

    async writeNBTFile(instanceId: string, relativePath: string, root: NBTNode) {
      demoInstance(instanceId);
      const entry = demoNbtEntries(instanceId).find((item) => item.path === relativePath);
      if (!entry) throw new Error(t("demo.error.fileMissing", { path: relativePath }));
      if (!root || root.type !== "compound") throw new Error(t("demo.error.nbtRoot"));
      nbtStore.set(nbtKey(instanceId, relativePath), JSON.parse(JSON.stringify(root)) as NBTNode);
      emitLog(t("demo.log.nbtWritten", { path: relativePath }));
    },

    async listJavaRuntimes(): Promise<JavaRuntime[]> {
      return javaRuntimes.map((item) => ({
        ...item,
        label: t("demo.java.label", { major: item.major, version: item.version }),
        vendor: item.vendor || t("demo.java.unknownVendor"),
      }));
    },

    async installJava(request) {
      const major = Math.round(Number(request.major));
      if (
        !Number.isFinite(major) ||
        major < JAVA_MAJOR_RANGE.min ||
        major > JAVA_MAJOR_RANGE.max
      ) {
        throw new Error(
          t("demo.error.javaMajorUnsupported", {
            major: request.major,
            min: JAVA_MAJOR_RANGE.min,
            max: JAVA_MAJOR_RANGE.max,
          }),
        );
      }
      if (javaTimers.has(major)) throw new Error(t("demo.error.javaDownloading", { major }));
      if (major > DEMO_JAVA_MAX_AVAILABLE) {
        // 超出演示清单的版本：异步推一条 java:error，用于演示失败提示
        setTimeout(
          () => emitJavaError({ major, error: t("demo.error.javaPackageMissing", { major }) }),
          0,
        );
        return;
      }
      emitLog(t("demo.log.javaDownload", { major }));
      const ticks = buildJavaTicks(major);
      let index = 1;
      // 先推第一帧：界面立刻有反馈，不用等第一个定时器周期
      emitJavaProgress({ major, ...ticks[0] });
      const timer = setInterval(() => {
        if (index >= ticks.length) {
          clearInterval(timer);
          finishJavaInstall(major);
          return;
        }
        emitJavaProgress({ major, ...ticks[index] });
        index += 1;
      }, DEMO_JAVA_TICK_MS);
      javaTimers.set(major, timer);
    },

    async cancelJavaInstall(major: number) {
      const timer = javaTimers.get(major);
      if (timer === undefined) throw new Error(t("demo.error.javaNotDownloading", { major }));
      clearInterval(timer);
      javaTimers.delete(major);
      emitLog(t("demo.log.javaCanceled", { major }));
    },

    async addJavaPath(path: string) {
      const target = path.trim();
      if (!target) throw new Error(t("demo.error.javaPathInvalid"));
      if (!/[\\/](java|javaw)(\.exe)?$/i.test(target)) {
        throw new Error(t("demo.error.javaPathInvalid"));
      }
      if (javaRuntimes.some((item) => item.path.toLowerCase() === target.toLowerCase())) {
        throw new Error(t("demo.error.javaExists"));
      }
      const runtime: JavaRuntime = {
        path: target,
        version: "21.0.4",
        major: 21,
        vendor: "",
        arch: "x86_64",
        source: "custom",
        label: "",
      };
      javaRuntimes = [...javaRuntimes, runtime];
      emitLog(t("demo.log.javaAdded", { path: target }));
    },

    async removeJava(path: string) {
      const target = javaRuntimes.find((item) => item.path === path);
      if (!target) throw new Error(t("demo.error.javaMissing", { path }));
      if (target.source === "detected") {
        throw new Error(t("demo.error.javaRemoveBlocked", { path }));
      }
      javaRuntimes = javaRuntimes.filter((item) => item.path !== path);
      emitLog(
        t("demo.log.javaRemoved", {
          label: t("demo.java.label", { major: target.major, version: target.version }),
        }),
      );
    },

    async openJavaFolder() {
      emitLog(t("demo.log.openJavaFolder"));
    },

    async launchInstance(instanceId: string) {
      emitLog(t("demo.log.launch", { name: instanceId }));
      startLaunch(instanceId, false);
    },

    async testGame(instanceId: string) {
      emitLog(t("demo.log.testLaunchStart", { name: instanceId }));
      startLaunch(instanceId, true);
    },

    async stopLaunch(instanceId: string) {
      if (!launchTimers.has(instanceId)) throw new Error(t("demo.error.notRunning"));
      emitLog(t("demo.log.processStopped", { name: instanceId }));
      finishLaunch(instanceId, "stopped");
    },

    async generateLaunchScript(instanceId: string) {
      const instance = instances.find((item) => item.id === instanceId);
      if (!instance) throw new Error(t("demo.error.instanceMissing", { id: instanceId }));
      const path = demoGameDir() + "\\启动脚本-" + instanceId + ".bat";
      emitLog(t("demo.log.scriptExported", { path }));
      return path;
    },

    async getLaunchLog(instanceId: string) {
      return [...(launchLogs.get(instanceId) ?? [])];
    },

    async listDownloads() {
      return downloads.map((entry) => ({ ...entry.task }));
    },

    async pickDownloadFile(defaultName: string) {
      const name = defaultName.trim() || "download.bin";
      emitLog(t("demo.log.savePicked"));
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
      emitLog(t("demo.log.downloadAdded", { name: task.name }));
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

    async getDownloadCacheInfo(): Promise<DownloadCacheInfo> {
      return {
        dir: demoGameDir() + "\\cache",
        size_bytes: downloadCacheBytes,
        files: downloadCacheFiles,
      };
    },

    async clearDownloadCache() {
      downloadCacheBytes = 0;
      downloadCacheFiles = 0;
      emitLog(t("demo.log.cacheCleared"));
    },

    async openDataDir() {
      emitLog(t("demo.log.openFolder", { path: demoGameDir() }));
    },

    async openLogsDir() {
      emitLog(t("demo.log.openFolder", { path: demoGameDir() + "\\logs" }));
    },

    async exportLauncherLog(): Promise<string> {
      const path = demoGameDir() + "\\logs\\launcher.log";
      emitLog(t("demo.log.scriptExported", { path }));
      return path;
    },

    async exportTextFile(_content: string, suggestedName: string): Promise<string> {
      const name = sanitizeDemoName(suggestedName) || "export.log";
      const path = demoGameDir() + "\\logs\\" + name;
      emitLog(t("demo.log.scriptExported", { path }));
      return path;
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

    onMicrosoftLogin(handler) {
      microsoftLoginHandlers.add(handler);
      return () => microsoftLoginHandlers.delete(handler);
    },

    onMicrosoftProgress(handler) {
      microsoftProgressHandlers.add(handler);
      return () => microsoftProgressHandlers.delete(handler);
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

    onJavaProgress(handler) {
      javaProgressHandlers.add(handler);
      return () => javaProgressHandlers.delete(handler);
    },

    onJavaDone(handler) {
      javaDoneHandlers.add(handler);
      return () => javaDoneHandlers.delete(handler);
    },

    onJavaError(handler) {
      javaErrorHandlers.add(handler);
      return () => javaErrorHandlers.delete(handler);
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
