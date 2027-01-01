# Changelog

<!-- qegg:release 0.1.4 -->
## v0.1.4 - 2027-01-01

### Bug Fixes

- [`d52d2ec`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/d52d2ec4ddf7d7edddfa7e12b0c92c74e3b254c0): 实例设置里的内存条「已使用」段改为不透明蓝灰色（`#CFD8DC`），不再使用半透明灰，提升在背景图上的可读性。 ([#17](https://github.com/SuperQuail/MCMiyin-Launcher/pull/17) by @ABPolaris)

**Full Changelog**: https://github.com/SuperQuail/MCMiyin-Launcher/compare/v0.1.3...v0.1.4
<!-- qegg:release:end -->

<!-- qegg:release 0.1.3 -->
## v0.1.3 - 2026-12-31

### Features

- [`e668791`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/e6687914de0b0504f9f59d1f385a17ff93baa40f): 新增「弹窗不透明度」设置（`dialog_opacity`，50–100，默认 80）：弹窗卡片背景改为由 CSS 变量 `--glass-dialog` 合成，设置页拖动滑块即可实时预览并保存，默认值较原先的 62 更不透明，改善弹窗文字在壁纸上的可读性。 ([#6](https://github.com/SuperQuail/MCMiyin-Launcher/pull/6) by @ABPolaris)
- [`e17d0b3`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/e17d0b389e32399ff45bf8188b02588971f82ae3): 新增「启动器硬件加速」设置：Windows 默认开启、Linux 默认关闭，重启启动器后生效；设置项提示部分显卡开启后可能导致启动器白屏，README 说明可手动编辑 `.miyin/settings.json` 将 `launcher_gpu_acceleration` 改为 `false` 恢复；macOS 不显示该项。 ([#9](https://github.com/SuperQuail/MCMiyin-Launcher/pull/9) by @ABPolaris)

### Bug Fixes

- [`8c6731b`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/8c6731b6b099df0241ef2c34f34e66cd18e91fee): 修复启动中途关闭启动器（含标题栏关闭按钮）不会终止游戏启动流程的问题：启动准备、令牌刷新与进程创建统一使用可取消的启动上下文；窗口关闭 / 应用退出时注册清理钩子，取消补全与装配、停止尚未进入运行状态的启动进程，并拒绝退出后的新启动请求。
- [`8384c49`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/8384c49348ef81cba27e24c2e0422559fe6b08d3): 远程内容详情里的版本列表统一由后端按发布时间降序返回：Modrinth 与 CurseForge 的接口返回顺序不同，之前直接透传导致列表有时旧到新、有时新到旧；现在两个来源都统一为新到旧，无法解析的时间排在末尾，相同时间保持来源顺序。 ([#14](https://github.com/SuperQuail/MCMiyin-Launcher/pull/14) by @ABPolaris)
- [`dbabe10`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/dbabe10cb0ed59029ebeb0bddbe23703b15e906d): 修复下载任务在并发暂停 / 恢复 / 重新下载 / 取消时旧运行尚未退出就开出新一轮的竞态：控制操作会等旧的下载运行真正退出后再写入目标状态，切换期间拒绝其它控制操作，避免新旧两代运行同时改写同一份暂存文件与续传 sidecar 而留下内容错误的文件。
- [`08bc9d5`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/08bc9d53947be0d1296af3c339b6e3a4eec1564f): 下载页的远程内容筛选栏改为按「标签 + 控件」成组自动换行，窄窗口下不再把游戏版本输入框压到不可用或让筛选项横向溢出；筛选逻辑与列表的固定高度、内部滚动保持不变。 ([#12](https://github.com/SuperQuail/MCMiyin-Launcher/pull/12) by @ABPolaris)
- [`a5dbaab`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/a5dbaabfb6c6f3bb2368aff40a2249b60fb718a8): 修复原版安装的聚合下载进度在单线程重试、镜像回退或远程资源变化重下时重复累计已传输字节，导致「已下载」超过「总量」（显示大于 100%）的问题；下载速度仍按实际收到的字节统计，日志配置下载量也补计入已下载字节。 ([#11](https://github.com/SuperQuail/MCMiyin-Launcher/pull/11) by @ABPolaris)
- [`06f3832`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/06f3832c756538925554cac4e0d419e8b678bc39): 修复重命名原版实例后列表副标题显示实例名的问题：游戏版本按 HMCL 的方式从客户端 jar 识别，加载器与 OptiFine 版本号也按识别出的游戏版本解析。 ([#10](https://github.com/SuperQuail/MCMiyin-Launcher/pull/10) by @ABPolaris)
- [`5162494`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/5162494986b0b47d7c5d01d7c03b1ef27ebf1a20): Java 发行商探测增加兜底：路径关键词猜不到时，依次读取 `release` 文件的 `IMPLEMENTOR` 与运行时属性中的 `java.vendor`，仍取不到才显示“未知”。当前系统上通过 PATH 探测到的 `/usr/sbin/java` 会显示 `Arch Linux · x86_64`，不再显示 `未知 · x86_64`。 ([#5](https://github.com/SuperQuail/MCMiyin-Launcher/pull/5) by @ABPolaris)
- [`38325b8`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/38325b8587a78dcbcc109557c254d153e20c4e04): 启动日志窗口在启动进行中（补全 / 装配 / 运行）把底部按钮文案改为「取消」，点击（以及 Esc / 点遮罩关闭窗口）会先调用停止启动流程再关闭窗口；启动结束后恢复为「关闭」。新增对应组件测试。
- [`929747a`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/929747aa6f666ec4196bac5a3e3ae4aab491fdba): 修复 Linux 版窗口与任务栏显示 DE 默认图标的问题：`main.go` 内嵌 `build/appicon.png` 并配置 Wails 的 `Linux.Icon`；在同时提供 XWayland 的 Wayland 会话里优先使用 `x11,wayland` 后端（用户显式设置 `GDK_BACKEND` 时保持原样），让 GTK3 缺失的 Wayland 窗口图标能通过 X11 的 `_NET_WM_ICON` 生效，X11 不可用时自动回退 Wayland；同时显式保留 Linux 默认关闭 GPU 加速的行为。 ([#8](https://github.com/SuperQuail/MCMiyin-Launcher/pull/8) by @ABPolaris)
- [`8792379`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/8792379e2daa6937c6b1c7d489a3504fe398218c): Linux 发布按 WebKit2GTK ABI 拆分为两个产物：`MCMiyin-Launcher-<version>-linux-x64.tar.gz` 使用 4.1，面向 Arch、Ubuntu 22.04+、Debian 12+ 等现代发行版；新增 `MCMiyin-Launcher-<version>-linux-x64-legacy.tar.gz` 使用 4.0，兼容 Ubuntu 20.04、Debian 11、RHEL 8/9 等旧系统。CI 分别构建并校验两个二进制链接的 WebKit2GTK ABI。 ([#4](https://github.com/SuperQuail/MCMiyin-Launcher/pull/4) by @ABPolaris)
- [`e18c9e0`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/e18c9e09d00f33830019791eb0c69b83c0c41dc5): 修复重命名或复制实例成功后、实例列表刷新早于命名弹窗关闭时短暂误报「实例名称已存在」的问题：提交期间将刚提交的名称视为本次目标并禁用输入，成功后先关闭弹窗；补充组件回归测试。 ([#13](https://github.com/SuperQuail/MCMiyin-Launcher/pull/13) by @ABPolaris)

**Full Changelog**: https://github.com/SuperQuail/MCMiyin-Launcher/compare/v0.1.2...v0.1.3
<!-- qegg:release:end -->

<!-- qegg:release 0.1.2 -->
## v0.1.2 - 2026-12-25

### Bug Fixes

- [`d5a3859`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/d5a3859bc643cf1c1eefa65d3850de5624e164e6): 修复 Windows 系统代理开启时微软登录失败（`auto` 模式不读取系统代理，导致 `login_with_xbox` EOF、刷新令牌超时）：新增 `internal/netproxy` 支持环境变量 → Windows 系统代理 → 直连与回环绕过，全部 HTTP 客户端共用；微软登录对齐 HMCL（授权页 `prompt=select_account`、刷新不带 `scope`、瞬时错误与 5xx 重试 5 次）。

**Full Changelog**: https://github.com/SuperQuail/MCMiyin-Launcher/compare/v0.1.1...v0.1.2
<!-- qegg:release:end -->

<!-- qegg:release 0.1.1 -->
## v0.1.1 - 2026-12-25

### Features

- [`590673c`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/590673c8743c286072d411de8f201dd96dd681f3): 三路对齐复查并补齐 HMCL 功能缺口：Java 版本范围与安装器选 Java、旧整合包禁用参数、旧版快速进入/分辨率门槛、启动脚本环境变量与命令、崩溃规则；账号皮肤上传与离线皮肤、默认头像/皮肤缓存、微软登录错误细分；内容分类/项目详情/检查更新、下载缓存清理、镜像跟随设置、依赖自动安装、CurseForge 指纹更新；日志目录与导出、账号刷新、实例加载器版本/整合包标记、实例浏览与管理菜单、内容搜索、崩溃后查看日志、下载进行中安装弹窗保护、启动失败 Java 下载引导。
- [`01df71a`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/01df71a37a653e528a6276ba613897fd18af5c8d): 对齐 HMCL 补齐外置登录（authlib-injector）：登录时支持选择角色（返回待选角色与票据后选定角色再刷新令牌），保存登录名与用户属性；启动时补齐 `-Dauthlibinjector.side=client` 与认证服务器元数据预取（`-Dauthlibinjector.yggdrasil.prefetched`）参数并缓存元数据，注入器清单或下载失败时沿用本地已有 jar；删除认证服务器时一并清理它名下的账号与待选会话。
- [`d873fb0`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/d873fb0afbf105b159e7c66460976e3203aa7b33): 左上角图标与默认用户头像改用弥音头像图，左下角不再显示启动器图标。
- [`5cbad7a`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/5cbad7a08f4580ee7cff9544aaffb030de3e32d9): 按 HMCL 的 TaskDialogPane/TaskListPane 增加更详细的下载状态：安装进度显示 7 个阶段的状态列表与计数、聚合下载速度（B/s / KiB/s / MiB/s）和已下载字节；自定义链接下载任务行也显示实时速度。
- [`1cc286a`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/1cc286abc68bc25706aef9e8423f9ea48d85000a): 界面按 HMCL 原版改为高透明液态玻璃、弱边框与方形头像，只保留夜间调色；新增随机背景池（3 张弥音插画 + 3 张 HMCL 壁纸 + 4 张忘却的旋律背景）、指定背景与自定义背景，并接入自定义背景的本地文件桥接。
- [`eaa8dbf`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/eaa8dbfb42eb70c9a9adda6582a7b530065a4bb4): 全站补齐液态玻璃与动态效果：修复弹窗遮罩自身模糊导致弹窗卡片发实的问题，为 Sheet / 浮层菜单 / Select 下拉 / Toast 增加进场动画，统一按钮、列表行、页签、账号卡、选项、进度条与安装阶段的状态过渡和按下反馈，并加入全局 prefers-reduced-motion 降级。
- [`2b1f5ba`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/2b1f5ba10cc80c177d941160d9ae97bc54e08f2e): 全局设置新增「自动分配内存」（`auto_memory`，默认开启，对齐 HMCL）：没有单独设置内存的实例默认按设备物理内存计算堆上限，实例仍可用自己的自动 / 手动选择覆盖，手动模式沿用手填的最大内存；已填具体内存的旧实例不受影响。
- [`4ebc6f3`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/4ebc6f3dfb0a3cdede9cd3f885e42b041c49f730): 设置改为存放在隐藏文件夹 .miyin/（JSON），默认游戏目录对齐 HMCL 使用同级 .minecraft/；背景图取消模糊处理，保持清晰显示。
- [`0c2f762`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/0c2f762e5dde75de7850664492ede32ebe6bc673): 下载页游戏列表按 HMCL 样式重做：名称搜索、版本类型筛选（默认正式版并持久化）、刷新与两行式列表行；安装后端补齐 HMCL 的版本分类、新版 natives 解压与旧版虚拟资源重建。
- [`be731d0`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/be731d0500e16a5e66b51c0f6a7086e0d9f627f1): 实例设置新增「自动分配内存」（对齐 HMCL 按设备物理内存计算堆上限，无法计算时回退设置值，用户已指定 `-Xmx` 时以用户为准），并提供设备内存总量 / 可用量 / 建议值的读取接口供设置界面展示滑块；设置里的游戏目录在默认目录时展示为 `.minecraft`，便于识别「跟随启动器」与自定义目录。
- [`5fa3dd1`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/5fa3dd1db12a2ad78c469e66a641e4c5a0ea7bb2): 下载页安装进度弹窗按钮改为「取消」并支持取消安装（后端新增 CancelInstall 与 install:canceled）；实例管理页参考 HMCL GameListPage 重做为工具栏 + 搜索 + 两行列表行 + 更多菜单；右下角启动区参考 HMCL MainPage 重做（无实例时「开始游戏」自动安装最新正式版、实例选择菜单、滚轮与右键切换）；安装弹窗改为全局窗口级。
- [`867c731`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/867c7312c3e66dce9468bb37882bf5c4f0e5542f): 按 HMCL 的界面布局搭出弥音启动器外壳：自定义标题栏、左侧导航栏、内容面板与右下角启动区，并接入控件层、弥音美术资产与启动器内自定义鼠标指针。
- [`7b6dec2`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/7b6dec207a8e21ba95bbdde1f558ecc2d47c7b80): 实现 M4 启动：Java 探测与选择（注册表/PATH/常见目录/自定义路径）、inheritsFrom 合并、classpath、natives 按架构解压、占位符与参数装配、进程与实时日志、崩溃原因分析与崩溃报告解析、生成启动脚本；前端接线启动游戏/测试游戏/结束进程，按 HMCL 增加日志窗口、崩溃窗口与启动失败提示。
- [`3b5f47d`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/3b5f47d424423b3d3f73546452838bbd732d6d58): 对齐 HMCL 补齐加载器安装：支持 OptiFine 及与原版 / Forge / NeoForge 的组合安装；旧格式 Forge 安装器（1.7.10 等）改为解出通用包与版本描述；LegacyFabric 旧式 natives 库按当前平台分类器下载；加载器版本列表按版本号排序；CurseForge 接口固定使用内置公共密钥，移除界面与设置中的 API Key 项。
- [`883439b`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/883439bcbf0db14035996087110c87cd823e3585): 实现 M5：加载器安装（Fabric / Quilt / LegacyFabric / Forge / NeoForge）与安装向导；实例独立设置（版本隔离、Java、内存、参数、窗口尺寸）与实例重命名/复制/删除/打开目录；实例内容管理（模组、资源包、世界、截图、服务器）；微软 OAuth 设备码登录与外置登录（authlib-injector）；整合包导入导出（mrpack / CurseForge / MultiMC）与远程内容浏览（Modrinth / CurseForge）。
- [`f11694a`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/f11694ad76838dd76feb17eca46f5ade9ae16702): 实现 M6 主要功能：启动参数调优（默认开启，应用 HMCL 的 JVM 优化参数、内存上下限、代理、日志加固与平台参数，可关闭）与启动增强（快速进入、前置 / 后置命令、环境变量、进程优先级、javaw 开关）；下载与安装对齐 HMCL（gzip、ETag 缓存、BMCLAPI 哈希复用、jar 完整性校验、默认重试 5 次）；Java 自动下载与管理；实例整合包更新与世界备份；NBT 查看与编辑；界面全量中英文切换；Linux 与 macOS 构建配置与发布流水线。
- [`7710d11`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/7710d11f7c28c306514cae2a9c13abc568c5ad5e): 对齐 HMCL 重做微软账号登录：改用内置的公共客户端 ID，支持浏览器授权码（PKCE + 本地回调）与设备码 / 二维码两种登录方式，补充 Minecraft 拥有权检查与完整的中文错误提示；移除设置与界面中的客户端 ID 配置项。
- [`b25eede`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/b25eede8aa73726f35ea3ed3776266af90640f34): 新增内置多线程分片下载器（默认启用，可暂停 / 恢复 / 重新下载 / 取消，设置内可配置线程数、分片大小与重试次数，并支持下载自定义链接）；新增原版安装流水线与下载页版本列表、安装向导。
- [`867c731`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/867c7312c3e66dce9468bb37882bf5c4f0e5542f): 后端配置、实例扫描与离线账号管理：设置持久化（默认深色主题、自定义指针开启、默认只接收正式版更新）、扫描 versions 目录识别加载器，以及离线账号 UUID 生成与切换。
- [`ea662bc`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/ea662bcc73c9f253ffb784e76ce3bacfd2343620): 继续补齐 HMCL 缺口：支持 HMCL 3.17 `root + patches` 版本清单重建（扫描、启动、补全、实例详情）、Forge/LiteLoader 组合的 OptiFine classpath 规则、macOS `-Xdock:icon` 与非 ASCII natives 临时链接、启动器日志子系统与日志导出数据源；新增世界复制/重命名/导出/导入、servers.dat 读写、截图缩略图、实例自定义图标设置与读取，并接入前端（世界菜单与命名弹窗、服务器表单、截图网格、图标更换与显示修复）。
- [`2b1f5ba`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/2b1f5ba10cc80c177d941160d9ae97bc54e08f2e): 顶部工具栏采用 HSCL 日间模式蓝渐变与按钮样式，保留原弥音头像与标题文本（名称下附英文小字 MiYin Launcher）；侧边栏点击当前页面入口回到主界面；全局内存默认自动分配，实例手动内存改为滑块显示容量、输入框显示百分比。
- [`5244e64`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/5244e64a3a2ba570c66a14d844693e8f427e72bd): 更新入口移至标题栏右上角（仅有更新时显示），启动时检测到更新自动弹窗一次；首页只保留背景壁纸。
- [`867c731`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/867c7312c3e66dce9468bb37882bf5c4f0e5542f): 内置远程更新引擎：从 GitHub Releases 检查、下载并替换自身，默认只接收正式版（可在设置中勾选预发行版本），支持镜像加速、代理自动探测与 sha256 校验。

### Bug Fixes

- [`8573188`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/8573188d4b325b9b221a0a00951f2d005e3d7af7): 修正跨平台测试在 Linux / macOS CI 上的失败：Java 运行时夹具按当前平台生成可执行文件名、原生库分类器测试按主机平台断言、macOS 现代原生库夹具使用 natives-macos 前缀、Windows 专用启动规则用例在非 Windows 跳过，并消除下载测试服务器的请求记录时序竞争。
- [`193c3bc`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/193c3bcc7d2e1f6d1060a22a5470b012d8dcfcf2): 修复安装进度面板被实例卡片 `.inst` 样式污染的问题（面板发白、悬停时变亮上浮）：类名改为模块专属前缀；下载页右侧列表与安装进度弹窗保持固定长方形，内容超出时使用内部滚动条；悬停提亮幅度收窄；类名前缀与固定面板约定写入 AGENTS.md。
- [`385033b`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/385033b698afb52a64bd0903c6f55d970e82b3ab): 修正替换脚本测试在非 Windows 环境下的路径断言，使后端测试在两个平台都能通过。
- [`6317b66`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/6317b6635f867b1b928e7f487462827eab2c7b3b): 移除 base.css 中残留的背景层模糊规则，背景图片保持清晰显示。
- [`a3cf5a5`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/a3cf5a578739f160b3f80089c86ac8ec7b1e8faf): 修复更新替换脚本在非 Windows 环境生成时路径分隔符不一致的问题（脚本始终按 Windows 路径规则生成），并清理 Wails 自动生成的运行时目录与对应 qegg 配置。
- [`c90d7cb`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/c90d7cb5df8b4877b598b85796ba1875a58f22f2): 修复版本清单拉取失败：下载器在远程资源大小变化（镜像节点缓存不一致）时清空暂存并重新探测下载，清单镜像解析失败时回退官方地址；修复下载页筛选下拉框超出容器宽度导致与「刷新」按钮错位。
- [`8376244`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/8376244141c5b2fcf40f419a04990f20b1bf1f27): 修复游戏进程窗口不可见的问题：Windows 上不再对游戏进程使用 STARTUPINFO HideWindow，改为优先使用同目录的 javaw.exe（无控制台窗口且不影响游戏窗口显示），无 javaw.exe 时用 CREATE_NO_WINDOW 隐藏控制台。
- [`1e0968e`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/1e0968e2508158a95f72326dd7939ebd8cc632df): 对照 HMCL 做对齐检查并补齐缺漏：安装与补全下载 logging.client 日志配置，启动参数追加 log4j 配置、UTF-8 输出、-Dminecraft.client.jar 与 -XX:-OmitStackTraceInFastThrow，统一规则求值、natives 架构过滤与 classpath 去重，补充崩溃原因分类、下载重试与 Retry-After、离线账号名校验；前端补齐设置项（JVM 参数）、实例/版本搜索 regex:、下载页分组与加载/失败态、Esc 关闭弹窗、日志清除、滚轮切换账号，并统一界面文案。
- [`638022d`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/638022d1e111cd273a8249b5a7f10e69e62845d5): 修复安装 1.7.10 等老版本时报 404 失败（只有 classifiers + natives 映射、没有 artifact 的纯 natives 库不再按 Maven 坐标猜一个不存在的 jar）；依赖库、资源对象与 natives 包改为按 HMCL 的并发度（min(CPU×4, 64)）并发下载，下载引擎对小文件改为单连接整包流式下载、只有大文件才分片，并精简「镜像与官方源均下载失败」的错误文案。
- [`638022d`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/638022d1e111cd273a8249b5a7f10e69e62845d5): 重做「安装失败」弹窗：拆分为一行摘要 + 可折叠的等宽技术细节块（可滚动、长 URL 可靠断行不溢出），toast 只显示摘要；全局弹窗文本补充长串断行。
- [`c6a09d5`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/c6a09d5022b802cfe27dd5dbd05cfd27575f5a9e): 修复找不到已安装 Java 的问题：探测补齐官方启动器与 Minecraft 自带运行时（MS Store 包、`Minecraft Launcher\runtime`、`.minecraft\runtime`）、`AdoptOpenJDK` / `Semeru` 发行商目录，跟随符号链接与 Windows 目录联接，启动时也扫描启动器托管的 Java 目录与游戏目录下的 `runtime`；缺少 Java 的提示改为多行文本，逐行列出已找到的 Java（最多 5 个）。 启动失败弹窗保留多行换行并自动折行。
- [`3ff0f3a`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/3ff0f3ab3711a8c0f051d8c339ea8e45984bf200): 启动前自动检查并补全游戏文件（对齐 HMCL 的启动完成性检查）：缺失或损坏的客户端 jar、依赖库、natives 包、资源索引与资源对象会按需重新下载并支持断点续传，上次异常退出时做全量 sha1 校验；日志窗口在准备阶段显示补全进度并可结束进程。
- [`3d1db7c`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/3d1db7cca7f3d91481c41447059d21962e30b31e): 游戏日志改用启动器生成的纯文本 log4j2 配置，日志窗口不再显示原始 XML 事件；账号列表读取并显示 Minecraft 皮肤头像（会话服务器纹理、裁剪合成与缓存）。
- [`cfe1f55`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/cfe1f55b18353fcbcc2aa7dc55f7ff0c557a3bdb): 默认游戏目录改为相对启动器目录的 `.minecraft` 保存，复制启动器（含 `.miyin` 配置）到新位置后自动读取新目录下的 `.minecraft`；旧版本写下的默认绝对路径按启动器数据目录标记迁移为可移植默认值；实例列表按 `.minecraft/versions` 的实际内容校正选中项（对齐 HMCL `refreshSelectedInstance`）。
- [`1809965`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/1809965c43a47b5fd9002d307e8d83ec198a486b): 修复弹窗受滚动页面影响而偏移的问题：Sheet 改为 portal 到 document.body 相对启动器窗口定位，切页动画不再保留 transform 包含块；并在开发约定中明确弹窗必须相对全局页面/启动器窗口，禁止绑定到滚动页面。
- [`e8aa631`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/e8aa6315dbf7dec61e867d6f6db11162ad403f0c): 左侧导航账号卡显示当前账号的 Minecraft 头像（复用账号页头像加载逻辑与缓存规则），读取失败时保留首字母兜底。
- [`cb3ad21`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/cb3ad21e267f2d94ac17ce1f151f87a32d0feb63): 修正两张弥音背景图的文件名：雪景归入「弥音 · 雪」，方块场景归入「弥音 · 方块」。

### Documentation

- [`215f85f`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/215f85fbffd3fe865eb95a29e80626e0d464a0ff): 新增开发约定文档 `AGENTS.md`，并在 `docs/PLAN.md` 与 README 中明确：基础功能补齐阶段除特定要求外，后端写法与 UI 逻辑一律尽可能复刻 HMCL。
- [`a0ba971`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/a0ba971a1dfae7f3e4d00cf5e33ab755db94335a): 重写后续开发计划文档：只保留未实现功能、后续里程碑、验收标准与风险，删除已完成里程碑、历史实现说明与无效信息；同步更新 README 中的计划引用。

### CI

- [`332fcca`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/332fccadf5bf0b73ea6442394d11cdfef6fdc912): 新增开发约定静态检查脚本并在 CI 中执行（弹窗挂窗口级、页面样式禁用 fixed、背景不加模糊、顶栏实色、默认筛选正式版等），本地可用 `pnpm -C frontend run check:conventions` 运行。
- [`867c731`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/867c7312c3e66dce9468bb37882bf5c4f0e5542f): 接入 QuailEgg 版本管理与发布流程，新增 CI 与 Windows 绿色版发布工作流（产物 MCMiyin-Launcher-<version>-win64.zip）。

### Chores

- [`cfc2547`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/cfc2547e135883dadb5795a7899bb9b449e8a973): 全面审查源码注释、界面文案与文档：统一为书面语，移除变更历史叙述与无信息量注释，删除失效引用与过期说明，行为与接口不变。
- [`3cfd281`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/3cfd281129808cb1780e2ee6f351c2f3ffe5edf2): 启动器 exe 图标改用弥音头像，移除不再使用的旧 Q 版图标资产。
- [`8043d18`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/8043d18aef4457c3f08271e034837e1c0ba0e339): 整理 0.1.1 发布：完善 CI 自动构建与版本发布流程，按 HSCL 前端审查调整样式与交互，并验证 GitHub Releases 自动更新链路可用。

### Style

- [`72e5c93`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/72e5c931ccf528bc56590d442f55d16024e1bdae): 顶部工具栏改为不透明实色，取消半透明玻璃效果。
- [`1cc286a`](https://github.com/SuperQuail/MCMiyin-Launcher/commit/1cc286abc68bc25706aef9e8423f9ea48d85000a): 精简界面文案：删除无意义的统计数字与口语化解释，统一为简洁书面语。

**Full Changelog**: https://github.com/SuperQuail/MCMiyin-Launcher/compare/v0.1.0...v0.1.1
<!-- qegg:release:end -->
