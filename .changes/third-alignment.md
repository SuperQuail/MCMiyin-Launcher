---
type: feat
scope: alignment
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

继续补齐 HMCL 缺口：支持 HMCL 3.17 `root + patches` 版本清单重建（扫描、启动、补全、实例详情）、Forge/LiteLoader 组合的 OptiFine classpath 规则、macOS `-Xdock:icon` 与非 ASCII natives 临时链接、启动器日志子系统与日志导出数据源；新增世界复制/重命名/导出/导入、servers.dat 读写、截图缩略图、实例自定义图标设置与读取，并接入前端（世界菜单与命名弹窗、服务器表单、截图网格、图标更换与显示修复）。
