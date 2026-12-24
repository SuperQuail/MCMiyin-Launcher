---
type: feat
scope: loader
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

对齐 HMCL 补齐加载器安装：支持 OptiFine 及与原版 / Forge / NeoForge 的组合安装；旧格式 Forge 安装器（1.7.10 等）改为解出通用包与版本描述；LegacyFabric 旧式 natives 库按当前平台分类器下载；加载器版本列表按版本号排序；CurseForge 接口固定使用内置公共密钥，移除界面与设置中的 API Key 项。
