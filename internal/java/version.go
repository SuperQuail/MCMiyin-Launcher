package java

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// 这一组是纯函数：版本号 / release 文件 / `java -version` 输出的解析都在这里，
// 不访问文件系统也不启动进程，便于在任意平台（含 Linux CI）上做单元测试。

// versionQuotePattern 匹配 `java -version` 输出里的版本号：
// `openjdk version "17.0.2" 2022-01-18`、`java version "1.8.0_392"`。
var versionQuotePattern = regexp.MustCompile(`(?i)\bversion\s+"([^"]+)"`)

// ParseMajor 从版本号字符串解析主版本号（对齐 Java 的命名习惯）：
//
//	"1.8.0_392" → 8      （1.x 系列：第二段就是主版本号）
//	"1.7.0_80"  → 7
//	"9.0.4"     → 9      （9 之后取消了 1.x 前缀）
//	"17.0.9"    → 17
//	"21"        → 21
//	"21-ea"     → 21     （预发行版本）
//
// 解析不出数字时返回错误。
func ParseMajor(version string) (int, error) {
	v := strings.TrimSpace(version)
	if v == "" {
		return 0, errors.New("版本号为空")
	}
	parts := strings.FieldsFunc(v, func(r rune) bool { return r == '.' || r == '_' || r == '-' || r == '+' })

	// 1.x 系列：主版本号在第二段。
	if len(parts) >= 2 && parts[0] == "1" {
		if major, ok := leadingInt(parts[1]); ok {
			return major, nil
		}
		return 0, errors.New("无法解析版本号")
	}
	if major, ok := leadingInt(parts[0]); ok {
		return major, nil
	}
	return 0, errors.New("无法解析版本号")
}

// leadingInt 取字符串开头连续的十进制数字。
func leadingInt(s string) (int, bool) {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(s[:end])
	if err != nil {
		return 0, false
	}
	return n, true
}

// ParseVersionLine 从 `java -version` 的输出里抽出引号中的版本号。
//
// 例：`openjdk version "17.0.2" 2022-01-18` → "17.0.2"；
// 输出里没有 `version "..."` 时返回空串。
func ParseVersionLine(output string) string {
	m := versionQuotePattern.FindStringSubmatch(output)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// ParsePropertiesOutput 从 `java -XshowSettings:properties -version` 的输出里
// 抽 java.version、os.arch 与 java.vendor（该命令把属性表打在 stderr）。
//
// 例：`    java.version = 17.0.2`、`    os.arch = amd64`、`    java.vendor = Eclipse Adoptium`。
func ParsePropertiesOutput(output string) (version, arch, vendor string) {
	for _, line := range strings.Split(output, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "java.version":
			if version == "" {
				version = value
			}
		case "os.arch":
			if arch == "" {
				arch = value
			}
		case "java.vendor":
			if vendor == "" {
				vendor = value
			}
		}
	}
	return version, arch, vendor
}

// ParseReleaseFile 解析 JDK/JRE 根目录下的 release 文件，返回 JAVA_VERSION、OS_ARCH 与 IMPLEMENTOR。
//
// release 文件是一行一个 `KEY="value"` 的文本：
//
//	IMPLEMENTOR="Eclipse Adoptium"
//	JAVA_VERSION="17.0.11"
//	OS_ARCH="x86_64"
//	OS_NAME="Windows"
//
// 缺失的键返回空串。
func ParseReleaseFile(content string) (version, arch, implementor string) {
	for _, line := range strings.Split(content, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"`)
		switch key {
		case "JAVA_VERSION":
			if version == "" {
				version = value
			}
		case "OS_ARCH":
			if arch == "" {
				arch = value
			}
		case "IMPLEMENTOR":
			if implementor == "" {
				implementor = value
			}
		}
	}
	return version, arch, implementor
}

// NormalizeArch 把各家对架构的写法归一到 "x86_64" / "x86" / "arm64"。
//
// 对齐 HMCL Architecture.parseArchName：amd64、x86-64、x64、intel64 都算 x86_64；
// i386/i686/ia32 算 x86；aarch64 算 arm64。无法识别的写法按小写原样返回，
// 空串仍返回空串。
func NormalizeArch(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return ""
	}
	switch v {
	case "amd64", "x86_64", "x86-64", "x8664", "x64", "ia32e", "em64t", "intel64", "64":
		return "x86_64"
	case "x86", "x86-32", "x86_32", "x8632", "i386", "i486", "i586", "i686", "ia32", "x32", "32":
		return "x86"
	case "arm64", "aarch64", "armv8":
		return "arm64"
	case "arm", "arm32":
		return "arm32"
	default:
		return v
	}
}

// RequiredMajorForGameVersion 按游戏版本号推断运行所需的最低 Java 主版本。
//
// 规则对齐 HMCL GameJavaVersion.getMinimumJavaVersion 与 Mojang 的版本要求：
//
//	1.20.5 及以上 → 21（Mojang 从 1.20.5 起要求 Java 21）
//	1.18 – 1.20.4 → 17
//	1.17.x       → 16（1.17 官方要求 Java 16，1.18 起要求 Java 17）
//	1.13 – 1.16  → 8
//	其余（1.12 及更早、快照、无法解析）→ 8
//
// 返回的是「最低要求」而不是精确版本：实际选 Java 时按范围挑（见 Constraints）。
func RequiredMajorForGameVersion(gameVersion string) int {
	switch {
	case GameVersionAtLeast(gameVersion, "1.20.5"):
		return 21
	case GameVersionAtLeast(gameVersion, "1.18"):
		return 17
	case GameVersionAtLeast(gameVersion, "1.17"):
		return 16
	default:
		return 8
	}
}

// GameVersionAtLeast 判断 "1.x[.y]" 形式的游戏版本号是否 >= target。
//
// 仅接受以数字开头的正式版写法（1.7.10、1.20.4、1.20.5…）；快照（21w13a）、
// 加载器自定义版本号等无法解析的写法返回 false。
func GameVersionAtLeast(v, target string) bool {
	a, ok := parseReleaseVersion(v)
	if !ok {
		return false
	}
	b, ok := parseReleaseVersion(target)
	if !ok {
		return false
	}
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if av != bv {
			return av > bv
		}
	}
	return true
}

// parseReleaseVersion 取版本号开头连续的数字段（"1.20.4-forge" → [1 20 4]）。
//
// 仅接受 "1.x" 这种正式版写法：快照（23w14a）与加载器自定义的版本号返回 false。
func parseReleaseVersion(v string) ([]int, bool) {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "1.") {
		return nil, false
	}
	parts := make([]int, 0, 3)
	cur := 0
	hasDigit := false
scan:
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= '0' && c <= '9':
			cur = cur*10 + int(c-'0')
			hasDigit = true
		case c == '.' && hasDigit:
			parts = append(parts, cur)
			cur = 0
			hasDigit = false
		default:
			// 遇到非数字且非点号的字符（如 "-forge"、"w13a"）时结束扫描。
			break scan
		}
	}
	if hasDigit {
		parts = append(parts, cur)
	}
	if len(parts) == 0 {
		return nil, false
	}
	return parts, true
}

// CompareVersions 比较两个版本号字符串：按 `.` `_` `-` `+` 切段，逐段比较数字，
// 数字段比完再比字符串。返回 -1（a<b）、0（相等）或 1（a>b）。
//
// 用于在多个 Java 中挑选版本号最高者：1.8.0_392 > 1.8.0_301，17.0.11 > 17.0.9。
func CompareVersions(a, b string) int {
	as := splitVersion(a)
	bs := splitVersion(b)
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		if i >= len(as) {
			// a 段数更少：只有 b 剩下的段都是 0 才算相等。
			if nonZeroTail(bs[i:]) {
				return -1
			}
			return 0
		}
		if i >= len(bs) {
			if nonZeroTail(as[i:]) {
				return 1
			}
			return 0
		}
		if c := compareSegment(as[i], bs[i]); c != 0 {
			return c
		}
	}
	return 0
}

// splitVersion 把版本号切成可比较的段。
func splitVersion(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return strings.FieldsFunc(v, func(r rune) bool { return r == '.' || r == '_' || r == '-' || r == '+' })
}

// compareSegment 比较两段：都是数字时按数值比，否则按字典序比（数字段大于非数字段）。
func compareSegment(a, b string) int {
	an, aok := leadingInt(a)
	bn, bok := leadingInt(b)
	switch {
	case aok && bok:
		switch {
		case an < bn:
			return -1
		case an > bn:
			return 1
		}
		return 0
	case aok:
		return 1
	case bok:
		return -1
	}
	return strings.Compare(a, b)
}

// nonZeroTail 判断剩下的段里是否还有非零值（"17.0.0" 与 "17" 视为相等）。
func nonZeroTail(segs []string) bool {
	for _, s := range segs {
		n, ok := leadingInt(s)
		if ok && n != 0 {
			return true
		}
		if !ok && s != "" {
			return true
		}
	}
	return false
}
