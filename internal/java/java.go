// Package java 探测本机可用的 Java 运行时，并解析版本号与架构。
//
// 探测来源（优先级从高到低，对齐 HMCL JavaManager.searchPotentialJavaExecutables）：
//  1. 用户在设置里指定的 java 可执行文件（settings.JavaPath，必须存在且可执行）；
//  2. JAVA_HOME/bin/java(.exe)；
//  3. PATH 上的 java(.exe)；
//  4. Windows 注册表（HKLM\SOFTWARE\JavaSoft\... 与 WOW6432Node、Eclipse Adoptium /
//     Microsoft / Zulu / Amazon Corretto / BellSoft / GraalVM 等厂商键）；
//  5. 常见安装目录（Program Files 与 Program Files (x86) 下的 Java、Eclipse Adoptium、
//     Eclipse Foundation、AdoptOpenJDK、Microsoft、Zulu、Amazon Corretto、BellSoft、
//     GraalVM、Semeru，以及用户目录下的 .jdks / .gradle/jdks / .sdkman）；
//  6. 官方启动器的运行时（MS Store 包、Minecraft Launcher\runtime、.minecraft\runtime，
//     类 Unix 平台是 ~/.minecraft/runtime 与 macOS 的
//     ~/Library/Application Support/minecraft/runtime）；
//  7. 调用方给出的额外目录（DetectAllIn / FindForIn / FindSuitableIn：启动器托管的 Java
//     目录与游戏目录下的 runtime）。
//
// 扫描时跟随符号链接与 Windows 目录联接，同一真实目录只进入一次。
//
// 选择 Java 有两个入口：FindFor 要求主版本精确相等（安装器这类「必须是某个版本」的场景），
// FindSuitableIn 按版本给出的主版本范围挑（启动游戏用，见 select.go）。
//
// 版本解析优先读 JDK/JRE 根目录下的 release 文件（JAVA_VERSION="..."、OS_ARCH="..."、
// IMPLEMENTOR="..."），读不到版本或 IMPLEMENTOR 时执行
// `<java> -XshowSettings:properties -version`（再退回 `<java> -version`）。
// 整个包只使用标准库；探测不到 Java 时返回空列表而不报错，因此测试环境（没有 Java 的机器、
// Linux CI）也能正常运行。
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
	// Vendor 是发行商：优先 release 文件的 IMPLEMENTOR，其次 java.vendor；
	// 都取不到时为空字符串（界面还会先按路径关键词推断）。
	Vendor string `json:"vendor"`
}

// Label 返回用于提示文案的简短描述，如 "Java 17（17.0.11）"。
func (j Java) Label() string {
	if j.Version != "" && j.Version != fmt.Sprintf("%d", j.Major) {
		return fmt.Sprintf("Java %d（%s）", j.Major, j.Version)
	}
	return fmt.Sprintf("Java %d", j.Major)
}

// String 返回「Java 17（17.0.11）：<路径>」形式的描述，用于错误提示里逐行列出找到的 Java。
func (j Java) String() string {
	return fmt.Sprintf("%s：%s", j.Label(), j.Path)
}

// DetectAll 扫描本机所有可用的 Java，按真实路径去重（符号链接 / 目录联接只留一个）。
//
// customPath 非空且可用时排在最前（用户显式指定的优先级最高）。探测不到任何 Java 时
// 返回空切片，不报错。
func DetectAll(customPath string) []Java {
	return DetectAllIn(customPath)
}

// DetectAllIn 在 DetectAll 的基础上追加扫描 extraDirs。
//
// 额外目录用于启动器托管的 Java 目录（<dataDir>/java）与游戏目录下的 runtime，
// 按官方运行时的四层结构（<dir>/<component>/<platform>/<component>/bin/java(.exe)）
// 扫描；结果仍按真实路径去重，空目录与不存在的目录跳过。
func DetectAllIn(customPath string, extraDirs ...string) []Java {
	javas := make([]Java, 0, 4)
	seen := make(map[string]bool, 4)
	infos := make([]os.FileInfo, 0, 4)
	add := func(path string, verify bool) {
		j, ok := probe(path, verify)
		if !ok {
			return
		}
		key := canonicalPath(j.Path)
		if seen[key] {
			return
		}
		// Windows 目录联接上的 EvalSymlinks 可能解析不出目标，再用文件标识判一次重。
		if info, err := os.Stat(j.Path); err == nil {
			for _, existing := range infos {
				if os.SameFile(existing, info) {
					return
				}
			}
			infos = append(infos, info)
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
	for _, dir := range extraDirs {
		for _, p := range scanJavaDir(dir, runtimeScanDepth) {
			add(p, false)
		}
	}
	return javas
}

// FindFor 选出合适的 Java。
//
//   - requiredMajor > 0：只接受主版本号精确相等的 Java，多个候选取版本号最高的一个；
//   - requiredMajor == 0：优先用 customPath（可用时），否则取版本号最高的一个。
//
// 找不到时返回错误（多行文案，带上需要的版本与已找到的 Java 列表），同时把探测到的
// 列表一起返回，方便调用方或界面展示。
func FindFor(requiredMajor int, customPath string) (Java, []Java, error) {
	return FindForIn(requiredMajor, customPath)
}

// FindForIn 与 FindFor 相同，但额外扫描 extraDirs（见 DetectAllIn）。
func FindForIn(requiredMajor int, customPath string, extraDirs ...string) (Java, []Java, error) {
	all := DetectAllIn(customPath, extraDirs...)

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
//
// 找不到时返回多行错误（见 javaSelectError）。
func selectJava(all []Java, requiredMajor int) (Java, error) {
	if len(all) == 0 {
		return Java{}, javaSelectError(requiredMajor, all)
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
			return Java{}, javaSelectError(requiredMajor, all)
		}
		return best, nil
	}

	return pickHighest(all), nil
}

// javaSelectError 生成找不到合适 Java 时的多行错误文案（界面按多行展示）。
//
// 形如：
//
//	未找到合适的 Java：需要 Java 25
//	已找到：
//	- Java 21（21.0.6）：C:\Program Files\Eclipse Adoptium\...\bin\java.exe
//	- Java 8（1.8.0_491）：C:\Program Files\Java\...\bin\java.exe
//	请在设置中指定 Java 路径
//
// 本机一个 Java 都没有时第二段是「本机未找到任何 Java」；找到的 Java 最多列 5 个，
// 超出时追加一行说明总数。
func javaSelectError(requiredMajor int, all []Java) error {
	headline := "未找到合适的 Java"
	if requiredMajor > 0 {
		headline = fmt.Sprintf("未找到合适的 Java：需要 Java %d", requiredMajor)
	}
	return errors.New(joinJavaErrorLines(headline, all))
}

// joinJavaErrorLines 拼出「找不到合适 Java」的多行文案：首行是 headline（说明需要的
// 版本），随后列出本机找到的 Java（最多 5 个，超出时注明总数），末行给出可操作提示。
func joinJavaErrorLines(headline string, all []Java) string {
	lines := make([]string, 0, 8)
	lines = append(lines, headline)
	if len(all) == 0 {
		lines = append(lines, "本机未找到任何 Java")
	} else {
		lines = append(lines, "已找到：")
		const maxShown = 5
		for i, j := range all {
			if i == maxShown {
				lines = append(lines, fmt.Sprintf("（共 %d 个，仅列出前 %d 个）", len(all), maxShown))
				break
			}
			lines = append(lines, "- "+j.String())
		}
	}
	lines = append(lines, "请在设置中指定 Java 路径")
	return strings.Join(lines, "\n")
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

	version, arch, releaseVendor := versionFromRelease(javaHomeOf(abs))
	runVendor := ""

	if verify {
		// 用户手动指定的路径必须可执行：执行一次 java，取不到版本即判定不可用
		// （不能因同目录存在 release 文件就认可无法执行的文件）。
		runVersion, runArch, vendor := runJavaVersion(abs)
		if runVersion == "" {
			return Java{}, false
		}
		version = runVersion
		if arch == "" {
			arch = runArch
		}
		runVendor = vendor
	} else if version == "" || releaseVendor == "" {
		// 扫描得到的候选：release 不可读，或缺少 IMPLEMENTOR 时，都执行一次 java。
		runVersion, runArch, vendor := runJavaVersion(abs)
		if version == "" {
			version = runVersion
		}
		if arch == "" {
			arch = runArch
		}
		runVendor = vendor
	}

	vendor := releaseVendor
	if vendor == "" {
		vendor = runVendor
	}
	vendor = strings.TrimSpace(vendor)

	major, err := ParseMajor(version)
	if err != nil {
		return Java{}, false
	}
	return Java{Path: abs, Version: version, Major: major, Arch: NormalizeArch(arch), Vendor: vendor}, true
}

// javaHomeOf 从 java 可执行文件路径推出 JAVA_HOME：<home>/bin/java(.exe) → <home>。
func javaHomeOf(javaPath string) string {
	binDir := filepath.Dir(javaPath)
	return filepath.Dir(binDir)
}

// versionFromRelease 读取 java 同目录上两级的 release 文件，解析 JAVA_VERSION、OS_ARCH 与 IMPLEMENTOR。
func versionFromRelease(javaHome string) (version, arch, implementor string) {
	data, err := os.ReadFile(filepath.Join(javaHome, "release"))
	if err != nil {
		return "", "", ""
	}
	return ParseReleaseFile(string(data))
}
