---
type: fix
scope: download
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修复版本清单拉取失败：下载器在远程资源大小变化（镜像节点缓存不一致）时清空暂存并重新探测下载，清单镜像解析失败时回退官方地址；修复下载页筛选下拉框超出容器宽度导致与「刷新」按钮错位。
