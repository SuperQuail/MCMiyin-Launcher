import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

/**
 * 弥音启动器前端构建配置。
 *
 * - 端口固定 5173，便于 Wails 的 `frontend:dev:serverUrl` 与浏览器调试共用
 * - 构建目标对齐 WebView2（Chromium 110+）
 * - 构建产物在 dist/，由 Go 侧 `//go:embed all:frontend/dist` 打包
 */
export default defineConfig({
  plugins: [react()],
  clearScreen: false,
  server: {
    port: 5173,
    strictPort: true,
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    target: "chrome110",
    sourcemap: false,
  },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.ts", "src/**/*.test.tsx"],
    restoreMocks: true,
  },
});
