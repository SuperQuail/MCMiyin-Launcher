import { describe, expect, it } from "vitest";

import {
  LOADER_VERSION_LIMIT,
  buildInstallRequest,
  installerOptions,
  loaderVersions,
  needsLoaderVersion,
  resolveInstanceName,
} from "./installers";
import type { LoaderOption } from "./types";

const OPTIONS: LoaderOption[] = [
  { kind: "vanilla", available: true, versions: [] },
  { kind: "optifine", available: false, versions: [] },
  { kind: "neoforge", available: true, versions: ["21.1.80"] },
  { kind: "fabric", available: true, versions: ["0.16.10", "0.16.9"] },
  { kind: "forge", available: true, versions: ["47.3.0"] },
];

describe("安装向导的加载器选项（对齐 HMCL 安装流程）", () => {
  it("原版永远在第一位，不可用的加载器不出现", () => {
    const options = installerOptions(OPTIONS);
    expect(options[0]).toEqual({ value: "vanilla", label: "原版" });
    expect(options.some((item) => item.value === "optifine")).toBe(false);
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
});
