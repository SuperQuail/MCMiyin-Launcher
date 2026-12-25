import { copyText } from "./clipboard";

/**
 * 右键菜单的纯逻辑（对齐 HSCL 外壳的编辑菜单）。
 *
 * 窗口内的原生右键菜单由外壳统一拦截：输入框里提供剪切 / 复制 / 粘贴 / 全选，
 * 其余位置提供刷新数据与设置入口。菜单宿主见 `ContextMenu.tsx`。
 */

/** 输入框里的编辑动作。 */
export type EditAction = "cut" | "copy" | "paste" | "selectAll";

/** 输入框右键菜单的编辑动作；密码框不提供剪切与复制，避免把口令写进剪贴板。 */
export function editableContextActions(type: string): EditAction[] {
  const secret = type.trim().toLowerCase() === "password";
  return secret ? ["paste", "selectAll"] : ["cut", "copy", "paste", "selectAll"];
}

/**
 * 把新值写进输入框并通知 React。
 *
 * 受控输入的 `value` 由 React 记录，直接赋值不会触发 `onChange`；必须走原型上的
 * setter 再派发 `input` 事件，React 才会把它当成用户输入。
 */
export function setFieldValue(field: HTMLInputElement | HTMLTextAreaElement, next: string): void {
  const proto = field instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  const setter = Object.getOwnPropertyDescriptor(proto, "value")?.set;
  if (setter) setter.call(field, next);
  else field.value = next;
  field.dispatchEvent(new Event("input", { bubbles: true }));
}

/** 读剪贴板文本；不可用或被拒绝时返回空串。 */
async function readClipboard(): Promise<string> {
  try {
    const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
    if (!clipboard || typeof clipboard.readText !== "function") return "";
    return await clipboard.readText();
  } catch {
    return "";
  }
}

/** 在输入框里执行一个编辑动作。 */
export async function applyEdit(
  field: HTMLInputElement | HTMLTextAreaElement,
  action: EditAction,
): Promise<void> {
  if (action === "selectAll") {
    field.focus();
    field.select();
    return;
  }

  const start = field.selectionStart ?? field.value.length;
  const end = field.selectionEnd ?? start;

  if (action === "copy" || action === "cut") {
    const selected = field.value.slice(start, end);
    if (selected === "") return;
    if (!(await copyText(selected))) return;
    if (action === "cut") {
      setFieldValue(field, field.value.slice(0, start) + field.value.slice(end));
      field.setSelectionRange(start, start);
    }
    return;
  }

  const text = await readClipboard();
  if (text === "") return;
  setFieldValue(field, field.value.slice(0, start) + text + field.value.slice(end));
  field.setSelectionRange(start + text.length, start + text.length);
}
