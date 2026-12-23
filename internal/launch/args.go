package launch

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// 启动器标识：写进 -Dminecraft.launcher.brand / -Dminecraft.launcher.version，
// 也用于 ${launcher_name} / ${launcher_version} 占位符。
const (
	LauncherName = "MCMiyin-Launcher"
	// defaultMaxMemoryMB 是设置里没填最大内存（<=0）时用的默认值，与 config 的默认一致。
	defaultMaxMemoryMB = 2048
	// defaultLanguage 是 ${language} 的取值（与界面语言一致）。
	defaultLanguage = "zh-CN"
	// 窗口设置尚未实现：自定义分辨率特性关掉，占位符给 Minecraft 的默认窗口尺寸。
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

	accountName string
	accountUUID string

	launcherName    string
	launcherVersion string
	testMode        bool
}

// buildArguments 装配完整命令行（不含 java 可执行文件本身）。
//
// 顺序对齐 HMCL DefaultLauncher.generateCommandLine：
//  1. -Xmx<MB>m（设置里的最大内存，<=0 时用默认 2048）
//  2. 用户附加 JVM 参数（settings.JVMArgs）
//  3. -Djava.library.path / -Dminecraft.launcher.brand / -Dminecraft.launcher.version
//     （版本 JSON 的 arguments.jvm 里已经写了同名参数时不重复加，对齐 HMCL 的 addDefault）
//  4. 版本 JSON 的 arguments.jvm（rules 过滤 + 占位符替换）
//  5. -cp <classpath>：arguments.jvm 里已经有 -cp / --class-path 就不补（现代版本自带
//     "-cp ${classpath}"）；legacy 版本没有 arguments 段，由这里补在 mainClass 前面
//  6. 主类
//  7. 游戏参数：legacy 用 minecraftArguments（按空白切分），现代用 arguments.game
//  8. 测试模式追加 --demo（已有就不重复）
//  9. 用户附加游戏参数
func buildArguments(c *argsContext) []string {
	values := placeholderValues(c)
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

	// 3. 默认 JVM 属性。先看版本 JSON 的 jvm 参数里有没有同名的，避免重复。
	var jvmArgs []string
	if c.arguments != nil {
		jvmArgs = resolveArguments(c.arguments.JVM, values, c.env)
	}
	args = appendDefaultProp(args, jvmArgs, "-Djava.library.path=", substitute("-Djava.library.path=${natives_directory}", values))
	args = appendDefaultProp(args, jvmArgs, "-Dminecraft.launcher.brand=", "-Dminecraft.launcher.brand="+c.launcherName)
	args = appendDefaultProp(args, jvmArgs, "-Dminecraft.launcher.version=", "-Dminecraft.launcher.version="+c.launcherVersion)

	// 4. 版本 JSON 的 jvm 参数。
	args = append(args, jvmArgs...)

	// 5. classpath：现代版本的 arguments.jvm 里已经有 -cp ${classpath}，不重复补。
	if !hasClasspathFlag(args) {
		args = append(args, "-cp", strings.Join(c.classpath, classpathSeparator(c.env.OS)))
	}

	// 6. 主类。
	args = append(args, c.mainClass)

	// 7. 游戏参数。
	if strings.TrimSpace(c.minecraftArguments) != "" {
		// legacy（1.12 及更早）：整串参数按空白切分，再逐个替换占位符。
		for _, token := range tokenize(c.minecraftArguments) {
			args = append(args, substitute(token, values))
		}
	}
	if c.arguments != nil {
		args = append(args, resolveArguments(c.arguments.Game, values, c.env)...)
	}

	// 8. 测试模式（HMCL 的「测试游戏」）：追加 --demo 进入试玩模式。
	if c.testMode && !containsArg(args, "--demo") {
		args = append(args, "--demo")
	}

	// 9. 用户附加游戏参数（原样追加）。
	for _, a := range c.userGameArgs {
		if strings.TrimSpace(a) != "" {
			args = append(args, a)
		}
	}

	return args
}

// placeholderValues 生成占位符取值表（键带 ${}，与参数里的写法一致）。
//
// 取值对齐 HMCL DefaultLauncher.getConfigurations：
//   - 离线账号：${auth_access_token} / ${auth_session} 用 "0"，${user_type} 用 "legacy"，
//     ${user_properties} 用 "{}"；
//   - ${game_assets}：老版本（virtual / map_to_resources 索引）用 assets/virtual/<index>，
//     该目录存在时才用，否则退回 assets_root（对齐 HMCL getActualAssetDirectory）；
//   - ${version_name} 用实例 id（版本隔离尚未实现，${game_directory} 就是 <gameDir>）。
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

	sep := classpathSeparator(c.env.OS)
	fileSep := fileSeparator(c.env.OS)

	values := map[string]string{
		// 官方启动器定义的占位符。
		"${auth_player_name}":    c.accountName,
		"${auth_session}":        "0",
		"${auth_access_token}":   "0",
		"${auth_uuid}":           c.accountUUID,
		"${version_name}":        c.instanceID,
		"${profile_name}":        "Minecraft",
		"${version_type}":        versionType,
		"${game_directory}":      c.gameDir,
		"${user_type}":           "legacy",
		"${user_properties}":     "{}",
		"${assets_root}":         assetsRoot,
		"${game_assets}":         gameAssets,
		"${assets_index_name}":   assetsIndex,
		"${resolution_width}":    defaultResolutionWidth,
		"${resolution_height}":   defaultResolutionHeight,
		"${library_directory}":   c.librariesDir,
		"${classpath_separator}": sep,
		"${classpath}":           strings.Join(c.classpath, sep),
		"${primary_jar}":         c.clientJar,
		"${primary_jar_name}":    filepath.Base(c.clientJar),
		"${natives_directory}":   c.nativesDir,
		"${language}":            defaultLanguage,

		// HMCL 自定义的占位符（历史遗留写法，模组包里的 arguments 可能用到）。
		"${libraries_directory}": c.librariesDir,
		"${file_separator}":      fileSep,
		"${launcher_name}":       c.launcherName,
		"${launcher_version}":    c.launcherVersion,

		// 快速进入（quick play）尚未实现，占位符留空而不是留一串 ${...}。
		"${quickPlaySingleplayer}": "",
		"${quickPlayMultiplayer}":  "",
		"${quickPlayRealms}":       "",
	}
	return values
}

// substitute 把字符串里的 ${...} 占位符替换成取值表里的值。
//
// 未提供的占位符**保持原样**（对齐 HMCL StringArgument：keys.getOrDefault(entry, entry)），
// 这样遇到没实现的占位符时，日志里还能看出原本写的是什么。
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

// appendDefaultProp 在「已经加进去的参数」与「版本 JSON 的 jvm 参数」里都没有同前缀参数时
// 才追加一个（对齐 HMCL CommandBuilder.addDefault：被用户或版本 JSON 显式写过的默认值不重复加）。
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
