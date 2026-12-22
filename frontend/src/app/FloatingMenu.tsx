import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

import { Button } from "../ui";
import { Icon, type IconName } from "./icons";

/** 菜单条目：普通项带 `onSelect`，分隔线只有 `separator: true`。 */
export type MenuEntry =
  | { id: string; label: string; icon?: IconName; onSelect: () => void }
  | { id: string; separator: true };

/** 菜单与窗口边缘留的余量（贴边时往回收，别跑出窗口）。 */
const EDGE = 8;

/**
 * 浮层菜单（对齐 HMCL `PopupMenu`）：**portal 到 `document.body` + `position: fixed`**。
 *
 * 挂在 body 上才不会被打断的滚动容器 / `transform` 包含块裁剪或带偏位置。
 * 点外面、按 Esc、滚动页面都会关掉。
 */
export function FloatingMenu({
  x,
  y,
  items,
  onClose,
}: {
  /** 期望的左上角（视口坐标）；放不下时自动往回收。 */
  x: number;
  y: number;
  items: MenuEntry[];
  onClose: () => void;
}) {
  const box = useRef<HTMLDivElement | null>(null);
  const [pos, setPos] = useState({ left: x, top: y });

  // 先按期望位置画，量到实际尺寸后再收回视口内（useLayoutEffect 在绘制前完成，不会闪）
  useLayoutEffect(() => {
    const node = box.current;
    if (!node) return;
    const rect = node.getBoundingClientRect();
    const left = Math.max(EDGE, Math.min(x, window.innerWidth - rect.width - EDGE));
    const top = Math.max(EDGE, Math.min(y, window.innerHeight - rect.height - EDGE));
    setPos({ left, top });
  }, [x, y]);

  useEffect(() => {
    const onDown = (event: MouseEvent) => {
      if (box.current?.contains(event.target as Node)) return;
      onClose();
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    // 捕获阶段的 scroll 能听到任意滚动容器（列表滚了就关菜单）
    const onScroll = () => onClose();
    document.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey);
    window.addEventListener("scroll", onScroll, true);
    return () => {
      document.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("scroll", onScroll, true);
    };
  }, [onClose]);

  const node = (
    <div
      className="menu-float"
      ref={box}
      style={{ left: pos.left, top: pos.top }}
      role="menu"
    >
      {items.map((item) =>
        "separator" in item ? (
          <div key={item.id} className="menu-float__sep" role="separator" />
        ) : (
          <div key={item.id} className="menu-float__item">
            <Button
              variant="text"
              onClick={() => {
                onClose();
                item.onSelect();
              }}
            >
              {item.icon && <Icon name={item.icon} />}
              <span className="menu-float__label">{item.label}</span>
            </Button>
          </div>
        ),
      )}
    </div>
  );

  // 无 DOM 环境（测试里的静态渲染）退回内联结构
  if (typeof document === "undefined" || !document.body) return node;
  return createPortal(node, document.body) as unknown as ReactNode;
}
