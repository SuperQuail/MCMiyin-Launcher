// Package java 探测本机可用的 Java 运行时，并解析版本号与架构。
//
// 探测来源（优先级从高到低，对齐 HMCL JavaManager.searchPotentialJavaExecutables）：
//  1. 用户在设置里指定的 java 可执行文件（settings.JavaPath，必须存在且可执行）；
//  2. JAVA_HOME/bin/java(.exe)；
//  3. PATH 上的 java(.exe)；
//  4. Windows 注册表（HKLM\SOFTWARE\JavaSoft\... 与 WOW6432Node、Eclipse Adoptium /
//     Microsoft / Zulu / Amazon Corretto / BellSoft / GraalVM 等厂商键）；
//  5. 常见安装目录（C:\Program Files\Java\*、Eclipse Adoptium、Microsoft、Zulu、
//     Amazon Corretto、BellSoft、GraalVM，以及用户目录下的 .jdks / .gradle/jdks）。
//
// 版本解析优先读 JDK/JRE 根目录下的 release 文件（JAVA_VERSION="..."、OS_ARCH="..."），
// 读取失败时才执行 `<java> -version`。整个包只使用标准库；探测不到 Java 时返回空列表而不报错，
// 因此测试环境（没有 Java 的机器、Linux CI）也能正常运行。
package java

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Java 是一个探测到的 Java 运行时。
type Java struct {
	// Path java 可执行文件的绝对路径。
	Path string `json:"path"`
	// Version 版本号字符串（release 文件或 `java -version` 里的原始写法），
	// 例如 "1.8.0_392"、"17.0.9"、"21"。
	Version string `json:"version"`
	// Major 主版本号：1.8.0_392 → 8，17.0.9 → 17，21 → 21。
	Major int `json:"major"`
	// Arch 架构："x86_64" | "x86" | "arm64"（其它架构保留归一化后的原值）；
	// 探测不到时为空字符串。
	Arch string `json:"arch"`
}

// Label 返回用于提示文案的简短描述，如 "Java 17（17.0.11）"。
func (j Java) Label() string {
	if j.Version != "" && j.Version != fmt.Sprintf("%d", j.Major) {
		return fmt.Sprintf("Java %d（%s）", j.Major, j.Version)
	}
	return fmt.Sprintf("Java %d", j.Major)
}

// String 返回带路径的描述，用于错误提示里列出找到的 Java。
func (j Java) String() string {
	return fmt.Sprintf("%s %s", j.Label(), j.Path)
}

// DetectAll 扫描本机所有可用的 Java，按真实路径去重（符号链接 / 目录联接只留一个）。
//
// customPath 非空且可用时排在最前（用户显式指定的优先级最高）。探测不到任何 Java 时
// 返回空切片，不报错。
func DetectAll(customPath string) []Java {
	javas := make([]Java, 0, 4)
	seen := make(map[string]bool, 4)
	add := func(path string, verify bool) {
		j, ok := probe(path, verify)
		if !ok {
			return
		}
		key := canonicalPath(j.Path)
		if seen[key] {
			return
		}
		seen[key] = true
		javas = append(javas, j)
	}

	// 用户指定的路径：必须可执行（会实际执行一次 java）。
	if p := strings.TrimSpace(customPath); p != "" {
		add(p, true)
	}
	for _, p := range candidatePaths() {
		add(p, false)
	}
	return javas
}

// FindFor 选出合适的 Java。
//
//   - requiredMajor > 0：只接受主版本号精确相等的 Java，多个候选取版本号最高的一个；
//   - requiredMajor == 0：优先用 customPath（可用时），否则取版本号最高的一个。
//
// 找不到时返回错误（信息里带上已找到的 Java 列表与需要的版本），同时把探测到的列表
// 一起返回，方便调用方或界面展示。
func FindFor(requiredMajor int, customPath string) (Java, []Java, error) {
	all := DetectAll(customPath)

	// requiredMajor == 0 表示「版本不限」：用户指定的路径优先（DetectAll 已校验其可执行性，
	// 可执行时必然出现在 all 中）。
	if requiredMajor == 0 {
		if p := strings.TrimSpace(customPath); p != "" {
			if j, ok := probe(p, true); ok {
				return j, all, nil
			}
		}
	}

	best, err := selectJava(all, requiredMajor)
	return best, all, err
}

// selectJava 从候选列表里挑出合适的 Java（纯函数，便于单测）。
//
//   - requiredMajor > 0：只看主版本号精确相等的，取版本号最高的一个；
//   - requiredMajor == 0：取版本号最高的一个。
func selectJava(all []Java, requiredMajor int) (Java, error) {
	if len(all) == 0 {
		return Java{}, fmt.Errorf("未找到合适的 Java：%s本机未找到任何 Java，请在设置中指定 Java 路径",
			requirementText(requiredMajor))
	}

	if requiredMajor > 0 {
		best, found := Java{}, false
		for _, j := range all {
			if j.Major != requiredMajor {
				continue
			}
			if !found || CompareVersions(j.Version, best.Version) > 0 {
				best, found = j, true
			}
		}
		if !found {
			return Java{}, fmt.Errorf("未找到合适的 Java：%s已找到 %s，请在设置中指定 Java 路径",
				requirementText(requiredMajor), joinLabels(all))
		}
		return best, nil
	}

	return pickHighest(all), nil
}

// pickHighest 取版本号最高的一个（版本号相同时保留靠前的那个，保证结果稳定）。
func pickHighest(all []Java) Java {
	if len(all) == 0 {
		return Java{}
	}
	best := all[0]
	for _, j := range all[1:] {
		if CompareVersions(j.Version, best.Version) > 0 {
			best = j
		}
	}
	return best
}

// Verify 校验用户指定的 java 路径：必须存在且可执行（会实际执行一次 java）。
//
// 与 Probe 的区别是它无论是否存在 release 文件都会实际执行一次，并说明失败原因。
func Verify(path string) (Java, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return Java{}, errors.New("未指定 Java 路径")
	}
	if info, err := os.Stat(p); err != nil {
		return Java{}, fmt.Errorf("设置中指定的 Java 路径不存在：%s", p)
	} else if info.IsDir() {
		return Java{}, fmt.Errorf("设置中指定的 Java 路径是目录而不是可执行文件：%s", p)
	}
	j, ok := probe(p, true)
	if !ok {
		return Java{}, fmt.Errorf("设置中指定的 Java 无法运行：%s", p)
	}
	return j, nil
}

// Probe 探测 path 指向的 java 可执行文件：文件必须存在；版本优先读同目录上两级的
// release 文件，读不到再执行 `<java> -version`。ok=false 表示它不是一个可用的 Java。
func Probe(path string) (Java, bool) {
	return probe(path, false)
}

// VerifyExecutable 校验 path 指向的 java 可执行文件：必须存在、不是目录，且能实际
// 运行一次并解析出主版本号。
//
// 与 Verify 的区别只在错误文案（这里不假定路径来自设置），用于手动添加 Java 路径
// 这类场景。
func VerifyExecutable(path string) (Java, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return Java{}, errors.New("未指定 Java 路径")
	}
	info, err := os.Stat(p)
	if err != nil {
		return Java{}, fmt.Errorf("Java 路径不存在：%s", p)
	}
	if info.IsDir() {
		return Java{}, fmt.Errorf("Java 路径是目录而不是可执行文件：%s", p)
	}
	j, ok := probe(p, true)
	if !ok {
		return Java{}, fmt.Errorf("Java 无法运行：%s", p)
	}
	return j, nil
}

// CanonicalPath 返回路径的真实路径（解析符号链接 / Windows 目录联接）并做规范化，
// 用于对指向同一份 Java 的多个路径去重。
func CanonicalPath(path string) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return ""
	}
	return canonicalPath(p)
}

// requirementText 生成「需要 Java N，」这样的前缀；requiredMajor<=0 时返回空串。
func requirementText(requiredMajor int) string {
	if requiredMajor <= 0 {
		return ""
	}
	return fmt.Sprintf("需要 Java %d，", requiredMajor)
}

// joinLabels 把找到的 Java 拼成一行，最多列 5 个（再多就用省略号）。
func joinLabels(all []Java) string {
	const maxShown = 5
	parts := make([]string, 0, len(all))
	for i, j := range all {
		if i == maxShown {
			parts = append(parts, fmt.Sprintf("等 %d 个", len(all)))
			break
		}
		parts = append(parts, j.String())
	}
	return strings.Join(parts, "、")
}

// canonicalPath 取路径的真实路径（解析符号链接 / Windows 目录联接），失败时退回原路径。
// 用于对指向同一份 JDK 的多个路径去重。
func canonicalPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return strings.ToLower(path)
	}
	// Windows 上路径大小写不敏感，统一小写避免重复。
	if runtime.GOOS == "windows" {
		return strings.ToLower(abs)
	}
	return abs
}

// probe 是 Probe 的内部实现。verify=true 时强制实际执行一次 java 以确认其可用。
func probe(path string, verify bool) (Java, bool) {
	p := strings.TrimSpace(path)
	if p == "" {
		return Java{}, false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return Java{}, false
	}
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return Java{}, false
	}

	version, arch := versionFromRelease(javaHomeOf(abs))

	if verify {
		// 用户手动指定的路径必须可执行：执行一次 java，取不到版本即判定不可用
		// （不能因同目录存在 release 文件就认可无法执行的文件）。
		runVersion, runArch := runJavaVersion(abs)
		if runVersion == "" {
			return Java{}, false
		}
		version = runVersion
		if arch == "" {
			arch = runArch
		}
	} else if version == "" {
		// 扫描得到的候选：仅在 release 文件不可读时执行 java。
		runVersion, runArch := runJavaVersion(abs)
		version = runVersion
		if arch == "" {
			arch = runArch
		}
	}

	major, err := ParseMajor(version)
	if err != nil {
		return Java{}, false
	}
	return Java{Path: abs, Version: version, Major: major, Arch: NormalizeArch(arch)}, true
}

// javaHomeOf 从 java 可执行文件路径推出 JAVA_HOME：<home>/bin/java(.exe) → <home>。
func javaHomeOf(javaPath string) string {
	binDir := filepath.Dir(javaPath)
	return filepath.Dir(binDir)
}

// versionFromRelease 读取 java 同目录上两级的 release 文件，解析 JAVA_VERSION 与 OS_ARCH。
func versionFromRelease(javaHome string) (version, arch string) {
	data, err := os.ReadFile(filepath.Join(javaHome, "release"))
	if err != nil {
		return "", ""
	}
	return ParseReleaseFile(string(data))
}
