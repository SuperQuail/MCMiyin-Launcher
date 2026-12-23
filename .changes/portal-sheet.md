---
type: fix
scope: ui
packages:
  npm@minecraft-miyin-launcher-ui: patch
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
---

修复弹窗受滚动页面影响而偏移的问题：Sheet 改为 portal 到 document.body 相对启动器窗口定位，切页动画不再保留 transform 包含块；并在开发约定中明确弹窗必须相对全局页面/启动器窗口，禁止绑定到滚动页面。
