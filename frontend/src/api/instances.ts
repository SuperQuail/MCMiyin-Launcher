/**
 * 实例列表的展示与筛选口径（对齐 HMCL `GameListPage` / `GameItem` / `MainPage`）。
 *
 * 纯函数，视图与测试共用：列表行副标题的拼接、搜索过滤、启动区与账号卡的滚轮循环、
 * 安装完成后的实例选择规则都集中在此。
 */

import { t } from "../i18n";
import { DECOR, loaderIcon, loaderLabel } from "./art";
import type { Account, GameManifest, Instance } from "./types";

/** 搜索框里的正则前缀（对齐 HMCL `GameListPage.createPredicate`）。 */
const REGEX_QUERY_PREFIX = "regex:";

/** 原版加载器的标识（实例的 `loader` 与安装向导的加载器取值都用它）。 */
export const VANILLA_LOADER = "vanilla";

/** 实例名称允许的字符（与后端实例目录名规则一致）：字母、数字、`.`、`_`、`-`。 */
const INSTANCE_NAME_PATTERN = /^[A-Za-z0-9._-]+$/;

/** 实例名称的默认值：原版就是版本号，装了加载器的拼上加载器名。 */
export function defaultInstanceName(version: string, loader: string): string {
  const base = version.trim();
  if (loader === VANILLA_LOADER) return base;
  return base ? base + "-" + loader : loader;
}

/**
 * 实例名称校验：合法返回空串，否则返回提示文字。
 *
 * 名称同时用作实例目录名，因此不允许空串、路径分隔符与空白。
 */
export function validateInstanceName(name: string): string {
  const value = name.trim();
  if (!value) return t("instances.error.empty");
  if (/[\\/]/.test(value)) return t("instances.error.separator");
  if (!INSTANCE_NAME_PATTERN.test(value)) return t("instances.error.charset");
  return "";
}

/** 实例名称是否与已有实例冲突（不区分大小写）。 */
export function isInstanceNameTaken(name: string, existing: string[]): boolean {
  const value = name.trim().toLowerCase();
  if (!value) return false;
  return existing.some((id) => id.toLowerCase() === value);
}

/** 复制实例时的默认名称。 */
export function duplicateInstanceName(id: string): string {
  return id + "-copy";
}

/** 实例参与搜索的字段：实例名、版本号、加载器标识与中文名、OptiFine 名称与版本。 */
function searchFields(instance: Instance): string[] {
  const optifine = (instance.optifine ?? "").trim();
  const fields = [instance.name, instance.version, instance.loader, loaderLabel(instance.loader)];
  if (instance.loader_version) fields.push(instance.loader_version);
  if (optifine) fields.push("OptiFine", optifine);
  return fields;
}

/**
 * 列表行副标题：游戏版本 + 加载器（对齐 HMCL `GameItem` 的 subtitle）。
 *
 * 原版实例只有版本号；装了加载器的写成 `1.20.1, Fabric` 这样，有加载器版本号时
 * 写作 `1.19.2, Forge: 47.3.0`（对齐 HMCL 的 `1.7.10, Forge: 14.23.5.2859`）；
 * 同时装了 OptiFine 的写作 `1.20.1, Forge · OptiFine`。
 */
export function instanceSubtitle(instance: Instance): string {
  const version = instance.version.trim();
  const loader = instance.loader.trim().toLowerCase();
  const optifine = (instance.optifine ?? "").trim();
  const labels: string[] = [];
  if (loader && loader !== "vanilla") {
    const loaderVersion = (instance.loader_version ?? "").trim();
    const name = loaderLabel(loader);
    labels.push(loaderVersion ? name + ": " + loaderVersion : name);
  }
  if (optifine) labels.push("OptiFine");
  const loaderText = labels.join(" · ");
  if (!version) return loaderText || loaderLabel(loader);
  return loaderText ? version + ", " + loaderText : version;
}

/**
 * 实例图标的图片地址：自定义图标（data URI）→ 加载器图标 → 装饰图兜底。
 *
 * `icons` 是 `useInstanceIcons` 拉到的自定义图标表；`Instance.icon` 只是标记，
 * 不能直接当图片地址用。
 */
export function instanceIconSrc(instance: Instance, icons: Record<string, string> = {}): string {
  return icons[instance.id] ?? loaderIcon(instance.loader) ?? DECOR.craftTable;
}

/**
 * 搜索过滤（对齐 HMCL `GameListPage.createPredicate`）：
 * 不区分大小写，按实例名 / 版本号 / 加载器名匹配；空查询返回原列表。
 *
 * 以 `regex:` 开头时按正则匹配（同样不区分大小写）；正则非法时返回空列表，
 * 与 HMCL 的处理一致（该页的非法正则不命中任何条目）。
 */
export function filterInstances(instances: Instance[], query: string): Instance[] {
  const text = query.trim();
  if (!text) return instances;
  if (text.startsWith(REGEX_QUERY_PREFIX)) {
    let pattern: RegExp;
    try {
      pattern = new RegExp(text.slice(REGEX_QUERY_PREFIX.length), "i");
    } catch {
      return [];
    }
    return instances.filter((instance) => searchFields(instance).some((field) => pattern.test(field)));
  }
  const needle = text.toLowerCase();
  return instances.filter((instance) =>
    searchFields(instance).some((field) => field.toLowerCase().includes(needle)),
  );
}

/**
 * 按列表顺序循环切换（`delta > 0` 下一个、`delta < 0` 上一个；到达边界时回到另一端）。
 *
 * 列表为空或当前项不在列表里时返回空串由调用方忽略。
 */
function cycleId<T extends { id: string }>(items: T[], currentId: string, delta: number): string {
  if (items.length === 0) return "";
  const step = delta === 0 ? 0 : delta > 0 ? 1 : -1;
  const index = items.findIndex((item) => item.id === currentId);
  // 当前没有选中任何一项：往前从最后一个开始，往后从第一个开始
  if (index < 0) return (step < 0 ? items[items.length - 1] : items[0]).id;
  const next = (index + step + items.length) % items.length;
  return items[next].id;
}

/** 启动区滚轮切换实例（对齐 HMCL `FXUtils.onScroll`）。 */
export function cycleInstanceId(instances: Instance[], currentId: string, delta: number): string {
  return cycleId(instances, currentId, delta);
}

/** 侧栏账号卡滚轮切换账号（对齐 HMCL `AccountAdvancedListItem` 的滚轮切换）。 */
export function cycleAccountId(accounts: Account[], currentId: string, delta: number): string {
  return cycleId(accounts, currentId, delta);
}

/**
 * 装完之后要选中的那个实例。
 *
 * 安装事件里的 `version` 是版本号（原版安装）或实例 id（带加载器的安装），
 * 因此按 id / `vanilla-<版本>` / 名字 / 版本号 + 原版加载器依次匹配，取第一条命中的。
 */
export function findInstalledInstance(instances: Instance[], versionId: string): Instance | null {
  const id = versionId.trim();
  if (!id) return null;
  const lower = id.toLowerCase();
  return (
    instances.find((item) => item.id.toLowerCase() === lower) ??
    instances.find((item) => item.id.toLowerCase() === "vanilla-" + lower) ??
    instances.find((item) => item.name.toLowerCase() === lower) ??
    instances.find((item) => item.version.toLowerCase() === lower && item.loader === "vanilla") ??
    instances.find((item) => item.version.toLowerCase() === lower) ??
    null
  );
}

/**
 * 版本清单里最新的**正式版**（启动区「开始游戏」自动安装用，对齐 HMCL `launchNoGame`）。
 *
 * 优先 `manifest.latest.release` 对应的那一条；它不在清单里（或后端没给）时，
 * 退到 `kind === "release"` 里发布时间最新的那一项。都没有就返回空串。
 */
export function pickLatestReleaseVersion(manifest: GameManifest | null | undefined): string {
  const versions = manifest?.versions ?? [];
  const latest = manifest?.latest?.release ?? "";
  if (latest) {
    const matched = versions.find((item) => item.id === latest);
    if (matched) return matched.id;
  }
  let best: { id: string; time: number } | null = null;
  for (const version of versions) {
    if (version.kind !== "release") continue;
    const time = Date.parse(version.release_time);
    const value = Number.isFinite(time) ? time : 0;
    if (!best || value > best.time) best = { id: version.id, time: value };
  }
  // `latest.release` 无法识别但清单中存在正式版时继续处理，避免整条路径中断
  return best?.id ?? "";
}
