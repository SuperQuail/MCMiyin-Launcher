# MCMiyin Launcher · Minecraft 弥音启动器

**Go + React / Wails v2** 实现的 Minecraft 启动器：功能与界面布局按 HMCL 复刻，控件层与弥音美术资产沿用 HSCL（SC2 弥音启动器）。

---

## 当前状态

后续计划与待实现功能见 [docs/PLAN.md](docs/PLAN.md)：

| 里程碑 | 内容 | 状态 |
| --- | --- | --- |
| M5 | 加载器、微软账号与内容管理 | 已完成 |
| M6 | 启动调优、Java 自动下载与管理、中英文切换、NBT 编辑、下载对齐、跨平台构建 | 主要功能已完成（剩余项见 PLAN） |

当前代码包含：**更新引擎**（`internal/update`）、**配置与实例管理**（`internal/config`、`internal/game`、`internal/instance`）、**账号**（离线、微软、外置登录，`internal/auth`）、**多线程下载器与原版安装**（`internal/download`、`internal/install`）、**加载器安装**（`internal/modloader`）、**整合包**（`internal/modpack`）、**远程内容浏览**（`internal/content`）、**Java 管理**（`internal/java`）、**NBT 读写**（`internal/nbt`）、**启动**（`internal/launch`）、**前端外壳与中英文界面**（`frontend/`）、**QuailEgg 版本管理与 CI / 发布流水线**（`.quailegg.toml`、`.changes/`、`.github/workflows/`）。

支持 Windows、Linux 与 macOS：本地构建当前平台，Linux / macOS 的发布包由 GitHub Actions 原生 runner 构建（见 [docs/BUILD.md](docs/BUILD.md)）。

> 后续计划见 [docs/PLAN.md](docs/PLAN.md)，包含待实现功能、验收标准与风险。
>
> **开发约定见 [AGENTS.md](AGENTS.md)**：当前处于基础功能补齐阶段，除本项目特定要求外，后端写法与 UI 逻辑都必须尽可能复刻 HMCL。

## 界面与背景

- 界面按 HMCL 的布局与观感复刻：自定义标题栏、左侧半透明导航栏、内容面板与右下角启动区，高透明液态玻璃、弱边框、方形账号头像。
- 只保留夜间调色（不做日 / 夜模式切换），控件层沿用 HSCL 的弥音控件。
- 启动器内鼠标指针使用弥音指针（默认开启，设置中可关闭）；不使用 HMCL logo 与《星际争霸》素材。
- **随机背景池**（默认 `random`）：3 张弥音插画 + 3 张 HMCL 壁纸 + 4 张「忘却的旋律」启动器背景，共 10 张，每次启动随机一张，设置中可「换一张」；也可固定某一张、选弥音渐变，或选择**自定义背景图片**（复制到 `.miyin/backgrounds/`）。

## 数据目录（对齐 HMCL）

- 游戏目录默认是启动器同级的 `.minecraft/`（`versions/`、`libraries/`、`assets/` 等结构与 HMCL 一致），可在设置中修改；默认目录以相对值保存，复制启动器到新位置后仍会读取新目录下的 `.minecraft/`。
- 启动器设置存放在同级隐藏文件夹 `.miyin/`（Windows 带隐藏属性），全部用 JSON 保存：`settings.json`、`accounts.json`，自定义背景在 `.miyin/backgrounds/`。

## 远程更新

启动器自带更新检查，数据源是本仓库的 GitHub Releases：

- 仓库：`SuperQuail/MCMiyin-Launcher`
- 选择规则：读取 Releases 列表，**按解析出的版本号取最大值**（不按发布时间）
- **默认只接收正式版**：`prerelease` 版本不参与选择；如需预发行版本，可在设置中勾选「接收预发行版本」，此后 `-alpha` / `-beta` / `-rc` 也参与选择
- 网络：支持 GitHub 镜像加速前缀，并自动探测可用代理；下载采用并发竞速，单连接速度偏低时自动切换线路
- 完整性：下载完成后做 **sha256 校验**，校验失败则拒绝安装（`UpdateCheck` 的错误只影响提示，不影响启动器本身）
- 安装：解开 zip 取 `MCMiyin-Launcher.exe`，由生成的 **`.cmd` 脚本在进程退出后替换自身**，重启后生效

## 从源码构建

需要：**Go 1.27**、**Node 24**、**pnpm 11**、**Wails v2 CLI**（`github.com/wailsapp/wails/v2/cmd/wails@v2.17.4`）。各平台依赖、命令与发布产物见 [docs/BUILD.md](docs/BUILD.md)。

```bash
# 1. 前端产物（main.go 里是 //go:embed all:frontend/dist，必须先构建出来）
pnpm -C frontend install
pnpm -C frontend build

# 2. 桌面壳（产物在 build/bin/MCMiyin-Launcher.exe）
wails build
```

只运行测试：

```bash
go test ./internal/...            # 后端（根包 main.go 需要 Wails 与前端产物，不在其中）
pnpm -C frontend test             # 前端（vitest）
```

开发模式：`wails dev` 启动带热更新的窗口；`pnpm -C frontend dev` 在浏览器中独立预览界面（使用演示数据，不依赖 Go）。

## 目录结构

```text
MinecraftMiYinLauncher/
├─ .github/workflows/
│  ├─ ci.yml                 # push/PR 到 main：多平台后端测试、前端构建测试、Windows / Linux / macOS 完整构建
│  ├─ qegg-release.yml       # QuailEgg 发布流水线：plan / build-windows / build-linux / build-linux-legacy / build-macos / version / publish
│  ├─ qegg-pr.yml            # PR 上执行 qegg check 与发布计划预览
│  ├─ qegg-pr-comment.yml    # 把发布计划回写到 PR 评论
│  └─ qegg-status.yml        # 手动查看 QuailEgg 状态
├─ .quailegg.toml            # QuailEgg 版本与发布配置（Windows / Linux / macOS 构建步骤）
├─ .changes/                 # 变更记录（每条用户可见改动一个 md）
├─ AGENTS.md                 # 开发约定（复刻 HMCL 总约定 + 项目特定要求）
├─ docs/PLAN.md              # 后续开发计划（待实现功能、验收标准、风险）
├─ docs/INSTALL.md           # 原版安装系统设计（internal/install）
├─ docs/LAUNCH.md            # 启动系统设计（internal/java + internal/launch）
├─ docs/ALIGNMENT.md         # 与 HMCL 的对齐检查（已补齐的缺漏与保留差异）
├─ docs/M5.md                # M5 契约（加载器、实例、账号、整合包、远程内容）
├─ docs/M6.md                # M6 契约（下载对齐、Java 管理与 NBT）
├─ docs/BUILD.md             # 各平台构建与发布说明
├─ main.go                   # Wails 入口
├─ app.go                    # 绑定层：把 internal/* 暴露给前端
├─ app_m6.go                 # M6 绑定：Java 管理、NBT、下载缓存接线
├─ wails.json                # Wails 配置（产物名 MCMiyin-Launcher）
├─ go.mod
├─ internal/
│  ├─ version/               # 启动器版本号（发布时由 ldflags 注入）
│  ├─ update/                # 自更新：版本比较、镜像、并发下载、sha256、替换脚本
│  ├─ config/                # 启动器配置、路径、主题、指针开关
│  ├─ game/                  # 实例、版本 JSON、库与资源索引
│  ├─ auth/                  # 账号：离线 / 微软 OAuth / authlib-injector 外置登录
│  ├─ download/              # 多线程分片下载引擎（断点续传、重试、sha1 校验）
│  ├─ install/               # 安装流水线（原版、加载器、文件补全）
│  ├─ modloader/             # 加载器元数据（Fabric/Quilt/LegacyFabric/Forge/NeoForge）
│  ├─ instance/              # 实例操作、独立设置、世界备份、内容扫描与 NBT 读取
│  ├─ modpack/               # 整合包导入导出与更新（mrpack / CurseForge / MultiMC）
│  ├─ content/               # 远程内容浏览（Modrinth / CurseForge）
│  ├─ java/                  # Java 探测、Adoptium 下载与管理
│  ├─ nbt/                   # NBT 读写
│  └─ launch/                # 启动装配（调优参数、快速进入）、进程与日志、崩溃分析、启动脚本
├─ frontend/                 # React 18 + TypeScript + Vite
│  ├─ src/                   # api / ui 控件层 / styles / app 外壳 / state / views
│  └─ public/                # 弥音立绘、自定义指针、背景池（backgrounds/）与开屏动画
└─ reference/                # 本地 HMCL 只读参考，已 .gitignore，不入库
```

## 发布方式（QuailEgg）

版本管理与发布使用 [QuailEgg](https://github.com/SuperQuail/QuailEgg)，与 HSCL 同一套流程：

1. 每个用户可见的改动在 `.changes/` 里放一条记录（`qegg commit` 可自动生成）；`frontend`（npm）与 Go 模块共用同一版本号（`version_scope = "shared"`），标签为 `vX.Y.Z`。
2. 合入 `main` 后，`qegg-release.yml` 先执行 `plan`：有待发布记录时自动准备版本并开一个发布 PR（`chore(release): vX.Y.Z`）。
3. 合并发布 PR 后，`publish` 阶段在 Windows、Linux（WebKit2GTK 4.1 / 4.0 两个构建任务）与 macOS 的原生 runner 上构建并创建 GitHub Release，上传 `MCMiyin-Launcher-<version>-win64.zip`、`MCMiyin-Launcher-<version>-linux-x64.tar.gz`、`MCMiyin-Launcher-<version>-linux-x64-legacy.tar.gz` 与 `MCMiyin-Launcher-<version>-macos-universal.zip`。预发行用 `qegg pre` 进入 alpha / beta / rc 通道，对应 tag 带后缀并标记为 prerelease，而启动器默认只接收正式版。

本地常用命令（qegg ≥ 0.15.0）：

```bash
qegg check          # 校验配置与变更记录
qegg plan           # 预览下一版本
qegg commit -m "feat: ..." --body "..."   # 写变更记录并提交
qegg status         # 查看发布状态
```

- 版本号写回 `frontend/package.json`；构建时再用 `-ldflags` 注入 `internal/version.Version`（Go 模块的版本来自标签，由 QuailEgg 在发布阶段打 tag）
- 资产名**严格**为 `MCMiyin-Launcher-<version>-win64.zip`（zip 根目录即 `MCMiyin-Launcher.exe`），启动器更新器按 `-win64.zip` / `.zip` 匹配资产，改名会导致旧版本无法接收更新
- Linux 分两个包：`MCMiyin-Launcher-<version>-linux-x64.tar.gz` 使用 WebKit2GTK 4.1（Arch、Ubuntu 22.04+、Debian 12+ 等），`MCMiyin-Launcher-<version>-linux-x64-legacy.tar.gz` 使用 WebKit2GTK 4.0（Ubuntu 20.04、Debian 11、RHEL 8/9 等旧系统）

日常提交由 `.github/workflows/ci.yml` 校验：`backend`（ubuntu/windows/macos 矩阵，`go vet` + `go test ./internal/...`）、`frontend`（`pnpm install/build/test`）、`build`（Windows 完整 `wails build`）、`build-linux`（WebKit2GTK 4.1 / 4.0 两种 ABI 分别构建并校验链接库）与 `build-macos`。

## 授权说明

- **代码**：MIT
- `reference/` 是本地 HMCL 源码副本，只读参考，**不入库**
- 弥音立绘由项目作者提供
- 界面不使用 HMCL 的 logo，也不使用《星际争霸》素材（HSCL 的 SC2 背景不纳入本项目）
- HMCL 的静态美术（壁纸、加载器图标、装饰图）遵循 HMCL 项目的许可，公开发布前需复核
- 「忘却的旋律」启动器背景图取自 [The-Melody-of-Oblivion-Remake](https://github.com/leiming2333/The-Melody-of-Oblivion-Remake) 仓库（GPL-3.0 项目），公开发布前需复核素材权利
