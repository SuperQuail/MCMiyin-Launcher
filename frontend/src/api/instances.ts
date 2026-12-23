/**
 * 实例列表的展示与筛选口径（对齐 HMCL `GameListPage` / `GameItem` / `MainPage`）。
 *
 * 纯函数，视图与测试共用：列表行副标题的拼接、搜索过滤、启动区滚轮循环、
 * 安装完成后的实例选择规则都集中在此。
 */

import { loaderLabel } from "./art";
import type { GameManifest, Instance } from "./types";

/**
 * 列表行副标题：游戏版本 + 加载器（对齐 HMCL `GameItem` 的 subtitle）。
 *
 * 原版实例只有版本号；装了加载器的写成 `1.20.1, Fabric` 这样。
 */
export function instanceSubtitle(instance: Instance): string {
  const version = instance.version.trim();
  const loader = instance.loader.trim().toLowerCase();
  const label = loaderLabel(loader);
  if (!loader || loader === "vanilla") return version || label;
  if (!version) return label;
  return version + ", " + label;
}

/**
 * 搜索过滤（对齐 HMCL `GameListPage.createPredicate` 的子串匹配）：
 * 不区分大小写，按实例名 / 版本号 / 加载器名匹配；空查询返回原列表。
 */
export function filterInstances(instances: Instance[], query: string): Instance[] {
  const needle = query.trim().toLowerCase();
  if (!needle) return instances;
  return instances.filter((instance) =>
    [instance.name, instance.version, instance.loader, loaderLabel(instance.loader)].some((field) =>
      field.toLowerCase().includes(needle),
    ),
  );
}

/**
 * 按实例列表顺序循环切换（启动区滚轮用，对齐 HMCL `FXUtils.onScroll`）。
 *
 * `delta > 0` 下一个、`delta < 0` 上一个；到达边界时循环回到另一端。列表为空返回空串。
 */
export function cycleInstanceId(instances: Instance[], currentId: string, delta: number): string {
  if (instances.length === 0) return "";
  const step = delta === 0 ? 0 : delta > 0 ? 1 : -1;
  const index = instances.findIndex((item) => item.id === currentId);
  // 当前没有选中任何实例：往前从最后一个开始，往后从第一个开始
  if (index < 0) return (step < 0 ? instances[instances.length - 1] : instances[0]).id;
  const next = (index + step + instances.length) % instances.length;
  return instances[next].id;
}

/**
 * 装完之后要选中的那个实例。
 *
 * 后端装原版会在实例列表里加一条（demo 是 `vanilla-<版本>`，名字就是版本号），
 * 所以按 id / 名字 / 版本号 + 原版加载器依次匹配，取第一条命中的。
 */
export function findInstalledInstance(instances: Instance[], versionId: string): Instance | null {
  const id = versionId.trim();
  if (!id) return null;
  const lower = id.toLowerCase();
  return (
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
