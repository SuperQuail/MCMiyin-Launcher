import { describe, expect, it } from "vitest";

import {
  applyContentEnabled,
  applyContentRemoved,
  contentItemsOf,
  contentItemSubtitle,
  contentTabConfig,
  duplicateWorldName,
  filterContentItems,
  validateWorldName,
} from "./instanceContent";
import type { ContentItem, InstanceContent } from "./types";

function item(patch: Partial<ContentItem> & { file_name: string }): ContentItem {
  return {
    name: patch.file_name,
    base_name: patch.file_name.replace(/\.[^.]+$/, ""),
    enabled: true,
    size: 0,
    modified: "",
    extra: "",
    ...patch,
  };
}

const CONTENT: InstanceContent = {
  mods: [item({ file_name: "sodium.jar", name: "Sodium", size: 1_254_400, enabled: true })],
  resource_packs: [item({ file_name: "pack.zip", name: "弥音材质包", enabled: false })],
  shader_packs: [],
  worlds: [item({ file_name: "新的世界", name: "新的世界", extra: "生存模式" })],
  screenshots: [item({ file_name: "a.png", modified: "2026-12-20T20:11:03Z" })],
  servers: [item({ file_name: "弥音服务器", extra: "play.miyin.example" })],
};

describe("实例内容页签配置（对齐 HMCL 内容页）", () => {
  it("模组与资源包可启禁用、可删除", () => {
    const mods = contentTabConfig("mods");
    expect(mods.title).toBe("模组管理");
    expect(mods.kind).toBe("mods");
    expect(mods.folder).toBe("mods");
    expect(mods.toggleable).toBe(true);
    expect(mods.removable).toBe(true);
  });

  it("世界与截图只能删除，服务器只读", () => {
    expect(contentTabConfig("saves").toggleable).toBe(false);
    expect(contentTabConfig("saves").removable).toBe(true);
    expect(contentTabConfig("saves").folder).toBe("saves");
    expect(contentTabConfig("screenshots").kind).toBe("screenshots");
    expect(contentTabConfig("servers").removable).toBe(false);
    expect(contentTabConfig("servers").folder).toBe("");
  });

  it("原理图没有数据源（不读取内容清单）", () => {
    expect(contentTabConfig("schematics").field).toBeNull();
    expect(contentItemsOf(CONTENT, "schematics")).toEqual([]);
  });

  it("取对应页签的条目，未加载时返回空列表", () => {
    expect(contentItemsOf(CONTENT, "mods")).toHaveLength(1);
    expect(contentItemsOf(CONTENT, "saves")[0].name).toBe("新的世界");
    expect(contentItemsOf(null, "mods")).toEqual([]);
  });
});

describe("内容行副标题", () => {
  it("补充信息 · 大小 · 修改时间，缺的项不显示", () => {
    const full = contentItemSubtitle(
      item({
        file_name: "a.jar",
        extra: "1.20.1",
        size: 1024 * 1024,
        modified: "2026-12-20T12:00:00Z",
      }),
    );
    // 日期按本地时区格式化，这里只校验格式与前半段
    expect(full).toMatch(/^1\.20\.1 · 1\.0 MB · 2026-12-2\d$/);
    expect(contentItemSubtitle(item({ file_name: "s", extra: "play.miyin.example" }))).toBe(
      "play.miyin.example",
    );
    expect(contentItemSubtitle(item({ file_name: "s" }))).toBe("");
  });
});

describe("启用 / 删除后的本地列表更新", () => {
  it("切换启用状态只改对应条目", () => {
    const next = applyContentEnabled(CONTENT, "mods", "sodium.jar", false);
    expect(next.mods[0].enabled).toBe(false);
    // 其它分类不受影响
    expect(next.resource_packs).toEqual(CONTENT.resource_packs);
  });

  it("删除只去掉对应条目", () => {
    const next = applyContentRemoved(CONTENT, "mods", "sodium.jar");
    expect(next.mods).toEqual([]);
    expect(next.worlds).toHaveLength(1);
  });

  it("找不到条目时列表保持不变", () => {
    expect(applyContentEnabled(CONTENT, "mods", "missing.jar", false).mods).toEqual(CONTENT.mods);
    expect(applyContentRemoved(CONTENT, "worlds", "不存在").worlds).toEqual(CONTENT.worlds);
  });
});

describe("内容清单搜索", () => {
  it("按显示名与文件名匹配，不区分大小写", () => {
    const mods = CONTENT.mods;
    expect(filterContentItems(mods, "sodium")).toHaveLength(1);
    expect(filterContentItems(mods, "SOD")).toHaveLength(1);
    expect(filterContentItems(mods, ".jar")).toHaveLength(1);
    expect(filterContentItems(CONTENT.resource_packs, "材质")).toHaveLength(1);
  });

  it("空查询返回原列表，无匹配返回空列表", () => {
    expect(filterContentItems(CONTENT.mods, "   ")).toEqual(CONTENT.mods);
    expect(filterContentItems(CONTENT.mods, "zzz")).toEqual([]);
  });
});

describe("存档名称校验与默认副本名", () => {
  it("合法名称通过，空串与非法字符被拒", () => {
    expect(validateWorldName("新的世界", ["旧的"])).toBe("");
    expect(validateWorldName("  ", [])).toBe("请输入存档名称");
    expect(validateWorldName("a/b", [])).toBe("存档名称不能包含 / \\ : 或 ..");
    expect(validateWorldName("a:b", [])).toBe("存档名称不能包含 / \\ : 或 ..");
    expect(validateWorldName("..", [])).toBe("存档名称不能包含 / \\ : 或 ..");
    expect(validateWorldName("a".repeat(65), [])).toBe("存档名称不能包含 / \\ : 或 ..");
  });

  it("重名不区分大小写，改名成自己（仅大小写变化）允许", () => {
    expect(validateWorldName("World", ["world"])).toBe("存档名称已存在");
    expect(validateWorldName("World", ["world"], "world")).toBe("");
    expect(validateWorldName("other", ["world"])).toBe("");
  });

  it("复制存档的默认名追加 -copy，冲突时加序号", () => {
    expect(duplicateWorldName("新的世界", ["新的世界"])).toBe("新的世界-copy");
    expect(duplicateWorldName("新的世界", ["新的世界", "新的世界-copy"])).toBe("新的世界-copy-2");
    expect(duplicateWorldName("  ", [])).toBe("world-copy");
  });
});
