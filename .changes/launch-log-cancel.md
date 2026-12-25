---
type: fix
scope: launch
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

启动日志窗口在启动进行中（补全 / 装配 / 运行）把底部按钮文案改为「取消」，点击（以及 Esc / 点遮罩关闭窗口）会先调用停止启动流程再关闭窗口；启动结束后恢复为「关闭」。新增对应组件测试。
