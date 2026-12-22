---
type: fix
scope: ui
packages:
  npm@minecraft-miyin-launcher-ui: patch
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
---

修复安装进度面板被实例卡片 `.inst` 样式污染（发白、悬停变亮上浮）的问题：类名改为模块专属前缀；下载页右侧列表与安装进度弹窗保持固定长方形，内容超出时改为内部滚动条；悬停提亮更克制，并把类名前缀/固定面板约定写入 AGENTS.md。
