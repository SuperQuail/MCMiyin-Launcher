# MCMiyin Launcher · Minecraft 弥音启动器

用 **Go + React / Wails v2** 写的 Minecraft 启动器：按 HMCL 的功能与界面布局复刻，控件层与弥音美术资产沿用 HSCL（SC2 弥音启动器）。

---

## 当前状态

第一批开发进行中（见 [docs/PLAN.md](docs/PLAN.md) 的 M0–M6 里程碑）：

| 里程碑 | 内容 | 状态 |
| --- | --- | --- |
| M0 | 脚手架与资产搬运 | 已完成 |
| M1 | 外壳与导航（复刻 HMCL 布局） | 已完成 |
| M2 | 配置、实例与账号（离线可用） | 已完成 |
| M3 | 下载与安装引擎（多线程下载器、原版安装、下载页版本列表） | 已完成 |
| M4 | 启动（Java 探测、参数拼接、日志与崩溃窗口） | 下一步 |
| M5 | 加载器、微软账号与内容管理 | 待开始 |
| M6 | 完善与发布（自更新、打包、文档） | 进行中 |

第一批已交付：**更新引擎**（`internal/update`）、**配置 / 实例 / 离线账号**（`internal/config`、`internal/game`、`internal/auth`）、**前端外壳**（`frontend/`）、**QuailEgg 版本管理与 CI / 发布流水线**（`.quailegg.toml`、`.changes/`、`.github/workflows/`）。

> 规划文档见 [docs/PLAN.md](docs/PLAN.md)，功能优先级与验收标准都在里面。
>
> **开发约定见 [AGENTS.md](AGENTS.md)**：目前处于基础功能补齐阶段，除本项目特定要求外，后端写法与 UI 逻辑都必须尽可能复刻 HMCL。

## 界面与背景

- 界面按 HMCL 的布局与观感复刻：自定义标题栏、左侧半透明导航栏、内容面板与右下角启动区，高透明液态玻璃、弱边框、方形账号头像。
- 只保留夜间调色（不做日 / 夜模式切换），控件层沿用 HSCL 的弥音控件。
- 启动器内鼠标指针使用弥音指针（设置里可关闭，默认开启）；不使用 HMCL logo 与《星际争霸》素材。
- **随机背景池**（默认 `random`）：3 张弥音插画 + 3 张 HMCL 壁纸 + 4 张「忘却的旋律」启动器背景，共 10 张，每次启动随机一张，设置里可「换一张」；也可以固定某一张、选弥音渐变，或选择**自定义背景图片**（会复制到 `.miyin/backgrounds/`）。

## 数据目录（对齐 HMCL）

- 游戏目录默认是启动器同级的 `.minecraft/`（`versions/`、`libraries/`、`assets/` 等结构与 HMCL 一致），可在设置里改。
- 启动器设置存放在同级隐藏文件夹 `.miyin/`（Windows 带隐藏属性），全部用 JSON 保存：`settings.json`、`accounts.json`，自定义背景在 `.miyin/backgrounds/`。

## 远程更新

启动器自带更新检查，数据源是本仓库的 GitHub Releases：

- 仓库：`SuperQuail/MCMiyin-Launcher`
- 选择规则：读取 Releases 列表，**按解析出的版本号挑最大的那个**（不是按发布时间）
- **默认只接收正式版**：`prerelease` 的版本不参与选择；需要尝鲜可在设置里勾选「接收预发行版本」，之后 `-alpha` / `-beta` / `-rc` 也会被考虑
- 网络：支持 GitHub 镜像加速前缀，并自动探测可用代理；下载走并发竞速，单线慢会自己换线
- 完整性：下载完成后做 **sha256 校验**，对不上就拒绝安装（`UpdateCheck` 的错误只影响提示，不影响启动器本身）
- 安装：解开 zip 取 `MCMiyin-Launcher.exe`，由生成的 **`.cmd` 脚本在进程退出后替换自身**，重启即是新版本

## 从源码构建

需要：**Go 1.27**、**Node 24**、**pnpm 11**、**Wails v2 CLI**（`github.com/wailsapp/wails/v2/cmd/wails@v2.17.4`）。

```bash
# 1. 前端产物（main.go 里是 //go:embed all:frontend/dist，必须先构建出来）
pnpm -C frontend install
pnpm -C frontend build

# 2. 桌面壳（产物在 build/bin/MCMiyin-Launcher.exe）
wails build
```

只跑测试：

```bash
go test ./internal/...            # 后端（根包 main.go 需要 Wails 与前端产物，不在其中）
pnpm -C frontend test             # 前端（vitest）
```

开发模式：`wails dev` 起带热更新的窗口；`pnpm -C frontend dev` 单独在浏览器里看界面（走演示数据，不依赖 Go）。

## 目录结构

```text
MinecraftMiYinLauncher/
├─ .github/workflows/
│  ├─ ci.yml                 # push/PR 到 main：后端测试、前端构建测试、Windows 完整构建
│  ├─ qegg-release.yml       # QuailEgg 发布流水线：plan / build-windows / version / publish
│  ├─ qegg-pr.yml            # PR 上跑 qegg check 与发布计划预览
│  ├─ qegg-pr-comment.yml    # 把发布计划贴回 PR 评论
│  └─ qegg-status.yml        # 手动查看 QuailEgg 状态
├─ .quailegg.toml            # QuailEgg 版本与发布配置（Windows 绿色版构建步骤也在里面）
├─ .changes/                 # 变更记录（每条用户可见改动一个 md）
├─ AGENTS.md                 # 开发约定（复刻 HMCL 总约定 + 项目特定要求）
├─ docs/PLAN.md              # 实现规划（M0–M6 里程碑、优先级、风险）
├─ main.go                   # Wails 入口
├─ app.go                    # 绑定层：把 internal/* 暴露给前端
├─ wails.json                # Wails 配置（产物名 MCMiyin-Launcher）
├─ go.mod
├─ internal/
│  ├─ version/               # 启动器版本号（发布时由 ldflags 注入）
│  ├─ update/                # 自更新：版本比较、镜像、concurrency 下载、sha256、替换脚本
│  ├─ config/                # 启动器配置、路径、主题、指针开关
│  ├─ game/                  # 实例、版本 JSON、库与资源索引
│  └─ auth/                  # 离线账号（M5 起再加微软登录 / authlib-injector）
├─ frontend/                 # React 18 + TypeScript + Vite
│  ├─ src/                   # api / ui 控件层 / styles / app 外壳 / state / views
│  └─ public/                # 弥音立绘、自定义指针、背景池（backgrounds/）与开屏动画
└─ reference/                # 本地 HMCL 只读参考，已 .gitignore，不入库
```

`internal/` 下还会有（按 M3–M5 逐步加）：`download/`、`launch/`、`java/`、`modloader/`、`modpack/`、`addon/`。

## 发布方式（QuailEgg）

版本管理与发布走 [QuailEgg](https://github.com/SuperQuail/QuailEgg)，与 HSCL 同一套流程：

1. 每个用户可见的改动在 `.changes/` 里放一条记录（`qegg commit` 可自动生成）；`frontend`（npm）与 Go 模块共用同一版本号（`version_scope = "shared"`），标签为 `vX.Y.Z`。
2. 合入 `main` 后，`qegg-release.yml` 先跑 `plan`：有待发布记录时自动准备版本并开一个发布 PR（`chore(release): vX.Y.Z`）。
3. 合并发布 PR 后，`publish` 阶段在 Windows 上构建绿色版并创建 GitHub Release，上传 `MCMiyin-Launcher-<version>-win64.zip`。预发行用 `qegg pre` 进入 alpha / beta / rc 通道，对应 tag 会带后缀并标成 prerelease —— 启动器默认只接收正式版。

本地常用命令（qegg ≥ 0.15.0）：

```bash
qegg check          # 校验配置与变更记录
qegg plan           # 预览下一版本
qegg commit -m "feat: ..." --body "..."   # 写变更记录并提交
qegg status         # 查看发布状态
```

- 版本号写回 `frontend/package.json`；构建时再用 `-ldflags` 注入 `internal/version.Version`（Go 模块的版本来自标签，由 QuailEgg 在发布阶段打 tag）
- 资产名**严格**是 `MCMiyin-Launcher-<version>-win64.zip`（zip 根目录直接是 `MCMiyin-Launcher.exe`），启动器更新器按 `-win64.zip` / `.zip` 找资产，改名会让老版本收不到更新

日常提交走 `.github/workflows/ci.yml`：`backend`（ubuntu/windows 矩阵，`go vet` + `go test ./internal/...`）、`frontend`（`pnpm install/build/test`）、`build`（windows-latest 完整 `wails build`，确认 `build/bin/MCMiyin-Launcher.exe` 真的产出）。

## 授权说明

- **代码**：MIT
- `reference/` 是本地 HMCL 源码副本，只读参考，**不入库**
- 弥音立绘由项目作者提供
- 界面不使用 HMCL 的 logo，也不使用《星际争霸》素材（HSCL 的 SC2 背景未带入）
- HMCL 的静态美术（壁纸、加载器图标、装饰图）遵循 HMCL 项目的许可，公开发布前需再复核一次
- 「忘却的旋律」启动器背景图取自 [The-Melody-of-Oblivion-Remake](https://github.com/leiming2333/The-Melody-of-Oblivion-Remake) 仓库（GPL-3.0 项目），公开发布前需再复核素材权利
