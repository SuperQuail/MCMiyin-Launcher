import type { ReactNode } from "react";

/**
 * 按钮（React）。
 *
 * 统一 `<button class="btn btn-xxx">` 的结构；样式来自全局 base.css，
 * 本组件只负责结构，不定义样式。
 */
export type ButtonVariant = "primary" | "tonal" | "text" | "outline" | "danger";

export function Button({
  variant = "text",
  size = "md",
  disabled = false,
  loading = false,
  title,
  type = "button",
  onClick,
  children,
}: {
  variant?: ButtonVariant;
  size?: "md" | "lg";
  disabled?: boolean;
  /** 正在处理：转圈 + 禁用（异步动作别只靠 disabled，用户分不清"没点上"和"在跑"）。 */
  loading?: boolean;
  title?: string;
  type?: "button" | "submit";
  onClick?: (event: React.MouseEvent<HTMLButtonElement>) => void;
  children: ReactNode;
}) {
  const className = ["btn", `btn-${variant}`, size === "lg" ? "btn-lg" : "", loading ? "btn--loading" : ""]
    .filter(Boolean)
    .join(" ");
  return (
    <button
      className={className}
      type={type}
      disabled={disabled || loading}
      title={title}
      onClick={onClick}
      aria-busy={loading || undefined}
    >
      {loading && <span className="btn__spinner" aria-hidden="true" />}
      {children}
    </button>
  );
}
