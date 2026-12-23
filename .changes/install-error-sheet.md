---
type: fix
scope: ui
packages:
  npm@minecraft-miyin-launcher-ui: patch
---

重做「安装失败」弹窗：拆分为一行摘要 + 可折叠的等宽技术细节块（可滚动、长 URL 可靠断行不溢出），toast 只显示摘要；全局弹窗文本补充长串断行。
