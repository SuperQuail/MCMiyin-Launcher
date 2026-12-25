---
type: fix
scope: launch
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修复启动中途关闭启动器（含标题栏关闭按钮）不会终止游戏启动流程的问题：启动准备、令牌刷新与进程创建统一使用可取消的启动上下文；窗口关闭 / 应用退出时注册清理钩子，取消补全与装配、停止尚未进入运行状态的启动进程，并拒绝退出后的新启动请求。
