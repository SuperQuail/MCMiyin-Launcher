/**
 * 随应用打包的美术资产（见 `public/`）。
 *
 * - 弥音立绘：`public/miyin/`（HSCL 项目提供）
 * - 启动器图标、壁纸、加载器图标、装饰图：`public/art/`（HMCL 静态美术）
 */

/** 弥音立绘（本项目的看板娘）。 */
export const MIYIN = {
  /** 眨眼比心 —— 首页看板娘。 */
  wink: "/miyin/wink.png",
  /** Q 版握拳 —— 小尺寸吉祥物、标题栏图标。 */
  chibi: "/miyin/chibi.png",
  /** 特写 —— 关于页立绘。 */
  portrait: "/miyin/portrait.png",
  /** 哭脸 —— 空状态与错误提示。 */
  cry: "/miyin/cry.png",
} as const;

/** 启动器标题图标（标题栏左侧）。 */
export const TITLE_ICON = "/art/icon-title.png";

/** 默认背景。 */
export const BACKDROP = "/backdrop.jpg";

/** 开屏动画（这轮还没用上，留在包里）。 */
export const SPLASH_VIDEO = "/splash.mp4";

/** 可选的启动器背景：弥音 backdrop + HMCL 自带壁纸。 */
export const BACKGROUNDS = [
  { id: "backdrop", label: "弥音 · 星海", url: BACKDROP },
  { id: "2021-08-26", label: "壁纸 · 2021", url: "/art/wallpapers/2021-08-26.jpg" },
  { id: "2016-02-25", label: "壁纸 · 2016", url: "/art/wallpapers/2016-02-25.jpg" },
  { id: "2015-06-22", label: "壁纸 · 2015", url: "/art/wallpapers/2015-06-22.jpg" },
] as const;

/** 背景标识 → 图片 URL；认不出来的回退到弥音 backdrop。 */
export function backgroundUrl(id: string): string {
  return BACKGROUNDS.find((item) => item.id === id)?.url ?? BACKDROP;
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
