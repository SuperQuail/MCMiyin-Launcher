---
type: fix
scope: ci
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修正跨平台测试在 Linux / macOS CI 上的失败：Java 运行时夹具按当前平台生成可执行文件名、原生库分类器测试按主机平台断言、macOS 现代原生库夹具使用 natives-macos 前缀、Windows 专用启动规则用例在非 Windows 跳过，并消除下载测试服务器的请求记录时序竞争。
