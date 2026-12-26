---
type: fix
scope: linux
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修复 Linux 版窗口与任务栏显示 DE 默认图标的问题：`main.go` 内嵌 `build/appicon.png` 并配置 Wails 的 `Linux.Icon`，同时显式保留 Linux 默认关闭 GPU 加速的行为。
