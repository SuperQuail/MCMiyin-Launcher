---
type: feat
scope: ui
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

下载页安装进度弹窗按钮改为「取消」并支持取消安装（后端新增 CancelInstall 与 install:canceled）；实例管理页参考 HMCL GameListPage 重做为工具栏 + 搜索 + 两行列表行 + 更多菜单；右下角启动区参考 HMCL MainPage 重做（无实例时「开始游戏」自动安装最新正式版、实例选择菜单、滚轮与右键切换）；安装弹窗改为全局窗口级。
