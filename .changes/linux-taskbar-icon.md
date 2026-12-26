---
type: fix
scope: linux
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修复 Linux 版窗口与任务栏显示 DE 默认图标的问题：`main.go` 内嵌 `build/appicon.png` 并配置 Wails 的 `Linux.Icon`；在同时提供 XWayland 的 Wayland 会话里优先使用 `x11,wayland` 后端（用户显式设置 `GDK_BACKEND` 时保持原样），让 GTK3 缺失的 Wayland 窗口图标能通过 X11 的 `_NET_WM_ICON` 生效，X11 不可用时自动回退 Wayland；同时显式保留 Linux 默认关闭 GPU 加速的行为。
