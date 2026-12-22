---
type: fix
scope: install
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
---

修复安装 1.7.10 等老版本时报 404 失败（只有 classifiers + natives 映射、没有 artifact 的纯 natives 库不再按 Maven 坐标猜一个不存在的 jar）；依赖库、资源对象与 natives 包改为按 HMCL 的并发度（min(CPU×4, 64)）并发下载，下载引擎对小文件改为单连接整包流式下载、只有大文件才分片，并精简「镜像与官方源均下载失败」的错误文案。
