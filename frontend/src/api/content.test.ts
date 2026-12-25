import { describe, expect, it } from "vitest";

import {
  CONTENT_PAGE_SIZE,
  buildContentSearch,
  contentCategoryOptions,
  contentKindLabel,
  contentLoaderOptions,
  contentProjectMeta,
  contentProjectTags,
  contentSortOptions,
  contentSourceLabel,
  contentSourceOptions,
  contentSourcesFor,
  contentVersionFile,
  contentVersionMeta,
  formatDownloads,
} from "./content";
import {
  normalizeContentSearchResult,
  normalizeContentVersions,
  type ContentProject,
  type ContentVersion,
} from "./types";

function project(patch: Partial<ContentProject> = {}): ContentProject {
  return {
    id: "sodium",
    source: "modrinth",
    kind: "mod",
    slug: "sodium",
    title: "Sodium",
    description: "渲染优化",
    author: "CaffeineMC",
    icon_url: "",
    downloads: 42_000_000,
    updated: "2026-11-02T12:00:00Z",
    categories: ["优化", "渲染", "性能", "额外"],
    ...patch,
  };
}

function version(patch: Partial<ContentVersion> = {}): ContentVersion {
  return {
    id: "v1",
    name: "Sodium 5.0",
    version_number: "5.0",
    game_versions: ["1.21.4"],
    loaders: ["fabric"],
    files: [],
    date_published: "2026-11-02T12:00:00Z",
    downloads: 1000,
    version_type: "release",
    ...patch,
  };
}

describe("远程内容展示口径", () => {
  it("分类与来源的中文名", () => {
    expect(contentKindLabel("mod")).toBe("模组");
    expect(contentKindLabel("resourcepack")).toBe("资源包");
    expect(contentKindLabel("shader")).toBe("光影");
    expect(contentKindLabel("world")).toBe("世界");
    expect(contentSourceLabel("modrinth")).toBe("Modrinth");
    expect(contentSourceLabel("curseforge")).toBe("CurseForge");
  });

  it("世界分类只有 CurseForge，其余分类两个来源都有", () => {
    expect(contentSourcesFor("world")).toEqual(["curseforge"]);
    expect(contentSourcesFor("mod")).toEqual(["modrinth", "curseforge"]);
    expect(contentSourceOptions("world").map((item) => item.value)).toEqual(["curseforge"]);
    expect(contentSourceOptions("shader")).toHaveLength(2);
  });

  it("排序与加载器下拉的取值", () => {
    expect(contentSortOptions().map((item) => item.value)).toEqual(["relevance", "downloads", "updated"]);
    // 空串表示不限制
    expect(contentLoaderOptions()[0].value).toBe("");
    expect(contentLoaderOptions().map((item) => item.value)).toContain("neoforge");
  });

  it("下载量按万 / 亿简写，去掉多余的 .0", () => {
    expect(formatDownloads(0)).toBe("0");
    expect(formatDownloads(-5)).toBe("0");
    expect(formatDownloads(999)).toBe("999");
    expect(formatDownloads(20_000)).toBe("2 万");
    expect(formatDownloads(42_000_000)).toBe("4200 万");
    expect(formatDownloads(210_000_000)).toBe("2.1 亿");
  });

  it("项目行次要信息与标签", () => {
    const meta = contentProjectMeta(project());
    expect(meta).toContain("CaffeineMC");
    expect(meta).toContain("4200 万");
    expect(meta).toContain("2026-11-02");
    // 标签最多三个
    expect(contentProjectTags(project())).toEqual(["优化", "渲染", "性能"]);
  });

  it("版本的主文件与次要信息", () => {
    const files = [
      { url: "a", file_name: "a.jar", size: 1, sha1: "", primary: false },
      { url: "b", file_name: "b.jar", size: 2, sha1: "", primary: true },
    ];
    expect(contentVersionFile(version({ files }))?.file_name).toBe("b.jar");
    // 没有 primary 时取第一个文件
    expect(
      contentVersionFile(version({ files: [files[0]] }))?.file_name,
    ).toBe("a.jar");
    expect(contentVersionFile(version())).toBeNull();

    expect(contentVersionMeta(version())).toBe("1.21.4 · Fabric");
    expect(contentVersionMeta(version({ loaders: [] }))).toBe("1.21.4");
    expect(contentVersionMeta(version({ game_versions: [], loaders: ["iris"] }))).toBe("Iris");
  });

  it("搜索请求补齐缺省值并去掉首尾空白", () => {
    const request = buildContentSearch({ source: "modrinth", kind: "mod", query: "  sodium " });
    expect(request.query).toBe("sodium");
    expect(request.offset).toBe(0);
    expect(request.limit).toBe(CONTENT_PAGE_SIZE);
    expect(request.sort).toBe("relevance");
    expect(request.game_version).toBe("");
    expect(request.loader).toBe("");

    const paged = buildContentSearch({
      source: "curseforge",
      kind: "world",
      offset: 24,
      limit: 6,
      sort: "downloads",
    });
    expect(paged.offset).toBe(24);
    expect(paged.limit).toBe(6);
    expect(paged.sort).toBe("downloads");
  });

  it("搜索结果与版本列表归一化：字段缺失时补缺省值", () => {
    expect(normalizeContentSearchResult(null)).toEqual({ items: [], total: 0, has_more: false });
    const result = normalizeContentSearchResult({
      items: [{ id: "a", title: "A", downloads: "1200", categories: ["x", ""] }],
      has_more: true,
    });
    expect(result.items[0]).toMatchObject({ id: "a", title: "A", downloads: 1200, categories: ["x"] });
    // total 缺失时按条目数补齐
    expect(result.total).toBe(1);
    expect(result.has_more).toBe(true);

    expect(normalizeContentVersions(null)).toEqual([]);
    const [parsed] = normalizeContentVersions([{ id: "v1", files: [{ file_name: "a.jar", size: "1024" }] }]);
    expect(parsed.files[0]).toMatchObject({ file_name: "a.jar", size: 1024, primary: false });
    expect(parsed.version_type).toBe("release");
  });
});

describe("内容分类筛选", () => {
  it("分类下拉首项是「全部分类」，子分类拼成 父 / 子", () => {
    const options = contentCategoryOptions([
      { id: "412", name: "API and Library", kind: "mod", children: [] },
      {
        id: "423",
        name: "Utility",
        kind: "mod",
        children: [{ id: "424", name: "Economy", kind: "mod", children: [] }],
      },
    ]);
    expect(options[0].value).toBe("");
    expect(options.map((item) => item.value)).toEqual(["", "412", "423", "424"]);
    expect(options[3].label).toBe("Utility / Economy");
  });

  it("搜索请求带上分类（空串表示不限制）", () => {
    const request = buildContentSearch({
      source: "modrinth",
      kind: "mod",
      category: "  optimization  ",
    });
    expect(request.category).toBe("optimization");
    expect(buildContentSearch({ source: "modrinth", kind: "mod" }).category).toBe("");
  });
});
