---
type: feat
scope: m6
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: minor
  npm@minecraft-miyin-launcher-ui: minor
---

实现 M6 主要功能：启动参数调优（默认开启，应用 HMCL 的 JVM 优化参数、内存上下限、代理、日志加固与平台参数，可关闭）与启动增强（快速进入、前置 / 后置命令、环境变量、进程优先级、javaw 开关）；下载与安装对齐 HMCL（gzip、ETag 缓存、BMCLAPI 哈希复用、jar 完整性校验、默认重试 5 次）；Java 自动下载与管理；实例整合包更新与世界备份；NBT 查看与编辑；界面全量中英文切换；Linux 与 macOS 构建配置与发布流水线。
