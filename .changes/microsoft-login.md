---
type: feat
scope: auth
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

对齐 HMCL 重做微软账号登录：改用内置的公共客户端 ID，支持浏览器授权码（PKCE + 本地回调）与设备码 / 二维码两种登录方式，补充 Minecraft 拥有权检查与完整的中文错误提示；移除设置与界面中的客户端 ID 配置项。
