package install

import (
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// 规则里的操作系统名取值（与版本 JSON 的 rules.os.name 一致）。
const (
	osWindows = "windows"
	osOSX     = "osx"
	osLinux   = "linux"
)

// 规则动作取值。
const (
	actionAllow    = "allow"
	actionDisallow = "disallow"
)

// currentOS 把 runtime.GOOS 映射成版本 JSON 里的操作系统名：
// windows→windows、darwin→osx、其余→linux。
func currentOS(goos string) string {
	switch goos {
	case "windows":
		return osWindows
	case "darwin":
		return osOSX
	default:
		return osLinux
	}
}

// currentArch 把 runtime.GOARCH 映射成版本 JSON 里的架构名（x86 / x86_64）。
// 其它架构原样返回，规则里写不到的架构自然不会命中。
func currentArch(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64"
	case "386":
		return "x86"
	default:
		return goarch
	}
}

// hostOS 返回当前运行平台在版本 JSON 里的名字。
func hostOS() string { return currentOS(runtime.GOOS) }

// hostArch 返回当前运行平台在版本 JSON 里的架构名。
func hostArch() string { return currentArch(runtime.GOARCH) }

// hostArchBits 返回当前进程的位数（32 / 64），用于展开 natives 里的 ${arch}。
func hostArchBits() string { return strconv.Itoa(strconv.IntSize) }

// rulesAllow 按版本 JSON 的 rules 判定某个依赖库在当前平台是否适用。
//
// 语义对齐 HMCL CompatibilityRule.appliesToCurrentEnvironment，与 internal/launch 的
// 规则求值保持一致：
//   - 没有 rules：允许；
//   - 有 rules：从「不允许」起算，逐条应用命中的规则（后命中的覆盖先命中的），
//     只有最终结果是 allow 才允许。
//
// 缺少 action 字段的规则按 allow 处理。
func rulesAllow(rules []rule) bool {
	if len(rules) == 0 {
		return true
	}
	allowed := false
	for _, r := range rules {
		if !ruleMatches(r) {
			continue
		}
		allowed = ruleActionAllows(r.Action)
	}
	return allowed
}

// ruleActionAllows 判断规则的 action 是否表示「允许」。
func ruleActionAllows(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case actionDisallow:
		return false
	default:
		// allow 与缺省的 action 都表示允许。
		return true
	}
}

// ruleMatches 判断单条规则的平台条件是否命中当前环境。
//
// features 一律按 false 求值（安装阶段没有「自定义分辨率」「测试模式」这类特性开关），
// os.version 在没有系统版本信息时忽略，避免误判。
func ruleMatches(r rule) bool {
	if r.OS != nil && !osRestrictionAllows(r.OS) {
		return false
	}
	for _, want := range r.Features {
		if want {
			// 安装阶段没有任何特性为真。
			return false
		}
	}
	return true
}

// osRestrictionAllows 判断规则的 os 条件是否满足当前平台。
//
// 支持三种写法：
//   - os.name：windows / linux / osx；也兼容模组包里把 os 与 arch 写在一起的
//     "windows-x86_64" 这种合并写法；
//   - os.arch：x86 / x86_64 / arm64 等，先归一化再比；带正则元字符时按正则全匹配；
//   - os.version：系统版本正则；安装阶段取不到系统版本，此时忽略该条件。
func osRestrictionAllows(osRule *ruleOS) bool {
	if name := strings.TrimSpace(osRule.Name); name != "" {
		if parts := strings.SplitN(name, "-", 2); len(parts) == 2 {
			osName, archName := normalizeOSName(parts[0]), normalizeArchName(parts[1])
			if knownOS(osName) && knownArch(archName) {
				return osName == hostOS() && archName == hostArch()
			}
		}
		if normalizeOSName(name) != hostOS() {
			return false
		}
	}
	if arch := strings.TrimSpace(osRule.Arch); arch != "" {
		if !archAllows(arch) {
			return false
		}
	}
	return true
}

// normalizeOSName 把操作系统名归一到 windows / linux / osx。
func normalizeOSName(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "windows", "win":
		return osWindows
	case "osx", "macos", "darwin", "mac":
		return osOSX
	case "linux":
		return osLinux
	default:
		return strings.ToLower(strings.TrimSpace(name))
	}
}

// normalizeArchName 把架构名归一到 x86_64 / x86 / arm64。
func normalizeArchName(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "amd64", "x86_64", "x86-64", "x8664", "x64", "ia32e", "em64t", "intel64":
		return "x86_64"
	case "x86", "x86-32", "x86_32", "i386", "i486", "i586", "i686", "ia32", "x32":
		return "x86"
	case "arm64", "aarch64":
		return "arm64"
	default:
		return strings.ToLower(strings.TrimSpace(name))
	}
}

// knownOS 判断 name 是否为已知的操作系统名。
func knownOS(name string) bool {
	switch name {
	case osWindows, osLinux, osOSX:
		return true
	}
	return false
}

// knownArch 判断 name 是否为已知的架构名。
func knownArch(name string) bool {
	switch name {
	case "x86_64", "x86", "arm64", "arm32":
		return true
	}
	return false
}

// archAllows 判断规则的 os.arch 是否匹配当前架构。
//
// 官方清单里的写法（x86 / x86_64 / arm64）与各家别名（amd64 / aarch64 …）先归一化
// 再比；带正则元字符的写法（如 "x86.*"）按正则全匹配，对齐 HMCL 用 Pattern.matches 的语义。
func archAllows(pattern string) bool {
	if strings.ContainsAny(pattern, `.*+?()[]{}|^$\`) {
		re, err := regexp.Compile("^(?:" + pattern + ")$")
		if err != nil {
			return false
		}
		return re.MatchString(hostArch())
	}
	return normalizeArchName(pattern) == normalizeArchName(hostArch())
}

// nativesClassifier 取某条库在指定平台上的 natives 分类器名，并把 ${arch}
// 占位展开成 32 / 64。
//
// 版本 JSON 的 natives 映射用 osx 作 macOS 的键，但部分资料写作 macos，
// 此处两种都识别（优先 osx）。archBits 传 "32" 或 "64"。
func nativesClassifier(natives map[string]string, platform, archBits string) (string, bool) {
	if len(natives) == 0 {
		return "", false
	}
	keys := []string{platform}
	if platform == osOSX {
		keys = []string{"osx", "macos"}
	}
	for _, key := range keys {
		cls, ok := natives[key]
		if !ok || strings.TrimSpace(cls) == "" {
			continue
		}
		cls = strings.ReplaceAll(cls, "${arch}", archBits)
		return cls, true
	}
	return "", false
}
