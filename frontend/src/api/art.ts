/**
 * 随应用打包的美术资产（见 `public/`）。
 *
 * - 弥音立绘 / 指针 / 开屏动画：`public/miyin/`、`public/cursors/`、`public/splash.mp4`
 *   （来自 HSCL 项目的弥音美术）
 * - 背景池图片：`public/backgrounds/`（弥音插画 3 张 + 忘却的旋律 4 张）
 * - 加载器图标、壁纸、装饰图：`public/art/`（HMCL 静态美术）
 *
 * **不含 HMCL 的启动器 logo** —— 标题栏图标用弥音 Q 版。
 */

import {
  BACKGROUND_CUSTOM,
  BACKGROUND_MIYIN,
  BACKGROUND_RANDOM,
  type BackgroundPoolId,
} from "./types";

/** 弥音立绘（本项目的看板娘）。 */
export const MIYIN = {
  /** 眨眼比心 —— 首页看板娘。 */
  wink: "/miyin/wink.png",
  /** 特写 —— 关于页立绘。 */
  portrait: "/miyin/portrait.png",
  /** 哭脸 —— 空状态与错误提示。 */
  cry: "/miyin/cry.png",
  /** 默认头像（左上角图标 / 未登录时的头像）。 */
  avatar: "/miyin/avatar.png",
} as const;

/** 标题栏 / 侧栏底部的小图标（弥音 Q 版）。 */
export const TITLE_ICON = MIYIN.avatar;

/** 开屏动画（这一轮还没用上，留在包里）。 */
export const SPLASH_VIDEO = "/splash.mp4";

/** 背景池里的一张图片。 */
export interface BackgroundOption {
  id: BackgroundPoolId;
  label: string;
  /** 图片地址（`public/` 下的绝对路径）。 */
  url: string;
}

/**
 * 背景池：**3 张弥音插画 + 3 张 HMCL 壁纸 + 4 张「忘却的旋律」背景 = 10 张**。
 *
 * 除了这 10 张，界面还有两个非图片选项：`miyin`（纯 CSS 渐变 + 立绘）与
 * `custom`（用户自选图片），以及默认的 `random`（每次启动从本池随机挑一张）。
 */
export const BACKGROUND_POOL: BackgroundOption[] = [
  { id: "miyin-snow", label: "弥音 · 雪", url: "/backgrounds/miyin-snow.jpg" },
  { id: "miyin-mc", label: "弥音 · 方块", url: "/backgrounds/miyin-mc.jpg" },
  { id: "miyin-smile", label: "弥音 · 微笑", url: "/backgrounds/miyin-smile.jpg" },
  { id: "wallpaper-2015", label: "HMCL 壁纸 · 2015", url: "/art/wallpapers/2015-06-22.jpg" },
  { id: "wallpaper-2016", label: "HMCL 壁纸 · 2016", url: "/art/wallpapers/2016-02-25.jpg" },
  { id: "wallpaper-2021", label: "HMCL 壁纸 · 2021", url: "/art/wallpapers/2021-08-26.jpg" },
  { id: "melody-1", label: "忘却的旋律 · 1", url: "/backgrounds/melody-1.jpg" },
  { id: "melody-2", label: "忘却的旋律 · 2", url: "/backgrounds/melody-2.jpg" },
  { id: "melody-3", label: "忘却的旋律 · 3", url: "/backgrounds/melody-3.jpg" },
  { id: "melody-4", label: "忘却的旋律 · 4", url: "/backgrounds/melody-4.jpg" },
];

/** 池里的图片张数（`random` 就是在这 10 张里挑）。 */
export const BACKGROUND_POOL_SIZE = BACKGROUND_POOL.length;

/** 背景池 id → 条目；不在池里返回 `null`。 */
export function poolBackground(id: string): BackgroundOption | null {
  return BACKGROUND_POOL.find((item) => item.id === id) ?? null;
}

/**
 * 背景标识 → 图片地址。
 *
 * `miyin`（CSS 渐变）、`custom`（data URL 由运行时提供）、`random` 与认不出来的
 * 值都返回 `null`，由调用方决定怎么画。
 */
export function backgroundUrl(id: string): string | null {
  return poolBackground(id)?.url ?? null;
}

/** 背景标识 → 中文名（认不出来的按「随机」显示）。 */
export function backgroundLabel(id: string): string {
  if (id === BACKGROUND_RANDOM) return "随机";
  if (id === BACKGROUND_MIYIN) return "弥音 · 星海（渐变）";
  if (id === BACKGROUND_CUSTOM) return "自定义图片";
  return poolBackground(id)?.label ?? "随机";
}

/**
 * 从背景池里随机挑一张。
 *
 * `exclude` 用来避开当前这一张 —— 「换一张」按下去总该换个样子，
 * 只有池里仅剩一张时才会撞上。
 */
export function pickRandomBackgroundId(
  exclude?: string,
  random: () => number = Math.random,
): BackgroundPoolId {
  const candidates = exclude
    ? BACKGROUND_POOL.filter((item) => item.id !== exclude)
    : BACKGROUND_POOL;
  const list = candidates.length > 0 ? candidates : BACKGROUND_POOL;
  const index = Math.min(list.length - 1, Math.max(0, Math.floor(random() * list.length)));
  return list[index].id;
}

/** 加载器标识 → 图标（@2x 的 PNG）。 */
const LOADER_ICONS: Record<string, string> = {
  forge: "/art/loaders/forge@2x.png",
  neoforge: "/art/loaders/neoforge@2x.png",
  fabric: "/art/loaders/fabric@2x.png",
  legacyfabric: "/art/loaders/legacyfabric@2x.png",
  quilt: "/art/loaders/quilt@2x.png",
  optifine: "/art/loaders/optifine@2x.png",
  cleanroom: "/art/loaders/cleanroom@2x.png",
};

/** 加载器标识 → 中文名。 */
const LOADER_LABELS: Record<string, string> = {
  vanilla: "原版",
  forge: "Forge",
  neoforge: "NeoForge",
  fabric: "Fabric",
  legacyfabric: "Legacy Fabric",
  quilt: "Quilt",
  optifine: "OptiFine",
  cleanroom: "Cleanroom",
  liteloader: "LiteLoader",
};

/** 加载器图标；`vanilla` 或认不出来的返回 `null`（界面上不画徽标）。 */
export function loaderIcon(loader: string): string | null {
  return LOADER_ICONS[loader.trim().toLowerCase()] ?? null;
}

/** 加载器显示名。 */
export function loaderLabel(loader: string): string {
  const key = loader.trim().toLowerCase();
  return LOADER_LABELS[key] ?? (key ? loader : "未知加载器");
}

/** 装饰图（下载页 / 空状态的占位）。 */
export const DECOR = {
  chest: "/art/chest@2x.png",
  craftTable: "/art/craft_table@2x.png",
  furnace: "/art/furnace@2x.png",
  grass: "/art/grass@2x.png",
  command: "/art/command@2x.png",
  unknownPack: "/art/unknown_pack.png",
  unknownServer: "/art/unknown_server.png",
} as const;

/** 人类可读的体积。 */
export function formatBytes(bytes: number | null | undefined): string {
  if (bytes === null || bytes === undefined || bytes <= 0) return "—";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return (unit === 0 ? value.toFixed(0) : value.toFixed(1)) + " " + units[unit];
}

/**
 * 下载速度（字节 / 秒）→ 文本，单位与文案对齐 HMCL `download.speed.*`：
 * `<1024` → `N B/s`、`<1024 KiB` → `x.x KiB/s`、再往上 → `x.x MiB/s`。
 *
 * 负数 / 非数一律当 0（`0 B/s`），免得界面上出现 `NaN`。
 */
export function formatSpeed(bytesPerSec: number): string {
  const value = Number.isFinite(bytesPerSec) ? Math.max(0, bytesPerSec) : 0;
  if (value < 1024) return Math.round(value) + " B/s";
  if (value < 1024 * 1024) return (value / 1024).toFixed(1) + " KiB/s";
  return (value / (1024 * 1024)).toFixed(1) + " MiB/s";
}

/** 人类可读的日期（ISO 8601 → `YYYY-MM-DD`）；空值返回 `—`。 */
export function formatDate(iso: string | null | undefined): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso.slice(0, 10) || "—";
  const pad = (value: number) => String(value).padStart(2, "0");
  return date.getFullYear() + "-" + pad(date.getMonth() + 1) + "-" + pad(date.getDate());
}

/**
 * Release 正文的纯文本预览。
 *
 * 这一批还没引 Markdown 渲染器（不想为它多一个依赖），所以只把 `##` 这类
 * 标题记号去掉 —— 剩下的用 `white-space: pre-wrap` 原样显示，比满屏 `##` 好看。
 */
export function plainNotes(notes: string | null | undefined): string {
  if (!notes) return "";
  return notes
    .split(/\r?\n/)
    .map((line) => line.replace(/^\s{0,3}#{1,6}\s*/, ""))
    .join("\n")
    .trim();
}
