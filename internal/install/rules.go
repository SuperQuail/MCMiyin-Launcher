package install

import (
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
// 语义与官方启动器一致，并兼顾「只写 disallow」这种简写：
//   - 没有 rules：允许（默认 allow）；
//   - 存在 allow 规则：从「不允许」起算，命中的规则决定结果（后命中的覆盖先命中的）；
//   - 只有 disallow 规则：从「允许」起算，命中 disallow 即排除。
//
// 未知的匹配条件（os.version、features 等）一律忽略，视为满足，
// 避免把本该可用的库错误排除掉。
func rulesAllow(rules []rule) bool {
	if len(rules) == 0 {
		return true
	}
	allowed := !hasAllowRule(rules)
	for _, r := range rules {
		if r.Action != actionAllow && r.Action != actionDisallow {
			continue
		}
		if !ruleMatches(r) {
			continue
		}
		allowed = r.Action == actionAllow
	}
	return allowed
}

// hasAllowRule 判断规则表里是否存在 allow 规则。
func hasAllowRule(rules []rule) bool {
	for _, r := range rules {
		if r.Action == actionAllow {
			return true
		}
	}
	return false
}

// ruleMatches 判断单条规则的平台条件是否命中当前环境。
func ruleMatches(r rule) bool {
	if r.OS == nil {
		return true
	}
	if r.OS.Name != "" && !strings.EqualFold(r.OS.Name, hostOS()) {
		return false
	}
	if r.OS.Arch != "" && !strings.EqualFold(r.OS.Arch, hostArch()) {
		return false
	}
	// os.version（正则匹配系统版本）当前不做判定，按「忽略该条件」处理。
	return true
}

// nativesClassifier 取某条库在指定平台上的 natives 分类器名，并把 ${arch}
// 占位展开成 32 / 64。
//
// 版本 JSON 的 natives 映射用 osx 作 macOS 的键，但有些资料写作 macos，
// 这里两种都认（优先 osx）。archBits 传 "32" 或 "64"。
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
