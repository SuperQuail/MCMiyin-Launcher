---
type: feat
scope: appearance
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: minor
  npm@minecraft-miyin-launcher-ui: minor
---

新增「启动器硬件加速」设置：Windows 默认开启、Linux 默认关闭，重启启动器后生效；设置项提示部分显卡开启后可能导致启动器白屏，README 说明可手动编辑 `.miyin/settings.json` 将 `launcher_gpu_acceleration` 改为 `false` 恢复；macOS 不显示该项。
