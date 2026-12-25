---
type: fix
scope: java
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修复找不到已安装 Java 的问题：探测补齐官方启动器与 Minecraft 自带运行时（MS Store 包、`Minecraft Launcher\runtime`、`.minecraft\runtime`）、`AdoptOpenJDK` / `Semeru` 发行商目录，跟随符号链接与 Windows 目录联接，启动时也扫描启动器托管的 Java 目录与游戏目录下的 `runtime`；缺少 Java 的提示改为多行文本，逐行列出已找到的 Java（最多 5 个）。 启动失败弹窗保留多行换行并自动折行。
