package launch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// Account 是启动账号。
//
// 离线账号只需要 Name 与 UUID：AccessToken 取 "0"、UserType 取 "legacy"
// （离线参数兼容性要求），其余字段留空。
type Account struct {
	// Name 玩家名。
	Name string
	// UUID 带横线的 UUID 字符串；离线账号留空时用 auth.OfflineUUID(Name) 兜底。
	UUID string
	// AccessToken 登录令牌；空表示离线账号（取 "0"）。
	AccessToken string
	// UserType 账号类型（legacy / mojang / msa）；空表示离线账号（取 "legacy"）。
	UserType string
	// ClientID 微软登录的客户端 id（${clientid}）；空表示不提供该占位符。
	ClientID string
	// XUID Xbox 用户 id（${auth_xuid}）；空表示不提供该占位符。
	XUID string
}

// Options 是一次启动的全部输入。
type Options struct {
	// GameDir 游戏根目录（.minecraft）。
	GameDir string
	// InstanceID 实例 id（<gameDir>/versions/<id>/）。
	InstanceID string
	// JavaPath 用户指定的 java 可执行文件；空表示自动探测。
	JavaPath string
	// MaxMemoryMB 最大内存（MB）；<= 0 时用默认 2048。
	MaxMemoryMB int
	// JVMArgs / GameArgs 是用户在设置里加的附加参数。
	JVMArgs  []string
	GameArgs []string
	// JavaAgents 是以 -javaagent:<路径> 注入 JVM 的代理包（authlib-injector 等）。
	JavaAgents []string
	// VersionIsolation 为 true 时游戏工作目录（${game_directory}、进程工作目录、
	// 存档与模组目录）是 <gameDir>/versions/<id>，否则是 <gameDir>；
	// 资源、依赖库、natives 与版本 JSON 始终在 <gameDir> 下的共享路径。
	VersionIsolation bool
	// WindowWidth / WindowHeight 大于 0 时启用自定义分辨率（has_custom_resolution）。
	WindowWidth  int
	WindowHeight int
	// Account 启动账号。
	Account Account
	// TestMode 测试模式（HMCL 的「测试游戏」）：游戏参数追加 --demo。
	TestMode bool
	// LauncherVersion 写进 -Dminecraft.launcher.version 与 ${launcher_version}。
	LauncherVersion string
	// OS / Arch 主机平台，留空取当前运行时（单测里可以覆盖成 windows / x86_64）。
	OS   string
	Arch string
}

// Plan 是装配好的启动方案：Prepare 的全部产物，Start 与 GenerateScript 只依赖它。
type Plan struct {
	InstanceID string
	// GameDir 实际工作目录：版本隔离时为 <RootDir>/versions/<instanceID>，
	// 否则同 RootDir。进程工作目录与 crash-reports / logs 的查找都用它。
	GameDir string
	// RootDir 游戏根目录（.minecraft），versions / libraries / assets 都在它下面。
	RootDir string
	// VersionDir 实例目录（<RootDir>/versions/<instanceID>）。
	VersionDir string
	// VersionIsolation 是否启用版本隔离（GameDir 是否指向实例目录）。
	VersionIsolation bool
	// WindowWidth / WindowHeight 自定义分辨率；0 表示使用默认尺寸。
	WindowWidth  int
	WindowHeight int
	// Java 选中的 Java 运行时。
	Java java.Java
	// RequiredJavaMajor 版本要求的 Java 主版本。
	RequiredJavaMajor int
	// MainClass 主类。
	MainClass string
	// VersionType 版本类型（release / snapshot / old_beta …），缺省 release。
	VersionType string
	// AssetsIndex 资源索引 id。
	AssetsIndex string
	// ClientJar 客户端 jar 的绝对路径。
	ClientJar string
	// NativesDir natives 解压目录（java.library.path 指向它）。
	NativesDir string
	// LogConfig 日志配置文件（assets/log_configs/<id>）；版本描述文件没有 logging.client
	// 或不需要日志配置时为空。
	LogConfig string
	// Classpath classpath 条目（库 jar + 客户端 jar，绝对路径，保序去重）。
	Classpath []string
	// Libraries 库 jar 的绝对路径（不含客户端 jar）。
	Libraries []string
	// Arguments 完整命令行参数（不含 java 可执行文件本身）。
	Arguments []string
	// OS / Arch 主机平台（决定 classpath 分隔符与脚本格式）。
	OS   string
	Arch string
	// TestMode 是否是测试模式启动。
	TestMode bool
	// Warnings 不阻断启动的提示（例如虚拟资源目录缺失）。
	Warnings []string
}

// CommandLine 返回完整命令行（java 可执行文件 + 参数）。
func (p *Plan) CommandLine() []string {
	out := make([]string, 0, len(p.Arguments)+1)
	out = append(out, p.Java.Path)
	out = append(out, p.Arguments...)
	return out
}

// MissingFilesError 是启动前校验发现必要文件缺失时返回的结构化错误。
//
// Items 是缺失文件的完整路径（或可读名称），界面可以直接列出来。
type MissingFilesError struct {
	Items []string
}

// Error 返回中文摘要，例如：
//
//	缺少 3 个必要文件，请重新安装该版本：.../lwjgl-2.9.1.jar、.../1.7.10.json（等 3 个）
func (e *MissingFilesError) Error() string {
	if e == nil || len(e.Items) == 0 {
		return "启动所需的文件不完整，请重新安装该版本"
	}
	const maxShown = 3
	shown := e.Items
	extra := ""
	if len(shown) > maxShown {
		shown = shown[:maxShown]
		extra = fmt.Sprintf("（等 %d 个）", len(e.Items))
	}
	return fmt.Sprintf("缺少 %d 个必要文件，请重新安装该版本：%s%s", len(e.Items), strings.Join(shown, "、"), extra)
}

// ValidInstanceID 判断实例 id 是否合法（规则见 game.ValidInstanceID）。
func ValidInstanceID(id string) bool {
	return game.ValidInstanceID(id)
}

// Prepare 解析版本、选择 Java、计算 classpath、解压 natives 并装配参数。
//
// 任何一步失败都返回带中文说明的错误：Java 找不到 / 版本不匹配、版本 JSON 链
// 损坏、必要文件缺失（*MissingFilesError）。Prepare 不启动进程，因此单测里
// 可以完全不依赖真实 Java 环境。
func Prepare(opts *Options) (*Plan, error) {
	if opts == nil {
		return nil, errors.New("launch: 缺少启动参数")
	}
	gameDir := strings.TrimSpace(opts.GameDir)
	if gameDir == "" {
		return nil, errors.New("未设置游戏目录，请先在设置里选择游戏目录")
	}
	absGameDir, err := filepath.Abs(gameDir)
	if err != nil {
		return nil, fmt.Errorf("游戏目录 %q 不可用：%v", gameDir, err)
	}
	id := strings.TrimSpace(opts.InstanceID)
	if !ValidInstanceID(id) {
		return nil, fmt.Errorf("实例 id %q 非法", opts.InstanceID)
	}

	// 1. 版本 JSON 继承链与合并。
	chain, err := loadVersionChain(absGameDir, id)
	if err != nil {
		return nil, err
	}
	merged := mergeChain(chain)
	rootID := chain[len(chain)-1].ID
	if strings.TrimSpace(rootID) == "" {
		rootID = id
	}

	// 2. 主机环境（rules 求值 + natives 分类器过滤）。
	e := hostEnvironment(featuresOf(opts))
	if osName := strings.TrimSpace(opts.OS); osName != "" {
		e.OS = normalizeOS(osName)
	}
	if arch := strings.TrimSpace(opts.Arch); arch != "" {
		e.Arch = normalizeArchName(arch)
	}
	e.Bits = bitsOf(e.Arch)

	// 3. 需要的 Java 主版本与具体 Java。
	required := requiredJavaMajor(merged, id)
	selected, err := chooseJava(opts, required)
	if err != nil {
		return nil, err
	}

	// 4. 库：classpath 与 natives 清单。
	versionDir := filepath.Join(absGameDir, "versions", id)
	librariesDir := filepath.Join(absGameDir, "libraries")
	entries := resolveLibraries(merged.Libraries, librariesDir, e)
	libClasspath, missingLibs := classpathEntries(entries)
	nativesDir := filepath.Join(versionDir, "natives")
	nTasks := nativeTasks(entries, librariesDir, e)

	// 5. 客户端 jar 与资源索引。
	clientJar, missingJar := resolveClientJar(absGameDir, id, merged, rootID)
	assetsIndex := assetsIndexID(merged)
	assetsDir := filepath.Join(absGameDir, "assets")
	logConfigArg, logConfigPath, err := resolveLogConfig(absGameDir, merged)
	if err != nil {
		return nil, err
	}
	missing := make([]string, 0, 5)
	if missingJar != "" {
		missing = append(missing, missingJar)
	}
	missing = append(missing, missingLibs...)
	for _, task := range nTasks {
		if !isRegularFile(task.jarPath) {
			missing = append(missing, task.jarPath)
		}
	}
	if assetsIndex != "" {
		indexPath := filepath.Join(assetsDir, "indexes", assetsIndex+".json")
		if !isRegularFile(indexPath) {
			missing = append(missing, indexPath)
		}
	}
	missing = uniquePaths(missing)
	if len(missing) > 0 {
		return nil, &MissingFilesError{Items: missing}
	}

	// 日志配置文件缺失不阻断启动：本次跳过日志配置参数（游戏以默认 log4j 配置运行），
	// 补全流程会在能联网时把它下载回来。
	if logConfigPath != "" && !isRegularFile(logConfigPath) {
		logConfigArg = ""
	}

	// 6. 解压 natives（清空重建）。
	if err := prepareNativesDir(nativesDir, nTasks); err != nil {
		return nil, err
	}

	// 7. classpath：库 jar 在前，客户端 jar 在最后（对齐 HMCL 用 LinkedHashSet 拼
	// classpath：保序去重，客户端 jar 排最后）。
	classpath := make([]string, 0, len(libClasspath)+1)
	classpath = append(classpath, libClasspath...)
	classpath = append(classpath, clientJar)
	classpath = uniquePaths(classpath)

	// 8. 参数装配。版本隔离时游戏工作目录是实例目录，其余路径仍在游戏根目录下。
	runDir := absGameDir
	if opts.VersionIsolation {
		runDir = versionDir
	}
	windowWidth, windowHeight := resolutionOf(opts)
	accountName := strings.TrimSpace(opts.Account.Name)
	accountUUID := strings.TrimSpace(opts.Account.UUID)
	if accountUUID == "" && accountName != "" {
		// 离线账号兜底：UUID = MD5("OfflinePlayer:" + name)。
		accountUUID = auth.OfflineUUID(accountName)
	}
	launcherVersion := strings.TrimSpace(opts.LauncherVersion)
	ctx := &argsContext{
		instanceID:         id,
		gameDir:            runDir,
		nativesDir:         nativesDir,
		librariesDir:       librariesDir,
		classpath:          classpath,
		clientJar:          clientJar,
		assetsDir:          assetsDir,
		assetsIndex:        assetsIndex,
		versionType:        strings.TrimSpace(merged.Type),
		mainClass:          strings.TrimSpace(merged.MainClass),
		minecraftArguments: merged.MinecraftArguments,
		arguments:          merged.Arguments,
		env:                e,
		maxMemoryMB:        opts.MaxMemoryMB,
		userJVMArgs:        opts.JVMArgs,
		userGameArgs:       opts.GameArgs,
		javaAgents:         opts.JavaAgents,
		accountName:        accountName,
		accountUUID:        accountUUID,
		accountToken:       strings.TrimSpace(opts.Account.AccessToken),
		accountUserType:    strings.TrimSpace(opts.Account.UserType),
		accountClientID:    strings.TrimSpace(opts.Account.ClientID),
		accountXUID:        strings.TrimSpace(opts.Account.XUID),
		windowWidth:        windowWidth,
		windowHeight:       windowHeight,
		logConfigPath:      logConfigPath,
		logConfigArg:       logConfigArg,
		javaMajor:          selected.Major,
		bootstrapVersion:   bootstrapVersionOf(merged.Libraries),
		optiFine:           hasOptiFineLibrary(merged.Libraries),
		forge:              hasForgeLibrary(merged.Libraries),
		launcherName:       LauncherName,
		launcherVersion:    launcherVersion,
		testMode:           opts.TestMode,
	}
	if ctx.mainClass == "" {
		return nil, fmt.Errorf("版本 %s 的版本描述文件里没有 mainClass，无法启动，请重新安装该版本", id)
	}

	warnings := make([]string, 0, 2)
	if logConfigPath != "" && logConfigArg == "" {
		warnings = append(warnings, fmt.Sprintf("日志配置文件 %s 不存在，本次启动不追加日志配置参数", logConfigPath))
	}
	if assetsIndex != "" {
		if index, err := readAssetIndex(filepath.Join(assetsDir, "indexes", assetsIndex+".json")); err == nil && index.needsVirtualAssets() {
			// 老版本（1.6 及更早）需要虚拟资源目录；缺失不阻断启动，只提示。
			if virtual := filepath.Join(assetsDir, "virtual", assetsIndex); !isDir(virtual) {
				warnings = append(warnings, fmt.Sprintf("虚拟资源目录 %s 不存在，老版本的游戏内声音与语言可能异常", virtual))
			}
		}
	}

	return &Plan{
		InstanceID:        id,
		GameDir:           runDir,
		RootDir:           absGameDir,
		VersionDir:        versionDir,
		VersionIsolation:  opts.VersionIsolation,
		WindowWidth:       windowWidth,
		WindowHeight:      windowHeight,
		Java:              selected,
		RequiredJavaMajor: required,
		MainClass:         ctx.mainClass,
		VersionType:       ctx.versionType,
		AssetsIndex:       assetsIndex,
		ClientJar:         clientJar,
		NativesDir:        nativesDir,
		LogConfig:         logConfigPath,
		Classpath:         classpath,
		Libraries:         libClasspath,
		Arguments:         buildArguments(ctx),
		OS:                e.OS,
		Arch:              e.Arch,
		TestMode:          opts.TestMode,
		Warnings:          warnings,
	}, nil
}

// hasOptiFineLibrary 判断依赖库里是否有 OptiFine（optifine / net.optifine 组，
// 不含 launchwrapper 库）。
func hasOptiFineLibrary(libs []library) bool {
	for _, lib := range libs {
		group, artifact := mavenGroupArtifact(lib.Name)
		if group != "optifine" && group != "net.optifine" {
			continue
		}
		if !strings.Contains(artifact, "launchwrapper") {
			return true
		}
	}
	return false
}

// hasForgeLibrary 判断依赖库里是否有 Forge / NeoForge / LiteLoader：与这些加载器
// 组合时 OptiFine 要用 OptiFineForgeTweaker（见 repairOptiFineTweaker）。
func hasForgeLibrary(libs []library) bool {
	for _, lib := range libs {
		group, _ := mavenGroupArtifact(lib.Name)
		switch {
		case strings.HasPrefix(group, "net.minecraftforge"),
			strings.HasPrefix(group, "net.neoforged"),
			strings.HasPrefix(group, "cpw.mods"),
			strings.HasPrefix(group, "com.mumfrey"):
			return true
		}
	}
	return false
}

// mavenGroupArtifact 取出 Maven 坐标里的 group 与 artifact（去掉 @ext 与分类器）。
func mavenGroupArtifact(name string) (group, artifact string) {
	name = strings.TrimSpace(name)
	if at := strings.LastIndex(name, "@"); at >= 0 {
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 2 {
		return strings.ToLower(strings.TrimSpace(name)), ""
	}
	return strings.ToLower(strings.TrimSpace(parts[0])), strings.ToLower(strings.TrimSpace(parts[1]))
}

// bootstrapVersionOf 取 Forge / NeoForge 依赖里的 BootstrapLauncher 版本
// （cpw.mods:bootstraplauncher:<版本>），没有时返回空串。
func bootstrapVersionOf(libs []library) string {
	for _, lib := range libs {
		name := strings.TrimSpace(lib.Name)
		if !strings.HasPrefix(strings.ToLower(name), "cpw.mods:bootstraplauncher:") {
			continue
		}
		if parts := strings.Split(name, ":"); len(parts) >= 3 {
			return strings.TrimSpace(parts[2])
		}
	}
	return ""
}

// resolutionOf 返回生效的自定义窗口尺寸：宽高都大于 0 才启用，否则都为 0。
//
// 对齐 HMCL DefaultLauncher.getFeatures：has_custom_resolution 要求宽高都非零。
func resolutionOf(opts *Options) (width, height int) {
	if opts.WindowWidth > 0 && opts.WindowHeight > 0 {
		return opts.WindowWidth, opts.WindowHeight
	}
	return 0, 0
}

// featuresOf 生成规则求值用的特性开关。
//
// 自定义分辨率在宽高都大于 0 时启用（此时版本 JSON 里带 has_custom_resolution
// 规则的 --width / --height 参数生效）；快速进入尚未实现，相关特性一律 false；
// 测试模式下 is_demo 为 true，让带 {"features":{"is_demo":true}} 规则的参数生效。
func featuresOf(opts *Options) map[string]bool {
	width, height := resolutionOf(opts)
	return map[string]bool{
		"has_custom_resolution":      width > 0 && height > 0,
		"has_quick_plays_support":    false,
		"is_quick_play_singleplayer": false,
		"is_quick_play_multiplayer":  false,
		"is_quick_play_realms":       false,
		"is_demo":                    opts.TestMode,
	}
}

// bitsOf 返回架构对应的位数（"64" / "32"），用于展开 natives 里的 ${arch}。
func bitsOf(arch string) string {
	switch arch {
	case "x86":
		return "32"
	default:
		return "64"
	}
}

// javaVerify / javaFindFor 是包级变量：单测里可以替换，避免依赖本机安装的 Java。
// 生产环境使用 internal/java 的实现。
var (
	javaVerify  = java.Verify
	javaFindFor = java.FindFor
)

// chooseJava 选出这次启动要用的 Java。
//
// 用户在设置里显式指定了 Java 路径时只使用该路径（对齐 FileSettings 语义：指定后即按
// 指定值使用，不会静默替换为其它版本）：路径不可用或主版本与要求不符时均报错返回，
// 由用户修改设置。未指定时按版本要求自动探测。
func chooseJava(opts *Options, required int) (java.Java, error) {
	custom := strings.TrimSpace(opts.JavaPath)
	if custom != "" {
		j, err := javaVerify(custom)
		if err != nil {
			return java.Java{}, fmt.Errorf("%v，请在设置中重新选择 Java 路径", err)
		}
		if required > 0 && j.Major != required {
			return java.Java{}, fmt.Errorf("设置中指定的 Java 与游戏不兼容：需要 Java %d，当前为 %s，请在设置中修改 Java 路径",
				required, j.Label())
		}
		return j, nil
	}
	j, _, err := javaFindFor(required, "")
	if err != nil {
		return java.Java{}, err
	}
	return j, nil
}

// requiredJavaMajor 取版本要求的 Java 主版本。
//
// 优先取版本 JSON 的 javaVersion.majorVersion（官方清单从 1.13 起都有该字段，
// 加载器补丁 JSON 通常不写，由继承链合并时自父版本继承）。缺失时按游戏版本号
// 启发式判断，见 java.RequiredMajorForGameVersion。
func requiredJavaMajor(v versionJSON, id string) int {
	if v.JavaVersion != nil && v.JavaVersion.MajorVersion > 0 {
		return v.JavaVersion.MajorVersion
	}
	ver := strings.TrimSpace(v.ID)
	if ver == "" {
		ver = id
	}
	return java.RequiredMajorForGameVersion(ver)
}

// resolveClientJar 决定客户端 jar 的路径。
//
// 优先版本 JSON 的 jar 字段（加载器补丁版本用它指向父版本的 jar），其次实例自己的
// <instanceID>.jar，最后继承链根版本的 <rootID>.jar。都不存在时返回第一个候选路径
// 作为「缺失文件」，由启动前校验报告。
func resolveClientJar(gameDir, instanceID string, merged versionJSON, rootID string) (path, missing string) {
	candidates := make([]string, 0, 3)
	if jar := strings.TrimSpace(merged.Jar); jar != "" && ValidInstanceID(jar) {
		candidates = append(candidates, jar)
	}
	candidates = append(candidates, instanceID)
	if rootID != "" && rootID != instanceID && ValidInstanceID(rootID) {
		candidates = append(candidates, rootID)
	}
	for _, id := range candidates {
		p := filepath.Join(gameDir, "versions", id, id+".jar")
		if isRegularFile(p) {
			return p, ""
		}
	}
	first := candidates[0]
	return "", filepath.Join(gameDir, "versions", first, first+".jar")
}

// resolveLogConfig 解析版本描述里的日志配置（logging.client）。
//
// 返回的 arg 是要追加进 JVM 参数的原始写法（含 ${path}），path 是日志配置文件的本地
// 路径（<gameDir>/assets/log_configs/<file.id>，与安装阶段的布局一致）。没有 logging
// 配置、没有文件名或没有启动参数时两者都为空。
func resolveLogConfig(gameDir string, v versionJSON) (arg, path string, err error) {
	info, ok := clientLogging(v)
	if !ok || info.File.ID == "" || info.Argument == "" {
		return "", "", nil
	}
	root := filepath.Join(gameDir, "assets", "log_configs")
	resolved, err := resolveUnder(root, info.File.ID)
	if err != nil {
		return "", "", fmt.Errorf("版本描述文件里的日志配置 %q 非法：%v", info.File.ID, err)
	}
	return info.Argument, resolved, nil
}

// assetsIndexID 取资源索引 id：优先 assetIndex.id，其次 assets 字段，都不存在时为空
// （极早期版本没有资源索引，跳过检查）。
func assetsIndexID(v versionJSON) string {
	if v.AssetIndex != nil && strings.TrimSpace(v.AssetIndex.ID) != "" {
		return strings.TrimSpace(v.AssetIndex.ID)
	}
	return strings.TrimSpace(v.Assets)
}

// uniquePaths 按路径去重（保序）。
func uniquePaths(items []string) []string {
	if len(items) < 2 {
		return items
	}
	out := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		key := pathKey(item)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, item)
	}
	return out
}

// assetIndexFile 是资源索引里启动关心的字段（是否要虚拟资源目录）。
type assetIndexFile struct {
	Virtual        bool `json:"virtual"`
	MapToResources bool `json:"map_to_resources"`
}

// needsVirtualAssets 判断老版本的资源索引是否需要虚拟资源目录。
func (a assetIndexFile) needsVirtualAssets() bool {
	return a.Virtual || a.MapToResources
}

// readAssetIndex 读取资源索引（只解析启动关心的字段）。
func readAssetIndex(path string) (assetIndexFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return assetIndexFile{}, err
	}
	var idx assetIndexFile
	if err := json.Unmarshal(data, &idx); err != nil {
		return assetIndexFile{}, err
	}
	return idx, nil
}
