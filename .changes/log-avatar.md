---
type: fix
scope: launch
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

游戏日志改用启动器生成的纯文本 log4j2 配置，日志窗口不再显示原始 XML 事件；账号列表读取并显示 Minecraft 皮肤头像（会话服务器纹理、裁剪合成与缓存）。
