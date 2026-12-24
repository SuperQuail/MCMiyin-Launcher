/**
 * 演示后端（纯浏览器 `pnpm dev` 用）。
 *
 * 没有 Wails 运行时（`window.go.main.App` 不存在）时，`bridge.ts` 会退回这里：
 * 全部数据在内存中，更新下载与进度用本地定时器模拟。目的是在没有 Go 后端时也能运行界面，
 * 因此这里不访问网络、不写磁盘。
 */

import { fileNameFromPath, fileNameFromUrl } from "./download";
import { defaultInstallName, supportsOptifine } from "./installers";
import { validateInstanceName } from "./instances";
import {
  BACKGROUND_CUSTOM,
  DEFAULT_INSTANCE_SETTINGS,
  defaultSettings,
  normalizeGameManifest,
  type Account,
  type AuthServer,
  type ContentItem,
  type ContentKind,
  type ContentProject,
  type ContentSearchRequest,
  type ContentSearchResult,
  type ContentVersion,
  type ContentVersionRequest,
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
  type InstanceSettings,
  type LauncherApi,
  type LaunchDone,
  type LaunchErrorEvent,
  type LaunchLogEvent,
  type LaunchProgress,
  type LoaderOption,
  type MicrosoftLogin,
  type MicrosoftLoginEvent,
  type ModpackPreview,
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
export const DEMO_AUTH_SERVERS: AuthServer[] = [
  {
    url: "https://littleskin.example/api/yggdrasil",
    name: "示例皮肤站",
    register_url: "https://littleskin.example/register",
  },
  {
    url: "https://auth.example.org/api/yggdrasil",
    name: "社区认证服务器",
    register_url: "https://auth.example.org/register",
  },
];

/** 演示用的微软设备码登录会话（`StartMicrosoftLogin`）。 */
export const DEMO_MICROSOFT_LOGIN: MicrosoftLogin = {
  device_code: "miyin-demo-device-code",
  user_code: "MIYIN-DEMO",
  verification_uri: "https://www.microsoft.com/link",
  interval: 5,
  expires_in: 900,
};

/** 演示里的微软登录在多久之后完成（毫秒）。 */
export const DEMO_MICROSOFT_LOGIN_MS = 3000;

/** 演示里登录成功后新增的微软账号名。 */
export const DEMO_MICROSOFT_ACCOUNT_NAME = "MiyinMC";

/** 演示用的整合包预览（`PreviewModpack`）。 */
export const DEMO_MODPACK_PREVIEW: ModpackPreview = {
  name: "弥音整合包",
  version: "1.2.0",
  format: "mrpack",
  minecraft_version: "1.20.1",
  loader: "fabric",
  loader_version: "0.16.10",
  file_count: 24,
  description: "演示用的整合包信息。",
};

/** 演示里选中的整合包文件路径。 */
export const DEMO_MODPACK_PATH = "C:\\Users\\demo\\Downloads\\miyin-pack.mrpack";

/**
 * 演示用的远程内容项目（`SearchContent` 的数据源）。
 *
 * `source` 与 `kind` 决定它出现在哪个分类下：「世界」只有 CurseForge 的条目。
 * 演示数据不按游戏版本与加载器过滤（同一批项目对所有版本都可见）。
 */
export const DEMO_CONTENT_PROJECTS: ContentProject[] = [
  {
    id: "sodium",
    source: "modrinth",
    kind: "mod",
    slug: "sodium",
    title: "Sodium",
    description: "渲染优化模组，大幅提升帧率。",
    author: "CaffeineMC",
    icon_url: "",
    downloads: 42_000_000,
    updated: "2026-11-02T12:00:00Z",
    categories: ["优化", "渲染"],
  },
  {
    id: "lithium",
    source: "modrinth",
    kind: "mod",
    slug: "lithium",
    title: "Lithium",
    description: "优化游戏逻辑与服务端性能。",
    author: "CaffeineMC",
    icon_url: "",
    downloads: 28_500_000,
    updated: "2026-10-21T08:30:00Z",
    categories: ["优化"],
  },
  {
    id: "iris",
    source: "modrinth",
    kind: "mod",
    slug: "iris",
    title: "Iris Shaders",
    description: "在 Fabric 上加载光影包。",
    author: "CaffeineMC",
    icon_url: "",
    downloads: 21_300_000,
    updated: "2026-09-18T16:10:00Z",
    categories: ["光影"],
  },
  {
    id: "jei",
    source: "curseforge",
    kind: "mod",
    slug: "jei",
    title: "Just Enough Items",
    description: "查看物品与配方的辅助模组。",
    author: "mezz",
    icon_url: "",
    downloads: 210_000_000,
    updated: "2026-11-08T10:20:00Z",
    categories: ["工具"],
  },
  {
    id: "twilight",
    source: "curseforge",
    kind: "mod",
    slug: "twilight",
    title: "暮色森林",
    description: "新增一个探索维度的冒险模组。",
    author: "Benimatic",
    icon_url: "",
    downloads: 38_000_000,
    updated: "2026-08-30T14:00:00Z",
    categories: ["冒险"],
  },
  {
    id: "fresh-animations",
    source: "modrinth",
    kind: "resourcepack",
    slug: "fresh-animations",
    title: "Fresh Animations",
    description: "为生物增加动画的资源包。",
    author: "FreshLX",
    icon_url: "",
    downloads: 18_000_000,
    updated: "2026-10-05T09:15:00Z",
    categories: ["动画"],
  },
  {
    id: "miyin-pack",
    source: "modrinth",
    kind: "resourcepack",
    slug: "miyin-pack",
    title: "弥音材质包",
    description: "演示用的主题材质包。",
    author: "Miyin",
    icon_url: "",
    downloads: 96_000,
    updated: "2026-09-21T15:20:00Z",
    categories: ["主题"],
  },
  {
    id: "faithful",
    source: "curseforge",
    kind: "resourcepack",
    slug: "faithful",
    title: "Faithful 32x",
    description: "原版风格的高清材质包。",
    author: "Faithful Team",
    icon_url: "",
    downloads: 54_000_000,
    updated: "2026-07-12T11:00:00Z",
    categories: ["高清"],
  },
  {
    id: "complementary",
    source: "modrinth",
    kind: "shader",
    slug: "complementary",
    title: "Complementary Shaders",
    description: "兼顾画面与性能的光影包。",
    author: "EminGT",
    icon_url: "",
    downloads: 16_000_000,
    updated: "2026-09-01T08:00:00Z",
    categories: ["光影"],
  },
  {
    id: "bsl",
    source: "modrinth",
    kind: "shader",
    slug: "bsl",
    title: "BSL Shaders",
    description: "柔和光照风格的光影包。",
    author: "capttatsu",
    icon_url: "",
    downloads: 11_000_000,
    updated: "2026-06-24T19:40:00Z",
    categories: ["光影"],
  },
  {
    id: "skyblock",
    source: "curseforge",
    kind: "world",
    slug: "skyblock",
    title: "SkyBlock 空岛",
    description: "从空岛开始的生存地图。",
    author: "DemoStudio",
    icon_url: "",
    downloads: 2_400_000,
    updated: "2026-05-16T13:00:00Z",
    categories: ["空岛"],
  },
  {
    id: "lucky-block",
    source: "curseforge",
    kind: "world",
    slug: "lucky-block",
    title: "幸运方块大冒险",
    description: "以幸运方块为核心的冒险地图。",
    author: "DemoStudio",
    icon_url: "",
    downloads: 860_000,
    updated: "2026-04-02T17:30:00Z",
    categories: ["冒险"],
  },
  {
    id: "better-mc",
    source: "modrinth",
    kind: "modpack",
    slug: "better-mc",
    title: "Better MC",
    description: "整合了常用模组的整合包。",
    author: "LunaPixel",
    icon_url: "",
    downloads: 3_200_000,
    updated: "2026-10-28T07:45:00Z",
    categories: ["整合包"],
  },
];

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
      demoItem("弥音材质包", "miyin-pack.zip", 8_400_000, "2026-09-21T15:20:00Z", "资源包"),
      demoItem("原版高清", "vanilla-hd.zip", 12_800_000, "2026-08-30T10:10:00Z", "资源包", false),
    ],
    shader_packs: [demoItem("Complementary", "complementary.zip", 4_200_000, "2026-09-01T08:00:00Z", "光影包")],
    worlds: [
      demoItem("新的世界", "新的世界", 48_200_000, "2026-12-20T20:10:00Z", "生存模式"),
      demoItem("创造测试", "创造测试", 12_400_000, "2026-11-11T19:40:00Z", "创造模式"),
    ],
    screenshots: [
      demoItem("2026-12-20_20.11.03.png", "2026-12-20_20.11.03.png", 1_820_000, "2026-12-20T20:11:03Z", "1920×1080"),
      demoItem("2026-12-18_21.02.44.png", "2026-12-18_21.02.44.png", 1_640_000, "2026-12-18T21:02:44Z", "1920×1080"),
    ],
    servers: [
      demoItem("弥音服务器", "弥音服务器", 0, "2026-11-20T13:00:00Z", "play.miyin.example"),
      demoItem("原版生存", "原版生存", 0, "2026-10-05T18:00:00Z", "mc.example.org:25565"),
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

  /** 各实例的独立设置（未保存过的按缺省值处理）。 */
  const instanceSettingsStore = new Map<string, InstanceSettings>();
  /** 各实例的内容条目（首次读取时按加载器生成）。 */
  const instanceContentStore = new Map<string, InstanceContent>();
  /** 各实例已安装的加载器（原版实例没有条目）。 */
  const instanceLoaders = new Map<string, InstalledLoader[]>();

  function demoInstance(id: string): Instance {
    const found = instances.find((item) => item.id === id);
    if (!found) throw new Error("找不到实例：" + id);
    return found;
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
    if (!field) throw new Error("不支持的内容类型：" + kind);
    return contentOf(id)[field];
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
  function finishInstall(target: DemoInstallTarget): void {
    const id = target.id;
    const optifine = (target.optifineVersion ?? "").trim();
    if (!instances.some((item) => item.id === id)) {
      instances = [
        ...instances,
        {
          id,
          name: target.name,
          version: target.version,
          loader: target.loader,
          path: settings.game_dir + "\\versions\\" + id,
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
    if (installed.length > 0) instanceLoaders.set(id, installed);
    emitInstallProgress({
      version: target.eventVersion,
      stage: "done",
      message: "安装完成",
      done: 0,
      total: 0,
      bytes_done: installBytesTotal,
      bytes_total: installBytesTotal,
      speed: 0,
    });
    emitLog("（演示模式）安装完成 " + id);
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

  // ---------- 账号：微软设备码登录与外置登录 ----------

  const microsoftLoginHandlers = new Set<(event: MicrosoftLoginEvent) => void>();
  /** 等待中的微软登录定时器；`null` 表示没有会话。 */
  let microsoftLoginTimer: ReturnType<typeof setTimeout> | null = null;
  let authServers: AuthServer[] = DEMO_AUTH_SERVERS.map((item) => ({ ...item }));

  function emitMicrosoftLogin(event: MicrosoftLoginEvent): void {
    for (const handler of microsoftLoginHandlers) handler(event);
  }

  function stopMicrosoftLogin(): void {
    if (microsoftLoginTimer !== null) {
      clearTimeout(microsoftLoginTimer);
      microsoftLoginTimer = null;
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
    emitLog("（演示模式）微软登录成功 " + name);
    emitMicrosoftLogin({ ok: true, account: { ...account, selected: true }, error: "" });
  }

  // ---------- 远程内容浏览 ----------

  /** 演示里一个项目给出的版本列表（最新在前）。 */
  function contentVersionsOf(
    project: ContentProject,
    gameVersion: string,
    loader: string,
  ): ContentVersion[] {
    const game = gameVersion.trim() || DEMO_MODPACK_PREVIEW.minecraft_version;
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

    async startMicrosoftLogin(): Promise<MicrosoftLogin> {
      stopMicrosoftLogin();
      emitLog("（演示模式）开始微软登录");
      microsoftLoginTimer = setTimeout(finishMicrosoftLogin, DEMO_MICROSOFT_LOGIN_MS);
      return { ...DEMO_MICROSOFT_LOGIN };
    },

    async cancelMicrosoftLogin() {
      if (microsoftLoginTimer === null) return;
      stopMicrosoftLogin();
      emitLog("（演示模式）已取消微软登录");
    },

    async openUrl(url: string) {
      if (!/^https?:\/\//i.test(url)) throw new Error("链接必须以 http 或 https 开头");
      emitLog("（演示模式）打开链接 " + url);
    },

    async listAuthServers(): Promise<AuthServer[]> {
      return authServers.map((item) => ({ ...item }));
    },

    async addAuthServer(url: string): Promise<AuthServer> {
      const target = url.trim();
      if (!/^https?:\/\//i.test(target)) throw new Error("服务器地址必须以 http 或 https 开头");
      const existing = authServers.find((item) => item.url === target);
      if (existing) throw new Error("该认证服务器已存在");
      const host = target.replace(/^https?:\/\//i, "").split("/")[0];
      const server: AuthServer = {
        url: target,
        name: host,
        register_url: target.replace(/\/api\/yggdrasil\/?$/i, "") + "/register",
      };
      authServers = [...authServers, server];
      emitLog("（演示模式）已添加认证服务器 " + server.name);
      return { ...server };
    },

    async removeAuthServer(url: string) {
      const next = authServers.filter((item) => item.url !== url);
      if (next.length === authServers.length) throw new Error("认证服务器不存在");
      authServers = next;
      emitLog("（演示模式）已移除认证服务器 " + url);
    },

    async addAuthlibAccount(serverUrl: string, username: string, password: string) {
      const server = authServers.find((item) => item.url === serverUrl);
      if (!server) throw new Error("请选择认证服务器");
      const name = username.trim();
      if (!name) throw new Error("请输入用户名");
      if (!password) throw new Error("请输入密码");
      const account: Account = {
        id: "authlib:" + name.toLowerCase(),
        type: "authlib",
        name,
        uuid: demoUuid(name),
        access_token: "demo-access-token",
        auth_server: server.url,
      };
      accounts = [...accounts.filter((item) => item.id !== account.id), account];
      emitLog("（演示模式）外置登录成功 " + name);
      return { ...account, selected: isSelected(account) };
    },

    async pickModpackFile(): Promise<string> {
      emitLog("（演示模式）已选择整合包文件");
      return DEMO_MODPACK_PATH;
    },

    async previewModpack(path: string): Promise<ModpackPreview> {
      if (!path.trim()) throw new Error("没有选择整合包文件");
      emitLog("（演示模式）读取整合包信息");
      return { ...DEMO_MODPACK_PREVIEW };
    },

    async importModpack(path: string, instanceName: string) {
      if (installTimer !== null) throw new Error("已有安装任务进行中");
      if (!path.trim()) throw new Error("没有选择整合包文件");
      const name = instanceName.trim() || DEMO_MODPACK_PREVIEW.name;
      const invalid = validateInstanceName(name);
      if (invalid) throw new Error(invalid);
      if (instances.some((item) => item.id === name)) {
        throw new Error("实例名称已存在：" + name);
      }
      emitLog("（演示模式）开始导入整合包 " + name);
      startInstall({
        eventVersion: name,
        id: name,
        name,
        version: DEMO_MODPACK_PREVIEW.minecraft_version,
        loader: DEMO_MODPACK_PREVIEW.loader,
        loaderVersion: DEMO_MODPACK_PREVIEW.loader_version,
      });
    },

    async exportModpack(instanceId: string): Promise<string> {
      demoInstance(instanceId);
      emitLog("（演示模式）已导出整合包 " + instanceId);
      return settings.game_dir + "\\整合包-" + instanceId + ".mrpack";
    },

    async searchContent(request: ContentSearchRequest): Promise<ContentSearchResult> {
      const needle = request.query.trim().toLowerCase();
      const matched = DEMO_CONTENT_PROJECTS.filter((item) => {
        if (item.source !== request.source || item.kind !== request.kind) return false;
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
      emitLog("（演示模式）搜索内容 " + request.kind + "：" + page.length + " 条");
      return {
        items: page.map((item) => ({ ...item, categories: [...item.categories] })),
        total: sorted.length,
        has_more: offset + page.length < sorted.length,
      };
    },

    async listContentVersions(request: ContentVersionRequest): Promise<ContentVersion[]> {
      const project = DEMO_CONTENT_PROJECTS.find((item) => item.id === request.project_id);
      if (!project) throw new Error("找不到内容：" + request.project_id);
      return contentVersionsOf(project, request.game_version, request.loader);
    },

    async installContent(request: InstallContentRequest): Promise<void> {
      const instance = demoInstance(request.instance_id);
      const project = DEMO_CONTENT_PROJECTS.find((item) => item.id === request.project_id);
      if (!project) throw new Error("找不到内容：" + request.project_id);
      if (!request.version_id) throw new Error("缺少版本信息");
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
      else throw new Error("不支持的内容类型：" + request.kind);
      emitLog("（演示模式）已安装 " + project.title + " 到 " + instance.name);
    },

    async listGameVersions(): Promise<GameManifest> {
      emitLog("（演示模式）读取版本清单");
      return normalizeGameManifest(DEMO_GAME_MANIFEST);
    },

    async installVersion(versionId: string) {
      if (installTimer !== null) throw new Error("已有安装任务进行中");
      emitLog("（演示模式）开始安装 " + versionId);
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
      emitLog("（演示模式）读取加载器列表 " + mcVersion);
      return DEMO_LOADERS.map((item) => ({ ...item, versions: [...item.versions] }));
    },

    async installGame(request: InstallGameRequest) {
      if (installTimer !== null) throw new Error("已有安装任务进行中");
      const version = request.version.trim();
      if (!version) throw new Error("缺少游戏版本");
      const loader = request.loader || "vanilla";
      const optifine = (request.optifine_version ?? "").trim();
      if (optifine && !supportsOptifine(loader)) {
        throw new Error("OptiFine 只能与原版、Forge 或 NeoForge 组合安装");
      }
      const instanceName =
        (request.instance_name ?? "").trim() || defaultInstallName(version, loader, optifine);
      if (instances.some((item) => item.id === instanceName)) {
        throw new Error("实例名称已存在：" + instanceName);
      }
      emitLog(
        "（演示模式）开始安装 " + version + "（" + loader + (optifine ? " + OptiFine " + optifine : "") + "）",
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
      if (!name) throw new Error("请输入实例名称");
      if (name !== id && instances.some((item) => item.id === name)) {
        throw new Error("实例名称已存在：" + name);
      }
      instances = instances.map((item) =>
        item.id === id ? { ...item, id: name, name, path: settings.game_dir + "\\versions\\" + name } : item,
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
      if (settings.selected_instance === id) settings = { ...settings, selected_instance: name };
      emitLog("（演示模式）已重命名实例 " + id + " → " + name);
    },

    async duplicateInstance(id: string, newName: string) {
      const source = demoInstance(id);
      const name = newName.trim();
      if (!name) throw new Error("请输入实例名称");
      if (instances.some((item) => item.id === name)) throw new Error("实例名称已存在：" + name);
      instances = [
        ...instances,
        { ...source, id: name, name, path: settings.game_dir + "\\versions\\" + name },
      ];
      const sourceSettings = instanceSettingsStore.get(id);
      if (sourceSettings) instanceSettingsStore.set(name, { ...sourceSettings });
      instanceContentStore.set(name, JSON.parse(JSON.stringify(contentOf(id))) as InstanceContent);
      const sourceLoaders = instanceLoaders.get(id);
      if (sourceLoaders) instanceLoaders.set(name, sourceLoaders.map((item) => ({ ...item })));
      emitLog("（演示模式）已复制实例 " + id + " → " + name);
    },

    async deleteInstance(id: string) {
      demoInstance(id);
      instances = instances.filter((item) => item.id !== id);
      instanceSettingsStore.delete(id);
      instanceContentStore.delete(id);
      instanceLoaders.delete(id);
      if (settings.selected_instance === id) settings = { ...settings, selected_instance: "" };
      emitLog("（演示模式）已删除实例 " + id);
    },

    async openInstanceFolder(id: string, sub?: string) {
      demoInstance(id);
      emitLog("（演示模式）打开实例文件夹 " + id + (sub ? "\\" + sub : ""));
    },

    async openGameDir() {
      emitLog("（演示模式）打开游戏目录");
    },

    async removeLoader(instanceId: string) {
      const target = demoInstance(instanceId);
      const installed = instanceLoaders.get(instanceId) ?? loaderListOf(target);
      if (installed.length === 0) throw new Error("该实例没有安装加载器");
      instanceLoaders.delete(instanceId);
      instances = instances.map((item) =>
        item.id === instanceId ? { ...item, loader: "vanilla", optifine: undefined } : item,
      );
      emitLog("（演示模式）已移除加载器 " + target.loader);
    },

    async getInstanceDetail(id: string): Promise<InstanceDetail> {
      const instance = demoInstance(id);
      const content = contentOf(id);
      return {
        instance: { ...instance },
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
        resource_packs: content.resource_packs.map((item) => ({ ...item })),
        shader_packs: content.shader_packs.map((item) => ({ ...item })),
        worlds: content.worlds.map((item) => ({ ...item })),
        screenshots: content.screenshots.map((item) => ({ ...item })),
        servers: content.servers.map((item) => ({ ...item })),
      };
    },

    async setContentEnabled(instanceId, kind, fileName, enabled) {
      demoInstance(instanceId);
      const item = contentList(instanceId, kind).find((entry) => entry.file_name === fileName);
      if (!item) throw new Error("找不到内容：" + fileName);
      item.enabled = enabled;
    },

    async deleteContent(instanceId, kind, fileName) {
      demoInstance(instanceId);
      const field = CONTENT_FIELD[kind];
      if (!field) throw new Error("不支持的内容类型：" + kind);
      const content = contentOf(instanceId);
      const next = content[field].filter((entry) => entry.file_name !== fileName);
      if (next.length === content[field].length) throw new Error("找不到内容：" + fileName);
      content[field] = next;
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

    onMicrosoftLogin(handler) {
      microsoftLoginHandlers.add(handler);
      return () => microsoftLoginHandlers.delete(handler);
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
