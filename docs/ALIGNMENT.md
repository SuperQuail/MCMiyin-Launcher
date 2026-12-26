# 与 HMCL 的对齐检查（Go 后端）

> 范围：`app.go`、`main.go`、`internal/**` 中已实现的功能（外壳配置、实例扫描、账号、
> 多线程下载器、原版与加载器安装、补全、启动与崩溃分析、整合包与远程内容、远程更新）。逐项对照 `reference/HMCL/` 的行为，
> 记录**已补齐的缺漏**与**有意保留的差异**。本文只描述当前状态。
>
> 行为细节见 `docs/INSTALL.md`（安装与补全）、`docs/LAUNCH.md`（启动）、`docs/PLAN.md`（里程碑）。

---

## 1. 已补齐的缺漏

| # | 位置 | 缺漏 | 现在的行为 | 对照依据 |
| --- | --- | --- | --- | --- |
| 1 | `internal/install` | 版本 JSON 的 `logging.client` 从不下载 | 安装与 `RepairVersion` 把 `logging.client.file.url` 下载到 `assets/log_configs/<file.id>`（与资源索引同属 `assets` 阶段） | HMCL `LoggingInfo`、`DefaultGameRepositoryLayout.getLoggingObject` |
| 2 | `internal/launch` | 版本 JSON 的 `logging.client.argument` 从不追加，`${path}` 无取值 | 追加 `-Dlog4j.configurationFile=<绝对路径>` 形式的参数；`${path}` 取 `assets/log_configs/<file.id>`；同名参数已存在时不重复；子版本空的 `logging` 段可关闭父版本的日志配置 | HMCL `DefaultLauncher.generateCommandLine`（`-Dlog4j.configurationFile=`）、`GameInstanceManifest` 的 `logging` 合并 |
| 3 | `internal/launch` | 日志配置文件缺失时无从感知，直接写出指向不存在文件的参数 | `Prepare` 发现日志配置文件缺失时不追加该参数，并记进 `Plan.Warnings`（不阻断启动） | 日志配置缺失只影响日志格式，不应阻止离线启动 |
| 4 | `internal/launch` | 规则缺少 `action` 字段时被当作 `disallow` | 缺少 `action`（或未知取值）按 `allow` 处理 | HMCL `CompatibilityRule`（`Action` 默认 `ALLOW`） |
| 5 | `internal/install` | 规则求值与 `launch` 不一致：只有 `disallow` 时从「允许」起算；`os.arch` 不做归一化、不支持正则；忽略 `features` | 与 `launch` 统一：有 `rules` 即从「不允许」起算；`os.arch` 归一化 + 正则全匹配；`os.name` 支持 `windows-x86_64` 合并写法；`features` 一律按 false 求值 | HMCL `CompatibilityRule.appliesToCurrentEnvironment`、`OSRestriction.allow` |
| 6 | `internal/install` | 现代原生库（1.19+）只看平台前缀，x86_64 主机会把 `natives-windows-arm64` / `natives-windows-x86` 也下载下来 | 按主机架构过滤（与 `launch` 用同一套描述符），只下当前平台与架构的 natives 包 | HMCL `Library.classifier()` / `isNative()` |
| 7 | `internal/launch`、`internal/install` | macOS 的现代原生库分类器写作 `natives-macos`（`rules` 里是 `osx`），描述符集合里没有该变体 | `osx` 平台额外列出 `macos` 变体 | 官方 LWJGL 原生库命名 |
| 8 | `internal/launch` | classpath 没有整体去重 | 库 jar + 客户端 jar 保序去重（客户端 jar 仍在最后） | HMCL 用 `LinkedHashSet` 拼 classpath |
| 9 | `internal/launch` | 缺少 `-Dminecraft.client.jar` | 追加 `-Dminecraft.client.jar=<clientJar>`（已有同名参数时不重复） | HMCL `DefaultLauncher` 的 `addDefault("-Dminecraft.client.jar=")` |
| 10 | `internal/launch` | 缺少 `-XX:-OmitStackTraceInFastThrow`，反复抛出的异常会丢失堆栈 | 默认追加；用户或版本 JSON 已指定同名选项时不重复 | HMCL 默认 JVM 参数（`OmitStackTraceInFastThrow` 关闭） |
| 11 | `internal/launch` | 游戏标准输出按平台默认编码写出，日志窗口按 UTF-8 解码会出现乱码 | 按 Java 主版本追加 `-Dsun.stdout.encoding=UTF-8` / `-Dsun.stderr.encoding=UTF-8`（Java 18 及更早）或 `-Dstdout.encoding=UTF-8` / `-Dstderr.encoding=UTF-8`（Java 19 起） | HMCL 用 `-Dfile.encoding` / `-Dsun.stdout.encoding` 统一输出编码 |
| 12 | `internal/launch` | 崩溃原因只有 6 类 | 补充：Java 版本过高、堆设置被 JVM 拒绝（32 位 Java）、缺少本地库、客户端 jar 校验失败、重复模组、mods 目录里有被解压的模组、手动触发的调试崩溃 | HMCL `CrashReportAnalyzer` 的常见规则（按行为重写） |
| 13 | `internal/launch` | 生成的 `.bat` 结尾没有 `pause`，双击运行时窗口一闪而过 | 结尾加 `pause` | HMCL `DefaultLauncher.makeLaunchScript` |
| 14 | `internal/download` | 408（请求超时）不重试；忽略 `Retry-After` | 408 与 429 一样按可重试处理；`Retry-After`（秒数或 HTTP 日期）夹在 `[200ms, 30s]` 内生效 | HMCL `FetchTask` 的重试策略（408 与 `Retry-After` 为加强项） |
| 15 | `internal/auth` | 离线账号玩家名只校验非空与长度，任意字符都能建 | 玩家名只能由字母、数字与下划线组成（`^[A-Za-z0-9_]+$`，最长 16 个字符） | HMCL `CreateAccountPane` 的离线账号名校验 |
| 16 | `internal/launch` | 没有 JVM 调优参数、内存上下限、元空间、log4j 加固参数、代理参数与 `-Dfile.encoding` | 新增「启动参数调优」（`settings.launch.tuning`，默认开启）按 HMCL 的优化组追加 G1GC / JIT / 代码缓存 / 版本兼容参数；另有 `-Xms`、`-XX:MetaspaceSize`（Java 8 之前 `-XX:PermSize`）、log4j2 四个加固参数、`-Dfile.encoding=UTF-8`、`-Duser.home`（非 Windows）、`-Xdock:name`（macOS）、代理参数与 legacy 版本的 `-Dos.name=Windows 10 -Dos.version=10.0` | HMCL `DefaultLauncher.generateCommandLine`、`Arguments.DEFAULT_JVM_ARGUMENTS` |
| 17 | `internal/launch` | 没有快速进入（quick play） | 实例设置 `quick_play_type` / `quick_play_target` 生效：打开 `has_quick_plays_support` 与对应 `is_quick_play_*` 特性，版本 JSON 没有参数时直接补 `--quickPlaySingleplayer` / `--quickPlayMultiplayer`；1.20（23w14a）之前忽略并给提示 | HMCL `DefaultLauncher` 的 quick play 参数、`World.supportQuickPlay` |
| 18 | `internal/launch` | 没有前置 / 后置命令、没有 `INST_*` 环境变量、没有进程优先级、没有 `javaw` 开关 | 新增 `PreCommand` / `PostCommand`（系统 shell 执行，占位符按环境变量替换，前置失败即启动失败、后置失败只记日志）、`INST_NAME` / `INST_ID` / `INST_DIR` / `INST_MC_DIR` / `INST_JAVA` / `INST_CLASSPATH` 与加载器标记、`ProcessPriority`（Windows `SetPriorityClass`，其它平台 `nice -n`）、`UseJavaw`（关闭时用 `java.exe` + `CREATE_NO_WINDOW`） | HMCL `DefaultLauncher.generateEnvVars` / `generateCommandLine`、`ProcessPriority` |
| 19 | `internal/launch`、`internal/game` | `os.version` 规则拿不到系统版本；实例 `lastPlayed` 用目录 mtime 近似 | 平台探测系统版本（Windows 注册表、Linux `/proc/sys/kernel/osrelease`）供 `os.version` 规则求值；启动成功后在实例目录写 `.lastplayed`（Unix 毫秒），实例扫描优先读它 | HMCL `OSVersion`、实例的启动时间记录 |
| 20 | `internal/instance` | 没有世界备份、整合包无法更新 | 新增世界备份（打包 / 列出 / 恢复 / 删除，含路径与 zip-slip 校验）与整合包更新（按记录核对文件、清理过期受管文件，不重装原版与加载器） | HMCL 的存档备份与整合包更新入口 |
| 21 | `internal/auth`、`app.go` | 微软登录只有设备码流程，且要求设置里填 OAuth 客户端 ID；没有授权码回调、没有拥有权检查 | 使用内置的公共客户端 ID（`auth.DefaultMicrosoftClientID`，取自 HMCL 官方包）；支持浏览器授权码 + PKCE + 本地回调服务器（29111–29115，中英文回调页面）与设备码 / 二维码两种流程；`Authenticate` 在换到 Minecraft 令牌后先做 `entitlements/mcstore` 拥有权检查；XErr 码补全到 HMCL 的六项 | HMCL `OAuth`、`OAuthServer`、`MicrosoftService.authenticateViaLiveAccessToken`、`MicrosoftAccountLoginPane` 的扫码地址 |
| 22 | `internal/config`、`app.go`、前端状态 | 默认游戏目录以绝对路径写进 `settings.json`，复制启动器到别处后仍指向旧目录的 `.minecraft`；选中实例只认配置里的旧 id，不按实际版本校正 | 默认游戏目录以相对值 `.minecraft` 保存，相对启动器目录解析；旧版本绝对默认值（父目录带 `.miyin`）自动迁移；`ListInstances` 按实际 `versions/` 校正选中项（有效则保留，不存在选第一个实际实例，没有实例清空）并写回配置，前端同步配置并以实际实例作为有效选中项 | HMCL `GameDirectoryManager` 的 `PortablePath.of(".minecraft")` 与 `HMCLGameRepository.refreshSelectedInstance` |
| 23 | `internal/launch` | 直接沿用版本 JSON 的 `logging.client`，官方配置的控制台 appender 用 `XMLLayout`，日志窗口里是 `<log4j:Event …>` 原始 XML | 1.7 及以上由 `Prepare` 写纯文本 layout 的 `log4j2.xml` 到实例目录（1.7–1.11 用 `%msg%n`，1.12 起加 `{nolookups}` 与 `NETWORK_PACKETS` 过滤），`-Dlog4j.configurationFile` 指向它且不覆盖用户/版本 JSON 同名参数；1.6.4 及更早与写入失败退回版本 JSON 的 `logging.client` 并记 `Plan.Warnings` | HMCL `DefaultLauncher.isUsingLog4j` / `getLog4jConfigurationFile` / `extractLog4jConfigurationFile` |
| 24 | `internal/avatar`、`app_avatar.go` | 账号列表只显示名字首字母，没有真实头像 | 新增 `GetAccountAvatar`：按会话服务器查档案纹理、下载皮肤、按 `drawAvatar` 规则裁成 64×64（脸部放大 + 帽子层叠加），缓存到 `<dataDir>/cache/avatars`（6 小时） | HMCL `TexturesLoader` 的 `loadTexture` / `drawAvatar` |
| 25 | `internal/launch`、`internal/instance`、`internal/config`、`app_memory.go` | 最大内存只能手填，不看设备物理内存；取不到可用内存时也无从判断 | 全局设置新增 `auto_memory`（缺省 true，对齐 HMCL 的 `autoMemory` 默认开启）；实例设置用 `auto_memory` 三态（`nil` 沿用 / `true` 自动 / `false` 手动）覆盖，判定顺序为「实例 `auto_memory` → 实例 `max_memory_mb`（填了具体内存仍按手动）→ 全局 `auto_memory`」；新增 `QueryPhysicalMemory`（Windows `GlobalMemoryStatusEx`、Linux `/proc/meminfo`、macOS `sysctl` + `vm_stat`）与 `AutoAllocateMemoryMB`（256 MiB 预留、8 / 16 GiB 分段 0.8 / 0.4 / 0.2、按 1 MiB 对齐、32 位 768 MiB 上限与 256 MiB 下限、64 位 24 GiB 上限与 512 MiB 下限），无法计算时回退实例或全局的 `max_memory_mb`，用户或版本 JSON 已写 `-Xmx` 时不追加默认值；绑定 `GetSystemMemory` 供界面展示设备内存与建议值 | HMCL `PhysicalMemoryStatus`、`HMCLGameRepository.getAutoAllocatedMemory`、`GameSettings.autoMemory`（默认 true） |
| 26 | `internal/config`、`app.go` | 设置界面里的游戏目录总是绝对路径，看不出哪一个是「默认目录」 | `GetSettings().GameDir` 按展示形式返回：默认目录是相对值 `.minecraft`（与 `settings.json` 一致），自定义目录是绝对路径；内部逻辑仍用绝对路径，`SaveSettings` 收到 `.minecraft` / 空串 / 默认目录绝对路径都解析回当前启动器下的默认目录 | HMCL 设置页用 `PortablePath` 展示与保存游戏目录 |
| 27 | `internal/auth`、`internal/launch`、`app.go` | 外置登录只做到「用户名密码登录 + 一个账号一条记录」：没有角色选择、不保存登录名与用户属性、启动只注入 `-javaagent`、元数据不缓存、删除认证服务器会留下悬空账号 | 新增 `AuthenticateSession` / `RefreshWithProfile` 与绑定 `BeginAuthlibLogin` / `CompleteAuthlibLogin`（服务器没选定角色时返回待选角色与票据，选角时在 refresh 请求里带 `selectedProfile`）；账号新增 `login_name` 与 `user_properties`（Yggdrasil `user.properties` 解析成 map），角色 UUID 统一规整成带连字符小写；启动参数补齐三件套（`-javaagent:<jar>=<url>`、`-Dauthlibinjector.side=client`、`-Dauthlibinjector.yggdrasil.prefetched=<元数据 Base64>`），`${user_properties}` 取 `{name:[value]}` 形态的 JSON；元数据原文缓存到 `<dataDir>/cache/authlib-metadata` 并在启动时优先联网、失败退回缓存；删除认证服务器时清理它名下的账号与待选会话并同步选中项；注入器清单或下载失败时沿用本地可用 jar | HMCL `YggdrasilAccount`（选角再 refresh）、`YggdrasilSession.toAuthInfo`、`AuthlibInjectorAccount.getLaunchArguments`、`AuthlibInjectorServer` 的元数据缓存、`Accounts.removeDanglingAuthlibInjectorAccounts` |
| 28 | `internal/java`、`internal/launch`、`app.go` | 启动找不到机器上的 Java 25：官方启动器与 Minecraft 自带运行时（MS Store 包、`Minecraft Launcher\runtime`、`.minecraft\runtime`）从不扫描，启动器自己下载到 `<dataDir>/java` 的运行时也不参与启动时的选择，符号链接 / Windows 目录联接下的 JDK（如 `.jdks` 里的链接）被跳过，发行商目录缺 `AdoptOpenJDK` 与 `Semeru`；缺 Java 的错误是挤在一行的长文本 | 扫描来源补齐 HMCL 的官方运行时与发行商目录（`Program Files` / `Program Files (x86)` 下加 `AdoptOpenJDK`、`Semeru`；MS Store 包固定包名与 `Microsoft.4297127D64EC6_*` 通配、`Minecraft Launcher\runtime`（`Program Files (x86)` 缺失时回退默认路径）、`%APPDATA%` 与 `%USERPROFILE%\.minecraft\runtime`、`~/.minecraft/runtime`、macOS 的 `~/Library/Application Support/minecraft/runtime` 与 `jre.bundle/Contents/Home`）；扫描跟随符号链接与目录联接并用 `os.SameFile` 防环去重；新增 `DetectAllIn` / `FindForIn`，启动时额外扫描 `<dataDir>/java` 与 `<gameDir>/runtime`（`launch.Options.ExtraJavaDirs`），`ListJavaRuntimes` 也扫描 `<gameDir>/runtime`；找不到合适 Java 时返回多行文案（首行说明需要的版本，逐行 `- Java X（版本）：<路径>` 最多 5 个，超出注明总数，末行提示在设置中指定） | HMCL `JavaManager.searchAllOfficialJava` / `searchJavaInProgramFiles` / `searchAllJavaInRepository`、`KNOWN_VENDOR_DIRECTORIES` |

---
| 29 | `internal/java`、`internal/launch`、`internal/install`、`internal/launch/args.go`、`internal/launch/script.go`、`internal/launch/crash.go` | Java 选择要求主版本精确相等且不看架构，只有更高版本 Java 时启动失败；旧整合包里的 `-Xincgc` 在现代 Java 上直接退出；1.20 前快速进入服务器被忽略；1.6 前仍追加 `--width/--height`；启动脚本缺 `INST_*` / `APPDATA` 与前后置命令；崩溃原因规则只有十几条；Forge 安装器选 Java 精确匹配且不扫描托管 Java | 新增 `internal/java/select.go`（`Constraints` 主版本范围、主机架构过滤、取最接近推荐版本，自定义路径按 `Allows` 判定；`RequiredMajorForGameVersion` 1.17 为 16）；`install.Options.JavaDirs` 与 `chooseInstallerJava` 用 `FindSuitableIn` 并传入启动器托管目录；`args.go` 在 Java ≥ 9 移除 `-Xincgc`；快速进入在旧版本退回 `--server` / `--port`（解析 IPv6 与查询串）；`has_custom_resolution` 按版本门槛控制；生成脚本写入环境变量与前后置命令；崩溃规则补齐 OptiFine/Forge 冲突、NeoForge+OptiFine、Forge 参数重复/安装不完整、Java 8u321+、模组加载阶段、OpenJ9、需要 Java 11、模块名非法、模组过多、Shaders Mod、分辨率过高、macOS 8u261 等 | HMCL `JavaVersionConstraint`、`JavaManager.findSuitableJava`、`DefaultLauncher.getForbiddens`、`DefaultLauncher.getFeatures`、`makeLaunchScript`、`CrashReportAnalyzer`、`ForgeNewInstallTask` 的默认 Java |
| 30 | `internal/auth`、`internal/avatar`、`internal/auth/offline_skin.go`、`app_align.go` | 没有账号皮肤上传 / 离线皮肤；头像不区分 slim/wide、不缓存皮肤原图、取不到皮肤时只能显示首字母；外置登录错误不区分令牌失效与账号迁移；微软档案 404 不区分有无拥有权；XSTS 401 只看 HTTP 状态；浏览器授权强制 `select_account` | 新增微软与外置皮肤上传（multipart：`variant` / `model` + `file`）、`NormalizedSkin` 尺寸与 slim 判定（4 组透明/黑色区域）、`uploadableTextures` 判定；离线账号皮肤设置（默认 / Steve / Alex / 本地图片 / LittleSkin / CustomSkinLoader API）与数据目录复制；`Account.Skin` 持久化；皮肤原图按哈希两级缓存、textures `metadata.model` 读取、默认头像按 UUID 哈希选（9 皮肤 × 2 模型）；`GetAccountAvatarOrFallback`；Yggdrasil `yggdrasilError.describe` 细分 Forbidden 与资源迁移提示；微软档案 404 查 `entitlements/license`；XSTS 401 先按 `XErr`、校验 `uhs` 一致性、400 `wrong_verify_method`；浏览器授权带 `prompt=select_account`（第 37 项修正） | HMCL `MicrosoftService.uploadSkin` / `getMinecraftProfile` / `authorizeXSTS`、`YggdrasilService.uploadSkin`、`YggdrasilAccount`、`NormalizedSkin.isSlim`、`AuthlibInjectorAccount.getUploadableTextures`、`OfflineAccount` 与 `YggdrasilServer`、`TexturesLoader.loadTexture` / `getDefaultSkin` / `skinBinding` |
| 31 | `internal/content`、`internal/download`、`app.go`、`app_align.go` | 内容页不能按分类筛选、看不到项目正文与支持范围、没有检查更新；CurseForge 本地文件无法反查更新；安装模组不装必需依赖；内容接口与下载不走国内镜像；不能查看/清理下载缓存；本地更新只查 Modrinth，安装更新不带实例游戏版本/加载器 | 新增 `Category` / `Categories`（Modrinth facets、CurseForge 分类树重组）、`ProjectDetail` / `Project`、`LocalFileSHA1` / `VersionBySHA1` / `CheckLocalFileUpdates`；内容镜像表（`mod.mcimirror.top`，失败回退官方），`contentClient` 按 `settings.Network.UseMirrors` 设置；`CacheRepository.Clean` 与 `GetDownloadCacheInfo` / `ClearDownloadCache`；`InstallDetailed`（`InstallRequest.GameVersion/Loader/SkipDependencies`）自动递归安装必需依赖（Modrinth `dependencies required`、CurseForge `relationType==3`，去重/防环/最多 16 个/深度 8，失败只警告），`InstallContent` 自动带入实例游戏版本与加载器；MurmurHash2 filtered 指纹与 `/v1/fingerprints/432` 批量匹配；`CheckInstanceContentUpdates` 模组并行查 Modrinth 与 CurseForge 并按文件名去重；Modrinth 搜索补 `follows` / `newest` 排序 | HMCL `RemoteAddonRepository.getCategories` / `ProjectDetail`、`HMCLDownloadProvider` 镜像规则、`LocalAddonFile.checkUpdates` / `getRemoteVersionBySHA1`、`Fingerprint`、`resolveDependency`、`FileUtils.cleanDirectoryQuietly` |
| 32 | `internal/game`、`internal/instance`、`internal/modpack`、`app_support.go`、前端 | 前端的日志目录 / 导出、启动器日志导出、日志窗口与崩溃窗口导出、账号刷新、皮肤文件选择均无绑定；实例不带加载器版本与整合包标记，设置页只能手填 Java 路径，内容页没有搜索；实例页只有「实例管理」按钮，不能在实例内打开目录或做测试/重命名/复制/删除/导出；崩溃后日志窗口无法重开；安装进行中切版本会覆盖进度弹窗；删除加载器确认文案与重置语义不符 | 新增 `OpenDataDir` / `OpenLogsDir` / `ExportLauncherLog` / `ExportTextFile` / `RefreshAccount` / `PickSkinFile`（`app_support.go`）；`game.Instance` 新增 `loader_version` / `optifine` / `modpack`（整合包导入/更新写 `.miyin-modpack.json`，复制实例不带标记）；实例页头部改为「浏览」「管理」菜单（目录、内容目录、测试、启动脚本、重命名、复制、删除、导出整合包）；崩溃窗加「查看日志」「导出崩溃信息」，日志窗加「导出日志」；`InstallState.origin` 防止安装弹窗被覆盖；内容页签搜索（`filterContentItems`）；账号页复制 UUID / 刷新 / 皮肤面板；设置页 Java 运行时「使用」按钮、下载缓存、日志组与镜像同步；实例副标题显示 `Forge: <版本>`；启动失败弹窗解析所需 Java 主版本并提供下载入口 | HMCL `GameInstancePage` 的浏览/管理菜单、`GameCrashWindow` / `LogWindow`、`ModListPage` / `ResourcePackListPage` / `WorldListPage` 搜索、`Accounts` 复制 UUID、`JavaManager` 列表、`DownloadPage` 缓存清理、`JavaInstallPage` |
| 33 | 三路对齐复查 | 仍有以下已知缺口（未在本轮实现）：HMCL 3.17 `patches` 版本清单格式（只读 `libraries` / `mainClass` / `arguments`）；Forge/LiteLoader 组合保留 `optifine:launchwrapper-of` 的差异；LiteLoader / OptiFabric / Cleanroom 加载器安装；缺失 Java 的自动下载引导已在启动失败界面提供（安装器选取仍以现有版本为主）；离线皮肤需内嵌 Yggdrasil 服务才能在游戏内生效（当前只影响启动器展示）；世界复制/导出/重命名与数据包、服务器 `servers.dat` 写回、截图缩略图、实例自定义图标、多游戏目录切换、Terracotta 联机、主题包、更新通道/公告、渲染后端、macOS `-Xdock:icon` 与临时符号链接；`internal/install` 的 Forge/NeoForge 安装器选 Java 仍走 `java.FindFor` 不接收额外目录 | 记录待后续专项处理（见 `docs/PLAN.md`） |
| 34 | `internal/game`、`internal/launch`、`internal/install`、`internal/instance` | HMCL 3.17 的 `root + patches` 版本清单在顶层没有 `libraries` / `mainClass` / `arguments`，我们扫描不出加载器、启动报缺 `mainClass`、补全找不到库；实例详情 `Loaders` 也看不到 | 新增 `internal/game/patches.go` 的 `ResolveVersionPatches`：按 HMCL `reconstructByPatches` / `Builder.merge` 语义合并 patches（库前置、arguments 合并、标量后覆盖、`minimumLauncherVersion` 取大、`root` 时按 patch 重建、无 `inheritsFrom` 时 `jar` 默认取实例 id、取出 base game 版本）；接入 `game` 扫描/加载器识别、`launch` 启动与继承链、`install` 补全/安装/OptiFine 补丁、`instance.Detail` 读取；标准版本 JSON 行为不变 | HMCL `GameInstanceManifest.reconstructByPatches` / `GameInstancePatch` |
| 35 | `internal/launch`、`internal/launcherlog`、`app.go` | Forge/LiteLoader + OptiFine 时把 `optifine:launchwrapper-of` 也放进 classpath，且不使用打过补丁的 installer jar；macOS 没有 `-Xdock:icon`，旧版本在非 ASCII 路径下 natives 找不到；启动器没有写 `<dataDir>/logs/launcher.log`，日志导出看不到内容 | Forge/LiteLoader 组合过滤 `optifine:launchwrapper-of`，优先使用本地同版本 `:installer` 分类器 jar 并排在客户端 jar 前（ModLauncher 主类不追加）；macOS 追加 `-Xdock:icon`（资源索引 `icons/minecraft.icns`）并在非 ASCII natives 路径且游戏 <1.19 时创建临时 ASCII 符号链接，退出清理；新增 `internal/launcherlog`（时间戳、级别、2 MiB 轮转、并发安全），启动器启动/退出、实例启动成功/失败/停止/崩溃与安装/微软登录关键事件写入 `launcher.log` | HMCL `DefaultLauncher.getClasspath` / `processOptiFine`、`dockIcon` 与 natives 临时链接、`Logger` |
| 36 | `internal/instance`、`internal/nbt`、`app_instance_extras.go`、前端 | 世界只能备份/删除，不能重命名、复制、导出、导入；服务器只读扫描不能写回 `servers.dat`；截图只能显示文件名没有缩略图；`instance.icon` 被当作 URL 使用，自定义图标不显示也无法更换 | 世界复制/重命名（校验名称≤64字节、禁止路径字符、防重名）、导出 zip（与备份同结构）、导入 zip（防 zip-slip/炸弹、重名自动加序号、跳过垃圾条目、版本隔离开关）；`servers.dat` 读写（NBT gzip、保留顺序、地址/名称校验、原子写）；截图缩略图（≤320px、JPEG q80、防穿越/超大、内存 LRU）；实例图标选 PNG/校验/设置/清除/读取 data URI；前端世界菜单+命名弹窗+导入、服务器表单、截图缩略图网格与大图预览、列表/侧栏/设置页图标显示与更换/恢复 | HMCL `World` copy/rename/export/import、`ServersPage`、`ScreenshotsPage`、`GameInstancePage` 图标 |
| 37 | `internal/netproxy`、`app.go`、`internal/auth` | 网络代理 `auto` 只读环境变量，Windows 系统代理开启时登录直连导致 `login_with_xbox` EOF / 令牌刷新超时；授权页缺 `prompt=select_account`；刷新令牌表单多带 `scope`；微软请求网络抖动/5xx 不重试，一次 EOF 即登录失败 | 新增 `internal/netproxy`：`auto` 先读环境变量（保留 `NO_PROXY`），再读取 Windows `Internet Settings` 的 `ProxyEnable/ProxyServer`（支持 `host:port` 与 `http=;https=;socks=` 写法，回环地址始终直连），`manual` 支持无协议地址与 socks5，`off` 强制直连；`httpClientFor` 以 `DefaultTransport` 副本为底仅替换 `Proxy`，微软/外置/内容/下载/安装/头像/加载器全部走同一代理函数；微软请求对齐 HMCL：授权页加 `prompt=select_account`、刷新表单去掉 `scope` 并请求 JSON、瞬时网络错误与 5xx/408/425/429 最多重试 5 次（单次超时独立计时）；测试补充代理模式/解析、刷新表单与 5xx 重试；实测本机系统代理 `127.0.0.1:7897` 下设备码接口 200、令牌接口返回 OAuth 400 而非超时 | HMCL `ProxyManager`（SYSTEM 模式用系统 `ProxySelector`、回环绕过）、`OAuth.authenticateAuthorizationCode` / `OAuth.refresh`、`MicrosoftService` 的 `.retry(5)` |
| 38 | `app.go`、`app_shutdown.go`、`main.go`、`internal/launch/process.go` | 启动流程的补全 / 装配 / 进程启动使用应用根上下文，`runLaunch` 在 `defer cancel()` 后把根上下文传给 `launch.Start`；关闭窗口没有清理钩子，启动准备不会取消，刚拉起的游戏进程会继续启动；`StopLaunch` 在进程创建阶段只能等会话就绪后再结束 | 启动上下文归 `launchEntry` 持有（准备阶段可取消、进程生命周期内有效、结束后清理）；`prepareLaunchContext` / `prepareAccountContext` / 令牌刷新 / 注入器与元数据请求跟随启动上下文；`launch.Start` 与前置命令使用同一上下文；`main.go` 注册 `OnBeforeClose` / `OnShutdown`，`shutdown` 取消安装、微软登录、正在补全或装配的启动，并结束「已拉起但未出现启动日志标记（LWJGL / Sound engine started 等）」的会话，已进入运行状态的游戏保留运行；无日志标记的进程 60 秒宽限后视为运行中；`StopLaunch` 在启动阶段取消并统一按用户结束上报 `launch:done`；退出后拒绝新的启动请求 | HMCL 退出时清理启动任务与窗口关闭流程；进程启动后的启动状态判定 |
| 39 | `internal/game`、`internal/instance` | 实例副标题的游戏版本取版本 JSON 继承链最底层 id；重命名原版实例会同步改写 id，副标题于是变成实例名；加载器版本号也按改名后的 id 去前缀，可能残留游戏版本 | 按 HMCL `JarVersionDetector` 的行为从实例实际使用的客户端 jar 识别版本：先读 `version.json`，旧版客户端再从 `Minecraft.class` / `MinecraftServer.class` 常量池取版本，最后才退回继承链；加载器与 OptiFine 版本号去掉识别出的游戏版本前缀，实例详情的 `Loaders` 同步使用该版本 | HMCL `DefaultGameInstance.detectVersion` / `JarVersionDetector` |

## 2. 有意保留的差异

### 2.1 启动参数

| 项 | HMCL | 本项目 | 保留原因 |
| --- | --- | --- | --- |
| `${auth_uuid}` | 紧凑 UUID（无横线） | 带横线的 UUID（官方启动器写法） | 离线服务器按玩家名重算 UUID，两种写法都被接受；带横线是规范写法 |
| `${auth_access_token}` / `${auth_session}` | 每次登录生成的随机紧凑 UUID | 离线账号固定 `"0"`；账号提供 `AccessToken` 时 `${auth_session}` 取 `token:<令牌>:<UUID>` | 离线账号不联网校验；固定值让启动脚本与日志可复现 |
| `${user_type}` | `msa` | 离线账号 `legacy`；账号提供 `UserType` 时取该值 | `legacy` 不触发客户端向 Mojang 用户 API 发请求，离线更干净 |
| `${clientid}` / `${auth_xuid}` | 未提供（占位符原样保留） | 账号提供 `ClientID` / `XUID` 时取值，否则保持占位符原样 | 账号记录不保存这两个字段（`docs/M5.md` §6.1） |
| JVM 参数顺序（账号级参数） | 用户 / 版本 jvm 参数 → 账号的 `-javaagent:` 与 `-Dauthlibinjector.*` → `options.javaAgents` | `-javaagent:`（`JavaAgents`）→ 账号级 `-Dauthlibinjector.*`（`ExtraJVMArgs`）→ 用户附加 JVM 参数 → 默认参数 | 三类参数都在主类之前，顺序对 JVM 行为无影响；这样账号级参数紧跟在注入器之后便于排查 |
| 调优参数开关 | 只有整组开关（`noGeneratedOptimizingJVMArgs`） | 同样整组开关，但默认**开启**，设置里可关闭（`settings.launch.tuning`） | 默认开启对齐 HMCL；保留开关便于排查启动问题 |
| `-Xss` 写法 | `addDefault("-Xss","1m")` → 拼成 `-Xss1m` | 同左（单个参数） | 与 HMCL 一致；拆成两个参数会让 JVM 把 `1m` 当成主类 |
| `--illegal-access=permit` / `--sun-misc-unsafe-memory-access=allow` | 与调优开关无关，总是按 Java 版本追加 | 归入调优开关（关闭时不追加） | 只影响少数 Java 版本，跟调优开关一起更简单 |
| `${language}` | 系统默认语言标签 | 设置里的界面语言（`zh-CN` / `en-US`），缺省 `zh-CN` | 与界面语言保持一致 |
| `${quickPlayPath}` | 官方启动器传入 | `<工作目录>/logs/quickplay.log` | 1.20 起的版本 JSON 会追加该参数，给一个固定可写路径 |
| 版本隔离（`--gameDir` 指向 `versions/<id>`） | 默认隔离 | 默认隔离，可在实例独立设置里关闭（见 `docs/M5.md` §3） | 与 HMCL 一致 |
| 自定义分辨率 / 快速进入（quick play） | 支持 | 自定义分辨率在实例设置里给出宽高后启用；快速进入支持存档与服务器（不支持领域），1.20 之前忽略 | 后端已支持，前端入口待补 |
| 前置 / 后置命令、`INST_NAME` 等环境变量、进程优先级、`javaw` 开关、渲染后端 | 支持（命令直接切分后创建进程） | 前三项与 `javaw` 开关已实现（命令走系统 shell）；渲染后端未实现 | 渲染后端需要额外下载与校验 Mesa / Vulkan 运行时 |
| macOS 非 ASCII natives 路径的临时符号链接、`-Xdock:icon` | 支持 | `-Xdock:name` 已实现；临时符号链接与 `-Xdock:icon` 未实现 | 本项目当前只发布 Windows 版 |

### 2.2 安装与下载

| 项 | HMCL | 本项目 | 保留原因 |
| --- | --- | --- | --- |
| 传输编码 | 请求 `accept-encoding: gzip` 并自行解压 | `Accept-Encoding: identity` | 避免压缩后长度与 `Range` 偏移不一致 |
| 重试次数 | 每个候选源固定 5 次 | 可配置（默认 5 次，0–10，与 HMCL 一致） | AGENTS 的多线程下载器设置 |
| 退避策略 | 固定间隔 | 固定间隔 + `Retry-After` | `Retry-After` 是加强项，其余保持一致 |
| 分片并发 | 单连接流式下载（`FileDownloadTask`） | 大文件（≥ 2×分片）多连接分片，默认开启 | AGENTS 的特定要求 |
| ETag 缓存仓库（`DefaultCacheRepository`） | 有本地缓存仓库，支持 304 复用 | 无独立缓存仓库；已存在的目标文件按 sha1 直接跳过 | 缓存命中收益主要在重复安装，sha1 跳过已覆盖 |
| BMCLAPI `x-bmclapi-hash` 缓存复用 | 支持 | 不支持 | 依赖 BMCLAPI 私有响应头 |
| `logging` 配置来源 | 使用启动器自带的 `log4j2.xml`（`instanceRoot/log4j2.xml`） | 1.7 及以上写 `<versions>/<id>/log4j2.xml` 并传给游戏；1.6.4 及更早与写入失败时回退版本 JSON 的 `logging.client`（`assets/log_configs/`） | 现代版本与 HMCL 一致；1.6.4 及更早没有 log4j2，沿用官方启动器的布局 |
| 1.6 及更早的 `resources/` 重建 | 支持 | 支持（`map_to_resources`） | — |

### 2.3 配置、账号、实例

| 项 | HMCL | 本项目 | 保留原因 |
| --- | --- | --- | --- |
| 最大内存 | 可空（自动建议），界面约束范围 | 配置层只做「`<=0` 回默认 2048」，范围由界面约束；全局 `auto_memory` 缺省 true、实例侧用 `auto_memory` 三态覆盖（第 25 项），全局最大内存仍是具体数值（手动分配的上限与自动分配的回退值） | 配置是纯 JSON，避免读盘时静默改小用户设置 |
| 自动分配的结果 | `getAutoAllocatedMemory` 返回字节，写入启动选项 | 按 1 MiB 对齐后换算成 MiB 整数（`AutoAllocateMemoryMB`），只影响 `-Xmx` | 启动参数与界面都按 MB 展示，避免半 MB 的取值 |
| 离线账号 UUID | `UUID.nameUUIDFromBytes`（与官方离线 UUID 相同） | 同左（`MD5("OfflinePlayer:"+name)`，版本位 3、variant 10xx） | 与官方离线 UUID 规则一致，避免进服被当成新玩家 |
| 实例 `lastPlayed` | 记录启动时间 | 启动成功后在实例目录写 `.lastplayed`（Unix 毫秒），缺失时退回目录 mtime | 与 HMCL 的语义一致，且兼容旧实例目录 |
| 实例图标 | 支持自定义图标集 | `icon.png` | 现有实例页只需一张图标 |
| 实例继承链深度上限 | 递归解析 | 16 层（`game` / `install` / `launch` 一致） | 防止环形继承挂死 |
| Java 探测结果的缓存 | 写入 `javaCache.json`，按可执行文件大小 / 修改时间 / release 文件哈希复用 | 不缓存探测结果，每次启动重新扫描（注册表查询并发，单条 3 秒超时；各目录按深度 3 / 4、每层最多 64 个子目录读取） | 新安装的 Java 立刻可见，避免缓存过期导致「装了 Java 却选不到」 |

### 2.4 远程更新（HSCL 对齐）

远程更新按 `D:/Code/Rust/HSCL/` 的行为实现，不对齐 HMCL：数据源 GitHub Releases、默认只接受
发行版、资产名 `MCMiyin-Launcher-<version>-win64.zip`、sha256 校验、zip 越界条目整体拒绝、
`.cmd` 脚本自替换并退出当前进程。

---

## 3. 逐项检查记录

| 检查项 | 结论 |
| --- | --- |
| `logging.client` 下载与 `${path}` 替换 | 1.7 及以上改为启动器自写的 `log4j2.xml`（第 23 项）；1.6.4 及更早沿用 `logging.client`（第 1、2、3 项） |
| 日志渲染 | 1.7 及以上写实例目录 `log4j2.xml`（1.7 / 1.12 两套 pattern）；真机 1.7.10 日志输出为 `[HH:MM:SS] [线程/级别]: 消息` 纯文本、无 `<log4j:` 行；1.12 布局用 log4j 2.8.1 验证 `{nolookups}` 不展开 `${…}` 且 `NETWORK_PACKETS` 被过滤 |
| 账号头像 / 皮肤 | 会话服务器纹理 → 皮肤 → `drawAvatar` 裁剪 → 缓存（第 24 项）；皮肤原图按哈希缓存、读取 `metadata.model`、取不到时按 UUID 选默认头像（第 30 项）；离线账号支持皮肤设置与预览、微软/外置账号支持上传皮肤（第 30 项）；`GetAccountAvatarOrFallback` 兜底 |
| Java 探测 | 目录来源对齐 HMCL `JavaManager`（含官方运行时、`AdoptOpenJDK` / `Semeru`、`.jdks` / `.sdkman` / `.gradle`）；跟随符号链接与 Windows 目录联接并按 `os.SameFile` 去重；启动时额外扫描 `<dataDir>/java` 与 `<gameDir>/runtime`；找不到合适 Java 时给出多行文案（最多列 5 个、超出注明总数）（第 28 项） |
| 自动内存分配 | 全局 `auto_memory` 缺省 true，实例三态覆盖（判定顺序见 `docs/M5.md` §3）→ 物理内存探测 → 公式（256 MiB 预留、8 / 16 GiB 分段、1 MiB 对齐、32 / 64 位上下限）→ 回退实例或全局的 `max_memory_mb` → 生成 `-Xmx`（第 25 项）；用户或版本 JSON 已写 `-Xmx` 时不追加默认值；`GetSystemMemory` 给界面展示总量 / 可用 / 已用与 64 位建议值 |
| 设置里的游戏目录 | 对外展示为相对值 `.minecraft`（默认目录）或绝对路径（自定义目录），内部逻辑按绝对路径工作（第 26 项）；`SaveSettings` 传 `.minecraft` / 空串 / 默认目录绝对路径都回到默认目录 |
| `jar`（继承版本指定父 jar） | 安装、补全、启动三处取用顺序一致（`jar` → 实例自身 → 根版本） |
| `mainClass` / `downloads` / `assets` / `assetIndex` / `type` / `javaVersion` | 已解析并在启动与补全中使用 |
| `releaseTime` / `complianceLevel` | 已解析；实例页暂无展示字段 |
| `arguments.jvm` 的 rules 与占位符全集 | 已对齐（`${launcher_name}` / `${launcher_version}` / `${classpath}` / `${classpath_separator}` / `${library_directory}` / `${natives_directory}` / `${version_name}` 等） |
| 离线账号参数 | 与官方启动器一致，差异见 §2.1 |
| 微软登录 | 内置公共客户端 ID（与 HMCL 官方包一致）；浏览器授权码（`prompt=select_account`）+ 设备码双流程；刷新令牌表单与 HMCL 一致（不带 `scope`）；微软链路瞬时错误 / 5xx 重试 5 次；本地回调 29111–29115 同时监听 IPv4 与 IPv6 回环地址（HMCL 只绑第一个可用地址）；授权完成后推送 `auth:microsoft-progress`（第 21、37 项） |
| 外置登录 | 认证服务器元数据（含 `x-authlib-injector-api-location`）→ 登录会话（`selectedProfile` / `availableProfiles` / `user.properties`）→ 需要时选角（票据 + `refresh` 带 `selectedProfile`）→ 账号保存选中；启动前三件套 `-javaagent:<jar>=<url>`、`-Dauthlibinjector.side=client`、`-Dauthlibinjector.yggdrasil.prefetched`；元数据缓存与失败回退；令牌失效才刷新并保留登录名与用户属性；删除认证服务器清理悬空账号；注入器清单 / 下载失败沿用本地 jar（第 27 项） |
| CurseForge 接口密钥 | 内置公共常量（与 HMCL 内置的一致），设置里没有对应字段 |
| 游戏目录 / 版本隔离 | 隔离开启时 `--gameDir` 与 `${game_directory}` 指向 `versions/<id>`，关闭时是 `.minecraft` |
| rules 的 `os.name` / `os.arch` / `os.version` / `features` / 缺省 `action` | 已对齐（第 4、5 项）；`os.version` 在没有系统版本信息时忽略 |
| natives 解压：`extract.exclude`、`META-INF/`、`.sha1`/`.git`、`${arch}`、架构过滤 | 已对齐（第 6、7 项） |
| 进程：`cmd.Dir`、`CREATE_NO_WINDOW`、`javaw`、stdout/stderr 合并、`launch:done` 语义 | 已对齐；环境变量与优先级差异见 §2.1 |
| 崩溃原因覆盖 | 已补齐常见项（第 12 项），并按 HMCL `CrashReportAnalyzer` 补加载器 / OptiFine / 模组加载阶段等规则（第 29 项） |
| 启动脚本引号、工作目录、`.bat` 编码 | 已对齐；引号规则与 HMCL 相同，反斜杠处理有注释说明（第 13 项） |
| `Prepare` 校验（assets index、classpath、natives 包、版本 JSON、日志配置） | 日志配置按「缺失时跳过参数并提示」处理（第 3 项），其余必要文件仍返回 `MissingFilesError` |
| 下载引擎（`Accept-Encoding`、状态码、重定向、超时、Range 降级、416、sha1、`.part` 侧车、校验器、协议校验、任务持久化、镜像回退、并发上限） | 已对齐；差异见 §2.2（第 14 项补齐 408 与 `Retry-After`） |
| `RepairVersion`（版本 JSON、客户端 jar、依赖库、natives 包、资源索引 sha1、资源对象、虚拟资源、继承链） | 已补齐日志配置（第 1 项），其余与安装一致 |
