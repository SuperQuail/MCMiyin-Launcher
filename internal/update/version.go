package update

import (
	"cmp"
	"strconv"
	"strings"
)

// 版本号比较。
//
// 只认 `major.minor.patch[-pre]` 这一种形态（GitHub tag 去掉 `v` 前缀之后的样子），
// 认不出来就返回 false —— 由调用方决定怎么办，**不要瞎猜**。
//
// 预发行的排序遵循 semver：`0.2.0-alpha.1 < 0.2.0-alpha.2 < 0.2.0`。

// Version 是解析出来的版本号。
type Version struct {
	Major uint64
	Minor uint64
	Patch uint64
	// Pre 是归一化后的预发行标识（如 `alpha.2`）；正式版是空串。
	Pre string
}

// ParseVersion 解析一个版本号；认不出来返回 false。
//
// 两种写法都认，而且**等价**：
//
//   - semver：`0.1.0-alpha.2`
//   - 紧凑：`0.1.0a2` / `0.1.0b1` / `0.1.0rc1`（对外的写法、git tag 用的就是它）
//
// 也接受 `v` 前缀与构建元数据（`0.1.0+build.5`，按 semver 忽略）。
func ParseVersion(raw string) (Version, bool) {
	trimmed := strings.TrimSpace(raw)
	withoutV := trimmed
	if len(trimmed) > 0 && (trimmed[0] == 'v' || trimmed[0] == 'V') {
		withoutV = trimmed[1:]
	}

	// 构建元数据不参与比较
	withoutBuild := withoutV
	if cut := strings.IndexByte(withoutV, '+'); cut >= 0 {
		withoutBuild = withoutV[:cut]
	}

	core := withoutBuild
	hyphenPre := ""
	hasHyphenPre := false
	if cut := strings.IndexByte(withoutBuild, '-'); cut >= 0 {
		pre := strings.TrimSpace(withoutBuild[cut+1:])
		if pre == "" {
			return Version{}, false
		}
		core = withoutBuild[:cut]
		hyphenPre = pre
		hasHyphenPre = true
	}

	parts := strings.Split(core, ".")
	major, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil {
		return Version{}, false
	}

	var minor uint64
	if len(parts) > 1 {
		if value, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 64); err == nil {
			minor = value
		}
	}

	patchRaw := "0"
	if len(parts) > 2 {
		patchRaw = strings.TrimSpace(parts[2])
	}
	// 紧凑写法把预发行粘在 patch 后面（`0a2`）：拆出数字前缀与字母尾巴
	digits, tail := splitNumericPrefix(patchRaw)
	patch, _ := strconv.ParseUint(digits, 10, 64)

	// 两种来源的预发行**归一成同一种写法**，否则 `a2` 与 `alpha.2` 会被当成两个版本。
	pre := ""
	switch {
	case hasHyphenPre:
		pre = normalizePre(hyphenPre)
	case tail != "":
		normalized, ok := normalizeCompactPre(tail)
		if !ok {
			return Version{}, false
		}
		pre = normalized
	}

	return Version{Major: major, Minor: minor, Patch: patch, Pre: pre}, true
}

// splitNumericPrefix 把 `0a2` 拆成 (`0`, `a2`)。
func splitNumericPrefix(raw string) (digits, tail string) {
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return raw[:i], raw[i:]
		}
	}
	return raw, ""
}

// normalizeCompactPre 把 `a2` 归一成 `alpha.2`、`b1` 成 `beta.1`、`rc1` 成 `rc.1`。
//
// 字母后面**必须**跟数字，否则不认（避免把 `alpha` 这种整词拆坏）。
func normalizeCompactPre(tail string) (string, bool) {
	lower := strings.ToLower(tail)
	for _, shape := range []struct{ prefix, label string }{
		{"rc", "rc"},
		{"a", "alpha"},
		{"b", "beta"},
	} {
		rest, ok := strings.CutPrefix(lower, shape.prefix)
		if ok && rest != "" && allDigits(rest) {
			return shape.label + "." + rest, true
		}
	}
	// 认不出来但确实有尾巴时，原样当作预发行段
	if lower == "" {
		return "", false
	}
	return lower, true
}

// normalizePre 把 `a.2` 这种归一成 `alpha.2`。
func normalizePre(pre string) string {
	label, rest, ok := strings.Cut(pre, ".")
	if !ok {
		return pre
	}
	switch strings.ToLower(label) {
	case "a", "alpha":
		label = "alpha"
	case "b", "beta":
		label = "beta"
	case "rc":
		label = "rc"
	}
	return label + "." + rest
}

// allDigits 判断一个字符串是不是纯 ASCII 数字（空串算 true）。
func allDigits(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}
	return true
}

// CompareVersions 比较两个版本字符串，返回 -1 / 0 / 1；任一边认不出来返回 false。
func CompareVersions(left, right string) (int, bool) {
	parsedLeft, ok := ParseVersion(left)
	if !ok {
		return 0, false
	}
	parsedRight, ok := ParseVersion(right)
	if !ok {
		return 0, false
	}
	return compareParsedVersions(parsedLeft, parsedRight), true
}

// compareParsedVersions 按 semver 的次序比较两个已解析的版本号。
func compareParsedVersions(left, right Version) int {
	if order := cmp.Compare(left.Major, right.Major); order != 0 {
		return order
	}
	if order := cmp.Compare(left.Minor, right.Minor); order != 0 {
		return order
	}
	if order := cmp.Compare(left.Patch, right.Patch); order != 0 {
		return order
	}
	return comparePre(left.Pre, right.Pre)
}

// comparePre 比较预发行段：**没有预发行段的更大**（正式版优先）。
func comparePre(left, right string) int {
	switch {
	case left == "" && right == "":
		return 0
	case left == "":
		return 1
	case right == "":
		return -1
	}
	return comparePreIdentifiers(left, right)
}

// comparePreIdentifiers 按 semver 的规则逐段比：数字段按数值比、数字段小于字母段、前缀相同则短的更小。
func comparePreIdentifiers(left, right string) int {
	a := strings.Split(left, ".")
	b := strings.Split(right, ".")

	for i := 0; ; i++ {
		if i >= len(a) || i >= len(b) {
			switch {
			case i >= len(a) && i >= len(b):
				return 0
			case i >= len(a):
				return -1
			default:
				return 1
			}
		}

		x, y := a[i], b[i]
		numberX, errX := strconv.ParseUint(x, 10, 64)
		numberY, errY := strconv.ParseUint(y, 10, 64)

		var order int
		switch {
		case errX == nil && errY == nil:
			order = cmp.Compare(numberX, numberY)
		case errX == nil:
			// 数字标识符优先级低于字母标识符
			order = -1
		case errY == nil:
			order = 1
		default:
			order = strings.Compare(x, y)
		}
		if order != 0 {
			return order
		}
	}
}

// IsNewer 判断 candidate 是不是比 current 新。认不出来一律返回 false。
//
// **认不出来就当没有更新** —— 宁可让用户手动去看，也不要提示一个错误的"有新版本"。
func IsNewer(candidate, current string) bool {
	order, ok := CompareVersions(candidate, current)
	return ok && order > 0
}

// Compact 把 semver 形式压成对外用的紧凑写法：`0.1.0-alpha.2` -> `0.1.0a2`。
//
// 正式版（没有 `-`）原样返回。
func Compact(raw string) string {
	stripped := strings.TrimPrefix(raw, "v")
	core, pre, ok := strings.Cut(stripped, "-")
	if !ok {
		return stripped
	}

	segments := strings.Split(pre, ".")
	label := strings.ToLower(segments[0])
	switch label {
	case "alpha", "a":
		label = "a"
	case "beta", "b":
		label = "b"
	case "rc":
		label = "rc"
	}

	return core + label + strings.Join(segments[1:], "")
}
