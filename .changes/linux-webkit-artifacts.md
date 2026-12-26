---
type: fix
scope: linux
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

Linux 发布按 WebKit2GTK ABI 拆分为两个产物：`MCMiyin-Launcher-<version>-linux-x64.tar.gz` 使用 4.1，面向 Arch、Ubuntu 22.04+、Debian 12+ 等现代发行版；新增 `MCMiyin-Launcher-<version>-linux-x64-legacy.tar.gz` 使用 4.0，兼容 Ubuntu 20.04、Debian 11、RHEL 8/9 等旧系统。CI 分别构建并校验两个二进制链接的 WebKit2GTK ABI。
