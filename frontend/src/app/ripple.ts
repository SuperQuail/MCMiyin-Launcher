/**
 * 点击波纹（对齐 HSCL 外壳的全局 mousedown 监听）。
 *
 * 在按钮、选项与列表行上按下时，从落点扩散一圈。波纹放在独立的
 * `.ripple-layer` 中按目标矩形裁剪，目标重新渲染不会丢失定位祖先；
 * 外观与动画在 `styles/ripple.css`。
 */

/** 会触发波纹的元素选择器（`.btn` 覆盖控件层的全部按钮）。 */
export const RIPPLE_TARGETS = [
  ".btn",
  ".choice__option",
  ".nav__item",
  ".nav__card",
  ".dl-ver",
  ".cb-row",
  ".instances-row",
  ".menu-float__item",
  ".launch__menu-item",
].join(", ");

/** 波纹层的存活时间（毫秒），与 `ripple-out` 动画时长一致。 */
export const RIPPLE_LIFETIME_MS = 620;

/** 波纹直径：取目标长边的两倍，保证从任意落点扩散都能铺满。 */
export function rippleSize(width: number, height: number): number {
  return Math.max(width, height) * 2;
}

/**
 * 在落点插入一层波纹。
 *
 * 非主键按下、落点不在可点元素上、目标已禁用，或落在窗口按钮区域时不生成。
 */
export function spawnRipple(event: MouseEvent): void {
  if (event.button !== 0) return;
  if (typeof document === "undefined" || !document.body) return;

  const target = (event.target as HTMLElement | null)?.closest<HTMLElement>(RIPPLE_TARGETS);
  if (!target) return;
  if (target.hasAttribute("disabled") || target.getAttribute("aria-disabled") === "true") return;
  // 窗口按钮贴住标题栏边缘，波纹会被窗口裁掉一半，这里不生成
  if (target.closest(".winctl")) return;

  const rect = target.getBoundingClientRect();
  const style = window.getComputedStyle(target);

  const layer = document.createElement("span");
  layer.className = "ripple-layer";
  layer.style.left = rect.left + "px";
  layer.style.top = rect.top + "px";
  layer.style.width = rect.width + "px";
  layer.style.height = rect.height + "px";
  layer.style.borderRadius = style.borderRadius;
  layer.style.color = style.color;

  const size = rippleSize(rect.width, rect.height);
  const dot = document.createElement("span");
  dot.className = "ripple";
  dot.style.width = size + "px";
  dot.style.height = size + "px";
  dot.style.left = event.clientX - rect.left - size / 2 + "px";
  dot.style.top = event.clientY - rect.top - size / 2 + "px";

  layer.appendChild(dot);
  document.body.appendChild(layer);
  window.setTimeout(() => layer.remove(), RIPPLE_LIFETIME_MS);
}
