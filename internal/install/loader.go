package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/modloader"
)

// InstallGameRequest 是安装游戏（原版 + 可选加载器 + 可选 OptiFine）的请求。
type InstallGameRequest struct {
	// Version 要安装的原版 Minecraft 版本 id（1.20.1 等）。
	Version string `json:"version"`
	// Loader 加载器种类：vanilla / fabric / quilt / legacyfabric / forge / neoforge。
	// 留空按 vanilla 处理。
	Loader string `json:"loader"`
	// LoaderVersion 加载器版本（Loader 为 vanilla 时忽略）。
	LoaderVersion string `json:"loader_version"`
	// InstanceName 实例名（实例目录名）；留空时默认 <Version>-<Loader>，
	// vanilla 时实例就是 <Version>。
	InstanceName string `json:"instance_name"`
	// OptifineVersion 同时安装的 OptiFine 版本（如 HD_U_G5），留空表示不安装。
	// OptiFine 只能与原版、Forge 或 NeoForge 组合安装。
	OptifineVersion string `json:"optifine_version"`
}

// normalizedLoader 返回规范化后的加载器种类（空值按 vanilla 处理）。
func (r InstallGameRequest) normalizedLoader() string {
	loader := strings.ToLower(strings.TrimSpace(r.Loader))
	if loader == "" {
		return modloader.KindVanilla
	}
	return loader
}

// normalizedOptiFine 返回去掉首尾空白的 OptiFine 版本（空表示不安装）。
func (r InstallGameRequest) normalizedOptiFine() string {
	return strings.TrimSpace(r.OptifineVersion)
}

// InstanceID 返回这次安装产生的实例 id。
//
// 只装原版时实例就是原版版本 id；其余情况（加载器或 OptiFine）的实例名取自
// InstanceName（去掉首尾空白），留空时默认 <Version>-<Loader>（原版加 OptiFine 时
// 为 <Version>-optifine），装了 OptiFine 再追加 -optifine（<Version>-forge-optifine）。
// 实例 id 必须是安全的目录名，且不能与基础版本同名（否则会覆盖原版版本目录）。
func (r InstallGameRequest) InstanceID() (string, error) {
	version := strings.TrimSpace(r.Version)
	if version == "" {
		return "", errors.New("未指定要安装的游戏版本")
	}
	if !validVersionID(version) {
		return "", fmt.Errorf("版本 id %q 含非法字符", r.Version)
	}
	loader := r.normalizedLoader()
	optifine := r.normalizedOptiFine()
	if loader == modloader.KindVanilla && optifine == "" {
		return version, nil
	}
	name := strings.TrimSpace(r.InstanceName)
	if name == "" {
		name = version
		if loader != modloader.KindVanilla {
			name += "-" + loader
		}
		if optifine != "" {
			name += "-" + modloader.KindOptiFine
		}
	}
	if !game.ValidInstanceID(name) {
		return "", fmt.Errorf("实例名 %q 含非法字符，不能包含 / \\ : 或 ..", r.InstanceName)
	}
	if name == version {
		return "", errors.New("实例名不能与基础版本相同，请换一个名称")
	}
	return name, nil
}

// loaderLabel 返回加载器的中文显示名。
func loaderLabel(kind string) string {
	switch kind {
	case modloader.KindFabric:
		return "Fabric"
	case modloader.KindQuilt:
		return "Quilt"
	case modloader.KindLegacyFabric:
		return "Legacy Fabric"
	case modloader.KindForge:
		return "Forge"
	case modloader.KindNeoForge:
		return "NeoForge"
	case modloader.KindOptiFine:
		return "OptiFine"
	case modloader.KindVanilla:
		return "原版"
	default:
		return kind
	}
}

// loaderClient 返回加载器元数据客户端（没有注入时用默认的官方源客户端）。
func (i *Installer) loaderClient() *modloader.Client {
	if i.Options.Loader != nil {
		return i.Options.Loader
	}
	return modloader.NewClient(nil)
}

// CheckInstallGame 校验安装请求并返回实例 id，同时确认目标实例目录尚不存在。
//
// 校验失败时返回带中文说明的错误；app 层在启动安装前调用它，这样参数错误与
// 实例重名能立即返回给界面。装了 OptiFine 时会查询 OptiFine 版本列表确认该版本
// 可用（列表有缓存）。
func (i *Installer) CheckInstallGame(req InstallGameRequest) (string, error) {
	return i.checkInstallGame(context.Background(), req)
}

// checkInstallGame 是 CheckInstallGame 的实现（带 ctx，供后台安装复用）。
func (i *Installer) checkInstallGame(ctx context.Context, req InstallGameRequest) (string, error) {
	if err := i.check(); err != nil {
		return "", err
	}
	instanceID, err := req.InstanceID()
	if err != nil {
		return "", err
	}
	loader := req.normalizedLoader()
	switch loader {
	case modloader.KindVanilla, modloader.KindFabric, modloader.KindQuilt,
		modloader.KindLegacyFabric, modloader.KindForge, modloader.KindNeoForge:
	case modloader.KindOptiFine:
		return "", errors.New("不支持的加载器 \"optifine\"：OptiFine 通过 optifine_version 选项安装")
	default:
		return "", fmt.Errorf("不支持的加载器 %q", req.Loader)
	}
	optifine := req.normalizedOptiFine()
	if optifine != "" {
		switch loader {
		case modloader.KindVanilla, modloader.KindForge, modloader.KindNeoForge:
		default:
			return "", errors.New("OptiFine 只能与原版、Forge 或 NeoForge 组合安装")
		}
	}
	if loader != modloader.KindVanilla && strings.TrimSpace(req.LoaderVersion) == "" {
		return "", errors.New("未指定加载器版本")
	}
	if loader != modloader.KindVanilla || optifine != "" {
		dir := filepath.Join(i.GameDir, "versions", instanceID)
		if _, err := os.Stat(dir); err == nil {
			return "", fmt.Errorf("实例 %s 已存在", instanceID)
		}
	}
	if optifine != "" {
		if err := i.checkOptiFineVersion(ctx, strings.TrimSpace(req.Version), optifine, loader); err != nil {
			return "", err
		}
	}
	return instanceID, nil
}

// checkOptiFineVersion 确认指定的 OptiFine 版本在该游戏版本下可用，并与主加载器兼容。
func (i *Installer) checkOptiFineVersion(ctx context.Context, mcVersion, optifine, loader string) error {
	info, ok, err := i.loaderClient().FindOptiFineVersion(ctx, mcVersion, optifine)
	if err != nil {
		return fmt.Errorf("查询 OptiFine 版本列表失败：%v", err)
	}
	if !ok {
		return fmt.Errorf("游戏版本 %s 没有可用的 OptiFine 版本 %s", mcVersion, optifine)
	}
	if (loader == modloader.KindForge || loader == modloader.KindNeoForge) && !info.SupportsForge() {
		return fmt.Errorf("OptiFine %s 不支持与 %s 组合安装，请换一个 OptiFine 版本", optifine, loaderLabel(loader))
	}
	return nil
}

// InstallGame 安装游戏：先装原版 Version，再按需安装加载器，最后按需安装 OptiFine。
//
// 阶段与原版安装相同（manifest → version → client → libraries → natives → assets），
// 加载器与 OptiFine 安装归入 loader 阶段，最后统一发一条 done。onProgress 里的
// Version 字段是实例 id（只装原版时等于原版版本 id）。
//
// 加载器或 OptiFine 安装失败时会清理本次创建的半成品实例目录，不留下损坏的版本目录。
func (i *Installer) InstallGame(ctx context.Context, req InstallGameRequest, onProgress func(StageProgress)) error {
	instanceID, err := i.checkInstallGame(ctx, req)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	p := &progressEmitter{version: instanceID, fn: onProgress, meter: newMeter()}
	stopTicker := p.startTicker()
	defer stopTicker()

	version := strings.TrimSpace(req.Version)
	if err := i.installVanilla(ctx, p, version); err != nil {
		return err
	}
	if loader := req.normalizedLoader(); loader != modloader.KindVanilla {
		if err := i.installLoader(ctx, p, req, instanceID); err != nil {
			// 清理半成品：本次创建的实例目录不保留。
			_ = os.RemoveAll(filepath.Join(i.GameDir, "versions", instanceID))
			return err
		}
	}
	if req.normalizedOptiFine() != "" {
		if err := i.installOptiFine(ctx, p, req, instanceID); err != nil {
			_ = os.RemoveAll(filepath.Join(i.GameDir, "versions", instanceID))
			return err
		}
	}
	stopTicker()
	p.finish()
	return nil
}

// installLoader 按加载器种类选择安装方式。
func (i *Installer) installLoader(ctx context.Context, p *progressEmitter, req InstallGameRequest, instanceID string) error {
	switch req.normalizedLoader() {
	case modloader.KindFabric, modloader.KindQuilt, modloader.KindLegacyFabric:
		return i.installProfileLoader(ctx, p, req, instanceID)
	case modloader.KindForge, modloader.KindNeoForge:
		return i.installInstallerLoader(ctx, p, req, instanceID)
	default:
		return fmt.Errorf("install: 不支持的加载器 %q", req.Loader)
	}
}

// installProfileLoader 安装 Fabric / Quilt / LegacyFabric：
// 取 meta 的 profile JSON，下载其中的依赖库，再写出继承原版的实例版本 JSON。
func (i *Installer) installProfileLoader(ctx context.Context, p *progressEmitter, req InstallGameRequest, instanceID string) error {
	label := loaderLabel(req.normalizedLoader())
	version := strings.TrimSpace(req.Version)
	loaderVersion := strings.TrimSpace(req.LoaderVersion)

	p.emit(StageLoader, "获取 "+label+" 加载器信息", 0, 1)
	data, err := i.loaderClient().FetchProfile(ctx, req.normalizedLoader(), version, loaderVersion)
	if err != nil {
		return fmt.Errorf("install: 获取 %s 加载器信息失败: %w", label, err)
	}
	profile, err := modloader.ParseProfile(data)
	if err != nil {
		return fmt.Errorf("install: %w", err)
	}
	p.emit(StageLoader, label+" 加载器信息已就绪", 1, 1)

	plan, err := i.loaderLibraryPlan(profile.Libraries)
	if err != nil {
		return err
	}
	total := int64(len(plan))
	if total == 0 {
		p.emit(StageLoader, "无需下载"+label+"依赖库", 0, 0)
	} else {
		for _, item := range plan {
			p.addTotal(item.dest, item.size)
		}
		if err := downloadAll(ctx, plan, func(ctx context.Context, _ int, item libraryDownload) error {
			if err := i.fetchWithFallback(ctx, item.url, item.dest, item.sha1, p.progress(nil)); err != nil {
				return fmt.Errorf("install: 下载 %s 加载器依赖库 %s 失败: %w", label, item.lib.Name, err)
			}
			p.advance(StageLoader, "安装 "+label+" 加载器", total)
			return nil
		}); err != nil {
			return err
		}
		p.emit(StageLoader, fmt.Sprintf("安装 %s 加载器 %d/%d", label, total, total), total, total)
	}

	// 实例版本 JSON：id 改成实例 id，inheritsFrom 指向原版版本。
	instanceJSON, err := profile.InstanceJSON(instanceID, version)
	if err != nil {
		return fmt.Errorf("install: %w", err)
	}
	dir := filepath.Join(i.GameDir, "versions", instanceID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("install: 创建实例目录 %q 失败: %w", dir, err)
	}
	jsonPath := filepath.Join(dir, instanceID+".json")
	if err := os.WriteFile(jsonPath, instanceJSON, 0o644); err != nil {
		return fmt.Errorf("install: 写入实例版本描述文件失败: %w", err)
	}
	p.emit(StageLoader, label+" 加载器已安装", 1, 1)
	return nil
}

// loaderLibraryPlan 把 profile 的依赖库列表转成下载计划（路径 + 地址 + 摘要）。
//
// 地址优先用 downloads.artifact.url，其次用库条目的 url 基址拼 Maven 相对路径，
// 都没有时退回官方 Maven 仓库；摘要与大小优先取 downloads.artifact，其次取库条目
// 上的 sha1 / size（Fabric / Quilt 的 profile 把它们写在库条目上）。
// nativeClassifierForHost 从旧式 natives 映射里取当前操作系统对应的分类器名，
// 并把 ${arch} 展开为主机位数。
func nativeClassifierForHost(natives map[string]string) string {
	if len(natives) == 0 {
		return ""
	}
	osKey := ""
	switch runtime.GOOS {
	case "windows":
		osKey = "windows"
	case "darwin":
		osKey = "osx"
	default:
		osKey = runtime.GOOS
	}
	cls := strings.TrimSpace(natives[osKey])
	if cls == "" {
		return ""
	}
	bits := "32"
	if strconv.IntSize == 64 {
		bits = "64"
	}
	return strings.ReplaceAll(cls, "${arch}", bits)
}

func (i *Installer) loaderLibraryPlan(libs []modloader.ProfileLibrary) ([]libraryDownload, error) {
	root := filepath.Join(i.GameDir, "libraries")
	plan := make([]libraryDownload, 0, len(libs))
	for _, lib := range libs {
		rel := strings.TrimSpace(lib.Path)
		url := strings.TrimSpace(lib.ArtifactURL)
		if rel == "" && url == "" && len(lib.Natives) > 0 {
			// 旧式纯 natives 库（如 LegacyFabric 1.8.9 的 lwjgl-platform）没有普通 jar，
			// 只下载当前平台的分类器包，供启动时解压。
			if cls := nativeClassifierForHost(lib.Natives); cls != "" {
				rel = mavenPathWithClassifier(lib.Name, cls)
			}
			if rel == "" {
				continue
			}
		}
		if rel == "" {
			rel = mavenPath(lib.Name)
		}
		if rel == "" {
			continue
		}
		if url == "" {
			if base := strings.TrimSpace(lib.URL); base != "" {
				url = strings.TrimRight(base, "/") + "/" + strings.TrimLeft(rel, "/")
			} else {
				url = DefaultLibraryBase + rel
			}
		}
		sha1 := strings.TrimSpace(lib.ArtifactSHA1)
		if sha1 == "" {
			sha1 = strings.TrimSpace(lib.SHA1)
		}
		size := lib.ArtifactSize
		if size == 0 {
			size = lib.Size
		}
		dest, err := resolveUnder(root, rel)
		if err != nil {
			return nil, fmt.Errorf("install: 加载器依赖库 %q 的路径 %q 非法: %w", lib.Name, rel, err)
		}
		plan = append(plan, libraryDownload{
			lib:  library{Name: lib.Name},
			size: size,
			url:  url,
			sha1: sha1,
			dest: dest,
		})
	}
	return plan, nil
}

// installInstallerLoader 安装 Forge / NeoForge：下载安装器 jar，用合适的 Java 执行
// `--installClient`，再把安装器生成的版本目录改名为实例目录。
func (i *Installer) installInstallerLoader(ctx context.Context, p *progressEmitter, req InstallGameRequest, instanceID string) error {
	label := loaderLabel(req.normalizedLoader())
	version := strings.TrimSpace(req.Version)
	loaderVersion := strings.TrimSpace(req.LoaderVersion)

	url, err := i.loaderClient().InstallerURL(req.normalizedLoader(), version, loaderVersion)
	if err != nil {
		return fmt.Errorf("install: %w", err)
	}

	tmpDir, err := os.MkdirTemp("", "miyin-installer-")
	if err != nil {
		return fmt.Errorf("install: 创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	jarPath := filepath.Join(tmpDir, path.Base(strings.SplitN(url, "?", 2)[0]))

	p.emit(StageLoader, "下载 "+label+" 安装器", 0, 1)
	if err := i.fetchWithFallback(ctx, url, jarPath, "", nil); err != nil {
		return fmt.Errorf("install: 下载 %s 安装器失败: %w", label, err)
	}
	p.emit(StageLoader, label+" 安装器已就绪", 1, 1)

	// 旧格式安装器（1.7.10、1.12.2 等）不需要运行 Java：直接解出通用包并写加载器版本描述。
	if handled, err := i.installLegacyForgeInstaller(ctx, p, req, instanceID, jarPath); handled {
		if err != nil {
			return err
		}
		p.emit(StageLoader, label+" 加载器已安装", 1, 1)
		return nil
	}

	javaPath, err := i.chooseInstallerJava(java.RequiredMajorForGameVersion(version))
	if err != nil {
		return err
	}

	// Forge 安装器要求游戏目录里存在 launcher_profiles.json。
	gameDir, err := filepath.Abs(i.GameDir)
	if err != nil {
		gameDir = i.GameDir
	}
	if err := ensureLauncherProfiles(gameDir); err != nil {
		return err
	}

	before := snapshotVersions(gameDir)
	success := false
	defer func() {
		if success {
			return
		}
		// 失败时清理安装器本次新建的版本目录（含改名后的实例目录）。
		for name := range snapshotVersions(gameDir) {
			if _, existed := before[name]; !existed {
				_ = os.RemoveAll(filepath.Join(gameDir, "versions", name))
			}
		}
		_ = os.RemoveAll(filepath.Join(gameDir, "versions", instanceID))
	}()

	p.emit(StageLoader, "运行 "+label+" 安装器…", 0, 0)
	tail, err := i.runInstaller(ctx, javaPath, jarPath, gameDir)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if tail != "" {
			return fmt.Errorf("install: 运行 %s 安装器失败: %v（安装器输出：%s）", label, err, tail)
		}
		return fmt.Errorf("install: 运行 %s 安装器失败: %w", label, err)
	}

	generated, err := detectGeneratedVersion(gameDir, before)
	if err != nil {
		return fmt.Errorf("install: %s 安装器执行完成，但%w", label, err)
	}
	if generated != instanceID {
		if err := renameVersionDir(gameDir, generated, instanceID); err != nil {
			return fmt.Errorf("install: 把 %s 生成的版本 %q 改名为实例 %q 失败: %w", label, generated, instanceID, err)
		}
	}
	success = true
	p.emit(StageLoader, label+" 加载器已安装", 1, 1)
	return nil
}

// chooseInstallerJava 选择运行安装器所需的 Java。
//
// 顺序：注入的 JavaFor → 设置里指定的 JavaPath（校验主版本不低于要求）→ 自动探测。
// 自动探测按「不低于要求的 Java」挑选（同 HMCL 用启动器自身的 JVM 运行安装器），
// 机器上没有要求的那个主版本时用更高的版本，而不是直接失败。
func (i *Installer) chooseInstallerJava(required int) (string, error) {
	if i.Options.JavaFor != nil {
		javaPath, err := i.Options.JavaFor(required)
		if err != nil {
			return "", fmt.Errorf("install: %w", err)
		}
		return javaPath, nil
	}
	want := java.Constraints{Minimum: required}
	if custom := strings.TrimSpace(i.Options.JavaPath); custom != "" {
		j, err := java.Verify(custom)
		if err != nil {
			return "", fmt.Errorf("install: %v，请在设置中重新选择 Java 路径", err)
		}
		if !want.Allows(j) {
			return "", fmt.Errorf("install: 设置中指定的 Java 与游戏不兼容：需要 %s，当前为 %s，请在设置中修改 Java 路径",
				want.Label(), j.Label())
		}
		return j.Path, nil
	}
	j, _, err := java.FindSuitableIn(want, "", i.Options.JavaDirs...)
	if err != nil {
		return "", fmt.Errorf("install: %v", err)
	}
	return j.Path, nil
}

// runInstaller 运行安装器（默认执行 java -jar，测试里可注入）。
func (i *Installer) runInstaller(ctx context.Context, javaPath, jarPath, gameDir string) (string, error) {
	runner := i.Options.RunInstaller
	if runner == nil {
		runner = runInstallerProcess
	}
	return runner(ctx, javaPath, jarPath, gameDir)
}

// ensureLauncherProfiles 保证游戏目录里存在 launcher_profiles.json。
//
// Forge 安装器会检查该文件（官方启动器的配置），缺失时直接报错退出；
// 这里写一份最小内容，安装器随后会把自己的配置写进去。
func ensureLauncherProfiles(gameDir string) error {
	path := filepath.Join(gameDir, "launcher_profiles.json")
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return nil
	}
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		return fmt.Errorf("install: 创建游戏目录 %q 失败: %w", gameDir, err)
	}
	content := []byte("{\n  \"profiles\": {},\n  \"selectedProfile\": \"\",\n  \"clientToken\": \"\",\n  \"launchVersion\": \"1\"\n}\n")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("install: 写入 launcher_profiles.json 失败: %w", err)
	}
	return nil
}

// snapshotVersions 记录 versions/ 下各版本目录的版本描述文件修改时间（纳秒），
// 用于识别安装器本次新建或更新的版本目录。
func snapshotVersions(gameDir string) map[string]int64 {
	out := map[string]int64{}
	versionsDir := filepath.Join(gameDir, "versions")
	entries, err := os.ReadDir(versionsDir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		info, err := entry.Info()
		if err != nil {
			continue
		}
		stamp := info.ModTime().UnixNano()
		if jsonPath, ok := versionJSONPath(versionsDir, name); ok {
			if jsonInfo, err := os.Stat(jsonPath); err == nil {
				stamp = jsonInfo.ModTime().UnixNano()
			}
		}
		out[name] = stamp
	}
	return out
}

// detectGeneratedVersion 在安装器运行后找出它新建或更新的版本目录。
//
// 优先取名字里带 forge 的目录（Forge / NeoForge 安装器生成的版本 id 都带 forge），
// 多个候选时取修改时间最新的一个；一个都找不到时返回错误。
func detectGeneratedVersion(gameDir string, before map[string]int64) (string, error) {
	after := snapshotVersions(gameDir)
	best := ""
	var bestStamp int64
	for name, stamp := range after {
		old, existed := before[name]
		if existed && old == stamp {
			continue
		}
		preferred := strings.Contains(strings.ToLower(name), "forge")
		bestPreferred := strings.Contains(strings.ToLower(best), "forge")
		switch {
		case best == "":
		case preferred && !bestPreferred:
		case preferred == bestPreferred && stamp <= bestStamp:
			continue
		}
		best, bestStamp = name, stamp
	}
	if best == "" {
		return "", errors.New("未能识别安装器生成的版本目录")
	}
	return best, nil
}

// renameVersionDir 把 versions/<from> 改名为 versions/<to>，并同步版本描述文件与
// 客户端 jar 的文件名及版本 JSON 的 id 字段。
func renameVersionDir(gameDir, from, to string) error {
	versionsDir := filepath.Join(gameDir, "versions")
	src := filepath.Join(versionsDir, from)
	dst := filepath.Join(versionsDir, to)
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("实例 %s 已存在", to)
	}
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	jsonPath, ok := versionJSONPath(versionsDir, to)
	if !ok {
		return fmt.Errorf("实例 %s 缺少版本描述文件", to)
	}
	newJSONPath := filepath.Join(dst, to+".json")
	if jsonPath != newJSONPath {
		if err := os.Rename(jsonPath, newJSONPath); err != nil {
			return err
		}
	}
	if err := setVersionJSONID(newJSONPath, to); err != nil {
		return err
	}
	oldJar := filepath.Join(dst, from+".jar")
	newJar := filepath.Join(dst, to+".jar")
	if info, err := os.Stat(oldJar); err == nil && info.Mode().IsRegular() {
		if err := os.Rename(oldJar, newJar); err != nil {
			return err
		}
	}
	return nil
}

// setVersionJSONID 把版本描述文件里的 id 字段改成 id（其余字段原样保留）。
func setVersionJSONID(path, id string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取版本描述文件失败: %w", err)
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("解析版本描述文件 %q 失败: %w", filepath.Base(path), err)
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	idJSON, err := json.Marshal(id)
	if err != nil {
		return err
	}
	fields["id"] = idJSON
	out, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化版本描述文件失败: %w", err)
	}
	out = append(out, '\n')
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return fmt.Errorf("写入版本描述文件失败: %w", err)
	}
	return nil
}

// InstallerRunner 运行加载器安装器（Forge / NeoForge）。
//
// 返回安装器输出的最后几行（tail），失败时带进错误信息里。
type InstallerRunner func(ctx context.Context, javaPath, installerJar, gameDir string) (tail string, err error)

// lastLines 取文本的最后 n 个非空行。
func lastLines(text string, n int) string {
	if n <= 0 {
		return ""
	}
	lines := make([]string, 0, 8)
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}

// installerTimeout 是安装器运行的兜底超时（防止安装器卡住不退出）。
const installerTimeout = 10 * time.Minute
