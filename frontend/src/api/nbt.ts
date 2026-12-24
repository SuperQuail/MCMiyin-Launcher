/**
 * NBT 标签树的展示与编辑口径。
 *
 * 类型名与取值格式对齐 Go 侧 `internal/nbt`：标量是十进制文本、字符串原样、
 * 数组是逗号分隔的十进制整数，compound 与 list 的子项在 `children`。
 */

import { t } from "../i18n";
import type { NBTNode } from "./types";

/** 可以直接编辑取值的类型（compound 与 list 只承载子项）。 */
const EDITABLE_TYPES = new Set([
  "byte",
  "short",
  "int",
  "long",
  "float",
  "double",
  "string",
  "byte_array",
  "int_array",
  "long_array",
]);

/** 节点是否带子项。 */
export function nbtHasChildren(node: NBTNode): boolean {
  return node.type === "compound" || node.type === "list";
}

/** 节点的取值是否可以直接编辑。 */
export function nbtEditable(node: NBTNode): boolean {
  return EDITABLE_TYPES.has(node.type);
}

/**
 * 节点在树里的显示名：compound 的子项用标签名，list 的子项用下标。
 *
 * 根节点的名字为空串，显示成「根节点」。
 */
export function nbtRowName(node: NBTNode, index: number, parentType: string): string {
  if (parentType === "list") return "[" + index + "]";
  if (!node.name) return t("nbt.root");
  return node.name;
}

/** 节点的一行摘要（不可编辑的节点用）：子项数量与 list 的元素类型。 */
export function nbtSummary(node: NBTNode): string {
  const count = node.children?.length ?? 0;
  const items = t(count === 1 ? "nbt.summary.item" : "nbt.summary.items", { count });
  if (node.type === "list") {
    const element = node.element_type ? " · " + node.element_type : "";
    return items + element;
  }
  if (node.type === "compound") return items;
  return "";
}

/** 整数类型与各自的取值范围（long 用 BigInt 判界）。 */
const INT_LIMITS: Record<string, [bigint, bigint]> = {
  byte: [-128n, 127n],
  short: [-32768n, 32767n],
  int: [-2147483648n, 2147483647n],
  long: [-9223372036854775808n, 9223372036854775807n],
};

/** 解析一个整数并判界。 */
function checkInt(text: string, type: string): string {
  const value = text.trim();
  if (!value) return t("nbt.error.intRequired");
  if (!/^[+-]?\d+$/.test(value)) return t("nbt.error.intInvalid");
  const [min, max] = INT_LIMITS[type];
  const parsed = BigInt(value);
  if (parsed < min || parsed > max) return t("nbt.error.intRange", { type });
  return "";
}

/** 解析逗号分隔的整数数组（空串表示空数组）。 */
function checkIntList(text: string, type: string): string {
  const value = text.trim();
  if (!value) return "";
  const element = type === "byte_array" ? "byte" : type === "int_array" ? "int" : "long";
  const parts = value.split(",");
  for (const part of parts) {
    const item = part.trim();
    if (!item) return t("nbt.error.arrayComma");
    const error = checkInt(item, element);
    if (error) return t("nbt.error.arrayItem", { item, error });
  }
  return "";
}

/**
 * 校验一个节点的取值文本：合法返回空串，否则返回提示文字。
 *
 * 规则与 Go 侧 `nbtValueFromNode` 一致（整数按位宽判界、数组逐项校验）。
 */
export function validateNBTValue(node: NBTNode, text: string): string {
  switch (node.type) {
    case "string":
      return "";
    case "byte":
    case "short":
    case "int":
    case "long":
      return checkInt(text, node.type);
    case "float":
    case "double": {
      const value = text.trim();
      if (!value) return t("nbt.error.numberRequired");
      const parsed = Number(value);
      if (!Number.isFinite(parsed)) return t("nbt.error.numberInvalid");
      if (node.type === "float" && Math.abs(parsed) > 3.4028234663852886e38) {
        return t("nbt.error.floatRange");
      }
      return "";
    }
    case "byte_array":
    case "int_array":
    case "long_array":
      return checkIntList(text, node.type);
    default:
      return "";
  }
}

/** 改掉树里某个节点的取值（`path` 是逐层的子项下标）；其余节点原样返回。 */
export function updateNBTValue(root: NBTNode, path: number[], value: string): NBTNode {
  if (path.length === 0) return { ...root, value };
  const [index, ...rest] = path;
  const children = root.children ? [...root.children] : [];
  if (index < 0 || index >= children.length) return root;
  children[index] = updateNBTValue(children[index], rest, value);
  return { ...root, children };
}

/** 树里第一个不合法的取值（含它的标签路径）；全部合法返回空串。 */
export function firstNBTError(root: NBTNode): string {
  const walk = (node: NBTNode, path: string): string => {
    if (nbtEditable(node)) {
      const error = validateNBTValue(node, node.value ?? "");
      if (error) return path ? t("nbt.error.path", { path, error }) : error;
      return "";
    }
    const children = node.children ?? [];
    for (let index = 0; index < children.length; index += 1) {
      const child = children[index];
      const label = node.type === "list" ? "[" + index + "]" : child.name || "[" + index + "]";
      const error = walk(child, path ? path + "." + label : label);
      if (error) return error;
    }
    return "";
  };
  return walk(root, "");
}

/** 树里所有不合法的取值（渲染时按路径标红用）；键是路径 `0.1.2` 形式的字符串。 */
export function nbtErrorMap(root: NBTNode): Record<string, string> {
  const errors: Record<string, string> = {};
  const walk = (node: NBTNode, path: number[]): void => {
    if (nbtEditable(node)) {
      const error = validateNBTValue(node, node.value ?? "");
      if (error) errors[path.join(".")] = error;
      return;
    }
    const children = node.children ?? [];
    for (let index = 0; index < children.length; index += 1) {
      walk(children[index], [...path, index]);
    }
  };
  walk(root, []);
  return errors;
}
