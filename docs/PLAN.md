# 弥音版 Minecraft 启动器 · 实现规划

> 目标：用 **Go 后端 + React 前端**，按 HMCL 的功能与界面布局，结合 HSCL（SC2 弥音启动器）的控件层与弥音美术资产，实现本项目自己的 Minecraft 启动器，并带**启动器内自定义鼠标指针**。
>
> 状态：**基础功能补齐阶段**（M0 脚手架、M1 外壳、M2 配置/实例/账号、M3 多线程下载与原版安装、M4 启动（后端 + 接线 + 日志/崩溃窗口）已完成）。

**开发总约定（所有参与者必读，完整版见仓库根目录 `AGENTS.md`）**：当前处于基础功能补齐阶段，除「特定要求」外，所有后端实现与前端 UI 逻辑都必须尽可能复刻 HMCL。`reference/HMCL/` 为只读参考，实现前先查阅 HMCL 的写法；包结构、数据流、版本解析规则、筛选取值/默认值、页面结构、弹窗流程、中文文案都对齐 HMCL 的 `HMCLCore/`、`HMCL/` 与 `I18N_zh_Hans.properties`。HMCL 的 GPL 代码只按行为重写、不复制；JavaFX 控件用 HSCL React 控件层重绘。

特定要求优先于 HMCL 原行为，包括：Go + React/Wails、HSCL 控件与弥音美术、固定夜间调色与实色顶栏、背景不模糊、首页仅背景、方形头像、自定义指针、背景池、隐藏 `.miyin/` 设置、`.minecraft` 对齐 HMCL、远程更新对齐 HSCL 且默认只接收发行版、多线程下载器默认启用且可配置并支持自定义链接与暂停/恢复/重新下载、下载页版本默认筛选正式版、不使用 HMCL logo 与《星际争霸》素材、文案精简、QuailEgg 发布。

---

## 0. 参考资料与边界

| 资料 | 位置 | 用法 |
| --- | --- | --- |
| HMCL 源码（JavaFX / Java） | `reference/HMCL/`（浅克隆，`.gitignore` 已忽略） | **只读参考**：功能、界面布局、引擎行为 |
| HSCL 控件与资产 | `D:/Code/Rust/HSCL/`（位于本仓库外，只读引用） | **复用来源**：React 控件层、设计令牌、弥音立绘、自定义指针 |
| HMCL 静态美术 | `reference/HMCL/HMCL/src/main/resources/assets/img/` | **可用**：启动器图标、壁纸、模组加载器图标、装饰图 |

合规备注：HMCL 代码为 GPL-3.0-or-later，本项目**不复制其代码**，只按行为重新实现；HMCL 的静态美术资产沿用 HMCL 的许可，公开发布前需复核。

---

## 1. 可复用资产清单（HSCL）

### 1.1 控件层（`frontend/src/ui/`，React 18）

| 控件 | 文件 | 用途 |
| --- | --- | --- |
| `Button` | `Button.tsx` | primary / tonal / text / outline / danger，`loading` 显示加载态 |
| `Field` | `Field.tsx` + `field.css` | 表单一行（标签 + 控件 + 错误/提示） |
| `Checkbox` | `Checkbox.tsx` + `checkbox.css` | 开关/勾选 |
| `Choice` | `Choice.tsx` + `choice.css` | 单选段落按钮（原生 radio 无障碍） |
| `Disclosure` | `Disclosure.tsx` + `disclosure.css` | 折叠面板（原生 details） |
| `Progress` | `Progress.tsx` + `progress.css` | 进度条，支持不确定态、detail 文本 |
| `Select` | `Select.tsx` + `select.css` | 下拉选择 |
| `Sheet` | `Sheet.tsx` | 遮罩弹窗（title / body / actions，portal 到 `document.body`） |
| `Toast` | `Toast.tsx` + `toast.css` | 全局提示 |

配套样式：`styles/tokens.css`（设计令牌：弥音夜间调色、圆角、阴影、动效曲线）、`styles/base.css`（`.btn` / `.sheet` 等全局类）、`styles/glass.css`（液态玻璃层）、`ripple.css`。

外壳结构（参照实现，不整体搬入）：`AppShell.tsx`（顶栏 / 页签 / 窗口按钮 / 内容区 / 全局弹窗）、`TitleBar.tsx`、`Sidebar.tsx`、`LaunchPane.tsx`、`FloatingMenu.tsx`、`ErrorBoundary.tsx`。

### 1.2 弥音美术（`frontend/public/`）

| 文件 | 说明 | 用途 |
| --- | --- | --- |
| `miyin/wink.png`（680×680） | 眨眼比心立绘 | 首页 / 欢迎区看板娘 |
| `miyin/portrait.png`（560×560） | 特写立绘 | 关于页 / 账号页 |
| `miyin/cry.png`（400×400） | 哭脸 | 空状态、错误提示（崩溃窗口 / 无实例） |
| `miyin/avatar.png`（512×512） | 头像 | 左上角图标、默认用户头像、exe 与窗口图标 |
| `splash.mp4` | 开屏动画 | 启动闪屏（预留） |

### 1.3 自定义鼠标指针（`frontend/public/cursors/miyin/pointer/` + `frontend/src/api/customCursor.ts`）

- 17 个 32px PNG：`normal-select` `link` `text-select` `precision-select` `busy` `work` `help-select` `unavailable` `move` `alternate-select` `horizontal-resize` `vertical-resize` `diagonal-resize-1/2` `handwriting` `location-select` `person-select`。
- 机制：`customCursor.ts` 遍历样式表的 `CSSStyleRule`，把 `cursor: <关键字>` 替换为 `url("/cursors/miyin/pointer/xx.png") 5 5, <关键字>`；关闭时按记录的原始值还原。开关存 `localStorage`，默认开启。
- 接线：`main.tsx` 在首帧前调用 `applyInitialCursor()`；设置页提供「启动器内使用自定义鼠标指针」开关。所有可点击元素都需要带 `cursor` 的样式（原生按钮的 `cursor: pointer` 需要额外覆盖规则）。

### 1.4 HMCL 静态美术（`reference/HMCL/.../assets/img/` → `frontend/public/art/`）

- `icon.png / icon@2x / @4x / @8x`、`icon-title.png`、`icon-mac.png` → 应用图标底稿（实际使用弥音头像）
- `wallpapers/2015-06-22.jpg`、`2016-02-25.jpg`、`2021-08-26.jpg` → 背景池（`art/wallpapers/`）
- 模组加载器图标：`forge` `neoforge` `fabric` `legacyfabric` `quilt` `optifine` `cleanroom`（每套 @1x/@2x）→ 实例列表 / 安装向导里的加载器标识（`art/loaders/`）
- 装饰图：`chest` `command` `craft_table` `furnace` `grass` `unknown_pack` `unknown_server` → 下载页 / 实例页图标与占位图（`art/`）
- `nbt/` → NBT 查看器图标（若实现 NBT 页）

---

## 2. HMCL 代码阅读结论

HMCL 三个模块：`HMCL`（456 个 Java 文件，JavaFX + JFoenix UI）、`HMCLCore`（442 个 Java 文件，无 GUI 的领域核心）、`HMCLBoot`（引导）。

### 2.1 界面布局（按 HMCL 复刻）

- **自绘窗口装饰（Decorator）**：顶栏标题 + 返回/菜单按钮 + 窗口最小化/最大化/关闭；左侧导航栏（灰色底）；中间 `TransitionPane` 做页面切换动画；底部/右下角悬浮启动区。
- **首页 `RootPage` 左侧栏**（分类标题 + 条目）：
  - 账号：`AccountAdvancedListItem`（当前账号卡，点击进账号列表，右键弹快速切换菜单）
  - 实例：`GameAdvancedListItem`（当前实例卡，点击进实例设置，滚轮切换实例，右键弹实例菜单）
  - 实例管理 `GameListPage`
  - 下载 `DownloadPage`
  - 设置 `SettingsPage`（进入时先定位到「游戏设置」分区，再进启动器设置）
  - 联机 `TerracottaPage`（多人联机模组，可选）
  - 反馈/聊天（进设置页的反馈分区）
- **首页 `MainPage`**：右下角 `launchPane` = 大号启动按钮「启动游戏」（文字随实例状态变化：未选实例时显示「安装新游戏」等）+ 下拉菜单按钮（启动日志 / 其他操作），滚轮在实例间切换；顶部有更新气泡 / 公告卡片。
- **实例管理 `GameListPage`**：实例卡片列表（图标、名称、版本、加载器徽标、上次游玩时间），右键菜单（启动测试 / 生成启动脚本 / 重命名 / 复制 / 删除 / 补全资源 / 清理等），顶部「新建实例」「导入整合包」。
- **实例设置 `GameInstancePage`**：页签 — 游戏设置（独立设置）、安装器列表、模组、资源包、世界/存档、Schematics、截图、服务器；右上角菜单含重命名 / 复制 / 删除 / 清洗等。
- **下载 `DownloadPage`**：左侧分类导航
  - 游戏：游戏版本（原版 + 加载器筛选：Forge / NeoForge / Fabric / Quilt / LiteLoader / OptiFine / Cleanroom，可选加载器组合进入安装向导）、整合包（本地文件 / 远程列表）
  - 内容：模组、资源包、光影、世界（CurseForge / Modrinth 远程列表 + 下载到实例）
- **账号 `AccountListPage`**：微软登录（OAuth）、离线/经典账号、authlib-injector 外置登录服务器；账号编辑、皮肤设置（离线皮肤）。
- **设置 `SettingsPage`**：启动器设置（更新通道、语言、愚人节彩蛋开关、调试模式、打开/导出日志）、游戏设置（全局默认 + 按实例覆盖：Java 选择、内存、JVM 参数、MC 参数、窗口大小等）、个性化/主题、Java 管理（自动探测 + 下载安装）、关于/帮助/反馈、更新检查。
- **其它窗口**：日志窗口 `LogWindow`、崩溃窗口 `GameCrashWindow`（读取 crash-report 给出分析）、NBT 编辑器页、任务管理页。

### 2.2 核心能力（HMCLCore → Go 侧职责）

| 领域 | HMCL 位置 | 本项目职责 |
| --- | --- | --- |
| 版本清单 | `download/game/`、`download/ComponentRemoteVersion` | 拉取 Mojang `version_manifest_v2.json`，支持 BMCLAPI 等镜像源切换 |
| 实例与版本 JSON | `game/GameInstance`、`GameInstancePatch`、`Library`、`CompatibilityRule`、`Arguments`、`RuledArgument`、`ExtractRules`、`AssetIndex`、`DownloadInfo` | 解析 version JSON / 继承（inheritsFrom）/ 补丁；库的 OS 规则、natives 分类与解压、资源索引与对象校验（SHA1） |
| 启动 | `launch/DefaultLauncher` | 拼 classpath、主类、JVM 参数与游戏参数，替换 `${}` 占位符（classpath、natives_directory、auth_player_name、auth_uuid、auth_access_token、version_name、game_directory、assets_root、assets_index_name、launcher_name/version 等）；启动进程、继承 IO、日志重定向、退出等待 |
| Java | `java/`、JavaManagementPage | 扫描系统 Java、解析版本与厂商；自动/手动选择；可选从 Adoptium 下载 JRE |
| 加载器安装 | `download/forge|neoforge|fabric|quilt|liteloader|optifine|cleanroom` | 安装 Forge / NeoForge（含安装器 jar 运行）、Fabric / Quilt / LegacyFabric（profile JSON）、OptiFine 等 |
| 账号 | `auth/` | 离线账号 UUID = MD5("OfflinePlayer:"+name)（RFC 4122 v3 格式）；微软 OAuth（device code / 回调）+ access_token 刷新；authlib-injector 下载与 `-javaagent` 注入 |
| 整合包 | `modpack/{modrinth,curse,mcbbs,multimc,server}` | 导入导出（`.mrpack`、CurseForge zip、MultiMC 实例、`ModpackManifest`），安装任务流水线 |
| 模组/资源包/世界管理 | `instances/*Page`、addon 包 | 扫描实例目录 mods / resourcepacks / saves / servers.dat / screenshots，启用禁用、删除、打开目录 |
| 状态与配置 | `setting/` | 启动器配置（仓库路径、选中实例、主题、语言、指针开关…）JSON 持久化 |

---

## 3. 技术选型

| 层 | 选择 | 理由 |
| --- | --- | --- |
| 桌面壳 + 后端 | **Go + Wails v2**（Windows WebView2） | 与 HSCL 的 Tauri 形态对应；Go 承担业务逻辑，Wails 提供窗口/绑定/事件/资产打包；单 exe 分发 |
| 前端 | **React 18 + TypeScript + Vite** | 与 HSCL 控件层同构，可复用 `react/ui` 与 `tokens.css` |
| 状态 | 轻量自写 Context/Hooks（沿用 HSCL `AppState` 风格） | 不引入重依赖 |
| 配置 | JSON（隐藏目录 `.miyin/`，与 `.minecraft/` 同级） | 与 HMCL 类似，便携 |
| 工具链 | Go 1.27、Node 24、pnpm 11；Wails CLI 需自行安装（`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.4`） | — |

### 3.1 目录结构

```text
MinecraftMiYinLauncher/
├─ .gitignore
├─ reference/HMCL/            # 只读参考，已忽略
├─ docs/PLAN.md               # 实现规划
├─ docs/INSTALL.md            # 原版安装系统设计
├─ docs/LAUNCH.md             # 启动系统设计
├─ main.go                    # Wails 入口
├─ app.go                     # 绑定层：把 internal/* 暴露给前端
├─ wails.json
├─ go.mod
├─ internal/
│   ├─ config/                # 启动器配置、路径、主题、指针开关
│   ├─ game/                  # 实例、版本 JSON、继承/补丁、库与 OS 规则、资源索引
│   ├─ download/              # 多线程分片下载引擎、断点续传、重试、sha1 校验
│   ├─ install/               # 原版安装流水线（清单、版本 JSON、库、natives、资源）
│   ├─ launch/                # 启动参数装配、占位符、进程管理、日志流、崩溃分析
│   ├─ java/                  # Java 探测、版本解析
│   ├─ auth/                  # 离线账号（M5 起加微软 OAuth / authlib-injector）
│   ├─ update/                # 启动器自更新
│   └─ version/               # 启动器版本号
├─ frontend/
│   ├─ index.html
│   ├─ src/
│   │   ├─ main.tsx
│   │   ├─ api/               # bridge（Wails 调用封装）+ demo 演示后端 + types
│   │   ├─ ui/                # 控件层 + 样式
│   │   ├─ styles/            # tokens.css / base.css / glass.css / ripple.css
│   │   ├─ app/               # AppShell / TitleBar / Sidebar / LaunchPane / FloatingMenu / ErrorBoundary
│   │   ├─ state/             # 账号、实例、下载、设置等 hooks
│   │   └─ views/             # home / instances / instance / download / accounts / settings / launch
│   └─ public/
│       ├─ miyin/             # wink / portrait / cry / avatar
│       ├─ cursors/miyin/pointer/
│       ├─ backgrounds/       # 弥音插画 3 张 + 忘却的旋律 4 张
│       ├─ splash.mp4
│       └─ art/               # HMCL 静态美术（wallpapers、loaders、装饰图）
└─ build/                     # 图标与打包资源
```

待补的包（M5）：`internal/modloader/`、`internal/modpack/`、`internal/addon/`。

---

## 4. 实施步骤（里程碑）

### M0 · 脚手架与资产搬运
> 状态：**已完成**。

1. 初始化 Go module + Wails v2 项目（`wails init -n MinecraftMiYinLauncher -t react-ts` 或手工搭建）。
2. 新建 `frontend/`，复用 HSCL 的 `react/ui/*`、`styles/tokens.css`、`styles/base.css`、`ripple.css`、`api/customCursor.ts`、`customCursor.test.ts`。
3. 复制弥音资产：`miyin/*.png`、`cursors/miyin/pointer/*.png`、`splash.mp4`；按需从 `reference/HMCL/.../assets/img/` 复制壁纸、加载器图标、装饰图到 `frontend/public/art/`。
4. `main.tsx` 首帧前调用 `applyInitialCursor()`，`AppShell` 骨架 + 演示数据模式（不依赖 Go 也可在浏览器 `pnpm dev` 预览界面）。
- **验收**：`pnpm dev` 可见带弥音背景/立绘/自定义指针的启动器外壳；`wails dev` 能启动窗口。

### M1 · 外壳与导航（复刻 HMCL 布局）
> 状态：**已完成**。

1. 自绘标题栏（标题图标 + 标题 + 最小化/最大化/关闭，支持拖动、双击最大化、边缘缩放）。
2. 左侧导航栏（分类：账号 / 实例 / 设置），条目：账号卡、当前实例卡、实例管理、下载、启动器设置（→ 联机可选）。
3. 中央页面切换（淡入/滑动过渡），右下角悬浮 `launchPane`（大启动按钮 + 下拉菜单，滚轮切换实例）。
4. 主题：固定夜间调色（`data-theme`），持久化；toast / sheet / 右键菜单基础件。
5. 设置页加「启动器内使用自定义鼠标指针」开关（默认开启），联动 `customCursor.ts`。
- **验收**：界面结构与 HMCL 首页一致；所有可点击控件显示弥音指针，关闭开关后恢复系统指针。

### M2 · 配置、实例与账号（无网络也能用）
> 状态：**已完成**。

1. `internal/config`：启动器配置文件（游戏目录、Java 路径、全局内存/JVM 参数、主题、语言、指针开关、镜像源）。
2. `internal/game`：扫描 `versions/` 目录下每个版本文件夹（`<id>.json` + `<id>.jar`），生成实例列表；实例元数据（最后游玩、图标、加载器识别）；支持重命名 / 复制 / 删除 / 打开目录。
3. 实例管理页 + 实例设置页页签骨架（模组 / 资源包 / 存档 / 服务器 / 截图 扫描，mods 启用禁用即改后缀）。
4. `internal/auth`：离线账号（UUID v3 / MD5 规则）创建、切换、编辑、删除；账号列表页。
5. 游戏设置页：Java 选择（先手动 + 系统扫描）、内存滑块、JVM 参数、窗口大小。
- **验收**：可新建离线账号、管理实例列表、切换主题与指针，重启后配置保留。

### M3 · 下载与安装引擎
> 状态：**已完成**。

1. `internal/download`：HTTP 客户端（重试、断点、进度事件）、镜像源（官方 / BMCLAPI）、并发下载队列、SHA1 校验、缓存。
2. 版本清单拉取与缓存；版本列表（正式版/快照/远古版 + 过滤）。
3. 原版安装流水线：版本 JSON → 客户端 jar → 库（含 OS/arch 规则）→ 资源索引 → 资源对象（按需/全部）→ natives 解压。
4. 下载任务中心：进度条（`Progress`）、详情、取消、失败重试；任务日志。
5. 安装向导（新建实例）：选择版本 → 实例名 → 确认 → 安装完成。
- **验收**：可下载并安装一个原版版本（如 1.20.1），目录结构与官方启动器兼容。

### M4 · 启动
> 状态：**已完成**（`internal/java`、`internal/launch` + 前端接线 + 日志窗口 / 崩溃窗口；事件契约见 `docs/LAUNCH.md` §7；已真机验证 1.7.10 离线启动进入游戏）。

1. ✅ `internal/java`：Windows 注册表（`reg query`，只用标准库）与常见路径扫描 Java，解析版本与架构（release 文件 → `java -version`），按游戏要求的 Java 主版本选择（精确匹配、多版本取最高、自定义路径优先且不静默替换）。
2. ✅ `internal/launch`：
   - ✅ 合并 `inheritsFrom` 链（深度上限 16，环形/缺失报错），产出 classpath（去重、规则过滤、纯 natives 库剔除）；
   - ✅ natives 目录解压（清空重建，旧式 `natives` 映射 + 现代 `:natives-windows`，**按主机架构过滤**）、`java.library.path`；
   - ✅ 占位符替换（含 `${classpath_separator}`、特性开关、测试模式 `--demo`、未识别占位符保持原样）；
   - ✅ JVM 参数 / 游戏参数 / 内存参数装配（legacy `minecraftArguments` 与现代 `arguments`，`-cp` 不重复）；
   - ✅ 启动进程（Windows 隐藏控制台窗口）、stdout/stderr 合并成逐行日志、退出码处理；
   - ✅ 崩溃分析：找本次新生成的 `crash-reports/*.txt` 并按 7 类线索给出中文原因（`launch:done.reason`）；
   - ✅ `GenerateScript` 生成 `.bat`（UTF-8 + `chcp 65001`，参数按 cmd 规则加引号）。
3. ✅ 后端：日志环形缓冲（每实例 5000 行，`GetLaunchLog` 补齐早期日志）+ 启动前校验（`*MissingFilesError`，报缺失数量并提示重新安装）；✅ 前端：日志窗口（实时 tail）与崩溃窗口（配 `miyin/cry.png`）。
- **验收**：离线账号下可装配并启动原版（真机验证 1.7.10 离线启动进入游戏；目录不完整时如实报缺失文件）；日志与崩溃提示的界面按 `docs/LAUNCH.md` §7 的事件契约接入。

### M5 · 加载器、账号与内容管理
> 状态：**下一步**。

1. `internal/modloader`：Fabric / Quilt / LegacyFabric（profile JSON 生成）、Forge / NeoForge（下载安装器并执行 `--installClient` 流程）、OptiFine；安装向导中可选加载器与版本。
2. 微软账号登录（OAuth 设备码或本地回调）、token 刷新；authlib-injector 外置登录（下载注入器 + 服务器管理）。
3. 整合包：`.mrpack`（Modrinth）、CurseForge zip、MultiMC 实例导入；导出整合包（含 mods / 配置）。
4. 远程内容浏览器（模组 / 资源包 / 光影 / 世界）：Modrinth 与 CurseForge API，搜索、筛选、安装到指定实例。
5. 实例设置里的安装器列表（可删加载器）、世界备份可选。
- **验收**：可安装 Fabric/Forge 实例、使用微软账号登录、导入一个 mrpack 整合包并启动。

### M6 · 完善与发布
> 状态：**进行中**（更新引擎与 QuailEgg 发布流水线已就位）。

1. 更新检查与自更新（按通道）、公告卡片。
2. Java 自动下载安装（Adoptium API）。
3. 主题包 / 个性化（背景图选择：弥音插画、HMCL 壁纸、忘却的旋律、自定义图片）、语言（中英）。
4. NBT 查看、世界备份、Terracotta 联机等按优先级排序（可后置）。
5. 打包：应用图标（弥音）、单 exe 绿色版、版本信息、测试与文档。
- **验收**：发布包可在干净的 Windows 10/11 上运行。

---

## 5. 需求-功能对照（优先级）

| 优先级 | 功能 |
| --- | --- |
| **P0** | 窗口外壳与导航、账号（离线）、实例管理（增删改查/复制/打开目录）、版本下载与原版安装、Java 探测、启动与日志、设置（游戏/启动器）、主题（固定夜间调色）、自定义指针 |
| **P1** | 微软登录、Fabric/Forge/NeoForge/Quilt 安装、模组/资源包/存档/服务器/截图管理、整合包导入、Java 自动下载、崩溃窗口与崩溃分析、更新检查 |
| **P2** | 远程内容浏览（Modrinth/CurseForge）、整合包导出、authlib-injector 外置登录、OptiFine、NBT 编辑、世界备份、Terracotta 联机、主题包 |

---

## 6. 自定义指针规格

- 资源：`frontend/public/cursors/miyin/pointer/*.png`（32×32，热点 5,5）。
- 逻辑：`customCursor.ts`（`applyInitialCursor` / `setCustomCursorEnabled` / `isCustomCursorEnabled`），对 CSS 规则逐条改写，保留原关键字作回退。
- 覆盖映射：default/pointer/text/crosshair/wait/progress/help/not-allowed/move/grab/alias/copy/col-resize/ew-resize/row-resize/ns-resize/nwse-resize/nesw-resize → 对应图片。
- 补充：窗口原生按钮区域（标题栏）也需要 `cursor: pointer`；指针只在 WebView 内容区生效，窗口边框由系统接管。
- 设置项：设置页「外观」分区一个开关，默认开启；变更即时生效，不重启。

---

## 7. 已定默认值

1. **桌面壳**：Wails v2。
2. **发布形态**：单 exe 便携版；启动器配置放同级隐藏目录 `.miyin/`，游戏目录为同级 `.minecraft/`。
3. **账号范围**：P0 只做离线账号，微软登录放 M5。
4. **Terracotta 联机 / NBT 编辑 / 世界备份**：降级到 P2。

---

## 8. 风险点

- **启动兼容性**：Forge/NeoForge 安装器需要调用 Java 运行安装器 jar；部分旧版本参数语法（`minecraftArguments` vs `arguments`）与规则（features、os）需完整实现。
- **下载稳定性**：国内网络需支持 BMCLAPI 镜像；并发/限速/校验失败重试。
- **镜像源与 API 变更**：Modrinth/CurseForge API Key、微软 OAuth 客户端 ID 需自行申请。
- **WebView2 依赖**：Win10 需 Edge WebView2 Runtime（HSCL 已有静态占位提示可复用）。
- **资源许可**：HMCL 美术为 HMCL 项目资产、HSCL 弥音立绘由项目作者提供，发布前复核。
