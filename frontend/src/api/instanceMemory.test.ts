import { describe, expect, it } from "vitest";

import {
  INSTANCE_MEMORY_MAX,
  INSTANCE_MEMORY_MIN,
  INSTANCE_MEMORY_ROUND,
  JAVA_CUSTOM_VALUE,
  MEMORY_REFERENCE_MB,
  allocatedMemoryMb,
  clampManualMemory,
  gibText,
  hasDeviceMemory,
  initialManualMemory,
  isValidManualMemory,
  javaChoiceOf,
  memoryBarRatio,
  memoryExceedsAvailable,
  memoryModeOf,
  memoryPercentOf,
  memoryPercentToMb,
  memorySettingsPatch,
  memorySliderToMb,
  memorySliderValue,
  parseMemoryPercent,
  totalMemoryMb,
} from "./instanceMemory";

const GiB = 1024 * 1024 * 1024;

describe("内存模式推导", () => {
  it("auto_memory === true 为自动，有手动值即手动，其余继承", () => {
    expect(memoryModeOf({ auto_memory: true, max_memory_mb: 0 })).toBe("auto");
    expect(memoryModeOf({ auto_memory: true, max_memory_mb: 4096 })).toBe("auto");
    expect(memoryModeOf({ auto_memory: false, max_memory_mb: 2048 })).toBe("manual");
    expect(memoryModeOf({ auto_memory: null, max_memory_mb: 2048 })).toBe("manual");
    expect(memoryModeOf({ auto_memory: null, max_memory_mb: 0 })).toBe("inherit");
    expect(memoryModeOf({ max_memory_mb: 0 })).toBe("inherit");
  });

  it("保存时按模式回填两个字段", () => {
    expect(memorySettingsPatch("inherit", 2048)).toEqual({ auto_memory: null, max_memory_mb: 0 });
    expect(memorySettingsPatch("auto", 2048)).toEqual({ auto_memory: true, max_memory_mb: 0 });
    expect(memorySettingsPatch("manual", 3072)).toEqual({
      auto_memory: false,
      max_memory_mb: 3072,
    });
  });
});

describe("分配量与设备内存条", () => {
  it("各模式取用对应的内存值，自动建议为 0 时回退全局", () => {
    expect(allocatedMemoryMb("inherit", 0, 4096, 2048)).toBe(4096);
    expect(allocatedMemoryMb("auto", 0, 4096, 2048)).toBe(2048);
    expect(allocatedMemoryMb("auto", 0, 4096, 0)).toBe(4096);
    expect(allocatedMemoryMb("manual", 3072, 4096, 2048)).toBe(3072);
  });

  it("全局自动分配时继承模式取自动建议", () => {
    expect(allocatedMemoryMb("inherit", 0, 4096, 6144, true)).toBe(6144);
    // 自动建议无法计算时回退全局值
    expect(allocatedMemoryMb("inherit", 0, 4096, 0, true)).toBe(4096);
    expect(allocatedMemoryMb("inherit", 0, 4096, 6144, false)).toBe(4096);
  });

  it("内存条按已用段 + 分配段叠放，超出总内存时截断", () => {
    const memory = { total_bytes: 16 * GiB, used_bytes: 6 * GiB, available_bytes: 10 * GiB };
    const half = memoryBarRatio(memory, 4096);
    expect(half.usedRatio).toBeCloseTo(0.375, 6);
    expect(half.allocRatio).toBeCloseTo(0.25, 6);

    const over = memoryBarRatio(memory, 32768);
    expect(over.usedRatio + over.allocRatio).toBeCloseTo(1, 6);
    expect(over.allocRatio).toBeCloseTo(0.625, 6);

    expect(memoryBarRatio({ total_bytes: 0, used_bytes: 0, available_bytes: 0 }, 2048)).toEqual({
      usedRatio: 0,
      allocRatio: 0,
    });
  });

  it("分配量超过设备可用内存时给出提示标记", () => {
    const memory = { available_bytes: 2 * GiB };
    expect(memoryExceedsAvailable(memory, 4096)).toBe(true);
    expect(memoryExceedsAvailable(memory, 1024)).toBe(false);
    // 可用内存未知（-1）时不判断
    expect(memoryExceedsAvailable({ available_bytes: -1 }, 8192)).toBe(false);
  });

  it("设备内存信息是否可用于展示", () => {
    expect(hasDeviceMemory({ total_bytes: 16 * GiB, available_bytes: 10 * GiB })).toBe(true);
    expect(hasDeviceMemory({ total_bytes: 16 * GiB, available_bytes: -1 })).toBe(false);
    expect(hasDeviceMemory({ total_bytes: 0, available_bytes: 0 })).toBe(false);
  });
});

describe("手动内存滑块与校验", () => {
  it("滑块位置与数值互相换算", () => {
    expect(memorySliderValue(4096, 16384)).toBe(0.25);
    expect(memorySliderToMb(0.25, 16384)).toBe(4096);
    expect(memorySliderValue(99999, 16384)).toBe(1);
    expect(memorySliderToMb(1.5, 16384)).toBe(16384);
    expect(memorySliderToMb(1, 100000)).toBe(INSTANCE_MEMORY_MAX);
    expect(memorySliderToMb(0, 16384)).toBe(INSTANCE_MEMORY_MIN);
  });

  it("设备总量未知时按参考值换算", () => {
    expect(memorySliderValue(MEMORY_REFERENCE_MB / 2, 0)).toBeCloseTo(0.5, 6);
    expect(memorySliderToMb(0.5, 0)).toBe(MEMORY_REFERENCE_MB / 2);
  });

  it("滑块换算结果按步长取整并钳制范围", () => {
    const value = memorySliderToMb(0.3, 16384);
    expect(value % INSTANCE_MEMORY_ROUND).toBe(0);
    expect(value).toBeGreaterThanOrEqual(INSTANCE_MEMORY_MIN);
    expect(value).toBeLessThanOrEqual(INSTANCE_MEMORY_MAX);
  });

  it("手动范围是 256–65536", () => {
    expect(isValidManualMemory(INSTANCE_MEMORY_MIN)).toBe(true);
    expect(isValidManualMemory(INSTANCE_MEMORY_MAX)).toBe(true);
    expect(isValidManualMemory(0)).toBe(false);
    expect(isValidManualMemory(128)).toBe(false);
    expect(isValidManualMemory(70000)).toBe(false);
    expect(isValidManualMemory(Number.NaN)).toBe(false);
    expect(clampManualMemory(0)).toBe(INSTANCE_MEMORY_MIN);
    expect(clampManualMemory(999999)).toBe(INSTANCE_MEMORY_MAX);
  });

  it("切换到手动模式的初始值：沿用已填值、全局值、自动建议依次退回", () => {
    expect(initialManualMemory(3072, 4096, 2048)).toBe(3072);
    expect(initialManualMemory(0, 4096, 2048)).toBe(4096);
    expect(initialManualMemory(0, 0, 2048)).toBe(2048);
    expect(initialManualMemory(0, 0, 0)).toBe(INSTANCE_MEMORY_MIN);
  });
});

describe("内存占比换算", () => {
  it("容量与百分比互相换算，总量未知时按参考值", () => {
    expect(memoryPercentOf(4096, 16384)).toBe(25);
    expect(memoryPercentOf(8192, 16384)).toBe(50);
    expect(memoryPercentOf(4096, 0)).toBe(25);
    expect(memoryPercentToMb(25, 16384)).toBe(4096);
    expect(memoryPercentToMb(50, 0)).toBe(MEMORY_REFERENCE_MB / 2);
    expect(memoryPercentOf(99999, 16384)).toBe(100);
  });

  it("百分比换算结果按步长取整并钳制到可填范围", () => {
    expect(memoryPercentToMb(0, 16384)).toBe(INSTANCE_MEMORY_MIN);
    expect(memoryPercentToMb(100, 65536)).toBe(INSTANCE_MEMORY_MAX);
    expect(memoryPercentToMb(1, 16384)).toBe(INSTANCE_MEMORY_MIN);
    const value = memoryPercentToMb(33, 16384);
    expect(value % INSTANCE_MEMORY_ROUND).toBe(0);
    expect(value).toBeGreaterThanOrEqual(INSTANCE_MEMORY_MIN);
    expect(value).toBeLessThanOrEqual(INSTANCE_MEMORY_MAX);
  });

  it("百分比输入文本解析：空串与越界不合法，0 与 100 合法", () => {
    expect(parseMemoryPercent("50")).toBe(50);
    expect(parseMemoryPercent(" 0 ")).toBe(0);
    expect(parseMemoryPercent("100")).toBe(100);
    expect(parseMemoryPercent("")).toBeNull();
    expect(parseMemoryPercent("  ")).toBeNull();
    expect(parseMemoryPercent("-1")).toBeNull();
    expect(parseMemoryPercent("101")).toBeNull();
    expect(parseMemoryPercent("abc")).toBeNull();
  });
});

describe("体积换算与 Java 选项", () => {
  it("字节换算成 GiB 保留 1 位小数", () => {
    expect(gibText(16 * GiB)).toBe("16.0");
    expect(gibText(6 * GiB)).toBe("6.0");
    expect(gibText(1536 * 1024 * 1024)).toBe("1.5");
    expect(gibText(0)).toBe("0.0");
    expect(totalMemoryMb(16 * GiB)).toBe(16384);
    expect(totalMemoryMb(0)).toBe(0);
  });

  it("Java 下拉选中项：空串跟随全局、命中运行时选该路径、其余算自定义", () => {
    const runtimes = ["C:\\Java\\17\\bin\\javaw.exe", "C:\\Java\\21\\bin\\javaw.exe"];
    expect(javaChoiceOf("", runtimes)).toBe("");
    expect(javaChoiceOf("  ", runtimes)).toBe("");
    expect(javaChoiceOf("C:\\Java\\17\\bin\\javaw.exe", runtimes)).toBe(
      "C:\\Java\\17\\bin\\javaw.exe",
    );
    expect(javaChoiceOf("D:\\jdk-8\\bin\\java.exe", runtimes)).toBe(JAVA_CUSTOM_VALUE);
    expect(javaChoiceOf("D:\\jdk-8\\bin\\java.exe", [])).toBe(JAVA_CUSTOM_VALUE);
  });
});
