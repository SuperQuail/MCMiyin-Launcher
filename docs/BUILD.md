# 构建与跨平台打包

> 说明 Windows、Linux 与 macOS 的本地构建步骤、平台依赖以及 GitHub Actions 发布流水线的产物。
> 版本号由 `frontend/package.json` 与 ldflags 注入 `internal/version.Version`。

## 通用前提

- Go 1.27（版本以 `go.mod` 为准）、Node 24、pnpm 11。
- Wails CLI：`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.4`（把 `go env GOPATH` 下的 `bin` 加入 `PATH`）。
- 先构建前端产物（`main.go` 使用 `//go:embed all:frontend/dist`）：

```bash
pnpm -C frontend install --frozen-lockfile
pnpm -C frontend build
```

- `wails build` 使用 `-skipbindings`（绑定层不需要重新生成），ldflags 注入版本号：

```bash
VERSION="$(node -p "require('./frontend/package.json').version")"
```

## Windows

```powershell
wails build -clean -skipbindings -platform windows/amd64 `
  -ldflags "-s -w -X github.com/SuperQuail/MCMiyin-Launcher/internal/version.Version=$VERSION"
Copy-Item build/bin/MCMiyin-Launcher.exe dist/MCMiyin-Launcher.exe
```

- 产物：`build/bin/MCMiyin-Launcher.exe`（`dist/MCMiyin-Launcher.exe` 为本地分发副本，不提交）。
- 发布包：`MCMiyin-Launcher-<version>-win64.zip`，内含 `MCMiyin-Launcher.exe` 与 `docs/PLAN.md`。
- 运行时需要 Microsoft Edge WebView2 Runtime（Windows 10 需自行安装，Windows 11 自带）。

## Linux

Wails v2 的 Linux 桌面端依赖 GTK3 与 WebKit2GTK。发布流水线同时提供现代与旧系统兼容两个包：

| 发布包 | WebKit2GTK ABI | 适用发行版 |
| --- | --- | --- |
| `MCMiyin-Launcher-<version>-linux-x64.tar.gz` | 4.1 | Arch、Ubuntu 22.04+、Debian 12+、Fedora 40+ 等 |
| `MCMiyin-Launcher-<version>-linux-x64-legacy.tar.gz` | 4.0 | Ubuntu 20.04、Debian 11、RHEL 8/9 等 |

现代包（WebKit2GTK 4.1）：

```bash
sudo apt-get update
sudo apt-get install -y libgtk-3-dev libwebkit2gtk-4.1-dev

wails build -clean -skipbindings -platform linux/amd64 -tags "webkit2_41" \
  -ldflags "-s -w -X github.com/SuperQuail/MCMiyin-Launcher/internal/version.Version=$VERSION"
stage="MCMiyin-Launcher-$VERSION-linux-x64"
mkdir -p "$stage"
cp build/bin/MCMiyin-Launcher "$stage/"
chmod +x "$stage/MCMiyin-Launcher"
cp docs/PLAN.md "$stage/"
tar -czf "$stage.tar.gz" "$stage"
```

兼容包（WebKit2GTK 4.0，沿用 Wails 默认的不带 WebKit tag 的构建）：

```bash
sudo apt-get update
sudo apt-get install -y libgtk-3-dev libwebkit2gtk-4.0-dev

wails build -clean -skipbindings -platform linux/amd64 \
  -ldflags "-s -w -X github.com/SuperQuail/MCMiyin-Launcher/internal/version.Version=$VERSION"
stage="MCMiyin-Launcher-$VERSION-linux-x64-legacy"
mkdir -p "$stage"
cp build/bin/MCMiyin-Launcher "$stage/"
chmod +x "$stage/MCMiyin-Launcher"
cp docs/PLAN.md "$stage/"
tar -czf "$stage.tar.gz" "$stage"
```

- 产物：`build/bin/MCMiyin-Launcher`；两个发布包分别为上面的 `linux-x64` 与 `linux-x64-legacy`。
- 发布流水线在 `ubuntu-22.04` 上分别构建两种 ABI，以保持相同的 glibc 基线；现代系统应下载 `linux-x64`，只有旧发行版才需要 `linux-x64-legacy`。
- WebKitGTK 2.52 起已移除 libsoup2 支持，Arch 官方源也不再提供 4.0；4.0 兼容包只用于尚未升级的旧系统。

## macOS

需要 Xcode Command Line Tools（`xcode-select --install`）。

```bash
# 通用二进制（arm64 + amd64），Wails 输出 .app 包
wails build -clean -skipbindings -platform darwin/universal \
  -ldflags "-s -w -X github.com/SuperQuail/MCMiyin-Launcher/internal/version.Version=$VERSION"
stage="MCMiyin-Launcher-$VERSION-macos-universal"
mkdir -p "$stage"
cp -R build/bin/MCMiyin-Launcher.app "$stage/"
cp docs/PLAN.md "$stage/"
ditto -c -k --sequesterRsrc --keepParent "$stage" "$stage.zip"
```

- 只构建单一架构时可把 `darwin/universal` 换成 `darwin/arm64` 或 `darwin/amd64`，产物为 `build/bin/MCMiyin-Launcher.app`。
- 发布包：`MCMiyin-Launcher-<version>-macos-universal.zip`。

## 为什么不能在一台机器上交叉编译全部平台

Windows 版 Wails 不支持交叉编译 Linux / macOS（Linux 需要本机 C 编译器与 GTK/WebKit 开发库，macOS 需要
macOS SDK 与 Clang）。本地只构建当前系统；Windows + Linux（两个 ABI 包）+ macOS 的发布包由 GitHub Actions
的原生 runner 构建：

- `.github/workflows/qegg-release.yml`（由 `.quailegg.toml` 的 `[[release.build]]` 生成）：
  - `build-windows`（`windows-latest`）→ `MCMiyin-Launcher-*-win64.zip`
  - `build-linux`（`ubuntu-22.04`）→ `MCMiyin-Launcher-*-linux-x64.tar.gz`（WebKit2GTK 4.1）
  - `build-linux-legacy`（`ubuntu-22.04`）→ `MCMiyin-Launcher-*-linux-x64-legacy.tar.gz`（WebKit2GTK 4.0）
  - `build-macos`（`macos-latest`）→ `MCMiyin-Launcher-*-macos-universal.zip`
  - `publish` 汇总四个构建的资产并创建 GitHub Release。
- `.github/workflows/ci.yml` 在 `ubuntu-latest` / `windows-latest` / `macos-latest` 上运行后端测试，并在
  三个桌面平台上执行 `wails build` 验证完整构建；Linux 任务通过矩阵分别验证 4.1 与 4.0 两种 ABI。

## 平台运行时适配

Go 端已经按平台拆分的实现：

- 打开目录：Windows `explorer`、macOS `open`、Linux `xdg-open`（`app.go` 的 `openPath`）。
- Java 探测：Windows 注册表与 Program Files；Linux `/usr/java`、`/usr/lib*/jvm`；macOS
  `/Library/Java/JavaVirtualMachines`、Homebrew、`~/Library/Java/JavaVirtualMachines` 等（`internal/java/scan_*`、`commonCandidates`）。
- 托管 Java 解压：zip 与 tar.gz，Unix 可执行位 `0755`；定位 `bin/java`（macOS 兼容 `Contents/Home/bin/java`）。
- 启动：Windows 使用 `javaw.exe` / `java.exe` + `CREATE_NO_WINDOW` 并支持 `SetPriorityClass`；类 Unix 使用
  `/bin/sh -c` 执行前置 / 后置命令、`nice -n` 设置进程优先级。
- 系统信息：Windows 注册表版本与 `GlobalMemoryStatusEx`；Linux `/proc/sys/kernel/osrelease` 与 `/proc/meminfo`；
  macOS `sw_vers -productVersion` 与 `sysctl -n hw.memsize`（`internal/launch/platform_*`）。
- 启动参数：非 Windows 追加 `-Duser.home`，macOS 追加 `-Xdock:name`（`internal/launch/args.go`）。
- 启动脚本：Windows 生成 `.bat`（结尾 `pause`），其它平台生成 `.sh`。

## 已验证范围

- 本地（Windows）：`go test ./internal/...`、`go vet ./...`、`gofmt -l`、`pnpm -C frontend build`、`pnpm -C frontend test`、
  `node scripts/check-conventions.mjs`、`qegg check` 全部通过；`GOOS=linux GOARCH=amd64` 与 `GOOS=darwin GOARCH=arm64`
  下 `go build ./internal/...` 通过。
- Linux / macOS 的桌面包由 CI / 发布流水线构建；本地 Windows 环境无法生成这两个平台的二进制。
