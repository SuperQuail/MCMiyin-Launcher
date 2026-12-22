---
type: fix
scope: update
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修复更新替换脚本在非 Windows 环境生成时路径分隔符不一致的问题（脚本始终按 Windows 路径规则生成），并清理 Wails 自动生成的运行时目录与对应 qegg 配置。
