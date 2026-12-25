---
type: feat
scope: memory
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

全局设置新增「自动分配内存」（`auto_memory`，默认开启，对齐 HMCL）：没有单独设置内存的实例默认按设备物理内存计算堆上限，实例仍可用自己的自动 / 手动选择覆盖，手动模式沿用手填的最大内存；已填具体内存的旧实例不受影响。
