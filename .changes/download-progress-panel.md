---
type: fix
scope: ui
packages:
  npm@minecraft-miyin-launcher-ui: patch
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
---

修复安装进度面板被实例卡片 `.inst` 样式污染的问题（面板发白、悬停时变亮上浮）：类名改为模块专属前缀；下载页右侧列表与安装进度弹窗保持固定长方形，内容超出时使用内部滚动条；悬停提亮幅度收窄；类名前缀与固定面板约定写入 AGENTS.md。
