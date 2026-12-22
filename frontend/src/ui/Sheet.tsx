import type { ReactNode } from "react";
import { createPortal } from "react-dom";

/**
 * 遮罩弹窗（React）。
 *
 * 原先有 **16 处**手写的 `div.sheet > div.sheet__card > h3.sheet__title`。
 * 样式仍来自全局 base.css —— 迁移期两边观感必须一致（AGENTS §15.3 特意要求
 * `.sheet` 系列放全局，别写进某个组件的 scoped）。
 *
 * **必须 portal 到 document.body**：弹窗要相对整个启动器窗口（position: fixed）
 * 居中显示，而页面容器（.view 的切页动画）带有 transform，会成为 fixed 的包含块，
 * 导致弹窗跑到长页面中间、页面一滚就看不见了。挂到 body 上就与页面滚动无关。
 * 与 Select 弹层同一套做法。
 */
export function Sheet({
  title,
  onClose,
  dismissOnBackdrop = true,
  children,
  actions,
  className = "",
}: {
  title?: ReactNode;
  /** 点遮罩 / 点取消时调它。 */
  onClose?: () => void;
  /** 点遮罩关不关；默认关。原来不关的那些要显式传 false。 */
  dismissOnBackdrop?: boolean;
  children: ReactNode;
  /** 底部按钮那一排。 */
  actions?: ReactNode;
  className?: string;
}) {
  const node = (
    <div
      className="sheet"
      onClick={(event) => {
        if (event.target === event.currentTarget && dismissOnBackdrop) onClose?.();
      }}
    >
      <div className={"sheet__card" + (className ? " " + className : "")}>
        {title !== undefined && <h3 className="sheet__title">{title}</h3>}
        {/* 内容超过一屏时只滚这一块 —— 标题与底部按钮留在原位 */}
        <div className="sheet__body">{children}</div>
        {actions && <div className="sheet__actions">{actions}</div>}
      </div>
    </div>
  );

  // 服务端渲染（测试里的 renderToStaticMarkup / 无 DOM 环境）没有 body 可挂，退回内联结构。
  if (typeof document === "undefined" || !document.body) return node;

  // createPortal 的返回类型在 @types/react@19 与 React 18 的 ReactNode 不兼容（已知冲突），
  // 运行时没问题，这里只做类型转换。
  return createPortal(node, document.body) as unknown as ReactNode;
}
