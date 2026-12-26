---
type: fix
scope: java
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

Java 发行商探测增加兜底：路径关键词猜不到时，依次读取 `release` 文件的 `IMPLEMENTOR` 与运行时属性中的 `java.vendor`，仍取不到才显示“未知”。当前系统上通过 PATH 探测到的 `/usr/sbin/java` 会显示 `Arch Linux · x86_64`，不再显示 `未知 · x86_64`。
