import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";

import { t } from "../i18n";
import "./select.css";

export interface SelectOption {
  value: string;
  label: string;
  /** 副标题（比如「原版」「2 个版本」这种说明）。 */
  hint?: string;
}

/**
 * 下拉选择。
 *
 * **弹层 portal 到 document.body + position: fixed**：不能放在触发器内部，
 * 否则在滚动容器中会被裁剪，容器滚动时位置也会偏移。
 * 坐标按触发器的屏幕矩形计算，空间不足时向上翻转。
 *
 * 支持的操作：展开、选中、点击外部关闭、Esc 关闭、上下键移动、Enter 确认。
 */
export function Select({
  value,
  options,
  placeholder = t("ui.select.placeholder"),
  disabled = false,
  onChange,
  ariaLabel,
}: {
  value: string;
  options: SelectOption[];
  placeholder?: string;
  disabled?: boolean;
  onChange: (value: string) => void;
  ariaLabel?: string;
}) {
  const [open, setOpen] = useState(false);
  const [cursor, setCursor] = useState(0);
  const [box, setBox] = useState<{ left: number; top: number; width: number; up: boolean } | null>(null);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const popupRef = useRef<HTMLUListElement | null>(null);
  const listId = useId();
  const current = options.find((item) => item.value === value);

  /** 按触发器的屏幕矩形定位；下面放不下就往上翻。 */
  const place = useCallback(() => {
    const trigger = triggerRef.current;
    if (!trigger) return;
    const rect = trigger.getBoundingClientRect();
    const spaceBelow = window.innerHeight - rect.bottom;
    const up = spaceBelow < 260 && rect.top > spaceBelow;
    setBox({
      left: rect.left,
      top: up ? rect.top : rect.bottom + 4,
      width: rect.width,
      up,
    });
  }, []);

  useLayoutEffect(() => {
    if (open) place();
  }, [open, place]);

  useEffect(() => {
    if (!open) return;
    const onDown = (event: MouseEvent) => {
      const target = event.target as Node;
      if (triggerRef.current?.contains(target)) return;
      if (popupRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onMove = () => place();
    document.addEventListener("mousedown", onDown);
    // 滚动/缩放时跟着走：fixed 坐标是屏幕坐标，容器滚动它不会自己动
    window.addEventListener("scroll", onMove, true);
    window.addEventListener("resize", onMove);
    return () => {
      document.removeEventListener("mousedown", onDown);
      window.removeEventListener("scroll", onMove, true);
      window.removeEventListener("resize", onMove);
    };
  }, [open, place]);

  const choose = (next: string) => {
    onChange(next);
    setOpen(false);
  };

  const popup = open && box
    ? createPortal(
        <ul
          ref={popupRef}
          id={listId}
          role="listbox"
          style={{
            position: "fixed",
            left: box.left,
            top: box.top,
            minWidth: box.width,
            maxWidth: Math.min(420, window.innerWidth - box.left - 12),
            transform: box.up ? "translateY(-100%)" : undefined,
            zIndex: 70,
          }}
          className="sel__popup"
        >
          {options.length === 0 && <li className="sel__empty">{t("ui.select.empty")}</li>}
          {options.map((option, index) => {
            const selected = option.value === value;
            return (
              <li key={option.value}>
                <button
                  type="button"
                  role="option"
                  aria-selected={selected}
                  onMouseEnter={() => setCursor(index)}
                  onClick={() => choose(option.value)}
                  className={[
                    "sel__option",
                    index === cursor ? "sel__option--hot" : "",
                    selected ? "sel__option--on" : "",
                  ]
                    .filter(Boolean)
                    .join(" ")}
                >
                  <span className="sel__option-label">{option.label}</span>
                  {option.hint && <span className="sel__option-hint">{option.hint}</span>}
                </button>
              </li>
            );
          })}
        </ul>,
        document.body,
      )
    : null;

  return (
    <div className="sel">
      <button
        ref={triggerRef}
        type="button"
        disabled={disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={ariaLabel}
        onClick={() => {
          setOpen((was) => !was);
          setCursor(Math.max(0, options.findIndex((item) => item.value === value)));
        }}
        onKeyDown={(event) => {
          if (event.key === "Escape") setOpen(false);
          if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            event.preventDefault();
            if (!open) {
              setOpen(true);
              return;
            }
            const step = event.key === "ArrowDown" ? 1 : -1;
            setCursor((index) => (index + step + options.length) % Math.max(1, options.length));
          }
          if (event.key === "Enter" && open && options[cursor]) {
            event.preventDefault();
            choose(options[cursor].value);
          }
        }}
        className={"sel__trigger" + (open ? " sel__trigger--open" : "")}
      >
        <span className="sel__value">{current ? current.label : placeholder}</span>
        <svg aria-hidden viewBox="0 0 20 20" className="sel__caret">
          <path d="M5 7.5 10 12.5 15 7.5" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </button>

      {/* createPortal 的返回类型在 @types/react@19 与 React 18 的 ReactNode 不兼容（已知冲突），
          运行时没问题，这里只做类型转换 */}
      {popup as unknown as ReactNode}
    </div>
  );
}
