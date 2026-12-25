---
type: feat
scope: authlib
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
  npm@minecraft-miyin-launcher-ui: patch
---

对齐 HMCL 补齐外置登录（authlib-injector）：登录时支持选择角色（返回待选角色与票据后选定角色再刷新令牌），保存登录名与用户属性；启动时补齐 `-Dauthlibinjector.side=client` 与认证服务器元数据预取（`-Dauthlibinjector.yggdrasil.prefetched`）参数并缓存元数据，注入器清单或下载失败时沿用本地已有 jar；删除认证服务器时一并清理它名下的账号与待选会话。
