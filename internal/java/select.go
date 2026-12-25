package java

import (
	"errors"
	"fmt"
	"strings"
)

// 这一组按「版本对 Java 的要求」选 Java，对齐 HMCL 的 JavaVersionConstraint /
// JavaManager.findSuitableJava：
//
//   - 版本 JSON 的 javaVersion（或按游戏版本推出的最低要求）给出最低主版本；
//   - 旧版 LaunchWrapper（1.12 及更早）只能运行在 Java 8 及以下，给出最高主版本；
//   - 与主机同架构的 Java 优先；
//   - 通过过滤的候选里取主版本最低的一个（最接近版本推荐的 Java），同主版本取版本号最高的。
//
// 与 FindFor 的区别：FindFor 要求主版本精确相等，这里接受范围内任意主版本——机器上只装了
// Java 21 时，要求 Java 17 的版本仍然可以用它启动（与 HMCL 的行为一致）。

// Constraints 是游戏版本对 Java 运行时的要求。
//
// Minimum 与 Maximum 都为 0 表示版本没有给出要求，此时与 FindFor 的「版本不限」一致。
type Constraints struct {
	// Minimum 允许的最低主版本；0 表示不限。
	Minimum int
	// Maximum 允许的最高主版本；0 表示不限（例如 LaunchWrapper 版本只能到 Java 8）。
	Maximum int
	// HostArch 主机架构（x86_64 / x86 / arm64）；空表示不按架构区分。
	HostArch string
}

// Empty 判断约束是否没有任何限制。
func (c Constraints) Empty() bool {
	return c.Minimum <= 0 && c.Maximum <= 0
}

// Allows 判断某个 Java 是否满足主版本要求（不看架构）。
func (c Constraints) Allows(j Java) bool {
	if c.Minimum > 0 && j.Major < c.Minimum {
		return false
	}
	if c.Maximum > 0 && j.Major > c.Maximum {
		return false
	}
	return true
}

// Label 返回约束的中文描述，用于错误提示里的「需要 …」，如
// 「Java 17 或更高版本」「Java 8」「Java 16–21」。没有限制时返回空串。
func (c Constraints) Label() string {
	switch {
	case c.Minimum > 0 && c.Maximum > 0 && c.Minimum == c.Maximum:
		return fmt.Sprintf("Java %d", c.Minimum)
	case c.Minimum > 0 && c.Maximum > 0:
		return fmt.Sprintf("Java %d–%d", c.Minimum, c.Maximum)
	case c.Minimum > 0:
		return fmt.Sprintf("Java %d 或更高版本", c.Minimum)
	case c.Maximum > 0:
		return fmt.Sprintf("Java %d 或更低版本", c.Maximum)
	default:
		return ""
	}
}

// Select 在候选列表里按约束选出最合适的 Java（纯函数，便于单测）。
//
// 没有主版本要求（Minimum 与 Maximum 都是 0）时与 FindFor 的「版本不限」一致，取版本号
// 最高的一个；有要求时先只在与主机同架构的候选里挑，一个都没有时退回不限架构（例如
// 64 位主机上只装了 32 位 Java 8 的机器，仍然能启动 1.12.2）。两个返回值为空时表示没有
// 满足要求的 Java。
func Select(all []Java, c Constraints) (Java, bool) {
	if c.Empty() {
		if len(all) == 0 {
			return Java{}, false
		}
		return pickHighest(all), true
	}
	if best, ok := selectWithArch(all, c, true); ok {
		return best, true
	}
	return selectWithArch(all, c, false)
}

// selectWithArch 在候选里挑一个；sameArchOnly 为 true 时跳过架构与主机不同的候选。
func selectWithArch(all []Java, c Constraints, sameArchOnly bool) (Java, bool) {
	best := Java{}
	found := false
	for _, j := range all {
		if !c.Allows(j) {
			continue
		}
		if sameArchOnly && !sameArch(j.Arch, c.HostArch) {
			continue
		}
		if !found || preferJava(j, best) {
			best, found = j, true
		}
	}
	return best, found
}

// sameArch 判断 Java 的架构是否与主机一致；任意一方未知时视为一致（不排除）。
//
// 主机是 arm64 而 Java 是 x86_64 时视为一致：Apple Silicon 与 Windows on ARM 上
// x86_64 运行时通过转译运行，是可用且常见的选择。
func sameArch(javaArch, hostArch string) bool {
	a, b := NormalizeArch(javaArch), NormalizeArch(hostArch)
	if a == "" || b == "" || a == b {
		return true
	}
	return b == "arm64" && a == "x86_64"
}

// preferJava 判断 a 是否比 b 更适合（对齐 HMCL JavaManager.chooseJava）：
// 主版本更低的优先（更接近版本推荐的 Java），同主版本时版本号更高的优先。
func preferJava(a, b Java) bool {
	if a.Major != b.Major {
		return a.Major < b.Major
	}
	return CompareVersions(a.Version, b.Version) > 0
}

// FindSuitableIn 探测本机 Java 并选出满足约束的一个（额外扫描 extraDirs，见 DetectAllIn）。
//
// 找不到时返回多行错误文案（首行说明需要什么版本的 Java，随后列出已找到的 Java），
// 同时把探测到的列表一起返回。
func FindSuitableIn(c Constraints, customPath string, extraDirs ...string) (Java, []Java, error) {
	all := DetectAllIn(customPath, extraDirs...)

	// 没有版本要求时用户指定的路径优先（对齐 FindForIn 的 requiredMajor == 0 语义）。
	if c.Empty() {
		if p := strings.TrimSpace(customPath); p != "" {
			if j, ok := probe(p, true); ok {
				return j, all, nil
			}
		}
	}

	if best, ok := Select(all, c); ok {
		return best, all, nil
	}
	return Java{}, all, javaConstraintError(c, all)
}

// javaConstraintError 生成「没有满足约束的 Java」时的多行错误文案。
func javaConstraintError(c Constraints, all []Java) error {
	headline := "未找到合适的 Java"
	if label := c.Label(); label != "" {
		headline += "：需要 " + label
	}
	return errors.New(joinJavaErrorLines(headline, all))
}
