---
type: feat
scope: launch
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

实现 M4 启动：Java 探测与选择（注册表/PATH/常见目录/自定义路径）、inheritsFrom 合并、classpath、natives 按架构解压、占位符与参数装配、进程与实时日志、崩溃原因分析与崩溃报告解析、生成启动脚本；前端接线启动游戏/测试游戏/结束进程，按 HMCL 增加日志窗口、崩溃窗口与启动失败提示。
