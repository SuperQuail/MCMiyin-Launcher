package install

import (
	"strconv"
	"strings"
)

// 版本分类取值，即 VersionSummary.Kind。
//
// release / snapshot 对应清单里的 type，april_fools 是从 snapshot 里挑出来的
// 愚人节快照，old 涵盖 old_beta / old_alpha 以及清单里其它认不出的 type
// （对齐 HMCL VersionsPage 的 VersionTypeFilter）。
const (
	VersionKindRelease    = "release"
	VersionKindSnapshot   = "snapshot"
	VersionKindAprilFools = "april_fools"
	VersionKindOld        = "old"
)

// minYearMajorVersion 是 HMCL 里「按年份编号的正式版本号」的起始主版本号。
//
// 主版本号不是 1 又小于 26 的写法（如 2.0）不算正式版本号；同理，以年份开头的
// 快照写法（26w14a）也不再当作传统快照，而是落到「非标准写法」分支。
const minYearMajorVersion = 26

// unobfuscatedSuffixes 是 HMCL 认的两个「未混淆」标记，判定形态前要先剥掉。
var unobfuscatedSuffixes = []string{"_unobfuscated", " Unobfuscated"}

// versionIDForm 是版本 id 的形态，对应 HMCL GameVersionNumber 的几个解析分支。
type versionIDForm int

const (
	// formSpecial 是「认不出来的非标准写法」，如 23w13a_or_b、3D Shareware v1.34、13w12~。
	formSpecial versionIDForm = iota
	// formRelease 是 1.20.1 / 1.21.4-rc1 / 26.4.1 这类正式版本号（含 pre / rc 后缀）。
	formRelease
	// formLegacySnapshot 是 24w46a 这类「两位年份 + w + 两位周 + 字母」的传统快照。
	formLegacySnapshot
	// formOld 是 a1.2.6 / b1.7.3 / rd-132211 / in-… / inf-… 这类远古版本。
	formOld
)

// classifyVersion 把清单里的 type 与版本 id 归到四个 kind。
//
// 规则与 HMCL 一致：type == release 就是正式版；type == snapshot 时再看 id 是不是
// 愚人节快照；其余（old_beta / old_alpha / 未知 type）一律算 old。
func classifyVersion(versionType, id string) string {
	switch versionType {
	case "release":
		return VersionKindRelease
	case "snapshot":
		if isAprilFools(id) {
			return VersionKindAprilFools
		}
		return VersionKindSnapshot
	default:
		return VersionKindOld
	}
}

// isAprilFools 判断版本 id 是不是愚人节版本（对齐 HMCL
// GameVersionNumber.isAprilFools）。
//
//   - 非标准写法（Special）基本都是愚人节版本：20w14infinite、23w13a_or_b、
//     24w14potato、25w14craftmine、3D Shareware v1.34 都落在这个分支；但 13w12~
//     只是普通快照的别名、1.x 开头的是实验性快照，都不算；1.RV-Pre1 虽然以 1.
//     开头，却确实是愚人节版本。
//   - 传统快照（NNwNNa）里只有 15w14a 是愚人节版本。
//   - 正式版本号（含 pre / rc 后缀）与远古版本都不是。
func isAprilFools(id string) bool {
	if id == "" {
		// 空 id 不是版本号：HMCL 会把它落到 Special 分支判成愚人节，这里直接判否。
		return false
	}
	switch versionIDFormOf(id) {
	case formSpecial:
		return (!strings.HasPrefix(id, "1.") && id != "13w12~") || id == "1.RV-Pre1"
	case formLegacySnapshot:
		return id == "15w14a"
	default:
		return false
	}
}

// versionIDFormOf 按 HMCL GameVersionNumber.asGameVersion 的顺序判定 id 的形态：
// 先远古版本，再 0.0，再传统快照，最后正式版本号；都认不出来就是非标准写法。
func versionIDFormOf(id string) versionIDForm {
	if id == "" {
		return formSpecial
	}
	switch id[0] {
	case 'r', 'a', 'b', 'c', 'i':
		// 以这些字母开头时 HMCL 先按远古版本解析，解析失败才落到 Special。
		if isOldVersionID(id) {
			return formOld
		}
		return formSpecial
	}
	if id == "0.0" {
		return formRelease
	}
	if len(id) >= 6 && id[2] == 'w' {
		if isLegacySnapshotID(id) {
			return formLegacySnapshot
		}
		return formSpecial
	}
	if isReleaseVersionID(id) {
		return formRelease
	}
	return formSpecial
}

// isOldVersionID 判定远古版本 id：rd-… / in-… / inf-… / a… / b… / c…，
// 前缀后面必须紧跟数字（HMCL Old.parse 的要求）。
func isOldVersionID(id string) bool {
	var prefix int
	switch id[0] {
	case 'r':
		if !strings.HasPrefix(id, "rd-") {
			return false
		}
		prefix = len("rd-")
	case 'i':
		switch {
		case strings.HasPrefix(id, "inf-"):
			prefix = len("inf-")
		case strings.HasPrefix(id, "in-"):
			prefix = len("in-")
		default:
			return false
		}
	case 'a', 'b', 'c':
		prefix = 1
	default:
		return false
	}
	if len(id) <= prefix {
		return false
	}
	return isDigit(id[prefix])
}

// isLegacySnapshotID 判定传统快照 id（如 24w46a）：两位年份 + 'w' + 两位周 +
// 一个小写字母，末尾可以带未混淆标记。
//
// 与 HMCL 一致：年份 >= 26 的写法不再算传统快照（26 起是按年份编号的正式版本号），
// 所以 26w14a 会落到非标准写法分支 —— 它本来就是 2026 年的愚人节快照。
func isLegacySnapshotID(id string) bool {
	base := trimUnobfuscated(id)
	if len(base) != 6 || base[2] != 'w' {
		return false
	}
	year, ok := twoDigits(base[0:2])
	if !ok {
		return false
	}
	if _, ok := twoDigits(base[3:5]); !ok {
		return false
	}
	if year >= minYearMajorVersion {
		return false
	}
	suffix := base[5]
	return suffix >= 'a' && suffix <= 'z'
}

// isReleaseVersionID 判定正式版本号：主版本号.次版本号[.补丁号][后缀]。
//
// 后缀与 HMCL Release.parse 认的一致：-snapshot-N / " Snapshot N" / -pre /
// -pre-N / " Pre-Release N" / -rc / -rc-N / " Release Candidate N"，
// 末尾还可以带未混淆标记。
func isReleaseVersionID(id string) bool {
	dot := strings.IndexByte(id, '.')
	if dot <= 0 {
		return false
	}
	majorText := id[:dot]
	if len(majorText) > 1 && majorText[0] == '0' {
		// HMCL 的正则里主版本号只能是 1 或 [1-9]\d+，不接受前导零。
		return false
	}
	for i := 0; i < len(majorText); i++ {
		if !isDigit(majorText[i]) {
			return false
		}
	}
	major, err := strconv.Atoi(majorText)
	if err != nil || (major != 1 && major < minYearMajorVersion) {
		return false
	}
	rest := id[dot+1:]
	minorLen := digitPrefixLen(rest)
	if minorLen == 0 {
		return false
	}
	suffix := rest[minorLen:]
	if strings.HasPrefix(suffix, ".") {
		patchLen := digitPrefixLen(suffix[1:])
		if patchLen == 0 {
			return false
		}
		suffix = suffix[1+patchLen:]
	}
	return isReleaseSuffix(suffix)
}

// isReleaseSuffix 判断正式版本号的后缀是否是 HMCL 认的那几种。
func isReleaseSuffix(suffix string) bool {
	if suffix == "" {
		return true
	}
	suffix = trimUnobfuscated(suffix)
	if suffix == "" {
		return true
	}
	for _, prefix := range []string{
		"-snapshot-", " Snapshot ",
		"-pre-", "-pre", " Pre-Release ", " Pre-release ",
		"-rc-", "-rc", " Release Candidate ",
	} {
		if strings.HasPrefix(suffix, prefix) {
			return true
		}
	}
	return false
}

// trimUnobfuscated 剥掉末尾的未混淆标记（"_unobfuscated" / " Unobfuscated"）。
func trimUnobfuscated(s string) string {
	for _, marker := range unobfuscatedSuffixes {
		if strings.HasSuffix(s, marker) {
			return strings.TrimSuffix(s, marker)
		}
	}
	return s
}

// isDigit 判断字节是不是十进制数字。
func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// digitPrefixLen 返回 s 开头连续数字的个数。
func digitPrefixLen(s string) int {
	n := 0
	for n < len(s) && isDigit(s[n]) {
		n++
	}
	return n
}

// twoDigits 解析两位十进制数字。
func twoDigits(s string) (int, bool) {
	if len(s) != 2 || !isDigit(s[0]) || !isDigit(s[1]) {
		return 0, false
	}
	return int(s[0]-'0')*10 + int(s[1]-'0'), true
}
