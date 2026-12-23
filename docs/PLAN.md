# 弥音版 Minecraft 启动器 · 后续开发计划

> 本文档只记录尚未实现的功能与后续计划。已完成功能的行为说明见 `docs/INSTALL.md`、`docs/LAUNCH.md`、`docs/M5.md`、`docs/ALIGNMENT.md`。

---

## M5 · 加载器、账号与内容管理（剩余项）

- **OptiFine 安装**：下载安装器并执行安装，合并版本 JSON；目前 `ListLoaders` 不返回 `optifine`。
- **整合包更新**：实例管理列表行「更新」按钮，按整合包清单补齐或更新文件（当前仅支持导入与导出）。
- **世界备份**（可选）：按优先级后置。

---

## M6 · 完善与发布

### 1. Java 自动下载与管理
- 基于 Adoptium API 下载对应版本的 Java 运行时并安装到启动器目录。
- Java 管理页：探测结果列表、手动添加、删除，以及启动前缺失合适 Java 时的下载引导。

### 2. 语言与个性化
- 多语言（中文、英文）文案与切换。
- 主题包 / 更多个性化配置（在现有背景池与自定义背景基础上扩展）。

### 3. 其它可选功能
- NBT 查看与编辑。
- Terracotta 联机。

### 4. 发布准备
- 应用图标、版本信息与单 exe 绿色版打包配置复核。
- 在干净的 Windows 10 / 11 环境验证安装、启动与自更新全流程。
- 静态美术素材许可复核。

**验收**：发布包可在干净的 Windows 10 / 11 上运行，界面语言切换、Java 自动下载可用。

---

## 待评估与后续项（来自对齐检查）

- 启动能力可选增强：quick play（进入世界 / 服务器）、进程优先级、G1GC 等 JVM 调优参数、内置前置 / 后置命令、`javaw.exe` 开关（Windows）。
- 下载器可选增强：ETag 缓存复用、BMCLAPI 哈希复用、重试次数与 HMCL 默认值对齐。
- 启动器设置补充：Java 管理入口、语言、打开日志目录 / 导出日志、更新通道与公告卡片。
- 内容来源：世界远程浏览仅 CurseForge（Modrinth 不提供世界项目）；CurseForge 需在设置中配置 API Key。

完整差异记录见 `docs/ALIGNMENT.md`。

---

## 风险点

- **外部 API 凭据**：微软 OAuth 客户端 ID、CurseForge API Key 需自行申请或配置。
- **网络可达性**：NeoForge Maven、authlib-injector 下载与各内容来源受网络环境影响，镜像与回退需按实际可用性验证。
- **镜像源与 API 变更**：Modrinth / CurseForge / BMCLAPI 接口变化可能影响远程内容与下载。
- **WebView2 依赖**：Windows 10 需要 Edge WebView2 Runtime。
