import { Component, type ErrorInfo, type ReactNode } from "react";

/**
 * 渲染兜底。
 *
 * React 里抛出的异常不会自己消失 —— 没有这层的话界面直接空白，
 * 用户只能去任务管理器杀进程。这里把原始错误文本摆出来，让人能复制去提 issue。
 * 样式用的是 `base.css` 里的 `.boot-fail*`（和启动阶段的兜底同一套）。
 */
export class ErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  override state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error): { error: Error } {
    return { error };
  }

  override componentDidCatch(error: Error, info: ErrorInfo): void {
    console.error("界面渲染失败：", error, info.componentStack);
  }

  override render(): ReactNode {
    const { error } = this.state;
    if (!error) return this.props.children;

    return (
      <div className="boot-fail">
        <div className="boot-fail__card">
          <h1 className="boot-fail__title">界面出错了</h1>
          <p className="boot-fail__text">
            这是前端自己的问题，不是游戏或账号的问题。把下面这段文本复制下来反馈即可：
          </p>
          <pre className="boot-fail__reason">
            {error.message}
            {error.stack ? "\n\n" + error.stack : ""}
          </pre>
          <div>
            <button className="btn btn-primary" type="button" onClick={() => window.location.reload()}>
              重新加载
            </button>
          </div>
        </div>
      </div>
    );
  }
}
