import { describe, expect, it } from "vitest";

import {
  LOADER_VERSION_LIMIT,
  buildInstallRequest,
  defaultInstallName,
  installerOptions,
  loaderVersions,
  needsLoaderVersion,
  optifineOptions,
  optifineVersions,
  resolveInstanceName,
  supportsOptifine,
} from "./installers";
import type { LoaderOption } from "./types";

const OPTIONS: LoaderOption[] = [
  { kind: "vanilla", available: true, versions: [] },
  { kind: "optifine", available: true, versions: ["HD_U_I6", "HD_U_I5"] },
  { kind: "neoforge", available: true, versions: ["21.1.80"] },
  { kind: "fabric", available: true, versions: ["0.16.10", "0.16.9"] },
  { kind: "forge", available: true, versions: ["47.3.0"] },
];

describe("安装向导的加载器选项（对齐 HMCL 安装流程）", () => {
  it("原版永远在第一位，不可用的加载器不出现", () => {
    const options = installerOptions(OPTIONS);
    expect(options[0]).toEqual({ value: "vanilla", label: "原版" });
    const withDisabled: LoaderOption[] = [
      ...OPTIONS,
      { kind: "quilt", available: false, versions: [] },
    ];
    expect(installerOptions(withDisabled).some((item) => item.value === "quilt")).toBe(false);
  });

  it("OptiFine 不作为主加载器选项", () => {
    expect(installerOptions(OPTIONS).some((item) => item.value === "optifine")).toBe(false);
  });

  it("按固定顺序排列其余加载器，中文名取自加载器表", () => {
    const values = installerOptions(OPTIONS).map((item) => item.value);
    expect(values).toEqual(["vanilla", "fabric", "forge", "neoforge"]);
    const labels = installerOptions(OPTIONS).map((item) => item.label);
    expect(labels).toEqual(["原版", "Fabric", "Forge", "NeoForge"]);
  });

  it("清单为空时仍保留原版", () => {
    expect(installerOptions([])).toEqual([{ value: "vanilla", label: "原版" }]);
  });

  it("加载器版本最多列出 30 条，未知加载器返回空列表", () => {
    const many: LoaderOption[] = [
      { kind: "fabric", available: true, versions: Array.from({ length: 40 }, (_, i) => "v" + i) },
    ];
    expect(loaderVersions(many, "fabric")).toHaveLength(LOADER_VERSION_LIMIT);
    expect(loaderVersions(many, "fabric")[0]).toBe("v0");
    expect(loaderVersions(many, "forge")).toEqual([]);
  });

  it("原版不需要加载器版本", () => {
    expect(needsLoaderVersion("vanilla")).toBe(false);
    expect(needsLoaderVersion("fabric")).toBe(true);
  });
});

describe("OptiFine 组合", () => {
  it("只有原版 / Forge / NeoForge 可以附加 OptiFine", () => {
    expect(supportsOptifine("vanilla")).toBe(true);
    expect(supportsOptifine("forge")).toBe(true);
    expect(supportsOptifine("neoforge")).toBe(true);
    expect(supportsOptifine("fabric")).toBe(false);
    expect(supportsOptifine("quilt")).toBe(false);
    expect(supportsOptifine("legacyfabric")).toBe(false);
  });

  it("OptiFine 版本最多列出 30 条；不可用或缺失时为空", () => {
    const many: LoaderOption[] = [
      {
        kind: "optifine",
        available: true,
        versions: Array.from({ length: 40 }, (_, i) => "HD_U_" + i),
      },
    ];
    expect(optifineVersions(many)).toHaveLength(LOADER_VERSION_LIMIT);
    expect(optifineVersions(many)[0]).toBe("HD_U_0");
    expect(optifineVersions([{ kind: "optifine", available: false, versions: ["HD_U_I6"] }])).toEqual(
      [],
    );
    expect(optifineVersions([])).toEqual([]);
  });

  it("下拉首项为「不安装」，其余按清单顺序", () => {
    expect(optifineOptions(OPTIONS)).toEqual([
      { value: "", label: "不安装" },
      { value: "HD_U_I6", label: "HD_U_I6" },
      { value: "HD_U_I5", label: "HD_U_I5" },
    ]);
  });

  it("默认实例名称在装了 OptiFine 时追加 -optifine", () => {
    expect(defaultInstallName("1.21.4", "vanilla")).toBe("1.21.4");
    expect(defaultInstallName("1.21.4", "vanilla", "HD_U_I6")).toBe("1.21.4-optifine");
    expect(defaultInstallName("1.21.4", "forge", "HD_U_I6")).toBe("1.21.4-forge-optifine");
    expect(defaultInstallName("1.21.4", "neoforge", "HD_U_I6")).toBe("1.21.4-neoforge-optifine");
  });
});

describe("安装请求的组装", () => {
  it("原版只带版本与实例名称，不带加载器版本", () => {
    expect(buildInstallRequest("1.21.4", "vanilla", "0.16.10", "")).toEqual({
      version: "1.21.4",
      loader: "vanilla",
      instance_name: "1.21.4",
    });
  });

  it("加载器安装带上加载器版本，实例名称留空时用默认值", () => {
    expect(buildInstallRequest("1.21.4", "fabric", "0.16.10", "")).toEqual({
      version: "1.21.4",
      loader: "fabric",
      loader_version: "0.16.10",
      instance_name: "1.21.4-fabric",
    });
  });

  it("用户填写的实例名称优先，前后空白被去掉", () => {
    expect(resolveInstanceName("1.21.4", "fabric", "  my-game  ")).toBe("my-game");
    expect(buildInstallRequest("1.21.4", "fabric", "0.16.10", " my-game ").instance_name).toBe(
      "my-game",
    );
  });

  it("选了 OptiFine 时请求带上 optifine_version，实例名称带后缀", () => {
    expect(buildInstallRequest("1.21.4", "forge", "47.3.0", "", "HD_U_I6")).toEqual({
      version: "1.21.4",
      loader: "forge",
      loader_version: "47.3.0",
      instance_name: "1.21.4-forge-optifine",
      optifine_version: "HD_U_I6",
    });
  });

  it("没选 OptiFine 时不带 optifine_version；主加载器不支持时忽略", () => {
    expect(buildInstallRequest("1.21.4", "forge", "47.3.0", "")).toEqual({
      version: "1.21.4",
      loader: "forge",
      loader_version: "47.3.0",
      instance_name: "1.21.4-forge",
    });
    expect(buildInstallRequest("1.21.4", "fabric", "0.16.10", "", "HD_U_I6")).toEqual({
      version: "1.21.4",
      loader: "fabric",
      loader_version: "0.16.10",
      instance_name: "1.21.4-fabric",
    });
  });

  it("用户填写的实例名称在选了 OptiFine 时同样优先", () => {
    expect(buildInstallRequest("1.21.4", "forge", "47.3.0", " my-game ", "HD_U_I6").instance_name).toBe(
      "my-game",
    );
  });
});
