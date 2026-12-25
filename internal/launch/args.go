package launch

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// 启动器标识：写进 -Dminecraft.launcher.brand / -Dminecraft.launcher.version，
// 也用于 ${launcher_name} / ${launcher_version} 占位符。
const (
	LauncherName = "MCMiyin-Launcher"
	// defaultMaxMemoryMB 是设置里没填最大内存（<=0）时用的默认值，与 config 的默认一致。
	defaultMaxMemoryMB = 2048
	// defaultLanguage 是设置里没有语言项时 ${language} 的取值。
	defaultLanguage = "zh-CN"
	// 未启用自定义分辨率时 ${resolution_width} / ${resolution_height} 取
	// Minecraft 的默认窗口尺寸（对齐 HMCL 的默认值）。
	defaultResolutionWidth  = "854"
	defaultResolutionHeight = "480"
)

// placeholderPattern 匹配参数里的 ${...} 占位符（对齐 HMCL StringArgument 的正则）。
var placeholderPattern = regexp.MustCompile(`\$\{(.*?)}`)

// 快速进入的类型取值（与实例设置的 quick_play_type 一致）。
const (
	quickPlaySingleplayer = "singleplayer"
	quickPlayMultiplayer  = "multiplayer"
)

// argsContext 是装配参数需要的全部输入（字段多，集中放一个结构体避免超长签名）。
type argsContext struct {
	instanceID   string
	instanceName string
	gameDir      string
	// rootDir 是游戏根目录（.minecraft）；-Duser.home 取它的上级目录。
	rootDir    string
	nativesDir string
	// nativesDirValue 是 ${natives_directory} 的取值：通常是 nativesDir；Linux / macOS
	// 下 natives 路径含非 ASCII 字符且游戏版本低于 1.19 时是「ASCII 别名 + 分隔符 + 真实目录」。
	nativesDirValue string
	// dockIcon 是 macOS 的 -Xdock:icon 路径；空表示不追加。
	dockIcon     string
	librariesDir string
	classpath    []string
	clientJar    string
	assetsDir    string
	assetsIndex  string
	versionType  string
	mainClass    string
	// minecraftArguments 是 legacy 版本的整串游戏参数（1.12 及更早）。
	minecraftArguments string
	// arguments 是 1.13+ 的结构化参数。
	arguments *arguments

	env environment

	// autoMemory 表示堆上限按主机物理内存自动计算：此时用户 JVM 参数或版本 JSON 的
	// jvm 参数里已经写了 -Xmx 时不再追加默认 -Xmx。
	autoMemory   bool
	maxMemoryMB  int
	minMemoryMB  int
	metaspaceMB  int
	userJVMArgs  []string
	userGameArgs []string
	javaAgents   []string
	// extraJVMArgs 是账号级固定 JVM 参数（authlib-injector 的 -Dauthlibinjector.* 等）。
	extraJVMArgs []string

	// tuning 为 true 时追加 JVM 调优参数（G1GC、JIT、代码缓存等）。
	tuning bool
	// proxyMode / proxyURL 是网络代理设置（auto | off | manual + 代理地址）。
	proxyMode string
	proxyURL  string

	accountName      string
	accountUUID      string
	accountToken     string
	accountUserType  string
	accountClientID  string
	accountXUID      string
	accountUserProps string

	// windowWidth / windowHeight 是自定义分辨率；都为 0 表示不启用。
	windowWidth  int
	windowHeight int

	// quickPlayType / quickPlayTarget 是快速进入的目标；类型为空表示不启用。
	quickPlayType   string
	quickPlayTarget string
	// quickPlaySupported 表示游戏版本支持快速进入（1.20 / 23w14a 起）。
	quickPlaySupported bool

	// logConfigPath 是生效的日志配置文件的本地路径（1.7 及以上是实例目录的
	// log4j2.xml，老版本与回退时是 assets/log_configs/<id>）；空表示不需要日志配置。
	logConfigPath string
	// logConfigArg 是日志配置参数的原始写法（含 ${path}，通常是
	// -Dlog4j.configurationFile=${path}）；空表示不追加该参数。
	logConfigArg string

	// javaMajor 是选中 Java 的主版本，用于决定日志输出编码参数的写法与调优参数。
	javaMajor int
	// javaVersion 是选中 Java 的原始版本号（如 17.0.9），用于按补丁版本判断的调优项。
	javaVersion string
	// javaArch 是选中 Java 的架构（x86_64 / x86 / arm64）；空表示未知。
	javaArch string
	// java64 表示选中的 Java 是 64 位（架构未知时按 64 位处理）。
	java64 bool
	// physicalMemory 是主机物理内存（字节）；0 表示未知。
	physicalMemory uint64

	// bootstrapVersion 是 Forge / NeoForge 依赖的 BootstrapLauncher 版本；
	// 空表示版本链里没有它（不是 Forge / NeoForge 1.17+ 实例）。
	bootstrapVersion string

	// optiFine / forge 是版本链的依赖库里是否有 OptiFine 与 Forge / NeoForge /
	// LiteLoader，用于修正 OptiFine 的 tweakClass（见 repairOptiFineTweaker）。
	optiFine bool
	forge    bool

	// language 是设置里的界面语言（${language} 的取值）；空时取 zh-CN。
	language string

	launcherName    string
	launcherVersion string
	testMode        bool
}

// buildArguments 装配完整命令行（不含 java 可执行文件本身）。
//
// 顺序对齐 HMCL DefaultLauncher.generateCommandLine：
//  1. -Xmx<MB>m（设置里的最大内存，<=0 时用默认 2048）
//  2. -javaagent:<路径>（JavaAgents，authlib-injector 等代理包）
//  3. 账号级固定 JVM 参数（ExtraJVMArgs，authlib-injector 的 -Dauthlibinjector.* 等）
//     3.1 用户附加 JVM 参数（settings.JVMArgs）
//  4. 默认 JVM 属性：-Djava.library.path / -Dminecraft.launcher.brand /
//     -Dminecraft.launcher.version / -Dminecraft.client.jar，legacy 版本（没有
//     arguments 段）追加的平台默认参数，日志配置参数
//     （-Dlog4j.configurationFile=${path}，指向实例目录的 log4j2.xml），输出编码，
//     log4j 加固参数，平台路径 / dock 参数，代理参数，-XX:-OmitStackTraceInFastThrow，
//     FML 的两个校验开关（-Dfml.ignoreInvalidMinecraftCertificates /
//     -Dfml.ignorePatchDiscrepancies，对齐 HMCL 的默认参数；版本 JSON 的 arguments.jvm
//     里已经写了同名参数时不重复加），以及「启动参数调优」开启时的 JVM 调优参数
//  5. 版本 JSON 的 arguments.jvm（rules 过滤 + 占位符替换）
//  6. -cp <classpath>：arguments.jvm 里已经有 -cp / --class-path 就不补（现代版本自带
//     "-cp ${classpath}"）；legacy 版本没有 arguments 段，由这里补在 mainClass 前面
//  7. 主类
//  8. 游戏参数：legacy 用 minecraftArguments（按空白切分），现代用 arguments.game；
//     快速进入目标在版本 JSON 没有对应参数时补在这里；自定义分辨率启用时再补
//     --width / --height（参数里已有就不重复）
//  9. 测试模式追加 --demo（已有就不重复）
//  10. 用户附加游戏参数
func buildArguments(c *argsContext) []string {
	values := placeholderValues(c)
	if c.logConfigPath != "" {
		// ${path} 只对日志配置参数有意义（官方清单写作 -Dlog4j.configurationFile=${path}）。
		values["${path}"] = c.logConfigPath
	}
	args := make([]string, 0, 96)

	// 1. 内存与元空间。自动内存模式下用户参数或版本 JSON 已经写了 -Xmx 时跳过默认值，
	// 把堆上限交给这些参数。
	maxMemory := c.maxMemoryMB
	if maxMemory <= 0 {
		maxMemory = defaultMaxMemoryMB
	}
	if !(c.autoMemory && hasXmxArg(c)) {
		args = append(args, "-Xmx"+strconv.Itoa(maxMemory)+"m")
	}
	if c.minMemoryMB > 0 && (c.maxMemoryMB <= 0 || c.minMemoryMB <= c.maxMemoryMB) {
		args = appendDefaultPrefixed(args, nil, "-Xms", strconv.Itoa(c.minMemoryMB)+"m")
	}
	if c.metaspaceMB > 0 {
		// Java 8 之前是永久代（PermSize），之后是元空间（MetaspaceSize）。
		key := "-XX:MetaspaceSize="
		if c.javaMajor > 0 && c.javaMajor < 8 {
			key = "-XX:PermSize="
		}
		args = appendDefaultProp(args, nil, key, key+strconv.Itoa(c.metaspaceMB)+"m")
	}

	// 2. Java 代理包（authlib-injector 等）：必须在主类之前注入。
	for _, agent := range c.javaAgents {
		if a := strings.TrimSpace(agent); a != "" {
			args = append(args, "-javaagent:"+a)
		}
	}

	// 3. 账号级固定 JVM 参数（authlib-injector 的 -Dauthlibinjector.* 等）。
	for _, a := range c.extraJVMArgs {
		if strings.TrimSpace(a) != "" {
			args = append(args, a)
		}
	}

	// 3.1 用户附加 JVM 参数（原样追加，不做占位符替换）。
	for _, a := range c.userJVMArgs {
		if strings.TrimSpace(a) != "" {
			args = append(args, a)
		}
	}

	// 4. 默认 JVM 属性。先看版本 JSON 的 jvm 参数里有没有同名的，避免重复。
	var jvmArgs []string
	if c.arguments != nil {
		jvmArgs = resolveArguments(c.arguments.JVM, values, c.env)
	}
	args = appendDefaultProp(args, jvmArgs, "-Djava.library.path=", substitute("-Djava.library.path=${natives_directory}", values))
	args = appendDefaultProp(args, jvmArgs, "-Dminecraft.launcher.brand=", "-Dminecraft.launcher.brand="+c.launcherName)
	args = appendDefaultProp(args, jvmArgs, "-Dminecraft.launcher.version=", "-Dminecraft.launcher.version="+c.launcherVersion)
	args = appendDefaultProp(args, jvmArgs, "-Dminecraft.client.jar=", "-Dminecraft.client.jar="+c.clientJar)

	// 4.0 legacy 版本（没有 arguments 段）的默认平台参数，对齐 HMCL 的
	// Arguments.DEFAULT_JVM_ARGUMENTS：Windows 加 heapdump 路径，Windows 10 及以上
	// 再补 -Dos.name=Windows 10 与 -Dos.version=10.0（老版本据此识别系统版本）。
	if c.arguments == nil {
		args = appendLegacyPlatformArgs(args, jvmArgs, c)
	}

	// 4.1 日志配置参数（-Dlog4j.configurationFile=${path}）：1.7 及以上指向启动器写在
	// 实例目录的 log4j2.xml，老版本指向 assets/log_configs/<id>。版本 JSON 与用户参数里
	// 已经写了同名参数时不重复。
	if c.logConfigArg != "" && c.logConfigPath != "" {
		args = appendDefaultArg(args, jvmArgs, substitute(c.logConfigArg, values))
	}

	// 4.2 输出编码：本项目的日志窗口按 UTF-8 解码进程输出，因此把默认字符集与游戏
	// 标准输出的编码固定为 UTF-8（对齐 HMCL 用 -Dfile.encoding / -Dsun.stdout.encoding
	// 统一输出编码的做法）。Java 19 起用 stdout.encoding / stderr.encoding，更早的
	// 版本用 sun.stdout.encoding / sun.stderr.encoding。
	args = appendDefaultProp(args, jvmArgs, "-Dfile.encoding=", "-Dfile.encoding=UTF-8")
	if c.javaMajor >= 19 {
		args = appendDefaultProp(args, jvmArgs, "-Dstdout.encoding=", "-Dstdout.encoding=UTF-8")
		args = appendDefaultProp(args, jvmArgs, "-Dstderr.encoding=", "-Dstderr.encoding=UTF-8")
	} else {
		args = appendDefaultProp(args, jvmArgs, "-Dsun.stdout.encoding=", "-Dsun.stdout.encoding=UTF-8")
		args = appendDefaultProp(args, jvmArgs, "-Dsun.stderr.encoding=", "-Dsun.stderr.encoding=UTF-8")
	}

	// 4.2.1 log4j2 的 RCE 加固参数（对齐 HMCL DefaultLauncher 的三个 trustURLCodebase
	// 与 formatMsgNoLookups 默认值）。
	args = appendDefaultProp(args, jvmArgs, "-Djava.rmi.server.useCodebaseOnly=", "-Djava.rmi.server.useCodebaseOnly=true")
	args = appendDefaultProp(args, jvmArgs, "-Dcom.sun.jndi.rmi.object.trustURLCodebase=", "-Dcom.sun.jndi.rmi.object.trustURLCodebase=false")
	args = appendDefaultProp(args, jvmArgs, "-Dcom.sun.jndi.cosnaming.object.trustURLCodebase=", "-Dcom.sun.jndi.cosnaming.object.trustURLCodebase=false")
	args = appendDefaultProp(args, jvmArgs, "-Dlog4j2.formatMsgNoLookups=", "-Dlog4j2.formatMsgNoLookups=true")

	// 4.2.2 平台路径与 dock 参数：非 Windows 把 user.home 指到游戏目录的上级（避免在
	// 用户主目录留下 .minecraft 之类的文件）；macOS 设置 dock 名称（对齐 HMCL）。
	if c.env.OS != osWindows && c.rootDir != "" {
		args = appendDefaultProp(args, jvmArgs, "-Duser.home=", "-Duser.home="+filepath.Dir(c.rootDir))
	}
	if c.env.OS == osOSX {
		args = appendDefaultProp(args, jvmArgs, "-Xdock:name=", "-Xdock:name=Minecraft "+c.displayName())
		// dock 图标取资源索引里的 icons/minecraft.icns（对齐 HMCL DefaultLauncher）。
		if c.dockIcon != "" {
			args = appendDefaultProp(args, jvmArgs, "-Xdock:icon=", "-Xdock:icon="+c.dockIcon)
		}
	}

	// 4.2.3 代理参数：把启动器自身的代理设置传给游戏（对齐 HMCL DefaultLauncher）。
	args = appendProxyArgs(args, jvmArgs, c.proxyMode, c.proxyURL)

	// 4.3 崩溃日志保真：HMCL 默认关闭 OmitStackTraceInFastThrow，避免 HotSpot 把反复
	// 抛出的异常优化成没有堆栈的异常（日志与崩溃报告里看不到出错位置）。
	if !hasOption(args, "OmitStackTraceInFastThrow") && !hasOption(jvmArgs, "OmitStackTraceInFastThrow") {
		args = append(args, "-XX:-OmitStackTraceInFastThrow")
	}

	// 4.4 FML 的校验开关（对齐 HMCL DefaultLauncher）：OptiFine 会改写客户端类，FML 的
	// 二进制补丁校验发现校验和不一致时直接退出（「There is a binary discrepancy …」），
	// 因此装了 OptiFine 的 Forge 实例必须忽略该差异。版本 JSON 与用户参数里已经写了
	// 同名参数时不重复追加。
	args = appendDefaultProp(args, jvmArgs, "-Dfml.ignoreInvalidMinecraftCertificates=", "-Dfml.ignoreInvalidMinecraftCertificates=true")
	args = appendDefaultProp(args, jvmArgs, "-Dfml.ignorePatchDiscrepancies=", "-Dfml.ignorePatchDiscrepancies=true")

	// 4.5 启动参数调优（默认开启，Settings.Launch.Tuning 可关闭）。
	if c.tuning {
		args = appendTuningArgs(args, jvmArgs, c)
	}

	// 5. 版本 JSON 的 jvm 参数。Forge / NeoForge 的 BootstrapLauncher 需要修正
	// -DignoreList（见 repairIgnoreList）。
	jvmArgs = repairIgnoreList(jvmArgs, c)
	args = append(args, jvmArgs...)

	// 6. classpath：现代版本的 arguments.jvm 里已经有 -cp ${classpath}，不重复补。
	if !hasClasspathFlag(args) {
		args = append(args, "-cp", strings.Join(c.classpath, classpathSeparator(c.env.OS)))
	}

	// 7. 主类。
	args = append(args, c.mainClass)

	// 8. 游戏参数。
	gameArgs := make([]string, 0, 32)
	if strings.TrimSpace(c.minecraftArguments) != "" {
		// legacy（1.12 及更早）：整串参数按空白切分，再逐个替换占位符。
		for _, token := range tokenize(c.minecraftArguments) {
			gameArgs = append(gameArgs, substitute(token, values))
		}
	}
	if c.arguments != nil {
		gameArgs = append(gameArgs, resolveArguments(c.arguments.Game, values, c.env)...)
	}
	gameArgs = repairOptiFineTweaker(gameArgs, c.optiFine, c.forge)
	// 快速进入：现代版本 JSON 自带带特性的 --quickPlaySingleplayer / --quickPlayMultiplayer
	// 参数，设置特性后由上面的 resolveArguments 生成；版本 JSON 没有这些参数时在这里补。
	gameArgs = appendQuickPlayArgs(gameArgs, c)
	args = append(args, gameArgs...)
	// 自定义分辨率：版本 JSON 里带 has_custom_resolution 规则的参数已经给出
	// --width / --height（老版本没有这段参数），参数里没有时在这里补上。
	if c.windowWidth > 0 && c.windowHeight > 0 && !containsArg(args, "--width") {
		args = append(args, "--width", strconv.Itoa(c.windowWidth), "--height", strconv.Itoa(c.windowHeight))
	}

	// 9. 测试模式（HMCL 的「测试游戏」）：追加 --demo 进入试玩模式。
	if c.testMode && !containsArg(args, "--demo") {
		args = append(args, "--demo")
	}

	// 10. 用户附加游戏参数（原样追加）。
	for _, a := range c.userGameArgs {
		if strings.TrimSpace(a) != "" {
			args = append(args, a)
		}
	}

	// 11. 去掉当前 Java 不接受的参数（对齐 HMCL DefaultLauncher.getForbiddens）。
	return removeForbiddenArgs(args, c.javaMajor)
}

// removeForbiddenArgs 去掉选中 Java 不接受的参数。
//
// Java 9 起移除了 `-Xincgc`，JVM 遇到它会以「Unrecognized VM option 'Xincgc'」直接
// 退出；版本 JSON（老整合包）与用户参数里都可能写着它，这里统一删掉（对齐 HMCL
// DefaultLauncher 的 forbiddens 表）。
func removeForbiddenArgs(args []string, javaMajor int) []string {
	if javaMajor < 9 {
		return args
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		if a == "-Xincgc" {
			continue
		}
		out = append(out, a)
	}
	return out
}

// displayName 返回实例的展示名：优先版本 JSON 目录名之外的实例名，没有时用实例 id。
func (c *argsContext) displayName() string {
	if name := strings.TrimSpace(c.instanceName); name != "" {
		return name
	}
	return c.instanceID
}

// appendLegacyPlatformArgs 追加 legacy 版本（没有 arguments 段）的默认平台参数。
//
// 对齐 HMCL Arguments.DEFAULT_JVM_ARGUMENTS：Windows 关闭 Intel 驱动下的
// heapdump 路径技巧（MojangTricksIntelDriversForPerformance），Windows 10 及以上
// 再把 -Dos.name / -Dos.version 固定成 10（老版本据此选择系统相关的行为）。
func appendLegacyPlatformArgs(args, jvmArgs []string, c *argsContext) []string {
	if c.env.OS != osWindows {
		return args
	}
	args = appendDefaultArg(args, jvmArgs, "-XX:HeapDumpPath=MojangTricksIntelDriversForPerformance_javaw.exe_minecraft.exe.heapdump")
	if strings.HasPrefix(c.env.OSVersion, "10.") {
		args = appendDefaultProp(args, jvmArgs, "-Dos.name=", "-Dos.name=Windows 10")
		args = appendDefaultProp(args, jvmArgs, "-Dos.version=", "-Dos.version=10.0")
	}
	return args
}

// appendQuickPlayArgs 在版本 JSON 没有生成快速进入参数时把它们补在游戏参数末尾。
//
// 现代版本（1.20 起）的版本 JSON 自带带特性的 --quickPlaySingleplayer /
// --quickPlayMultiplayer，设置特性后已经出现在 gameArgs 里；版本 JSON 没有这段参数时
// 在这里补。1.20 之前的版本没有快速进入参数，多人游戏退回 `--server` / `--port`
// （对齐 HMCL DefaultLauncher：快速进入服务器在旧版本上用直接进服参数实现），
// 快速进入存档在旧版本上不支持（Prepare 会给出提示）。
func appendQuickPlayArgs(gameArgs []string, c *argsContext) []string {
	kind := strings.TrimSpace(c.quickPlayType)
	target := strings.TrimSpace(c.quickPlayTarget)
	if kind == "" || target == "" {
		return gameArgs
	}
	if !c.quickPlaySupported {
		if kind != quickPlayMultiplayer {
			return gameArgs
		}
		host, port, ok := splitServerAddress(target)
		if !ok {
			return gameArgs
		}
		if !containsArg(gameArgs, "--server") {
			gameArgs = append(gameArgs, "--server", host)
		}
		if !containsArg(gameArgs, "--port") {
			gameArgs = append(gameArgs, "--port", port)
		}
		return gameArgs
	}
	switch kind {
	case quickPlaySingleplayer:
		if !containsArg(gameArgs, "--quickPlaySingleplayer") {
			gameArgs = append(gameArgs, "--quickPlaySingleplayer", target)
		}
	case quickPlayMultiplayer:
		if !containsArg(gameArgs, "--quickPlayMultiplayer") {
			gameArgs = append(gameArgs, "--quickPlayMultiplayer", target)
		}
	}
	return gameArgs
}

// defaultServerPort 是服务器地址里没有写端口时的默认端口。
const defaultServerPort = "25565"

// splitServerAddress 把服务器地址拆成主机与端口（对齐 HMCL ServerAddress.parse 的用法）。
//
// 支持 `host`、`host:port`、`[::1]:port`；地址后面的查询参数与片段被忽略（老版本
// 的 `--server` / `--port` 不接受它们）。主机为空或端口不是 1–65535 的数字时返回 false。
func splitServerAddress(raw string) (host, port string, ok bool) {
	addr := strings.TrimSpace(raw)
	if idx := strings.IndexAny(addr, "?#"); idx >= 0 {
		addr = strings.TrimSpace(addr[:idx])
	}
	if addr == "" {
		return "", "", false
	}
	host, port = addr, defaultServerPort
	if strings.HasPrefix(addr, "[") {
		end := strings.Index(addr, "]")
		if end < 0 {
			return "", "", false
		}
		host = addr[1:end]
		rest := addr[end+1:]
		if rest != "" {
			if !strings.HasPrefix(rest, ":") {
				return "", "", false
			}
			port = rest[1:]
		}
	} else if idx := strings.LastIndex(addr, ":"); idx >= 0 {
		host, port = addr[:idx], addr[idx+1:]
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return "", "", false
	}
	if port == "" {
		port = defaultServerPort
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", "", false
	}
	return host, strconv.Itoa(n), true
}

// appendTuningArgs 追加 HMCL 的 JVM 调优参数（对齐 DefaultLauncher 的优化组）。
//
// 全部走「已有同名选项就不追加」的默认值语义：用户 JVM 参数或版本 JSON 里已经指定
// 过的选项一律保留原值。
func appendTuningArgs(args, jvmArgs []string, c *argsContext) []string {
	javaMajor := c.javaMajor

	args = appendUnstableBoolDefault(args, jvmArgs, "UnlockExperimentalVMOptions", true)
	args = appendUnstableBoolDefault(args, jvmArgs, "UnlockDiagnosticVMOptions", true)

	// G1GC 一组：Java 8 起，且用户 / 版本 JSON 没有显式选过垃圾回收器。
	if javaMajor >= 8 && !hasGCChoice(args, jvmArgs) {
		args = appendUnstableBoolDefault(args, jvmArgs, "UseG1GC", true)
		args = appendUnstableValueDefault(args, jvmArgs, "G1MixedGCCountTarget", "5")
		args = appendUnstableValueDefault(args, jvmArgs, "G1NewSizePercent", "20")
		args = appendUnstableValueDefault(args, jvmArgs, "G1ReservePercent", "20")
		args = appendUnstableValueDefault(args, jvmArgs, "MaxGCPauseMillis", "50")
		args = appendUnstableValueDefault(args, jvmArgs, "G1HeapRegionSize", "32m")
	}

	// JIT 一组：老版本方法内联上限放宽；64 位且物理内存大于 4 GiB 时再放宽编译与
	// 代码缓存限制（代码缓存默认太小会引起频繁的反优化与重新编译）。
	if javaMajor > 0 && javaMajor <= 8 {
		args = appendUnstableValueDefault(args, jvmArgs, "MaxInlineLevel", "15")
	}
	if c.java64 && c.physicalMemory > 4<<30 {
		args = appendUnstableBoolDefault(args, jvmArgs, "DontCompileHugeMethods", false)
		args = appendUnstableValueDefault(args, jvmArgs, "MaxNodeLimit", "240000")
		args = appendUnstableValueDefault(args, jvmArgs, "NodeLimitFudgeFactor", "8000")
		args = appendUnstableValueDefault(args, jvmArgs, "TieredCompileTaskTimeout", "10000")
		args = appendUnstableValueDefault(args, jvmArgs, "ReservedCodeCacheSize", "400M")
		if javaMajor >= 9 {
			args = appendUnstableValueDefault(args, jvmArgs, "NonNMethodCodeHeapSize", "12M")
			args = appendUnstableValueDefault(args, jvmArgs, "ProfiledCodeHeapSize", "194M")
		}
		if javaMajor >= 8 {
			args = appendUnstableValueDefault(args, jvmArgs, "NmethodSweepActivity", "1")
		}
	}

	if c.java64 && javaMajor >= 25 && javaMajor <= 26 {
		args = appendUnstableBoolDefault(args, jvmArgs, "UseCompactObjectHeaders", true)
	}

	if shouldDisableBase64Intrinsics(c.javaArch, javaMajor, c.javaVersion) {
		args = appendUnstableBoolDefault(args, jvmArgs, "UseBASE64Intrinsics", false)
	}

	// 32 位 JVM 的默认线程栈只有 320KB（64 位为 1MB），1.13 之后会因此 StackOverflow。
	if !c.java64 {
		args = appendDefaultPrefixed(args, jvmArgs, "-Xss", "1m")
	}

	if javaMajor == 16 {
		args = appendDefaultProp(args, jvmArgs, "--illegal-access=", "--illegal-access=permit")
	}
	if javaMajor == 24 || javaMajor == 25 {
		args = appendDefaultProp(args, jvmArgs, "--sun-misc-unsafe-memory-access=", "--sun-misc-unsafe-memory-access=allow")
	}
	return args
}

// shouldDisableBase64Intrinsics 判断是否要关闭 Base64 内联（对齐 HMCL
// Base64Utils.shouldDisableBase64Intrinsics 的版本区间）。
//
// 只影响 x86_64 的 Java，且只覆盖受影响的版本区间；版本号解析不出来时按不关闭处理。
func shouldDisableBase64Intrinsics(arch string, javaMajor int, javaVersion string) bool {
	if normalizeArchName(arch) != "x86_64" {
		return false
	}
	before := func(limit string) bool {
		if strings.TrimSpace(javaVersion) == "" {
			return false
		}
		return java.CompareVersions(javaVersion, limit) < 0
	}
	switch javaMajor {
	case 18, 19, 20, 22, 23, 24, 26:
		return true
	case 17:
		return java.CompareVersions(javaVersion, "17.0.6") >= 0 && before("17.0.21.1")
	case 21:
		return before("21.0.13.1")
	case 25:
		return before("25.0.5.1")
	case 27:
		return before("27.0.1.1")
	default:
		return false
	}
}

// hasGCChoice 判断参数里是否已经显式选过垃圾回收器（-XX:-UseG1GC 或任意 -XX:+Use*GC）。
func hasGCChoice(args, jvmArgs []string) bool {
	for _, group := range [][]string{args, jvmArgs} {
		for _, a := range group {
			if a == "-XX:-UseG1GC" {
				return true
			}
			if strings.HasPrefix(a, "-XX:+Use") && strings.HasSuffix(a, "GC") {
				return true
			}
		}
	}
	return false
}

// proxyAuto / proxyOff / proxyManual 与配置里的代理模式取值一致。
const (
	proxyAuto   = "auto"
	proxyOff    = "off"
	proxyManual = "manual"
)

// appendProxyArgs 按网络代理设置追加 JVM 代理参数（对齐 HMCL DefaultLauncher）。
//
// 参数里已经有代理相关的开关时不追加；manual 模式下 http(s) 代理写
// -Dhttp.proxyHost / -Dhttps.proxyHost 一组，socks 代理写 -DsocksProxyHost 一组；
// auto 模式交给 JVM 读系统代理设置。
func appendProxyArgs(args, jvmArgs []string, mode, rawURL string) []string {
	if hasProxyArg(args) || hasProxyArg(jvmArgs) {
		return args
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case proxyOff:
		return args
	case proxyManual:
		parsed, err := url.Parse(strings.TrimSpace(rawURL))
		if err != nil || parsed.Host == "" {
			return args
		}
		host := parsed.Hostname()
		port := parsed.Port()
		scheme := strings.ToLower(parsed.Scheme)
		switch {
		case scheme == "socks" || scheme == "socks5" || scheme == "socks5h":
			if port == "" {
				port = "1080"
			}
			args = append(args, "-DsocksProxyHost="+host, "-DsocksProxyPort="+port)
			if parsed.User != nil {
				password, _ := parsed.User.Password()
				args = append(args,
					"-Djava.net.socks.username="+parsed.User.Username(),
					"-Djava.net.socks.password="+password)
			}
		case scheme == "http" || scheme == "https":
			if port == "" {
				if scheme == "https" {
					port = "443"
				} else {
					port = "80"
				}
			}
			args = append(args,
				"-Dhttp.proxyHost="+host, "-Dhttp.proxyPort="+port,
				"-Dhttps.proxyHost="+host, "-Dhttps.proxyPort="+port)
			if parsed.User != nil {
				password, _ := parsed.User.Password()
				args = append(args,
					"-Dhttp.proxyUser="+parsed.User.Username(),
					"-Dhttp.proxyPassword="+password,
					"-Dhttps.proxyUser="+parsed.User.Username(),
					"-Dhttps.proxyPassword="+password)
			}
		}
		return args
	default:
		return append(args, "-Djava.net.useSystemProxies=true")
	}
}

// hasProxyArg 判断参数里是否已经有代理相关的开关。
func hasProxyArg(args []string) bool {
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "-Djava.net.useSystemProxies="),
			strings.HasPrefix(a, "-Dhttp.proxy"),
			strings.HasPrefix(a, "-Dhttps.proxy"),
			strings.HasPrefix(a, "-DsocksProxy"),
			strings.HasPrefix(a, "-Djava.net.socks."):
			return true
		}
	}
	return false
}

// appendUnstableBoolDefault 追加 -XX:+<key> / -XX:-<key>：已有同名选项时不追加
// （对齐 HMCL CommandBuilder.addUnstableDefault）。
func appendUnstableBoolDefault(args, jvmArgs []string, key string, value bool) []string {
	if hasUnstableOption(args, jvmArgs, key) {
		return args
	}
	if value {
		return append(args, "-XX:+"+key)
	}
	return append(args, "-XX:-"+key)
}

// appendUnstableValueDefault 追加 -XX:<key>=<value>：已有同名选项时不追加。
func appendUnstableValueDefault(args, jvmArgs []string, key, value string) []string {
	if hasUnstableOption(args, jvmArgs, key) {
		return args
	}
	return append(args, "-XX:"+key+"="+value)
}

// hasUnstableOption 判断参数里是否已有某个 -XX 选项（-XX:key=值 / -XX:+key / -XX:-key）。
func hasUnstableOption(args, jvmArgs []string, key string) bool {
	prefix := "-XX:" + key
	for _, a := range args {
		if isUnstableOption(a, prefix) {
			return true
		}
	}
	for _, a := range jvmArgs {
		if isUnstableOption(a, prefix) {
			return true
		}
	}
	return false
}

// isUnstableOption 判断参数 arg 是否就是 -XX:<prefix> 形式的选项。
func isUnstableOption(arg, prefix string) bool {
	if !strings.HasPrefix(arg, prefix) {
		return false
	}
	rest := arg[len(prefix):]
	return rest == "" || strings.HasPrefix(rest, "=") || strings.HasPrefix(rest, "+") || strings.HasPrefix(rest, "-")
}

// hasXmxArg 判断用户附加 JVM 参数或版本 JSON 的 jvm 参数里是否已经写了 -Xmx。
// 只按令牌前缀判断：版本 JSON 里可能是 -Xmx2G 这类具体值。
func hasXmxArg(c *argsContext) bool {
	for _, a := range c.userJVMArgs {
		if strings.HasPrefix(strings.TrimSpace(a), "-Xmx") {
			return true
		}
	}
	if c.arguments != nil {
		for _, arg := range c.arguments.JVM {
			for _, v := range arg.Values {
				if strings.HasPrefix(strings.TrimSpace(v), "-Xmx") {
					return true
				}
			}
		}
	}
	return false
}

// appendDefaultPrefixed 追加「前缀 + 取值」形式的默认参数（如 -Xms1024m、-Xss1m）：
// 参数里已有同前缀的选项时不重复追加（对齐 HMCL CommandBuilder.addDefault 的写法：
// 选项与其取值拼成一个参数）。
func appendDefaultPrefixed(args, existing []string, prefix, value string) []string {
	for _, group := range [][]string{args, existing} {
		for _, a := range group {
			if strings.HasPrefix(a, prefix) {
				return args
			}
		}
	}
	return append(args, prefix+value)
}

// OptiFine 的 tweakClass 取值。
const (
	// optiFineTweaker 是独立安装（原版 + OptiFine）用的 tweakClass。
	optiFineTweaker = "optifine.OptiFineTweaker"
	// optiFineForgeTweaker 是与 Forge / LiteLoader 组合时用的 tweakClass。
	optiFineForgeTweaker = "optifine.OptiFineForgeTweaker"
)

// repairOptiFineTweaker 修正 OptiFine 的 tweakClass（对齐 HMCL LaunchManifestNormalizer）。
//
// OptiFine 的独立 tweaker 会把 --gameDir / --assetsDir / --version 再追加进启动参数，
// 而 LaunchWrapper 会把所有 tweaker 的启动参数拼在一起：装了 Forge（或 LiteLoader）时
// 这会让游戏收到重复的 --version 而启动失败，因此与 Forge 组合时改用
// optifine.OptiFineForgeTweaker（它的启动参数为空）。同一个 tweakClass 只保留一条。
func repairOptiFineTweaker(gameArgs []string, optiFine, forge bool) []string {
	if !optiFine {
		return gameArgs
	}
	want := optiFineTweaker
	if forge || hasForgeTweaker(gameArgs) {
		want = optiFineForgeTweaker
	}
	out := make([]string, 0, len(gameArgs)+2)
	replaced := false
	for i := 0; i < len(gameArgs); i++ {
		if gameArgs[i] != "--tweakClass" || i+1 >= len(gameArgs) {
			out = append(out, gameArgs[i])
			continue
		}
		value := gameArgs[i+1]
		i++
		if value != optiFineTweaker && value != optiFineForgeTweaker {
			out = append(out, "--tweakClass", value)
			continue
		}
		if replaced {
			// 重复的 OptiFine tweakClass：只保留第一条。
			continue
		}
		replaced = true
		out = append(out, "--tweakClass", want)
	}
	if !replaced {
		out = append(out, "--tweakClass", want)
	}
	return out
}

// hasForgeTweaker 判断游戏参数里是否已经有 Forge 的 tweakClass。
func hasForgeTweaker(gameArgs []string) bool {
	for i := 0; i+1 < len(gameArgs); i++ {
		if gameArgs[i] != "--tweakClass" {
			continue
		}
		switch gameArgs[i+1] {
		case "net.minecraftforge.legacy._1_5_2.LibraryFixerTweaker",
			"cpw.mods.fml.common.launcher.FMLTweaker",
			"net.minecraftforge.fml.common.launcher.FMLTweaker":
			return true
		}
	}
	return false
}

// bootstrapLauncherMain 是 Forge / NeoForge 1.17+ 的主类。
const bootstrapLauncherMain = "cpw.mods.bootstraplauncher.BootstrapLauncher"

// bootstrapExactIgnoreListVersion 是 BootstrapLauncher 采用「只按 classpath 文件名匹配
// ignoreList」的版本（对齐 HMCL 的判定）。
const bootstrapExactIgnoreListVersion = "0.1.17"

// repairIgnoreList 修正 Forge / NeoForge（BootstrapLauncher）的 -DignoreList 参数。
//
// BootstrapLauncher 用 ignoreList 决定哪些 classpath 条目不当成模块加载。Forge 生成的
// 清单里写的是 ${version_name}.jar，实例改名后与实际的客户端 jar 名对不上，原版客户端
// jar 就会被当成模块加载，并与打过补丁的客户端 jar 冲突（模块解析失败）。
//
// 处理方式对齐 HMCL：
//   - BootstrapLauncher 0.1.17 及以上只按文件名匹配，把客户端 jar 的文件名补进列表即可；
//   - 更早的版本按完整路径做子串匹配，把列表里的词换成命中的 classpath 绝对路径，
//     避免游戏目录路径里的普通单词（如 asm）把无关的库也忽略掉。
func repairIgnoreList(jvmArgs []string, c *argsContext) []string {
	if strings.TrimSpace(c.mainClass) != bootstrapLauncherMain {
		return jvmArgs
	}
	clientName := filepath.Base(c.clientJar)
	if clientName == "" {
		return jvmArgs
	}
	legacy := c.bootstrapVersion != "" &&
		java.CompareVersions(c.bootstrapVersion, bootstrapExactIgnoreListVersion) < 0

	for i, arg := range jvmArgs {
		if !strings.HasPrefix(arg, "-DignoreList=") {
			continue
		}
		list := arg[len("-DignoreList="):]
		fixed := appendIgnoreName(list, clientName)
		if legacy {
			fixed = exactIgnoreList(list, c.classpath, c.clientJar)
		}
		if fixed == list {
			return jvmArgs
		}
		out := make([]string, len(jvmArgs))
		copy(out, jvmArgs)
		out[i] = "-DignoreList=" + fixed
		return out
	}
	return jvmArgs
}

// appendIgnoreName 在 ignoreList 里补上客户端 jar 的文件名（已有就不重复添加）。
func appendIgnoreName(list, clientName string) string {
	for _, item := range strings.Split(list, ",") {
		if strings.TrimSpace(item) == clientName {
			return list
		}
	}
	return list + "," + clientName
}

// exactIgnoreList 把按子串匹配的 ignoreList 换成精确的 classpath 路径。
//
// 第一个条目固定是客户端 jar（对齐 HMCL 保留 ${primary_jar} 的做法），其余是文件名
// 命中任意忽略词的库。
func exactIgnoreList(list string, classpath []string, clientJar string) string {
	tokens := make([]string, 0, 8)
	for _, token := range strings.Split(list, ",") {
		if token = strings.TrimSpace(token); token != "" {
			tokens = append(tokens, token)
		}
	}
	entries := make([]string, 0, len(classpath)+1)
	entries = append(entries, clientJar)
	seen := map[string]bool{clientJar: true}
	for _, entry := range classpath {
		if seen[entry] {
			continue
		}
		name := filepath.Base(entry)
		for _, token := range tokens {
			if strings.Contains(name, token) {
				entries = append(entries, entry)
				seen[entry] = true
				break
			}
		}
	}
	return strings.Join(entries, ",")
}

// placeholderValues 生成占位符取值表（键带 ${}，与参数里的写法一致）。
//
// 取值对齐 HMCL DefaultLauncher.getConfigurations：
//   - 离线账号：${auth_access_token} / ${auth_session} 用 "0"，${user_type} 用 "legacy"，
//     ${user_properties} 用 "{}"；提供了 AccessToken / UserType 时按账号取值，
//     UserProperties 非空时取该 JSON 串（外置账号把 Yggdrasil 的 user.properties 用上）；
//   - ${clientid} / ${auth_xuid} 只在账号给出对应字段时提供（微软登录），否则保持原样；
//   - ${game_assets}：老版本（virtual / map_to_resources 索引）用 assets/virtual/<index>，
//     该目录存在时才用，否则退回 assets_root（对齐 HMCL getActualAssetDirectory）；
//   - ${game_directory} 是实际工作目录：版本隔离时为 <gameDir>/versions/<id>；
//   - ${resolution_width} / ${resolution_height} 在启用自定义分辨率时取设置的尺寸。
func placeholderValues(c *argsContext) map[string]string {
	assetsRoot := c.assetsDir
	gameAssets := assetsRoot
	if c.assetsIndex != "" {
		if virtual := filepath.Join(assetsRoot, "virtual", c.assetsIndex); isDir(virtual) {
			gameAssets = virtual
		}
	}

	versionType := c.versionType
	if versionType == "" {
		versionType = "release"
	}
	assetsIndex := c.assetsIndex
	if assetsIndex == "" {
		assetsIndex = "legacy"
	}

	accessToken := c.accountToken
	if accessToken == "" {
		accessToken = "0"
	}
	session := "0"
	if c.accountToken != "" {
		// 官方启动器的旧版参数写法：token:<accessToken>:<uuid>。
		session = "token:" + c.accountToken + ":" + c.accountUUID
	}
	userType := c.accountUserType
	if userType == "" {
		userType = "legacy"
	}
	userProperties := strings.TrimSpace(c.accountUserProps)
	if userProperties == "" {
		userProperties = "{}"
	}
	resolutionWidth, resolutionHeight := defaultResolutionWidth, defaultResolutionHeight
	if c.windowWidth > 0 && c.windowHeight > 0 {
		resolutionWidth = strconv.Itoa(c.windowWidth)
		resolutionHeight = strconv.Itoa(c.windowHeight)
	}

	sep := classpathSeparator(c.env.OS)
	fileSep := fileSeparator(c.env.OS)

	values := map[string]string{
		// 官方启动器定义的占位符。
		"${auth_player_name}":    c.accountName,
		"${auth_session}":        session,
		"${auth_access_token}":   accessToken,
		"${auth_uuid}":           c.accountUUID,
		"${version_name}":        c.instanceID,
		"${profile_name}":        "Minecraft",
		"${version_type}":        versionType,
		"${game_directory}":      c.gameDir,
		"${user_type}":           userType,
		"${user_properties}":     userProperties,
		"${assets_root}":         assetsRoot,
		"${game_assets}":         gameAssets,
		"${assets_index_name}":   assetsIndex,
		"${resolution_width}":    resolutionWidth,
		"${resolution_height}":   resolutionHeight,
		"${library_directory}":   c.librariesDir,
		"${classpath_separator}": sep,
		"${classpath}":           strings.Join(c.classpath, sep),
		"${primary_jar}":         c.clientJar,
		"${primary_jar_name}":    filepath.Base(c.clientJar),
		"${natives_directory}":   c.nativesDirectoryValue(),
		"${language}":            c.languageValue(),

		// HMCL 自定义的占位符（旧式写法，模组包的 arguments 可能用到）。
		"${libraries_directory}": c.librariesDir,
		"${file_separator}":      fileSep,
		"${launcher_name}":       c.launcherName,
		"${launcher_version}":    c.launcherVersion,

		// 快速进入：目标取实例设置里的值，未启用时取空串（而非保留 ${...} 原文）。
		// 快速进入的日志文件固定落在工作目录的 logs/ 下（1.20 起版本 JSON 会在
		// has_quick_plays_support 生效时追加 --quickPlayPath ${quickPlayPath}）。
		"${quickPlaySingleplayer}": c.quickPlayValue(quickPlaySingleplayer),
		"${quickPlayMultiplayer}":  c.quickPlayValue(quickPlayMultiplayer),
		"${quickPlayRealms}":       "",
		"${quickPlayPath}":         filepath.Join(c.gameDir, "logs", "quickplay.log"),
	}
	// 微软登录才有的字段：账号没给出时保持 ${...} 原文。
	if c.accountClientID != "" {
		values["${clientid}"] = c.accountClientID
	}
	if c.accountXUID != "" {
		values["${auth_xuid}"] = c.accountXUID
	}
	return values
}

// nativesDirectoryValue 返回 ${natives_directory} 的取值：通常是 natives 目录本身，
// Linux / macOS 下需要 ASCII 别名时是「别名 + 路径分隔符 + 真实目录」。
func (c *argsContext) nativesDirectoryValue() string {
	if v := strings.TrimSpace(c.nativesDirValue); v != "" {
		return v
	}
	return c.nativesDir
}

// languageValue 返回 ${language} 的取值：设置里的界面语言，缺省 zh-CN。
func (c *argsContext) languageValue() string {
	if v := strings.TrimSpace(c.language); v != "" {
		return v
	}
	return defaultLanguage
}

// quickPlayValue 返回指定快速进入类型的占位符取值：类型匹配且版本支持时取目标值，
// 其余情况为空串。
func (c *argsContext) quickPlayValue(kind string) string {
	if !c.quickPlaySupported || c.quickPlayType != kind {
		return ""
	}
	return strings.TrimSpace(c.quickPlayTarget)
}

// substitute 把字符串里的 ${...} 占位符替换成取值表里的值。
//
// 未提供的占位符保持原样（对齐 HMCL StringArgument：keys.getOrDefault(entry, entry)），
// 这样遇到未实现的占位符时，日志仍能反映原始写法。
func substitute(s string, values map[string]string) string {
	if !strings.Contains(s, "${") {
		return s
	}
	return placeholderPattern.ReplaceAllStringFunc(s, func(m string) string {
		if v, ok := values[m]; ok {
			return v
		}
		return m
	})
}

// resolveArguments 把 arguments.game / arguments.jvm 的条目按 rules 过滤并替换占位符。
func resolveArguments(items []argument, values map[string]string, e environment) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if !ruleAllows(item.Rules, e) {
			continue
		}
		for _, v := range item.Values {
			out = append(out, substitute(v, values))
		}
	}
	return out
}

// appendDefaultProp 在「已加入的参数」与「版本 JSON 的 jvm 参数」里都没有同前缀参数时
// 才追加（对齐 HMCL CommandBuilder.addDefault：已被用户或版本 JSON 显式写出的默认值不重复追加）。
func appendDefaultProp(args, existing []string, prefix, value string) []string {
	for _, a := range args {
		if strings.HasPrefix(a, prefix) {
			return args
		}
	}
	for _, a := range existing {
		if strings.HasPrefix(a, prefix) {
			return args
		}
	}
	return append(args, value)
}

// appendDefaultArg 追加一条「键=值」形式的默认参数：已有同前缀的参数时不重复追加。
//
// 用于版本 JSON 的 logging.client.argument 这类写法固定的参数：参数里没有 '=' 时
// 按整串比较。
func appendDefaultArg(args, existing []string, arg string) []string {
	prefix := arg
	if idx := strings.Index(arg, "="); idx > 0 {
		prefix = arg[:idx+1]
	}
	return appendDefaultProp(args, existing, prefix, arg)
}

// hasOption 判断参数里是否已经有某个 JVM 选项（忽略 -XX:+ / -XX:- 的正负号差异）。
func hasOption(args []string, name string) bool {
	for _, a := range args {
		if strings.Contains(a, name) {
			return true
		}
	}
	return false
}

// hasClasspathFlag 判断参数里是否已经有 -cp / -classpath / --class-path。
func hasClasspathFlag(args []string) bool {
	for _, a := range args {
		switch a {
		case "-cp", "-classpath", "--class-path":
			return true
		}
	}
	return false
}

// containsArg 判断参数里是否已有某一项。
func containsArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

// classpathSeparator 返回 classpath 分隔符（Windows ';'，其它 ':'）。
func classpathSeparator(osName string) string {
	if osName == osWindows {
		return ";"
	}
	return ":"
}

// fileSeparator 返回 ${file_separator} 的取值。
func fileSeparator(osName string) string {
	if osName == osWindows {
		return `\`
	}
	return "/"
}

// tokenize 按空白切分参数串，尊重单/双引号与反斜杠转义（对齐 HMCL StringUtils.tokenize）。
//
// legacy 版本的 minecraftArguments 是一整串（如 `--username ${auth_player_name}
// --version ${version_name} ...`），占位符替换前要先切成一个个参数。
func tokenize(s string) []string {
	out := make([]string, 0, 16)
	var cur strings.Builder
	inToken := false
	var quote rune

	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			if r == '\\' && quote == '"' && i+1 < len(runes) {
				i++
				cur.WriteRune(runes[i])
				continue
			}
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			inToken = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inToken {
				out = append(out, cur.String())
				cur.Reset()
				inToken = false
			}
		case r == '\\' && i+1 < len(runes):
			i++
			cur.WriteRune(runes[i])
			inToken = true
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		out = append(out, cur.String())
	}
	return out
}

// isDir 判断 path 是否是存在的目录。
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
