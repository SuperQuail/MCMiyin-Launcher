---
type: fix
scope: update
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修正替换脚本测试在非 Windows 环境下的路径断言，使后端测试在两个平台都能通过。
