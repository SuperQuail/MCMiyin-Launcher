/** 实例内存分配方式（对齐 HMCL `GameSettingsPage` 的三态内存）。 */
export type MemoryMode = "inherit" | "auto" | "manual";

/** 手动内存的可填范围（MB），与后端一致。 */
export const INSTANCE_MEMORY_MIN = 256;
export const INSTANCE_MEMORY_MAX = 65536;
/** 滑块拖动时取整的步长（MB），避免逐像素抖动。 */
export const INSTANCE_MEMORY_ROUND = 128;
/** 设备内存未知时用于换算滑块比例的参考总量（MB）。 */
export const MEMORY_REFERENCE_MB = 16384;

const MB_PER_BYTES = 1024 * 1024;

/** 由已保存的实例设置推导内存模式：`auto_memory === true` 自动，否则有手动值即手动，其余继承。 */
export function memoryModeOf(settings: {
  auto_memory?: boolean | null;
  max_memory_mb: number;
}): MemoryMode {
  if (settings.auto_memory === true) return "auto";
  if (settings.max_memory_mb > 0) return "manual";
  return "inherit";
}

/** 设备总内存（MB）；未知时返回 0。 */
export function totalMemoryMb(totalBytes: number): number {
  return totalBytes > 0 ? Math.round(totalBytes / MB_PER_BYTES) : 0;
}

/**
 * 当前模式实际分配的内存（MB）。
 *
 * - 继承：全局自动分配时用自动建议（建议为 0 时回退全局值），否则用全局 `max_memory_mb`；
 * - 自动：用后端给出的自动建议，建议为 0（无法计算）时回退全局值；
 * - 手动：用表单里的手动值。
 */
export function allocatedMemoryMb(
  mode: MemoryMode,
  manualMb: number,
  globalMb: number,
  autoAllocateMb: number,
  globalAuto = false,
): number {
  if (mode === "manual") return Math.max(0, manualMb);
  if (mode === "auto") return autoAllocateMb > 0 ? autoAllocateMb : Math.max(0, globalMb);
  if (globalAuto && autoAllocateMb > 0) return autoAllocateMb;
  return Math.max(0, globalMb);
}

/** 手动内存是否在合法范围内。 */
export function isValidManualMemory(mb: number): boolean {
  return Number.isFinite(mb) && mb >= INSTANCE_MEMORY_MIN && mb <= INSTANCE_MEMORY_MAX;
}

/** 把任意内存值钳制到手动可填范围。 */
export function clampManualMemory(mb: number): number {
  if (!Number.isFinite(mb)) return INSTANCE_MEMORY_MIN;
  return Math.min(INSTANCE_MEMORY_MAX, Math.max(INSTANCE_MEMORY_MIN, Math.round(mb)));
}

/** 内存条的两段比例（0–1）：已用段，以及紧接在已用段之后的分配段（超出总内存时截断）。 */
export function memoryBarRatio(
  memory: { total_bytes: number; used_bytes: number; available_bytes: number },
  allocatedMb: number,
): { usedRatio: number; allocRatio: number } {
  const total = memory.total_bytes;
  if (!(total > 0)) return { usedRatio: 0, allocRatio: 0 };
  const usedRatio = Math.min(1, Math.max(0, memory.used_bytes / total));
  const allocRatio = Math.min(1 - usedRatio, Math.max(0, (allocatedMb * MB_PER_BYTES) / total));
  return { usedRatio, allocRatio };
}

/** 滑块位置（0–1）= 手动值 / 设备总内存；设备总量未知时按参考值换算。 */
export function memorySliderValue(manualMb: number, totalMb: number): number {
  const base = totalMb > 0 ? totalMb : MEMORY_REFERENCE_MB;
  if (!(base > 0)) return 0;
  return Math.min(1, Math.max(0, manualMb / base));
}

/** 滑块位置（0–1）换算成手动内存（MB）：按步长取整并钳制到可填范围。 */
export function memorySliderToMb(value: number, totalMb: number): number {
  const base = totalMb > 0 ? totalMb : MEMORY_REFERENCE_MB;
  const raw = (Number.isFinite(value) ? Math.min(1, Math.max(0, value)) : 0) * base;
  const rounded = Math.round(raw / INSTANCE_MEMORY_ROUND) * INSTANCE_MEMORY_ROUND;
  return clampManualMemory(rounded);
}

/** 手动内存占设备总内存的百分比（0–100 的整数）；总量未知时按参考值换算。 */
export function memoryPercentOf(manualMb: number, totalMb: number): number {
  const base = totalMb > 0 ? totalMb : MEMORY_REFERENCE_MB;
  if (!(base > 0)) return 0;
  const value = (Number.isFinite(manualMb) ? manualMb : 0) / base;
  return Math.min(100, Math.max(0, Math.round(value * 100)));
}

/** 百分比换算成手动内存（MB）：按总内存换算，取整到步长并钳制到可填范围。 */
export function memoryPercentToMb(percent: number, totalMb: number): number {
  const base = totalMb > 0 ? totalMb : MEMORY_REFERENCE_MB;
  const raw = ((Number.isFinite(percent) ? Math.min(100, Math.max(0, percent)) : 0) * base) / 100;
  const rounded = Math.round(raw / INSTANCE_MEMORY_ROUND) * INSTANCE_MEMORY_ROUND;
  return clampManualMemory(rounded);
}

/** 百分比输入文本 → 数值（0–100）；空串或越界返回 `null`。 */
export function parseMemoryPercent(text: string): number | null {
  const value = text.trim();
  if (value === "") return null;
  const parsed = Number(value);
  if (!Number.isFinite(parsed) || parsed < 0 || parsed > 100) return null;
  return parsed;
}

/**
 * 切换到手动模式时的初始内存：优先沿用已填的手动值，
 * 否则取全局设置值，再退回自动建议值，全部钳制到可填范围。
 */
export function initialManualMemory(
  current: number,
  globalMb: number,
  autoAllocateMb: number,
): number {
  if (isValidManualMemory(current)) return current;
  const seed = globalMb > 0 ? globalMb : autoAllocateMb > 0 ? autoAllocateMb : INSTANCE_MEMORY_MIN;
  return clampManualMemory(seed);
}

/** 分配量是否超过设备可用内存（对齐 HMCL 的「设备仅 N GiB 可用」提示）。 */
export function memoryExceedsAvailable(
  memory: { available_bytes: number },
  allocatedMb: number,
): boolean {
  if (!(memory.available_bytes >= 0)) return false;
  return allocatedMb * MB_PER_BYTES > memory.available_bytes;
}

/** 设备内存信息是否可用于展示（总量与可用量都已知）。 */
export function hasDeviceMemory(memory: { total_bytes: number; available_bytes: number }): boolean {
  return memory.total_bytes > 0 && memory.available_bytes >= 0;
}

/** 字节数换算成 GiB，保留 1 位小数。 */
export function gibText(bytes: number): string {
  if (!(bytes > 0)) return "0.0";
  return (bytes / (1024 * 1024 * 1024)).toFixed(1);
}

/** 保存时按模式回填的两个字段。 */
export function memorySettingsPatch(
  mode: MemoryMode,
  manualMb: number,
): { auto_memory: boolean | null; max_memory_mb: number } {
  if (mode === "auto") return { auto_memory: true, max_memory_mb: 0 };
  if (mode === "manual") return { auto_memory: false, max_memory_mb: manualMb };
  return { auto_memory: null, max_memory_mb: 0 };
}

/** Java 选择里「自定义路径」的取值（下拉选项的哨兵值，不会是真实路径）。 */
export const JAVA_CUSTOM_VALUE = "__custom__";

/**
 * 由已保存的 Java 路径推导下拉选中项：空串跟随全局，命中运行时则选该运行时，
 * 其余视为自定义路径。
 */
export function javaChoiceOf(javaPath: string, runtimePaths: string[]): string {
  const value = javaPath.trim();
  if (value === "") return "";
  return runtimePaths.includes(value) ? value : JAVA_CUSTOM_VALUE;
}
