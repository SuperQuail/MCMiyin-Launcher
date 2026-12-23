import type { ReactNode } from "react";

import "./field.css";

/**
 * 表单一行：标签 + 控件（React）。
 *
 * 样式随控件一同提供，页面不单独书写 `.field` 相关样式。
 */
export function Field({
  label,
  wide = false,
  row = false,
  invalid = false,
  error,
  hint,
  children,
}: {
  label?: ReactNode;
  /** 占满整行。 */
  wide?: boolean;
  /** 标签左、控件右（安装页那种"属性表"的样子）。 */
  row?: boolean;
  invalid?: boolean;
  error?: string;
  hint?: string;
  children: ReactNode;
}) {
  const className = ["field", wide ? "field--wide" : "", row ? "field--row" : "", invalid ? "field--bad" : ""]
    .filter(Boolean)
    .join(" ");
  return (
    <label className={className}>
      {label !== undefined && <span className="field__label">{label}</span>}
      {children}
      {error ? <em className="field__error">{error}</em> : hint ? <em className="field__hint">{hint}</em> : null}
    </label>
  );
}