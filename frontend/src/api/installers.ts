/**
 * 安装向导的展示口径（对齐 HMCL 的安装流程：版本 + 加载器 + 加载器版本 + 实例名称）。
 *
 * 纯函数，视图与测试共用：可用加载器的筛选、加载器版本列表的截取与安装请求的组装；
 * 实例名称的默认值与校验口径见 `instances.ts`。
 */

import { loaderLabel } from "./art";
import { VANILLA_LOADER, defaultInstanceName } from "./instances";
import type { InstallGameRequest, LoaderOption } from "./types";

/** 加载器下拉的展示顺序；不在这个表里的加载器排在后面。 */
const LOADER_ORDER: string[] = [
  VANILLA_LOADER,
  "fabric",
  "quilt",
  "legacyfabric",
  "forge",
  "neoforge",
  "optifine",
];

/** 加载器版本下拉最多列出的条数。 */
export const LOADER_VERSION_LIMIT = 30;

/** 加载器在安装向导里的显示名。 */
export function loaderOptionLabel(kind: string): string {
  return loaderLabel(kind);
}

/**
 * 安装向导里可选的加载器。
 *
 * 原版永远在第一位且永远可用；其余加载器只在后端标记为可用时出现。
 */
export function installerOptions(options: LoaderOption[]): { value: string; label: string }[] {
  const usable = options.filter((item) => item.kind !== VANILLA_LOADER && item.available);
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

/** 安装请求里的实例名称：用户填的优先，留空时退回默认值。 */
export function resolveInstanceName(version: string, loader: string, typed: string): string {
  const value = typed.trim();
  return value || defaultInstanceName(version, loader);
}

/** 安装请求的组装：原版不带加载器版本。 */
export function buildInstallRequest(
  version: string,
  loader: string,
  loaderVersion: string,
  instanceName: string,
): InstallGameRequest {
  const request: InstallGameRequest = {
    version,
    loader,
    instance_name: resolveInstanceName(version, loader, instanceName),
  };
  if (needsLoaderVersion(loader) && loaderVersion) request.loader_version = loaderVersion;
  return request;
}
