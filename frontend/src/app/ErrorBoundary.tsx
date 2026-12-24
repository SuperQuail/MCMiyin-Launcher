import { Component, type ErrorInfo, type ReactNode } from "react";

import { t } from "../i18n";
import { Button } from "../ui";

/**
 * 渲染兜底。
 *
 * React 中抛出的异常不会自行消失，缺少这层兜底时界面会完全空白，
 * 用户只能通过任务管理器结束进程。此处展示原始错误文本，便于复制后反馈。
 * 样式使用 `base.css` 里的 `.boot-fail*`（与启动阶段的兜底共用）。
 */
export class ErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  override state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error): { error: Error } {
    return { error };
  }

  override componentDidCatch(error: Error, info: ErrorInfo): void {
    console.error(t("app.error.log"), error, info.componentStack);
  }

  override render(): ReactNode {
    const { error } = this.state;
    if (!error) return this.props.children;

    return (
      <div className="boot-fail">
        <div className="boot-fail__card">
          <h1 className="boot-fail__title">{t("app.error.title")}</h1>
          <p className="boot-fail__text">{t("app.error.hint")}</p>
          <pre className="boot-fail__reason">
            {error.message}
            {error.stack ? "\n\n" + error.stack : ""}
          </pre>
          <div>
            <Button variant="primary" onClick={() => window.location.reload()}>
              {t("app.error.reload")}
            </Button>
          </div>
        </div>
      </div>
    );
  }
}
