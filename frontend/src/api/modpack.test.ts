import { describe, expect, it } from "vitest";

import {
  modpackFormatLabel,
  modpackInfoRows,
  modpackInstanceName,
  validateModpackInstanceName,
} from "./modpack";
import { normalizeModpackPreview, type ModpackPreview } from "./types";

function preview(patch: Partial<ModpackPreview> = {}): ModpackPreview {
  return {
    name: "弥音整合包",
    version: "1.2.0",
    format: "mrpack",
    minecraft_version: "1.20.1",
    loader: "fabric",
    loader_version: "0.16.10",
    file_count: 24,
    description: "",
    ...patch,
  };
}

describe("整合包展示口径", () => {
  it("格式名对齐整合包类型的中文名", () => {
    expect(modpackFormatLabel("mrpack")).toBe("Modrinth 整合包");
    expect(modpackFormatLabel("curseforge")).toBe("CurseForge 整合包");
    expect(modpackFormatLabel("multimc")).toBe("MultiMC 实例");
    // 无法识别的格式原样显示，空值有兜底
    expect(modpackFormatLabel("unknown")).toBe("unknown");
    expect(modpackFormatLabel("")).toBe("整合包");
  });

  it("默认实例名称取整合包名里合法的字符，非法字符换成 -", () => {
    expect(modpackInstanceName({ name: "Miyin Pack" })).toBe("Miyin-Pack");
    expect(modpackInstanceName({ name: "  弥音整合包  " })).toBe("modpack");
    expect(modpackInstanceName({ name: "1.20.1-pack" })).toBe("1.20.1-pack");
    expect(modpackInstanceName({ name: "---" })).toBe("modpack");
  });

  it("信息行省略空值，加载器拼上版本号", () => {
    const rows = modpackInfoRows(preview());
    const labels = rows.map((row) => row.label);
    expect(labels).toContain("整合包名称");
    expect(labels).toContain("整合包类型");
    expect(rows.find((row) => row.label === "加载器")?.value).toBe("Fabric 0.16.10");

    // 没有加载器版本时只显示加载器名；没有文件数时不显示该行
    const bare = modpackInfoRows(preview({ loader_version: "", file_count: 0, version: "" }));
    expect(bare.find((row) => row.label === "加载器")?.value).toBe("Fabric");
    expect(bare.some((row) => row.label === "文件数量")).toBe(false);
    expect(bare.some((row) => row.label === "整合包版本")).toBe(false);
  });

  it("实例名称校验沿用实例 id 规则", () => {
    expect(validateModpackInstanceName("miyin-pack")).toBe("");
    expect(validateModpackInstanceName("")).toBe("请输入实例名称");
    expect(validateModpackInstanceName("a/b")).toBe("名称不能包含路径分隔符");
    expect(validateModpackInstanceName("弥音")).toBe("仅支持字母、数字与 . _ -");
  });

  it("预览归一化：字段缺失时补缺省值，未知格式按 mrpack", () => {
    expect(normalizeModpackPreview(null)).toMatchObject({
      name: "",
      format: "mrpack",
      file_count: 0,
    });
    const parsed = normalizeModpackPreview({
      name: "包",
      format: "curseforge",
      file_count: "12",
      loader: "forge",
    });
    expect(parsed.format).toBe("curseforge");
    expect(parsed.file_count).toBe(12);
    expect(parsed.loader).toBe("forge");
  });
});
