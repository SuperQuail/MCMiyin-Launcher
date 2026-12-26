---
type: fix
scope: instances
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修复重命名原版实例后列表副标题显示实例名的问题：游戏版本按 HMCL 的方式从客户端 jar 识别，加载器与 OptiFine 版本号也按识别出的游戏版本解析。
