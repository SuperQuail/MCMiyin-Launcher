import { AppStateProvider } from "./../state/AppState";
import { AppShell } from "./AppShell";
import { ErrorBoundary } from "./ErrorBoundary";

/** 根组件：兜底边界 → 全局状态 → 外壳。 */
export function App() {
  return (
    <ErrorBoundary>
      <AppStateProvider>
        <AppShell />
      </AppStateProvider>
    </ErrorBoundary>
  );
}
