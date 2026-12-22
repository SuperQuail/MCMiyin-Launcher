# MCMiyin Launcher · Minecraft 弥音启动器

用 **Go + React / Wails v2** 写的 Minecraft 启动器：按 HMCL 的功能与界面布局复刻，控件层与弥音美术资产沿用 HSCL（SC2 弥音启动器）。

---

## 当前状态

第一批开发进行中（见 [docs/PLAN.md](docs/PLAN.md) 的 M0–M6 里程碑）：

| 里程碑 | 内容 | 状态 |
| --- | --- | --- |
| M0 | 脚手架与资产搬运 | 进行中 |
| M1 | 外壳与导航（复刻 HMCL 布局） | 进行中 |
| M2 | 配置、实例与账号（离线可用） | 进行中 |
| M3 | 下载与安装引擎 | 待开始 |
| M4 | 启动（Java 探测、参数拼接、日志与崩溃窗口） | 待开始 |
| M5 | 加载器、微软账号与内容管理 | 待开始 |
| M6 | 完善与发布（自更新、打包、文档） | 进行中 |

本轮第一批可交付的部分：**更新引擎**（`internal/update`）、**配置 / 实例 / 离线账号**（`internal/config`、`internal/game`、`internal/auth`）、**前端外壳**（`frontend/`）、**CI 与发布流水线**（`.github/workflows/`）。

> 规划文档见 [docs/PLAN.md](docs/PLAN.md)，功能优先级与验收标准都在里面。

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
│  └─ release.yml            # 打 v* tag：构建绿色版 zip + 创建 GitHub Release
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
│  └─ public/                # 弥音立绘、自定义指针、背景与开屏动画
└─ reference/                # 本地 HMCL 只读参考，已 .gitignore，不入库
```

`internal/` 下还会有（按 M3–M5 逐步加）：`download/`、`launch/`、`java/`、`modloader/`、`modpack/`、`addon/`。

## 发布方式

推送 `v*` tag 触发 `.github/workflows/release.yml`，在 Windows 上构建并创建 GitHub Release：

```bash
git tag -a v0.2.0 -m "0.2.0"          # 正式版
git tag -a v0.2.0-alpha.1 -m "..."    # 预发行版
git push origin v0.2.0
```

- 版本号 = tag 去掉前导 `v`：`v0.2.0` → `0.2.0`，`v0.2.0-alpha.1` → `0.2.0-alpha.1`；构建时通过 `-ldflags` 注入 `internal/version.Version`
- 资产名**严格**是 `MCMiyin-Launcher-<version>-win64.zip`（zip 根目录直接是 `MCMiyin-Launcher.exe`），启动器更新器按 `-win64.zip` / `.zip` 找资产，改名会让老版本收不到更新
- tag 带 `-alpha` / `-beta` / `-rc` 时创建 prerelease，否则是正式版 —— 启动器默认只接收正式版
- 发布说明优先用 tag 注释（附注 tag），没有就自动生成（最近提交 + 下载说明）

日常提交走 `.github/workflows/ci.yml`：`backend`（ubuntu/windows 矩阵，`go vet` + `go test ./internal/...`）、`frontend`（`pnpm install/build/test`）、`build`（windows-latest 完整 `wails build`，确认 `build/bin/MCMiyin-Launcher.exe` 真的产出）。

## 授权说明

- **代码**：MIT
- `reference/` 是本地 HMCL 源码副本，只读参考，**不入库**
- 弥音立绘由项目作者提供
- HMCL 的静态美术（图标、壁纸、加载器图标、装饰图）遵循 HMCL 项目的许可，公开发布前需再复核一次
