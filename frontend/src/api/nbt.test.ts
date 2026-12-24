import { describe, expect, it } from "vitest";

import {
  firstNBTError,
  nbtEditable,
  nbtErrorMap,
  nbtHasChildren,
  nbtRowName,
  nbtSummary,
  updateNBTValue,
  validateNBTValue,
} from "./nbt";
import type { NBTNode } from "./types";

/** 一棵演示树：compound 根 → Data（compound）+ 数组 + 列表。 */
function sampleTree(): NBTNode {
  return {
    name: "",
    type: "compound",
    children: [
      {
        name: "Data",
        type: "compound",
        children: [
          { name: "LevelName", type: "string", value: "新的世界" },
          { name: "SpawnY", type: "int", value: "64" },
          { name: "hardcore", type: "byte", value: "0" },
        ],
      },
      { name: "BiomeRange", type: "int_array", value: "-1,0,1" },
      {
        name: "Pos",
        type: "list",
        element_type: "double",
        children: [
          { name: "", type: "double", value: "1.5" },
          { name: "", type: "double", value: "2.5" },
        ],
      },
    ],
  };
}

describe("NBT 节点展示", () => {
  it("compound 子项显示标签名，list 子项显示下标，根节点显示根节点", () => {
    const root = sampleTree();
    expect(nbtRowName(root, 0, "compound")).toBe("根节点");
    expect(nbtRowName(root.children![0], 0, "compound")).toBe("Data");
    expect(nbtRowName(root.children![2].children![1], 1, "list")).toBe("[1]");
  });

  it("只有标量与数组可编辑，compound 与 list 只承载子项", () => {
    expect(nbtEditable({ name: "a", type: "int", value: "1" })).toBe(true);
    expect(nbtEditable({ name: "a", type: "int_array", value: "1,2" })).toBe(true);
    expect(nbtEditable({ name: "a", type: "string", value: "" })).toBe(true);
    expect(nbtEditable({ name: "a", type: "compound", children: [] })).toBe(false);
    expect(nbtEditable({ name: "a", type: "list", children: [] })).toBe(false);
    expect(nbtHasChildren({ name: "a", type: "compound" })).toBe(true);
    expect(nbtHasChildren({ name: "a", type: "list" })).toBe(true);
    expect(nbtHasChildren({ name: "a", type: "int" })).toBe(false);
  });

  it("摘要写出子项数量与 list 的元素类型", () => {
    expect(nbtSummary({ name: "Data", type: "compound", children: [{ name: "a", type: "int" }] })).toBe(
      "1 项",
    );
    expect(
      nbtSummary({ name: "Pos", type: "list", element_type: "double", children: [{ name: "", type: "double" }] }),
    ).toBe("1 项 · double");
  });
});

describe("NBT 取值校验", () => {
  it("整数按位宽判界", () => {
    expect(validateNBTValue({ name: "a", type: "byte", value: "127" }, "127")).toBe("");
    expect(validateNBTValue({ name: "a", type: "byte" }, "128")).toContain("超出");
    expect(validateNBTValue({ name: "a", type: "short" }, "-32768")).toBe("");
    expect(validateNBTValue({ name: "a", type: "short" }, "32768")).toContain("超出");
    expect(validateNBTValue({ name: "a", type: "int" }, "2147483648")).toContain("超出");
    expect(validateNBTValue({ name: "a", type: "long" }, "9223372036854775807")).toBe("");
    expect(validateNBTValue({ name: "a", type: "long" }, "9223372036854775808")).toContain("超出");
    expect(validateNBTValue({ name: "a", type: "int" }, "abc")).toBe("不是合法的整数");
    expect(validateNBTValue({ name: "a", type: "int" }, "")).toBe("请输入整数");
  });

  it("浮点与字符串", () => {
    expect(validateNBTValue({ name: "a", type: "double" }, "20.0")).toBe("");
    expect(validateNBTValue({ name: "a", type: "float" }, "1e40")).toContain("超出");
    expect(validateNBTValue({ name: "a", type: "double" }, "x")).toBe("不是合法的数字");
    expect(validateNBTValue({ name: "a", type: "string" }, "任意文本")).toBe("");
  });

  it("数组逐项校验，空串表示空数组", () => {
    expect(validateNBTValue({ name: "a", type: "int_array" }, "-1,0,1")).toBe("");
    expect(validateNBTValue({ name: "a", type: "int_array" }, "")).toBe("");
    expect(validateNBTValue({ name: "a", type: "int_array" }, "1,,2")).toContain("多余");
    expect(validateNBTValue({ name: "a", type: "byte_array" }, "200")).toContain("超出");
  });
});

describe("NBT 树编辑", () => {
  it("只改对应节点的取值，其余节点原样返回", () => {
    const root = sampleTree();
    const next = updateNBTValue(root, [0, 1], "128");
    expect(next.children![0].children![1].value).toBe("128");
    // 原树不被修改
    expect(root.children![0].children![1].value).toBe("64");
    // 其余节点保持原样
    expect(next.children![1].value).toBe("-1,0,1");
    expect(next.children![0].children![0].value).toBe("新的世界");
    expect(next.children![2].children![1].value).toBe("2.5");
  });

  it("列表子项也能按路径修改", () => {
    const next = updateNBTValue(sampleTree(), [2, 1], "9.5");
    expect(next.children![2].children![1].value).toBe("9.5");
  });

  it("路径越界时返回原树", () => {
    const root = sampleTree();
    expect(updateNBTValue(root, [9], "x")).toBe(root);
  });

  it("收集不合法取值与第一个错误的路径", () => {
    let tree = sampleTree();
    expect(firstNBTError(tree)).toBe("");
    tree = updateNBTValue(tree, [0, 1], "abc");
    expect(firstNBTError(tree)).toContain("Data.SpawnY");
    expect(nbtErrorMap(tree)["0.1"]).toBe("不是合法的整数");
    expect(Object.keys(nbtErrorMap(tree))).toEqual(["0.1"]);
  });
});
