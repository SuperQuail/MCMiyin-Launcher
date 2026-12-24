---
type: fix
scope: config
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

默认游戏目录改为相对启动器目录的 `.minecraft` 保存，复制启动器（含 `.miyin` 配置）到新位置后自动读取新目录下的 `.minecraft`；旧版本写下的默认绝对路径按启动器数据目录标记迁移为可移植默认值；实例列表按 `.minecraft/versions` 的实际内容校正选中项（对齐 HMCL `refreshSelectedInstance`）。
