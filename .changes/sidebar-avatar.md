---
type: fix
scope: avatar
packages:
  npm@minecraft-miyin-launcher-ui: patch
---

左侧导航账号卡显示当前账号的 Minecraft 头像（复用账号页头像加载逻辑与缓存规则），读取失败时保留首字母兜底。
