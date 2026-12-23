---
type: fix
scope: launch
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: minor
  npm@minecraft-miyin-launcher-ui: minor
---

启动前自动检查并补全游戏文件（对齐 HMCL 的启动完成性检查）：缺失或损坏的客户端 jar、依赖库、natives 包、资源索引与资源对象会按需重新下载并支持断点续传，上次异常退出时做全量 sha1 校验；日志窗口在准备阶段显示补全进度并可结束进程。
