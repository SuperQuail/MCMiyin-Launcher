package launch

import (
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
	// defaultLanguage 是 ${language} 的取值（与界面语言一致）。
	defaultLanguage = "zh-CN"
	// 未启用自定义分辨率时 ${resolution_width} / ${resolution_height} 取
	// Minecraft 的默认窗口尺寸（对齐 HMCL 的默认值）。
	defaultResolutionWidth  = "854"
	defaultResolutionHeight = "480"
)

// placeholderPattern 匹配参数里的 ${...} 占位符（对齐 HMCL StringArgument 的正则）。
var placeholderPattern = regexp.MustCompile(`\$\{(.*?)}`)

// argsContext 是装配参数需要的全部输入（字段多，集中放一个结构体避免超长签名）。
type argsContext struct {
	instanceID   string
	gameDir      string
	nativesDir   string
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

	maxMemoryMB  int
	userJVMArgs  []string
	userGameArgs []string
	javaAgents   []string

	accountName     string
	accountUUID     string
	accountToken    string
	accountUserType string
	accountClientID string
	accountXUID     string

	// windowWidth / windowHeight 是自定义分辨率；都为 0 表示不启用。
	windowWidth  int
	windowHeight int

	// logConfigPath 是日志配置文件的本地路径（assets/log_configs/<id>）；空表示版本
	// 描述文件没有 logging.client 或不需要日志配置。
	logConfigPath string
	// logConfigArg 是版本描述文件里 logging.client.argument 的原始写法（含 ${path}）。
	logConfigArg string

	// javaMajor 是选中 Java 的主版本，用于决定日志输出编码参数的写法。
	javaMajor int

	// bootstrapVersion 是 Forge / NeoForge 依赖的 BootstrapLauncher 版本；
	// 空表示版本链里没有它（不是 Forge / NeoForge 1.17+ 实例）。
	bootstrapVersion string

	// optiFine / forge 是版本链的依赖库里是否有 OptiFine 与 Forge / NeoForge /
	// LiteLoader，用于修正 OptiFine 的 tweakClass（见 repairOptiFineTweaker）。
	optiFine bool
	forge    bool

	launcherName    string
	launcherVersion string
	testMode        bool
}

// buildArguments 装配完整命令行（不含 java 可执行文件本身）。
//
// 顺序对齐 HMCL DefaultLauncher.generateCommandLine：
//  1. -Xmx<MB>m（设置里的最大内存，<=0 时用默认 2048）
//  2. 用户附加 JVM 参数（settings.JVMArgs）
//  3. -javaagent:<路径>（JavaAgents，authlib-injector 等代理包）
//  4. 默认 JVM 属性：-Djava.library.path / -Dminecraft.launcher.brand /
//     -Dminecraft.launcher.version / -Dminecraft.client.jar，版本 JSON 的
//     logging.client.argument（-Dlog4j.configurationFile=${path}），日志输出编码，
//     -XX:-OmitStackTraceInFastThrow，以及 FML 的两个校验开关
//     （-Dfml.ignoreInvalidMinecraftCertificates / -Dfml.ignorePatchDiscrepancies，
//     对齐 HMCL 的默认参数；版本 JSON 的 arguments.jvm 里已经写了同名参数时不重复加）
//  5. 版本 JSON 的 arguments.jvm（rules 过滤 + 占位符替换）
//  6. -cp <classpath>：arguments.jvm 里已经有 -cp / --class-path 就不补（现代版本自带
//     "-cp ${classpath}"）；legacy 版本没有 arguments 段，由这里补在 mainClass 前面
//  7. 主类
//  8. 游戏参数：legacy 用 minecraftArguments（按空白切分），现代用 arguments.game；
//     自定义分辨率启用时再补 --width / --height（参数里已有就不重复）
//  9. 测试模式追加 --demo（已有就不重复）
//  10. 用户附加游戏参数
func buildArguments(c *argsContext) []string {
	values := placeholderValues(c)
	if c.logConfigPath != "" {
		// ${path} 只对日志配置参数有意义（官方清单写作 -Dlog4j.configurationFile=${path}）。
		values["${path}"] = c.logConfigPath
	}
	args := make([]string, 0, 64)

	// 1. 内存。
	maxMemory := c.maxMemoryMB
	if maxMemory <= 0 {
		maxMemory = defaultMaxMemoryMB
	}
	args = append(args, "-Xmx"+strconv.Itoa(maxMemory)+"m")

	// 2. 用户附加 JVM 参数（原样追加，不做占位符替换）。
	for _, a := range c.userJVMArgs {
		if strings.TrimSpace(a) != "" {
			args = append(args, a)
		}
	}

	// 3. Java 代理包（authlib-injector 等）：必须在主类之前注入。
	for _, agent := range c.javaAgents {
		if a := strings.TrimSpace(agent); a != "" {
			args = append(args, "-javaagent:"+a)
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

	// 4.1 版本 JSON 的 logging.client.argument：官方清单从 1.7 起写作
	// -Dlog4j.configurationFile=${path}，指向 assets/log_configs/<id> 的日志配置文件。
	if c.logConfigArg != "" && c.logConfigPath != "" {
		args = appendDefaultArg(args, jvmArgs, substitute(c.logConfigArg, values))
	}

	// 4.2 日志输出编码：本项目的日志窗口按 UTF-8 解码进程输出，因此把游戏标准输出的
	// 编码固定为 UTF-8（对齐 HMCL 用 -Dfile.encoding / -Dsun.stdout.encoding 统一输出
	// 编码的做法）。Java 19 起用 stdout.encoding / stderr.encoding，更早的版本用
	// sun.stdout.encoding / sun.stderr.encoding。
	if c.javaMajor >= 19 {
		args = appendDefaultProp(args, jvmArgs, "-Dstdout.encoding=", "-Dstdout.encoding=UTF-8")
		args = appendDefaultProp(args, jvmArgs, "-Dstderr.encoding=", "-Dstderr.encoding=UTF-8")
	} else {
		args = appendDefaultProp(args, jvmArgs, "-Dsun.stdout.encoding=", "-Dsun.stdout.encoding=UTF-8")
		args = appendDefaultProp(args, jvmArgs, "-Dsun.stderr.encoding=", "-Dsun.stderr.encoding=UTF-8")
	}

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
	args = append(args, repairOptiFineTweaker(gameArgs, c.optiFine, c.forge)...)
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

	return args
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
//     ${user_properties} 用 "{}"；提供了 AccessToken / UserType 时按账号取值；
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
		"${user_properties}":     "{}",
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
		"${natives_directory}":   c.nativesDir,
		"${language}":            defaultLanguage,

		// HMCL 自定义的占位符（旧式写法，模组包的 arguments 可能用到）。
		"${libraries_directory}": c.librariesDir,
		"${file_separator}":      fileSep,
		"${launcher_name}":       c.launcherName,
		"${launcher_version}":    c.launcherVersion,

		// 快速进入（quick play）尚未实现，占位符取空串而非保留 ${...} 原文。
		"${quickPlaySingleplayer}": "",
		"${quickPlayMultiplayer}":  "",
		"${quickPlayRealms}":       "",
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
