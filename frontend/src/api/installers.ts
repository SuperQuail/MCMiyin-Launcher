/**
 * 安装向导的展示口径（对齐 HMCL 的安装流程：版本 + 加载器 + 加载器版本 + OptiFine + 实例名称）。
 *
 * 纯函数，视图与测试共用：可用加载器的筛选、加载器版本列表的截取、OptiFine 组合与安装请求的组装；
 * 实例名称的默认值与校验口径见 `instances.ts`。
 */

import { t } from "../i18n";
import { loaderLabel } from "./art";
import { VANILLA_LOADER, defaultInstanceName } from "./instances";
import type { InstallGameRequest, LoaderOption } from "./types";

/** OptiFine 的标识：不进入主加载器下拉，只能与部分加载器组合安装。 */
export const OPTIFINE_LOADER = "optifine";

/** 可附加 OptiFine 的主加载器（与后端的组合限制一致）。 */
const OPTIFINE_BASE_LOADERS: string[] = [VANILLA_LOADER, "forge", "neoforge"];

/** 主加载器下拉的展示顺序；不在这个表里的加载器排在后面。 */
const LOADER_ORDER: string[] = [
  VANILLA_LOADER,
  "fabric",
  "quilt",
  "legacyfabric",
  "forge",
  "neoforge",
];

/** 加载器版本下拉最多列出的条数。 */
export const LOADER_VERSION_LIMIT = 30;

/** 加载器在安装向导里的显示名。 */
export function loaderOptionLabel(kind: string): string {
  return loaderLabel(kind);
}

/**
 * 安装向导里可选的主加载器。
 *
 * 原版永远在第一位且永远可用；其余加载器只在后端标记为可用时出现。
 * OptiFine 走单独的「OptiFine 版本」下拉，不作为主加载器选项。
 */
export function installerOptions(options: LoaderOption[]): { value: string; label: string }[] {
  const usable = options.filter(
    (item) => item.kind !== VANILLA_LOADER && item.kind !== OPTIFINE_LOADER && item.available,
  );
  const rank = (kind: string): number => {
    const index = LOADER_ORDER.indexOf(kind);
    return index < 0 ? LOADER_ORDER.length : index;
  };
  const rest = [...usable].sort((a, b) => rank(a.kind) - rank(b.kind));
  return [
    { value: VANILLA_LOADER, label: loaderOptionLabel(VANILLA_LOADER) },
    ...rest.map((item) => ({ value: item.kind, label: loaderOptionLabel(item.kind) })),
  ];
}

/** 某个加载器在清单里的可用版本（最新在前，最多 {@link LOADER_VERSION_LIMIT} 条）。 */
export function loaderVersions(options: LoaderOption[], kind: string): string[] {
  const found = options.find((item) => item.kind === kind);
  if (!found) return [];
  return found.versions.slice(0, LOADER_VERSION_LIMIT);
}

/** 是否需要选择加载器版本（原版不需要）。 */
export function needsLoaderVersion(loader: string): boolean {
  return loader !== VANILLA_LOADER;
}

/** 该主加载器能否附加 OptiFine。 */
export function supportsOptifine(loader: string): boolean {
  return OPTIFINE_BASE_LOADERS.includes(loader);
}

/** OptiFine 清单里可用的版本（最新在前，最多 {@link LOADER_VERSION_LIMIT} 条）；不可用时为空。 */
export function optifineVersions(options: LoaderOption[]): string[] {
  const found = options.find((item) => item.kind === OPTIFINE_LOADER);
  if (!found || !found.available) return [];
  return found.versions.slice(0, LOADER_VERSION_LIMIT);
}

/** OptiFine 下拉的可选项：首项「不安装」，其余按清单顺序。 */
export function optifineOptions(options: LoaderOption[]): { value: string; label: string }[] {
  return [
    { value: "", label: t("installers.optifine.none") },
    ...optifineVersions(options).map((item) => ({ value: item, label: item })),
  ];
}

/** 安装向导里的默认实例名称：装了 OptiFine 时追加 `-optifine`（与后端的默认值一致）。 */
export function defaultInstallName(version: string, loader: string, optifine = ""): string {
  const base = defaultInstanceName(version, loader);
  return optifine.trim() ? base + "-" + OPTIFINE_LOADER : base;
}

/** 安装请求里的实例名称：用户填的优先，留空时退回默认值。 */
export function resolveInstanceName(
  version: string,
  loader: string,
  typed: string,
  optifine = "",
): string {
  const value = typed.trim();
  return value || defaultInstallName(version, loader, optifine);
}

/** 安装请求的组装：原版不带加载器版本，主加载器不支持 OptiFine 时不带 OptiFine 版本。 */
export function buildInstallRequest(
  version: string,
  loader: string,
  loaderVersion: string,
  instanceName: string,
  optifineVersion = "",
): InstallGameRequest {
  const optifine = supportsOptifine(loader) ? optifineVersion.trim() : "";
  const request: InstallGameRequest = {
    version,
    loader,
    instance_name: resolveInstanceName(version, loader, instanceName, optifine),
  };
  if (needsLoaderVersion(loader) && loaderVersion) request.loader_version = loaderVersion;
  if (optifine) request.optifine_version = optifine;
  return request;
}
