---
type: fix
scope: auth
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

修复 Windows 系统代理开启时微软登录失败（`auto` 模式不读取系统代理，导致 `login_with_xbox` EOF、刷新令牌超时）：新增 `internal/netproxy` 支持环境变量 → Windows 系统代理 → 直连与回环绕过，全部 HTTP 客户端共用；微软登录对齐 HMCL（授权页 `prompt=select_account`、刷新不带 `scope`、瞬时错误与 5xx 重试 5 次）。
