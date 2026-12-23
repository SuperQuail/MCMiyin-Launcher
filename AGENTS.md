# 开发约定（所有参与者必读）

本项目是 **Go 后端 + React 前端（Wails v2）** 的 Minecraft 启动器，目标是按 **HMCL** 的功能、界面布局、后端写法与 UI 逻辑实现「弥音版启动器」。

## 总约定（最高优先级）

**当前处于「基础功能补齐阶段」。**

除下面「特定要求」清单里的条目外，**所有后端实现与前端 UI 逻辑都必须尽可能复刻 HMCL**：

- **先查后写**：实现前先查阅 `reference/HMCL/`（`HMCLCore/` 为后端、`HMCL/` 为 UI 与 `ui/download` 等页面、`assets/lang/I18N_zh_Hans.properties` 为文案），按 HMCL 的结构、流程、判定规则、常量、默认值、交互与排版实现，不自行发明替代方案。
- **后端写法复刻**：包/模块划分、数据流、阶段划分、版本解析规则（rules、natives、资源索引、继承链、加载器补丁等）、错误处理与提示语义都对齐 HMCL 对应类。
- **UI 逻辑复刻**：页面结构、控件层级、筛选/排序/默认值、加载与空/错状态、弹窗流程、文案用词都对齐 HMCL（中文文案取 `I18N_zh_Hans.properties`）。
- **HMCL 的 GPL 代码不复制**，只按行为重写；JavaFX 控件用本项目的 HSCL React 控件层重绘，观感仍复刻 HMCL。
- HMCL 的行为与特定要求冲突时，**以特定要求为准**，其余仍按 HMCL 实现。

## 特定要求（覆盖 HMCL 行为）

### 平台与技术
- 后端 Go（Wails v2），前端 React 18 + TypeScript + Vite + pnpm。
- 前端控件层与弥音美术资产复用 HSCL（`D:/Code/Rust/HSCL/`）；只用弥音控件；内容面板 UI 尽可能复刻 HMCL。
- **不使用** HMCL 的 logo，也**不使用**《星际争霸》素材；HMCL 静态美术（壁纸、加载器图标、装饰图）可用，发布前复核许可。
- 版本管理使用 **QuailEgg**（`.quailegg.toml`，Go 与 npm 共用版本，标签 `vX.Y.Z`）；每条用户可见改动在 `.changes/` 留一条记录；发布流程见 README。
- 所有工作提交到 `main`（无特性分支）；可使用子代理并行开发。
- 编译产物放 `dist/MCMiyin-Launcher.exe`（`dist/` 已 gitignore，供本地测试）。

### 界面与美术
- 只做夜间调色，不做日/夜模式切换；顶部工具栏为不透明**实色**，不做半透明玻璃。
- 主内容面板保持 HMCL 的高透明液态玻璃、弱边框；背景图片**不加模糊**，保持清晰。
- 首页只显示背景壁纸，不放其他内容。
- 账号头像是**方形**；左上角与默认用户头像用弥音头像；左下角不显示启动器 logo；exe / 窗口图标同一张头像。
- 背景池：3 张弥音插画 + HMCL 原版壁纸 + 忘却的旋律壁纸，默认随机；允许固定某张与自定义背景（复制到数据目录）。
- 启动器内鼠标指针使用弥音指针，默认开启，设置中可关闭。
- 界面文案只保留必要信息：删除无意义的统计数字与解释性文字，统一使用书面语。
- **全局 CSS 类名必须带模块前缀**：全局样式没有作用域，严禁使用 `.inst`、`.list`、`.item`、`.head` 这类通用短类名；新组件的类名统一用模块前缀（如 `install-progress__*`、`install-stage*`、`dl-*`）。
- **面板/弹窗保持固定长方形**：内容多时用内部滚动条（`overflow-y: auto` + `min-height: 0`），不把面板或页面无限撑大；安装进度弹窗为固定尺寸矩形（对齐 HMCL `TaskDialogPane`）。悬停态仅做轻微提亮，避免整块刷白或高亮。
- **弹窗/提示层级约定**：Sheet 弹窗等浮层必须相对整个启动器窗口（或当前全局页面）居中/定位，统一用 `Sheet` 组件（portal 到 `document.body` + `position: fixed`），**禁止**把弹窗放进任何会滚动的页面容器，也不得让页面容器的 `transform`/动画影响弹窗定位（否则长列表页中的弹窗会偏移到页面中部，滚动后不可见）。新增浮层一律复用 `Sheet` / `Toast` 组件。
- 更新按钮放顶部工具栏右上角，有更新时显示，启动时检测到更新自动弹出一次。
- 「新建/安装」相关界面流程（版本选择、筛选、命名、进度、完成提示）按 HMCL 的向导逻辑实现。
- 下载页版本列表默认筛选「正式版」（`settings.download.game_filter` 持久化），其余文案与交互对齐 HMCL `VersionsPage`。

### 数据与配置
- 文件数据结构对齐 HMCL，游戏目录默认是启动器同级 `.minecraft/`（可在设置里改）。
- 启动器设置存放在隐藏目录 `.miyin/`，JSON 存储：`settings.json`、`accounts.json`，自定义背景在 `.miyin/backgrounds/`；多线程下载配置也在 `settings.json`（`download` 段）。
- 远程更新逻辑对齐 HSCL 的 `internal/update`：数据源 GitHub Releases，**默认只接受发行版**（`prerelease` 不参与选择，可在设置开启）；下载 sha256 校验，`.cmd` 脚本自替换；资产名固定 `MCMiyin-Launcher-<version>-win64.zip`。

### 多线程下载器（特定功能）
- 内置多线程分片下载器**默认启用**；设置里可配置线程数、分片大小、重试次数。
- 允许用内置下载器下载**自定义链接**（选保存路径），任务列表支持暂停（中断）/ 继续（断点续传）/ 重新下载 / 取消 / 移除。
- 不引入冷门或不可靠的小众库（例如 star 极少的库）；没有合适的成熟库时自行实现，只用标准库。
- 原版安装流水线复用该下载器（`internal/download.Manager` 实现 `install.Fetcher`）。

## 与 HMCL 的差异边界（已确认取舍）

- HMCL 的界面由 JavaFX 实现；本项目用 React 控件层重写，布局、流程与文案结构仍与 HMCL 一致。
- HMCL 需要登录或远端仓库的功能若依赖受限 API（如 CurseForge key），按 HMCL 的行为设计，实现可选用公开接口；优先保证行为一致。
- 本项目独有：旧版/弥音主题、自定义指针、自定义背景、多线程下载器的自定义链接与配置、QuailEgg 发布流。

## 常用命令

```bash
go test ./internal/...              # 后端测试
go vet ./...
pnpm -C frontend test               # 前端测试（vitest）
node scripts/check-conventions.mjs  # 开发约定静态检查（CI 的 conventions job 也执行这个）
pnpm -C frontend build              # 前端产物（main.go embed 需要）
# 构建 exe（产物 build/bin/MCMiyin-Launcher.exe，复制到 dist/）
wails build -clean -skipbindings -platform windows/amd64 \
  -ldflags "-s -w -X github.com/SuperQuail/MCMiyin-Launcher/internal/version.Version=0.1.0"
```

本地构建后需删除 `frontend/wailsjs/`（gitignored，`wails build` 会重新生成）。

## 当前进度

- 已完成：M1 外壳与导航、M2 配置/实例/离线账号、M3 多线程下载器与原版安装、M4 启动（Java 探测、参数装配、日志与崩溃窗口，已真机验证）。
- 下一步：M5 加载器、微软账号、整合包与内容源；M6 收尾（Java 自动下载、主题包、打包与文档）。
