---
type: fix
scope: launch
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: minor
  npm@minecraft-miyin-launcher-ui: minor
---

对照 HMCL 做对齐检查并补齐缺漏：安装与补全下载 logging.client 日志配置，启动参数追加 log4j 配置、UTF-8 输出、-Dminecraft.client.jar 与 -XX:-OmitStackTraceInFastThrow，统一规则求值、natives 架构过滤与 classpath 去重，补充崩溃原因分类、下载重试与 Retry-After、离线账号名校验；前端补齐设置项（JVM 参数）、实例/版本搜索 regex:、下载页分组与加载/失败态、Esc 关闭弹窗、日志清除、滚轮切换账号，并统一界面文案。
