# 弥音版 Minecraft 启动器 · 后续开发计划

> 本文档只记录尚未实现的功能与后续计划。已完成功能的行为说明见 `docs/INSTALL.md`、`docs/LAUNCH.md`、`docs/ALIGNMENT.md`。

---

## M5 · 加载器、账号与内容管理

### 1. 加载器安装（`internal/modloader`）
- Fabric / Quilt / LegacyFabric：拉取加载器版本清单，生成并写入继承原版版本 JSON 的 profile，合并 libraries 与参数。
- Forge / NeoForge：下载安装器 jar，调用所选 Java 执行 `--installClient` 安装流程，解析安装结果。
- OptiFine：下载安装器并执行安装，合并版本 JSON。
- 安装向导增加加载器与版本选择（对齐 HMCL 安装页）；加载器实例的安装、补全与启动链路需支持额外库来源（加载器 Maven 仓库）与版本补丁。

### 2. 账号体系
- 微软账号登录（OAuth 设备码或本地回调），access_token 持久化与过期刷新。
- authlib-injector 外置登录：下载注入器、`-javaagent` 注入、认证服务器管理与切换。

### 3. 整合包
- 导入 `.mrpack`（Modrinth）、CurseForge zip、MultiMC 实例。
- 导出整合包（含 mods 与配置）。
- 实例管理菜单接入导入 / 导出整合包。

### 4. 内容管理
- 远程内容浏览器：模组、资源包、光影、世界（Modrinth、CurseForge API），支持搜索、筛选、安装到指定实例；下载页「整合包 / 模组 / 资源包 / 光影 / 世界」分类接入对应来源。
- 实例管理菜单未接项：重命名、复制、删除、实例运行文件夹、更新整合包（列表行「更新」按钮）。
- 实例设置页内容标签：模组、资源包、世界、截图、服务器的扫描、启用 / 禁用、删除与打开目录。
- 世界备份（可选，按优先级后置）。

### 5. 实例独立设置
- 实例级 Java、内存、JVM 参数、游戏参数、窗口大小与版本隔离（`--gameDir` 指向 `versions/<id>`）及独立配置存储。
- 实例设置页展示并编辑上述配置，未覆盖项沿用全局设置。

**验收**：可安装 Fabric / Forge / NeoForge / Quilt / OptiFine 实例并启动；可使用微软账号登录并刷新令牌；可导入一个 `.mrpack` 整合包并启动；实例管理菜单与实例设置页的上述功能可用。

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

- 启动能力可选增强：quick play（进入世界 / 服务器）、自定义分辨率、进程优先级、G1GC 等 JVM 调优参数、内置前置 / 后置命令、`javaw.exe` 开关（Windows）。
- 下载器可选增强：ETag 缓存复用、BMCLAPI 哈希复用、重试次数与 HMCL 默认值对齐。
- 启动器设置补充：Java 管理入口、语言、打开日志目录 / 导出日志、更新通道与公告卡片。

完整差异记录见 `docs/ALIGNMENT.md`。

---

## 风险点

- **加载器兼容性**：Forge / NeoForge 安装器需调用 Java 运行安装器 jar；旧版本加载器的参数与库格式差异较大，需要按实际安装结果适配。
- **外部 API 凭据**：微软 OAuth 客户端 ID、CurseForge API Key 需自行申请或配置。
- **整合包格式**：`.mrpack` 与 CurseForge zip 的结构与校验规则不同，需逐格式处理。
- **镜像源与 API 变更**：Modrinth / CurseForge / BMCLAPI 接口变化可能影响远程内容与下载。
- **WebView2 依赖**：Windows 10 需要 Edge WebView2 Runtime。
