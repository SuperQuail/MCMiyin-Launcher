import { describe, expect, it } from "vitest";

import {
  cycleAccountId,
  cycleInstanceId,
  defaultInstanceName,
  duplicateInstanceName,
  filterInstances,
  findInstalledInstance,
  instanceIconSrc,
  instanceSubtitle,
  isInstanceNameTaken,
  pickLatestReleaseVersion,
  validateInstanceName,
} from "./instances";
import type { Account, GameManifest, Instance } from "./types";

function makeInstance(patch: Partial<Instance> & { id: string }): Instance {
  return {
    name: patch.id,
    version: "1.20.1",
    loader: "vanilla",
    path: "C:\\Users\\demo\\.minecraft\\versions\\" + patch.id,
    ...patch,
  };
}

const INSTANCES: Instance[] = [
  makeInstance({ id: "1.20.1-fabric", name: "1.20.1 · 弥音生存", version: "1.20.1", loader: "fabric" }),
  makeInstance({ id: "1.19.2-forge", name: "1.19.2 · 暮色森林", version: "1.19.2", loader: "forge" }),
  makeInstance({ id: "1.21-neoforge", name: "1.21 · 机械动力", version: "1.21", loader: "neoforge" }),
  makeInstance({ id: "1.20.4", name: "1.20.4 · 原版", version: "1.20.4", loader: "vanilla" }),
];

describe("实例行副标题（对齐 HMCL GameItem）", () => {
  it("装了加载器：版本 + 加载器名", () => {
    expect(instanceSubtitle(INSTANCES[0])).toBe("1.20.1, Fabric");
    expect(instanceSubtitle(INSTANCES[1])).toBe("1.19.2, Forge");
    expect(instanceSubtitle(INSTANCES[2])).toBe("1.21, NeoForge");
  });

  it("原版只有版本号", () => {
    expect(instanceSubtitle(INSTANCES[3])).toBe("1.20.4");
  });

  it("同时装了 OptiFine：加载器名后接 OptiFine", () => {
    expect(instanceSubtitle(makeInstance({ id: "1.20.1-forge-of", loader: "forge", optifine: "HD_U_I6" }))).toBe(
      "1.20.1, Forge · OptiFine",
    );
    expect(instanceSubtitle(makeInstance({ id: "1.20.4-of", version: "1.20.4", optifine: "HD_U_I6" }))).toBe(
      "1.20.4, OptiFine",
    );
  });
});

describe("实例搜索过滤（对齐 HMCL GameListPage.createPredicate）", () => {
  it("空查询返回原列表", () => {
    expect(filterInstances(INSTANCES, "")).toHaveLength(4);
    expect(filterInstances(INSTANCES, "   ")).toHaveLength(4);
  });

  it("按实例名子串过滤，不区分大小写", () => {
    expect(filterInstances(INSTANCES, "弥音").map((item) => item.id)).toEqual(["1.20.1-fabric"]);
    expect(filterInstances(INSTANCES, "机械").map((item) => item.id)).toEqual(["1.21-neoforge"]);
  });

  it("按版本号过滤", () => {
    expect(filterInstances(INSTANCES, "1.20").map((item) => item.id)).toEqual([
      "1.20.1-fabric",
      "1.20.4",
    ]);
    expect(filterInstances(INSTANCES, "1.21").map((item) => item.id)).toEqual(["1.21-neoforge"]);
  });

  it("按加载器过滤（中文名与原始 id 都认）", () => {
    expect(filterInstances(INSTANCES, "forge").map((item) => item.id)).toEqual([
      "1.19.2-forge",
      "1.21-neoforge",
    ]);
    expect(filterInstances(INSTANCES, "FABRIC").map((item) => item.id)).toEqual(["1.20.1-fabric"]);
    expect(filterInstances(INSTANCES, "原版").map((item) => item.id)).toEqual(["1.20.4"]);
  });

  it("按 OptiFine 过滤（名称与版本号都认）", () => {
    const list = [
      ...INSTANCES,
      makeInstance({ id: "1.20.1-forge-of", loader: "forge", optifine: "HD_U_I6" }),
    ];
    expect(filterInstances(list, "optifine").map((item) => item.id)).toEqual(["1.20.1-forge-of"]);
    expect(filterInstances(list, "HD_U_I6").map((item) => item.id)).toEqual(["1.20.1-forge-of"]);
  });

  it("没有命中就返回空列表（界面显示「搜索无结果」）", () => {
    expect(filterInstances(INSTANCES, "zzz")).toEqual([]);
  });

  it("regex: 前缀按正则匹配（不区分大小写）", () => {
    expect(filterInstances(INSTANCES, "regex:^1\\.20\\.[14]").map((item) => item.id)).toEqual([
      "1.20.1-fabric",
      "1.20.4",
    ]);
    expect(filterInstances(INSTANCES, "regex:forge$").map((item) => item.id)).toEqual([
      "1.19.2-forge",
      "1.21-neoforge",
    ]);
  });

  it("正则非法时返回空列表（对齐 HMCL GameListPage 的处理）", () => {
    expect(filterInstances(INSTANCES, "regex:(")).toEqual([]);
  });
});

describe("启动区滚轮循环切换实例（对齐 HMCL FXUtils.onScroll）", () => {
  it("向下滚动切换到下一个，到达末尾回到第一个", () => {
    expect(cycleInstanceId(INSTANCES, "1.20.1-fabric", 1)).toBe("1.19.2-forge");
    expect(cycleInstanceId(INSTANCES, "1.21-neoforge", 1)).toBe("1.20.4");
    expect(cycleInstanceId(INSTANCES, "1.20.4", 1)).toBe("1.20.1-fabric");
  });

  it("向上滚动切换到上一个，到达开头回到最后一个", () => {
    expect(cycleInstanceId(INSTANCES, "1.19.2-forge", -1)).toBe("1.20.1-fabric");
    expect(cycleInstanceId(INSTANCES, "1.20.1-fabric", -1)).toBe("1.20.4");
  });

  it("当前未选中：向下取第一个，向上取最后一个", () => {
    expect(cycleInstanceId(INSTANCES, "", 1)).toBe("1.20.1-fabric");
    expect(cycleInstanceId(INSTANCES, "missing", -1)).toBe("1.20.4");
  });

  it("列表为空时返回空串", () => {
    expect(cycleInstanceId([], "1.20.1-fabric", 1)).toBe("");
  });
});

describe("侧栏账号卡滚轮切换账号（对齐 HMCL AccountAdvancedListItem）", () => {
  const ACCOUNTS: Account[] = [
    { id: "a", type: "offline", name: "Steve", uuid: "a" },
    { id: "b", type: "offline", name: "Alex", uuid: "b" },
  ];

  it("按账号列表顺序循环，到边界回到另一端", () => {
    expect(cycleAccountId(ACCOUNTS, "a", 1)).toBe("b");
    expect(cycleAccountId(ACCOUNTS, "b", 1)).toBe("a");
    expect(cycleAccountId(ACCOUNTS, "a", -1)).toBe("b");
  });

  it("没有账号时返回空串", () => {
    expect(cycleAccountId([], "a", 1)).toBe("");
  });
});

describe("装完之后选中哪个实例", () => {
  it("优先按 `vanilla-<版本>` 的 id 命中", () => {
    const list = [
      ...INSTANCES,
      makeInstance({ id: "vanilla-1.21.4", name: "1.21.4", version: "1.21.4" }),
    ];
    expect(findInstalledInstance(list, "1.21.4")?.id).toBe("vanilla-1.21.4");
  });

  it("没有 id 命中时按名字 / 版本号 + 原版加载器匹配", () => {
    const list = [
      ...INSTANCES,
      makeInstance({ id: "custom-id", name: "1.21.4", version: "1.21.4" }),
    ];
    expect(findInstalledInstance(list, "1.21.4")?.id).toBe("custom-id");
    // 1.20.1 有一条 fabric 实例，但版本相同 → 也认（找不到原版的就退回它）
    expect(findInstalledInstance(INSTANCES, "1.20.1")?.id).toBe("1.20.1-fabric");
  });

  it("版本号为空或没有匹配时返回 null", () => {
    expect(findInstalledInstance(INSTANCES, "")).toBeNull();
    expect(findInstalledInstance(INSTANCES, "9.9.9")).toBeNull();
  });
});

describe("启动区「开始游戏」挑最新正式版（对齐 HMCL launchNoGame）", () => {
  const manifest: GameManifest = {
    latest: { release: "1.21.4", snapshot: "24w46a" },
    versions: [
      {
        id: "1.21.4",
        type: "release",
        kind: "release",
        release_time: "2024-12-03T10:00:00Z",
        url: "",
      },
      {
        id: "1.21.3",
        type: "release",
        kind: "release",
        release_time: "2024-10-23T10:00:00Z",
        url: "",
      },
      {
        id: "25w14craftmine",
        type: "snapshot",
        kind: "april_fools",
        release_time: "2025-04-01T10:00:00Z",
        url: "",
      },
    ],
  };

  it("优先用 latest.release 对应的那一条", () => {
    expect(pickLatestReleaseVersion(manifest)).toBe("1.21.4");
  });

  it("latest.release 无法识别时回退到发布时间最新的正式版", () => {
    expect(
      pickLatestReleaseVersion({ ...manifest, latest: { release: "9.9.9", snapshot: "" } }),
    ).toBe("1.21.4");
    // 清单顺序颠倒也按发布时间取最新
    expect(
      pickLatestReleaseVersion({
        latest: { release: "", snapshot: "" },
        versions: [...manifest.versions].reverse(),
      }),
    ).toBe("1.21.4");
  });

  it("清单中没有正式版（仅有愚人节 / 快照）时返回空串", () => {
    expect(
      pickLatestReleaseVersion({
        latest: { release: "", snapshot: "24w46a" },
        versions: manifest.versions.filter((item) => item.kind !== "release"),
      }),
    ).toBe("");
    expect(pickLatestReleaseVersion(null)).toBe("");
  });
});

describe("实例名称（安装向导与重命名共用）", () => {
  it("默认名称：原版就是版本号，装了加载器的拼上加载器名", () => {
    expect(defaultInstanceName("1.21.4", "vanilla")).toBe("1.21.4");
    expect(defaultInstanceName("1.21.4", "fabric")).toBe("1.21.4-fabric");
    expect(defaultInstanceName("", "fabric")).toBe("fabric");
  });

  it("复制实例的默认名称带 -copy 后缀", () => {
    expect(duplicateInstanceName("1.21.4-fabric")).toBe("1.21.4-fabric-copy");
  });

  it("名称校验：空串、路径分隔符与非法字符都被拒绝", () => {
    expect(validateInstanceName("1.21.4-fabric")).toBe("");
    expect(validateInstanceName("my_game.v2")).toBe("");
    expect(validateInstanceName("  ")).toBe("请输入实例名称");
    expect(validateInstanceName("a/b")).toBe("名称不能包含路径分隔符");
    expect(validateInstanceName("a\\b")).toBe("名称不能包含路径分隔符");
    expect(validateInstanceName("中文名")).toBe("仅支持字母、数字与 . _ -");
    expect(validateInstanceName("a b")).toBe("仅支持字母、数字与 . _ -");
  });

  it("重名检查不区分大小写", () => {
    expect(isInstanceNameTaken("1.20.1-Fabric", ["1.20.1-fabric"])).toBe(true);
    expect(isInstanceNameTaken("1.20.1-fabric-copy", ["1.20.1-fabric"])).toBe(false);
    expect(isInstanceNameTaken("", ["1.20.1-fabric"])).toBe(false);
  });
});

describe("装完选中的实例：实例 id 优先", () => {
  it("安装事件给出实例 id 时直接命中该实例", () => {
    const list = [...INSTANCES, makeInstance({ id: "1.21.4-fabric", name: "1.21.4-fabric", version: "1.21.4", loader: "fabric" })];
    expect(findInstalledInstance(list, "1.21.4-fabric")?.id).toBe("1.21.4-fabric");
  });
});

describe("实例图标地址", () => {
  it("自定义图标优先，没有时退回加载器图标", () => {
    const fabric = INSTANCES[0];
    const custom = instanceIconSrc(fabric, { [fabric.id]: "data:image/png;base64,AAA" });
    expect(custom).toBe("data:image/png;base64,AAA");
    const fallback = instanceIconSrc(fabric, {});
    expect(fallback).not.toBe("");
    expect(fallback).not.toBe("data:image/png;base64,AAA");
    expect(fallback).toBe(instanceIconSrc(fabric));
  });

  it("标记存在但图片还没读到时仍退回加载器图标", () => {
    const fabric = makeInstance({ id: "1.20.1-fabric", loader: "fabric", icon: "icon.png" });
    expect(instanceIconSrc(fabric, {})).not.toBe("icon.png");
  });
});
