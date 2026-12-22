---
type: ci
scope: ci
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

新增开发约定静态检查脚本并在 CI 中执行（弹窗挂窗口级、页面样式禁用 fixed、背景不加模糊、顶栏实色、默认筛选正式版等），本地可用 `pnpm -C frontend run check:conventions` 运行。
