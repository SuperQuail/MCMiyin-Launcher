---
type: fix
scope: install
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修复原版安装的聚合下载进度在单线程重试、镜像回退或远程资源变化重下时重复累计已传输字节，导致「已下载」超过「总量」（显示大于 100%）的问题；下载速度仍按实际收到的字节统计，日志配置下载量也补计入已下载字节。
