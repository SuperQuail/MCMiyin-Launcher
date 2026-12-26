---
type: feat
scope: appearance
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: minor
  npm@minecraft-miyin-launcher-ui: minor
---

新增「弹窗不透明度」设置（`dialog_opacity`，50–100，默认 80）：弹窗卡片背景改为由 CSS 变量 `--glass-dialog` 合成，设置页拖动滑块即可实时预览并保存，默认值较原先的 62 更不透明，改善弹窗文字在壁纸上的可读性。
