package launch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
	// UserProperties 账号的用户属性（${user_properties} 的取值）：已序列化成 JSON 字符串，
	// 形如 {"name":["value"]}（对齐 HMCL YggdrasilSession.toAuthInfo）；空表示取 "{}"。
	UserProperties string
}

// ProxySettings 是传给 JVM 的代理设置（与配置里的网络代理一一对应）。
type ProxySettings struct {
	// Mode 代理模式："auto" | "off" | "manual"。
	Mode string
	// URL 手动代理地址（http / https / socks5）。
	URL string
}

// Options 是一次启动的全部输入。
type Options struct {
	// GameDir 游戏根目录（.minecraft）。
	GameDir string
	// InstanceID 实例 id（<gameDir>/versions/<id>/）。
	InstanceID string
	// InstanceName 实例的展示名（环境变量 INST_NAME 与 macOS 的 dock 名称）；
	// 空表示用实例 id。
	InstanceName string
	// JavaPath 用户指定的 java 可执行文件；空表示自动探测。
	JavaPath string
	// ExtraJavaDirs 是额外参与 Java 探测的目录（启动器托管的 Java 目录与游戏目录下的
	// runtime）；JavaPath 非空时不使用。
	ExtraJavaDirs []string
	// MaxMemoryMB 最大内存（MB）；<= 0 时用默认 2048。
	MaxMemoryMB int
	// AutoMemory 是否按主机物理内存自动计算堆上限（对齐 HMCL 的自动内存分配）；
	// 无法计算时回退 MaxMemoryMB。
	AutoMemory bool
	// PhysicalMemory 物理内存快照（单测注入）；nil 表示取当前主机的探测结果。
	PhysicalMemory *PhysicalMemoryStatus
	// MinMemoryMB 初始内存（-Xms，MB）；0 表示不设置。
	MinMemoryMB int
	// MetaspaceMB 元空间 / 永久代大小（MB）；0 表示不设置。
	MetaspaceMB int
	// JVMArgs / GameArgs 是用户在设置里加的附加参数。
	JVMArgs  []string
	GameArgs []string
	// JavaAgents 是以 -javaagent:<路径> 注入 JVM 的代理包（authlib-injector 等）。
	JavaAgents []string
	// ExtraJVMArgs 是账号级固定 JVM 参数（例如 authlib-injector 的
	// -Dauthlibinjector.side=client 与 -Dauthlibinjector.yggdrasil.prefetched），
	// 追加在 -javaagent 之后、用户附加 JVM 参数之前。
	ExtraJVMArgs []string
	// Tuning 是否追加 JVM 调优参数（G1GC、JIT、代码缓存等，对齐 HMCL 的优化组）。
	Tuning bool
	// PreCommand / PostCommand 是启动前 / 游戏退出后执行的命令；空表示不执行。
	PreCommand  string
	PostCommand string
	// ProcessPriority 进程优先级："normal" | "below_normal" | "low" | "high"。
	ProcessPriority string
	// UseJavaw Windows 上优先使用 javaw.exe；为 false 时用 java.exe 并隐藏控制台窗口。
	UseJavaw bool
	// Proxy 网络代理设置（转成 JVM 的代理参数）。
	Proxy ProxySettings
	// VersionIsolation 为 true 时游戏工作目录（${game_directory}、进程工作目录、
	// 存档与模组目录）是 <gameDir>/versions/<id>，否则是 <gameDir>；
	// 资源、依赖库、natives 与版本 JSON 始终在 <gameDir> 下的共享路径。
	VersionIsolation bool
	// WindowWidth / WindowHeight 大于 0 时启用自定义分辨率（has_custom_resolution）。
	WindowWidth  int
	WindowHeight int
	// QuickPlayType / QuickPlayTarget 快速进入：类型（"singleplayer" | "multiplayer"）
	// 与目标（存档目录名 / 服务器地址）；类型为空表示不启用。
	QuickPlayType   string
	QuickPlayTarget string
	// Account 启动账号。
	Account Account
	// TestMode 测试模式（HMCL 的「测试游戏」）：游戏参数追加 --demo。
	TestMode bool
	// LauncherVersion 写进 -Dminecraft.launcher.version 与 ${launcher_version}。
	LauncherVersion string
	// Language 是界面语言（${language} 的取值）；空表示 zh-CN。
	Language string
	// OS / Arch 主机平台，留空取当前运行时（单测里可以覆盖成 windows / x86_64）。
	OS   string
	Arch string
	// OSVersion 系统版本（规则里的 os.version 匹配）；空表示取当前主机的探测结果。
	OSVersion string
}

// Plan 是装配好的启动方案：Prepare 的全部产物，Start 与 GenerateScript 只依赖它。
type Plan struct {
	InstanceID string
	// InstanceName 实例展示名（环境变量 INST_NAME 与 dock 名称）。
	InstanceName string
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
	// MaxMemoryMB 本次追加的 -Xmx 取值（MiB）；0 表示没有追加默认 -Xmx
	// （自动内存模式下用户参数或版本 JSON 已经指定了 -Xmx）。
	MaxMemoryMB int
	// Java 选中的 Java 运行时。
	Java java.Java
	// Executable 实际启动使用的可执行文件（Windows 上可能是同目录的 javaw.exe）。
	Executable string
	// RequiredJavaMajor 版本要求的最低 Java 主版本（选中的 Java 可能更高，见
	// javaConstraints）。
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
	// NativesAlias 是 Linux / macOS 下为 natives 目录临时创建的纯 ASCII 符号链接路径；
	// 空表示没有创建。进程退出后删除。
	NativesAlias string
	// LogConfig 生效的日志配置文件路径：1.7 及以上是启动器写在实例目录的
	// <RootDir>/versions/<instanceID>/log4j2.xml，1.6.4 及更早或写入失败时是
	// assets/log_configs/<id>；空表示不需要日志配置。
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
	// Env 传给游戏进程与前后置命令的环境变量（INST_NAME、INST_ID、INST_DIR、
	// INST_MC_DIR、INST_JAVA、INST_CLASSPATH 等，见 envVars）。
	Env map[string]string
	// PreCommand / PostCommand 是替换过占位符的启动前 / 退出后命令；空表示不执行。
	PreCommand  string
	PostCommand string
	// ProcessPriority 进程优先级（normal 表示不调整）。
	ProcessPriority string
	// Warnings 不阻断启动的提示（例如虚拟资源目录缺失、版本不支持快速进入）。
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
	rootID := chainRootVersion(chain)
	if strings.TrimSpace(rootID) == "" {
		rootID = id
	}
	// 快速进入按基础版本（继承链根版本，也就是游戏版本）判断支持与否。
	quickPlay := quickPlayOf(opts, rootID)

	// 2. 主机环境（rules 求值 + natives 分类器过滤）。
	e := hostEnvironment(featuresOf(opts, quickPlay, rootID))
	if osName := strings.TrimSpace(opts.OS); osName != "" {
		e.OS = normalizeOS(osName)
	}
	if arch := strings.TrimSpace(opts.Arch); arch != "" {
		e.Arch = normalizeArchName(arch)
	}
	e.Bits = bitsOf(e.Arch)
	if version := strings.TrimSpace(opts.OSVersion); version != "" {
		e.OSVersion = version
	}

	// 3. 需要的 Java 主版本与具体 Java。约束按版本 JSON 的 javaVersion（或按游戏版本
	// 推出的最低要求）与旧版 LaunchWrapper 的上限算出，见 javaConstraints。
	javaWant := javaConstraints(merged, rootID, e.Arch)
	required := javaWant.Minimum
	selected, err := chooseJava(opts, javaWant)
	if err != nil {
		return nil, err
	}
	javaArch := javaArchOf(selected)

	// 3.1 生效的堆上限：开启自动内存时按主机物理内存与 Java 位数计算，无法计算时
	// 回退设置里的最大值（对齐 HMCL HMCLGameInstance.getLaunchOptions 的取值顺序）。
	maxMemoryMB := opts.MaxMemoryMB
	if opts.AutoMemory {
		memory := QueryPhysicalMemory()
		if opts.PhysicalMemory != nil {
			memory = *opts.PhysicalMemory
		}
		bits := 64
		if !javaIs64Bit(javaArch) {
			bits = 32
		}
		if auto := AutoAllocateMemoryMB(memory.Total, memory.Available, bits); auto > 0 {
			maxMemoryMB = auto
		}
	}

	// 4. 库：classpath 与 natives 清单。
	versionDir := filepath.Join(absGameDir, "versions", id)
	librariesDir := filepath.Join(absGameDir, "libraries")
	entries := resolveLibraries(merged.Libraries, librariesDir, e)
	// Forge / LiteLoader + OptiFine 组合要丢掉 OptiFine 私有的 launchwrapper-of，
	// 并在本地存在 installer 分类器 jar 时改用它（对齐 HMCL DefaultLauncher.getClasspath）。
	var optiFineTrailing []string
	if hasOptiFineLibrary(merged.Libraries) && hasForgeOrLiteLoaderLibrary(merged.Libraries) {
		entries, optiFineTrailing = optiFineClasspath(entries, librariesDir, strings.TrimSpace(merged.MainClass))
	}
	libClasspath, missingLibs := classpathEntries(entries)
	nativesDir := filepath.Join(versionDir, "natives")
	nTasks := nativeTasks(entries, librariesDir, e)

	// 5. 客户端 jar 与资源索引。
	clientJar, missingJar := resolveClientJar(absGameDir, id, merged, rootID)
	assetsIndex := assetsIndexID(merged)
	assetsDir := filepath.Join(absGameDir, "assets")
	// macOS 的 dock 图标取资源索引里的 icons/minecraft.icns。
	dockIcon := ""
	if e.OS == osOSX {
		dockIcon = dockIconPath(assetsDir, assetsIndex)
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

	// 5.1 日志配置：1.7 及以上的版本写启动器自己的 log4j2.xml 到实例目录（官方版本 JSON
	// 的 logging 配置用 XML layout，日志窗口里会显示成原始 XML 事件）；老版本与写入失败
	// 退回版本 JSON 的 logging.client。
	logConfigArg, logConfigPath, logWarning, err := prepareLogConfig(absGameDir, versionDir, rootID, merged)
	if err != nil {
		return nil, err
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

	// 6.1 Linux / macOS 下 natives 路径含非 ASCII 字符且游戏版本低于 1.19 时，lwjgl 会把
	// 路径按 ASCII 编码而找不到 natives：另建一个纯 ASCII 的符号链接，并把两个路径一起
	// 放进 ${natives_directory}（对齐 HMCL DefaultLauncher）。链接在进程退出后删除。
	nativesDirValue := nativesDir
	nativesAlias := ""
	nativesAliasWarning := ""
	if needsASCIINativesAlias(e.OS, nativesDir, rootID) {
		alias, aliasErr := createNativesAlias(e.OS, nativesDir)
		switch {
		case aliasErr != nil:
			nativesAliasWarning = fmt.Sprintf("创建 natives 符号链接失败：%v，游戏可能找不到本地库", aliasErr)
		case alias != "":
			nativesAlias = alias
			nativesDirValue = alias + string(os.PathListSeparator) + nativesDir
		}
	}

	// 7. classpath：库 jar 在前，客户端 jar 在最后（对齐 HMCL 用 LinkedHashSet 拼
	// classpath：保序去重，客户端 jar 排最后）。Forge / LiteLoader + OptiFine 组合下
	// 选用的 OptiFine installer jar 排在客户端 jar 之前。
	classpath := make([]string, 0, len(libClasspath)+len(optiFineTrailing)+1)
	classpath = append(classpath, libClasspath...)
	classpath = append(classpath, optiFineTrailing...)
	classpath = append(classpath, clientJar)
	classpath = uniquePaths(classpath)

	// 8. 参数装配。版本隔离时游戏工作目录是实例目录，其余路径仍在游戏根目录下。
	runDir := absGameDir
	if opts.VersionIsolation {
		runDir = versionDir
	}
	windowWidth, windowHeight := resolutionOf(opts, rootID)
	accountName := strings.TrimSpace(opts.Account.Name)
	accountUUID := strings.TrimSpace(opts.Account.UUID)
	if accountUUID == "" && accountName != "" {
		// 离线账号兜底：UUID = MD5("OfflinePlayer:" + name)。
		accountUUID = auth.OfflineUUID(accountName)
	}
	launcherVersion := strings.TrimSpace(opts.LauncherVersion)
	instanceName := strings.TrimSpace(opts.InstanceName)
	if instanceName == "" {
		instanceName = id
	}
	ctx := &argsContext{
		instanceID:         id,
		instanceName:       instanceName,
		gameDir:            runDir,
		rootDir:            absGameDir,
		nativesDir:         nativesDir,
		nativesDirValue:    nativesDirValue,
		dockIcon:           dockIcon,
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
		autoMemory:         opts.AutoMemory,
		maxMemoryMB:        maxMemoryMB,
		minMemoryMB:        opts.MinMemoryMB,
		metaspaceMB:        opts.MetaspaceMB,
		userJVMArgs:        opts.JVMArgs,
		userGameArgs:       opts.GameArgs,
		javaAgents:         opts.JavaAgents,
		extraJVMArgs:       opts.ExtraJVMArgs,
		tuning:             opts.Tuning,
		proxyMode:          opts.Proxy.Mode,
		proxyURL:           opts.Proxy.URL,
		accountName:        accountName,
		accountUUID:        accountUUID,
		accountToken:       strings.TrimSpace(opts.Account.AccessToken),
		accountUserType:    strings.TrimSpace(opts.Account.UserType),
		accountClientID:    strings.TrimSpace(opts.Account.ClientID),
		accountXUID:        strings.TrimSpace(opts.Account.XUID),
		accountUserProps:   strings.TrimSpace(opts.Account.UserProperties),
		windowWidth:        windowWidth,
		windowHeight:       windowHeight,
		quickPlayType:      quickPlay.kind,
		quickPlayTarget:    quickPlay.target,
		quickPlaySupported: quickPlay.supported,
		logConfigPath:      logConfigPath,
		logConfigArg:       logConfigArg,
		javaMajor:          selected.Major,
		javaVersion:        selected.Version,
		javaArch:           javaArch,
		java64:             javaIs64Bit(javaArch),
		physicalMemory:     physicalMemoryOf(),
		bootstrapVersion:   bootstrapVersionOf(merged.Libraries),
		optiFine:           hasOptiFineLibrary(merged.Libraries),
		forge:              hasForgeLibrary(merged.Libraries),
		launcherName:       LauncherName,
		launcherVersion:    launcherVersion,
		testMode:           opts.TestMode,
		language:           strings.TrimSpace(opts.Language),
	}
	if ctx.mainClass == "" {
		return nil, fmt.Errorf("版本 %s 的版本描述文件里没有 mainClass，无法启动，请重新安装该版本", id)
	}

	warnings := make([]string, 0, 5)
	if logWarning != "" {
		warnings = append(warnings, logWarning)
	}
	if e.OS == osOSX && dockIcon == "" {
		warnings = append(warnings, "未找到 Minecraft 图标（icons/minecraft.icns），本次启动不追加 -Xdock:icon 参数")
	}
	if nativesAliasWarning != "" {
		warnings = append(warnings, nativesAliasWarning)
	}
	if logConfigPath != "" && logConfigArg == "" {
		warnings = append(warnings, fmt.Sprintf("日志配置文件 %s 不存在，本次启动不追加日志配置参数", logConfigPath))
	}
	if opts.WindowWidth > 0 && opts.WindowHeight > 0 && windowWidth == 0 {
		warnings = append(warnings, fmt.Sprintf("版本 %s 不支持自定义分辨率（需要 1.6 及以上），已忽略分辨率设置", rootID))
	}
	if quickPlay.kind != "" && !quickPlay.supported {
		// 1.20 之前没有快速进入参数：多人游戏退回 --server / --port（见 appendQuickPlayArgs），
		// 只有地址解析不了时才提示；快速进入存档在旧版本上不支持。
		if quickPlay.kind == quickPlayMultiplayer {
			if _, _, ok := splitServerAddress(quickPlay.target); !ok {
				warnings = append(warnings, fmt.Sprintf("快速进入的服务器地址 %q 无法解析，已忽略快速进入设置", quickPlay.target))
			}
		} else {
			warnings = append(warnings, fmt.Sprintf("版本 %s 不支持快速进入（需要 1.20 及以上），已忽略快速进入设置", rootID))
		}
	}
	if assetsIndex != "" {
		if index, err := readAssetIndex(filepath.Join(assetsDir, "indexes", assetsIndex+".json")); err == nil && index.needsVirtualAssets() {
			// 老版本（1.6 及更早）需要虚拟资源目录；缺失不阻断启动，只提示。
			if virtual := filepath.Join(assetsDir, "virtual", assetsIndex); !isDir(virtual) {
				warnings = append(warnings, fmt.Sprintf("虚拟资源目录 %s 不存在，老版本的游戏内声音与语言可能异常", virtual))
			}
		}
	}

	executable, _ := launchExecutable(selected.Path, opts.UseJavaw)
	plan := &Plan{
		InstanceID:        id,
		InstanceName:      instanceName,
		GameDir:           runDir,
		RootDir:           absGameDir,
		VersionDir:        versionDir,
		VersionIsolation:  opts.VersionIsolation,
		WindowWidth:       windowWidth,
		WindowHeight:      windowHeight,
		MaxMemoryMB:       planMaxMemoryMB(maxMemoryMB, opts, ctx),
		Java:              selected,
		Executable:        executable,
		RequiredJavaMajor: required,
		MainClass:         ctx.mainClass,
		VersionType:       ctx.versionType,
		AssetsIndex:       assetsIndex,
		ClientJar:         clientJar,
		NativesDir:        nativesDir,
		NativesAlias:      nativesAlias,
		LogConfig:         logConfigPath,
		Classpath:         classpath,
		Libraries:         libClasspath,
		Arguments:         buildArguments(ctx),
		OS:                e.OS,
		Arch:              e.Arch,
		TestMode:          opts.TestMode,
		PreCommand:        strings.TrimSpace(opts.PreCommand),
		PostCommand:       strings.TrimSpace(opts.PostCommand),
		ProcessPriority:   normalizePriority(opts.ProcessPriority),
		Warnings:          warnings,
	}
	plan.Env = envVars(plan, merged.Libraries, rootID)
	plan.PreCommand = substitutionWith(plan.PreCommand, plan.Env)
	plan.PostCommand = substitutionWith(plan.PostCommand, plan.Env)
	return plan, nil
}

// javaArchOf 返回选中 Java 的架构；探测不到时退回主机架构（Java 运行时与启动器
// 运行在同一台机器上）。
func javaArchOf(j java.Java) string {
	if arch := normalizeArchName(j.Arch); arch != "" {
		return arch
	}
	return hostArch()
}

// javaIs64Bit 判断 Java 是否是 64 位：只有明确是 32 位架构（x86）才按 32 位处理，
// 其余（x86_64 / arm64 / 未知）都按 64 位处理。
func javaIs64Bit(arch string) bool {
	return normalizeArchName(arch) != "x86"
}

// planMaxMemoryMB 返回本次启动追加的 -Xmx 取值（MiB，供 Plan 记录与展示）。
// 自动内存模式下用户参数或版本 JSON 已经写了 -Xmx 时不追加默认值，返回 0。
func planMaxMemoryMB(memoryMB int, opts *Options, ctx *argsContext) int {
	if memoryMB <= 0 {
		memoryMB = defaultMaxMemoryMB
	}
	if opts.AutoMemory && hasXmxArg(ctx) {
		return 0
	}
	return memoryMB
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

// hasForgeOrLiteLoaderLibrary 判断依赖库里是否有 Forge 或 LiteLoader（不含 NeoForge）。
//
// HMCL 只在 Forge / LiteLoader + OptiFine 组合下丢弃 OptiFine 私有的 launchwrapper-of
// （见 DefaultLauncher.getClasspath 的 processOptiFine），NeoForge 不在这个组合里，
// 因此这里只认 net.minecraftforge 与 com.mumfrey 两个库组。
func hasForgeOrLiteLoaderLibrary(libs []library) bool {
	for _, lib := range libs {
		group, _ := mavenGroupArtifact(lib.Name)
		switch {
		case strings.HasPrefix(group, "net.minecraftforge"),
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

// resolutionOf 返回生效的自定义窗口尺寸：宽高都大于 0 且游戏版本支持自定义分辨率
// 才启用，否则都为 0。
//
// 对齐 HMCL DefaultLauncher.getFeatures：has_custom_resolution 要求宽高都非零，且
// 游戏版本在 1.6（快照 13w25a）及以上——更早的版本不认识 --width / --height，传进去
// 会因为「未知参数」直接退出。
func resolutionOf(opts *Options, gameVersion string) (width, height int) {
	if opts.WindowWidth > 0 && opts.WindowHeight > 0 && customResolutionSupported(gameVersion) {
		return opts.WindowWidth, opts.WindowHeight
	}
	return 0, 0
}

// customResolutionSupported 判断游戏版本是否支持 --width / --height（1.6 / 13w25a 起）。
func customResolutionSupported(version string) bool {
	v := strings.TrimSpace(version)
	if v == "" {
		return false
	}
	if java.GameVersionAtLeast(v, "1.6") {
		return true
	}
	m := snapshotVersionPattern.FindStringSubmatch(strings.ToLower(v))
	if m == nil {
		return false
	}
	year := int(m[1][0]-'0')*10 + int(m[1][1]-'0')
	week := int(m[2][0]-'0')*10 + int(m[2][1]-'0')
	if year != 13 {
		return year > 13
	}
	return week >= 25
}

// quickPlayConfig 是整理后的快速进入设置：类型与目标只有都非空才生效。
type quickPlayConfig struct {
	kind      string
	target    string
	supported bool
}

// quickPlayOf 整理快速进入设置，并按基础版本判断是否支持。
func quickPlayOf(opts *Options, gameVersion string) quickPlayConfig {
	kind := strings.ToLower(strings.TrimSpace(opts.QuickPlayType))
	target := strings.TrimSpace(opts.QuickPlayTarget)
	if target == "" || (kind != quickPlaySingleplayer && kind != quickPlayMultiplayer) {
		return quickPlayConfig{}
	}
	return quickPlayConfig{kind: kind, target: target, supported: quickPlaySupported(gameVersion)}
}

// snapshotVersionPattern 匹配快照版本号（如 23w14a）。
var snapshotVersionPattern = regexp.MustCompile(`^(\d{2})w(\d{2})[a-z]$`)

// quickPlaySupported 判断游戏版本是否支持快速进入：1.20（快照 23w14a）起。
//
// 正式版按版本号比较；快照按年份 + 周次比较（23w14a 及以后算支持）。
// 无法识别的版本号按不支持处理。
func quickPlaySupported(version string) bool {
	v := strings.TrimSpace(version)
	if v == "" {
		return false
	}
	if java.GameVersionAtLeast(v, "1.20") {
		return true
	}
	m := snapshotVersionPattern.FindStringSubmatch(strings.ToLower(v))
	if m == nil {
		return false
	}
	year := int(m[1][0]-'0')*10 + int(m[1][1]-'0')
	week := int(m[2][0]-'0')*10 + int(m[2][1]-'0')
	if year != 23 {
		return year > 23
	}
	return week >= 14
}

// featuresOf 生成规则求值用的特性开关。
//
// 自定义分辨率在宽高都大于 0 时启用（此时版本 JSON 里带 has_custom_resolution
// 规则的 --width / --height 参数生效）；快速进入按类型开启对应的 is_quick_play_*
// 特性（版本不支持时全部保持 false）；测试模式下 is_demo 为 true，让带
// {"features":{"is_demo":true}} 规则的参数生效。
func featuresOf(opts *Options, qp quickPlayConfig, gameVersion string) map[string]bool {
	width, height := resolutionOf(opts, gameVersion)
	enabled := qp.kind != "" && qp.supported
	return map[string]bool{
		"has_custom_resolution":      width > 0 && height > 0,
		"has_quick_plays_support":    enabled,
		"is_quick_play_singleplayer": enabled && qp.kind == quickPlaySingleplayer,
		"is_quick_play_multiplayer":  enabled && qp.kind == quickPlayMultiplayer,
		"is_quick_play_realms":       false,
		"is_demo":                    opts.TestMode,
	}
}

// normalizePriority 把进程优先级规整成合法取值；无法识别时按 normal 处理。
func normalizePriority(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case priorityBelowNormal:
		return priorityBelowNormal
	case priorityLow:
		return priorityLow
	case priorityHigh:
		return priorityHigh
	default:
		return priorityNormal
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

// javaVerify / javaFindSuitable 是包级变量：单测里可以替换，避免依赖本机安装的 Java。
// 生产环境使用 internal/java 的实现。
var (
	javaVerify       = java.Verify
	javaFindSuitable = java.FindSuitableIn
)

// chooseJava 选出这次启动要用的 Java。
//
// 用户在设置里显式指定了 Java 路径时只使用该路径（对齐 FileSettings 语义：指定后即按
// 指定值使用，不会静默替换为其它版本）：路径不可用或主版本不在版本允许的范围内时均
// 报错返回，由用户修改设置。未指定时按版本要求自动探测，并把 Options.ExtraJavaDirs
// 一起交给探测（启动器托管的 Java 目录与游戏目录下的 runtime）。
func chooseJava(opts *Options, want java.Constraints) (java.Java, error) {
	custom := strings.TrimSpace(opts.JavaPath)
	if custom != "" {
		j, err := javaVerify(custom)
		if err != nil {
			return java.Java{}, fmt.Errorf("%v，请在设置中重新选择 Java 路径", err)
		}
		if !want.Allows(j) {
			return java.Java{}, fmt.Errorf("设置中指定的 Java 与游戏不兼容：需要 %s，当前为 %s，请在设置中修改 Java 路径",
				want.Label(), j.Label())
		}
		return j, nil
	}
	j, _, err := javaFindSuitable(want, "", opts.ExtraJavaDirs...)
	if err != nil {
		return java.Java{}, err
	}
	return j, nil
}

// launchWrapperMain 是 LaunchWrapper 的主类（1.6 – 1.12.2 的 Forge / OptiFine 与
// 1.6 – 1.12.2 的部分整合包用它启动）。
const launchWrapperMain = "net.minecraft.launchwrapper.Launch"

// javaConstraints 计算版本对 Java 的约束（对齐 HMCL JavaVersionConstraint）：
//
//   - 最低主版本：优先取版本 JSON 的 javaVersion.majorVersion（官方清单从 1.13 起都有该
//     字段，加载器补丁 JSON 通常不写，由继承链合并时自父版本继承）；缺失时按游戏版本号
//     启发式判断（java.RequiredMajorForGameVersion）；
//   - 最高主版本：主类是 LaunchWrapper 且依赖里带 launchwrapper < 1.13、游戏版本在
//     1.12 及以下时只能是 Java 8 及以下（LaunchWrapper 假定系统类加载器是
//     URLClassLoader，Java 9 起不再是）；版本 JSON 自己要求更高的 Java 时不受此限制；
//   - 主机架构：与主机同架构的 Java 优先。
//
// 没有精确匹配的 Java 时接受范围内的其它版本（例如机器上只有 Java 21 时，要求 Java 17
// 的 1.20.1 仍可用它启动），与 HMCL 一致。
func javaConstraints(v versionJSON, rootID, hostArch string) java.Constraints {
	c := java.Constraints{HostArch: hostArch}
	if v.JavaVersion != nil && v.JavaVersion.MajorVersion > 0 {
		c.Minimum = v.JavaVersion.MajorVersion
	} else {
		ver := strings.TrimSpace(v.ID)
		if ver == "" {
			ver = rootID
		}
		c.Minimum = java.RequiredMajorForGameVersion(ver)
	}
	if usesLegacyLaunchWrapper(v, rootID) && c.Minimum <= 8 {
		c.Maximum = 8
	}
	return c
}

// usesLegacyLaunchWrapper 判断版本是否用 LaunchWrapper 1.13 之前的版本启动（1.12 及
// 更早的 Forge / OptiFine 与部分整合包）：这种版本只能运行在 Java 8 及以下。
func usesLegacyLaunchWrapper(v versionJSON, rootID string) bool {
	if strings.TrimSpace(v.MainClass) != launchWrapperMain {
		return false
	}
	if java.GameVersionAtLeast(rootID, "1.13") {
		return false
	}
	for _, lib := range v.Libraries {
		_, artifact := mavenGroupArtifact(lib.Name)
		if artifact != "launchwrapper" {
			continue
		}
		version := mavenVersionOf(lib.Name)
		if version != "" && java.CompareVersions(version, "1.13") < 0 {
			return true
		}
	}
	return false
}

// mavenVersionOf 取出 Maven 坐标里的版本（group:artifact:version[:classifier]）。
func mavenVersionOf(name string) string {
	name = strings.TrimSpace(name)
	if at := strings.LastIndex(name, "@"); at >= 0 {
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return ""
	}
	return strings.TrimSpace(parts[2])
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
