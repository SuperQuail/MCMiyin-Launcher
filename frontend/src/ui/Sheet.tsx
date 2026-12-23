import type { ReactNode } from "react";
import { createPortal } from "react-dom";

/**
 * 遮罩弹窗（React）。
 *
 * 样式来自全局 base.css（`.sheet` 系列放在全局，不写进组件作用域）。
 *
 * **必须 portal 到 document.body**：弹窗需要相对整个启动器窗口（position: fixed）
 * 居中显示，而页面容器（`.view` 的切页动画）带有 transform，会成为 fixed 的包含块，
 * 导致弹窗出现在长页面中间、页面一滚动就看不见。挂到 body 上与页面滚动无关。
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
  /** 点击遮罩是否关闭；默认关闭，需要保持打开时传 `false`。 */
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
