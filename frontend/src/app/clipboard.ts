/**
 * 复制文本到剪贴板。
 *
 * 优先用异步 Clipboard API；不可用（非安全上下文、旧内核）时退回隐藏的
 * `<textarea>` + `execCommand("copy")`。返回是否复制成功，由调用方决定提示文案。
 */
export async function copyText(text: string): Promise<boolean> {
  if (text === "") return false;
  try {
    const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
    if (clipboard && typeof clipboard.writeText === "function") {
      await clipboard.writeText(text);
      return true;
    }
  } catch {
    // 权限被拒绝时继续走下面的回退路径
  }
  if (typeof document === "undefined" || !document.body) return false;
  // 回退用的文本框必须留在文档里才能被选中，放到视口外避免闪一下
  const holder = document.createElement("textarea");
  holder.value = text;
  holder.setAttribute("readonly", "true");
  holder.style.position = "fixed";
  holder.style.top = "-1000px";
  holder.style.opacity = "0";
  document.body.appendChild(holder);
  try {
    holder.select();
    return document.execCommand("copy");
  } catch {
    return false;
  } finally {
    holder.remove();
  }
}
