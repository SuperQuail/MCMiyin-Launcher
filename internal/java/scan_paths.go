package java

import (
	"path/filepath"
	"strings"
)

// 扫描深度：发行商目录是「<安装根>\<JDK 目录>\bin\java.exe」（一层），
// 官方运行时是「<runtime>\<component>\<platform>\<component>\bin\java.exe」（三层），
// 因此分别取 3 与 4。
const (
	// vendorScanDepth 是发行商与用户目录的扫描深度。
	vendorScanDepth = 3
	// runtimeScanDepth 是官方运行时的扫描深度。
	runtimeScanDepth = 4
)

// scanBase 是一个待扫描的目录与向下查找的层数。
type scanBase struct {
	dir   string
	depth int
}

// windowsVendorDirs 是 Windows 上各发行商的安装目录名。
//
// 对齐 HMCL JavaManager 的 KNOWN_VENDOR_DIRECTORIES（Java / BellSoft / AdoptOpenJDK /
// Zulu / Microsoft / Eclipse Foundation / Semeru），并补上 Eclipse Adoptium、
// Amazon Corretto 与 GraalVM。
var windowsVendorDirs = []string{
	"Java",
	"Eclipse Adoptium",
	"Eclipse Foundation",
	"AdoptOpenJDK",
	"Microsoft",
	"Zulu",
	"Amazon Corretto",
	"BellSoft",
	"GraalVM",
	"Semeru",
}

// windowsJavaBaseDirs 返回 Windows 上需要扫描的 Java 安装与运行时目录。
//
// getenv 用于读取环境变量（单测可注入）。目录来源对齐 HMCL JavaManager：
//   - Program Files 与 Program Files (x86) 下各发行商目录；
//   - 用户目录下的 .jdks / .gradle\jdks / .sdkman\candidates\java 与
//     %LOCALAPPDATA%\Programs\Eclipse Adoptium；
//   - 官方启动器的运行时：MS Store 包（固定包名与 Microsoft.4297127D64EC6_* 通配）、
//     Minecraft Launcher\runtime（Program Files (x86)，缺失时回退默认路径；Program Files 容错）、
//     %APPDATA%\.minecraft\runtime 与 %USERPROFILE%\.minecraft\runtime。
//
// 结果按规范化路径去重（Windows 上不区分大小写）。
func windowsJavaBaseDirs(getenv func(string) string) []scanBase {
	out := make([]scanBase, 0, 40)
	seen := make(map[string]bool, 40)
	add := func(dir string, depth int) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		key := strings.ToLower(filepath.Clean(dir))
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, scanBase{dir: dir, depth: depth})
	}

	programFiles := strings.TrimSpace(getenv("ProgramFiles"))
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}
	programFilesX86 := strings.TrimSpace(getenv("ProgramFiles(x86)"))
	if programFilesX86 == "" {
		programFilesX86 = `C:\Program Files (x86)`
	}
	for _, root := range []string{programFiles, programFilesX86} {
		for _, vendor := range windowsVendorDirs {
			add(filepath.Join(root, vendor), vendorScanDepth)
		}
	}

	if home := windowsHomeDir(getenv); home != "" {
		add(filepath.Join(home, ".jdks"), vendorScanDepth)
		add(filepath.Join(home, ".gradle", "jdks"), vendorScanDepth)
		add(filepath.Join(home, ".sdkman", "candidates", "java"), vendorScanDepth)
		add(filepath.Join(home, ".minecraft", "runtime"), runtimeScanDepth)
	}

	if localAppData := strings.TrimSpace(getenv("LOCALAPPDATA")); localAppData != "" {
		add(filepath.Join(localAppData, "Programs", "Eclipse Adoptium"), vendorScanDepth)
		add(filepath.Join(localAppData, "Packages", "Microsoft.4297127D64EC6_8wekyb3d8bbwe",
			"LocalCache", "Local", "runtime"), runtimeScanDepth)
		pattern := filepath.Join(localAppData, "Packages", "Microsoft.4297127D64EC6_*",
			"LocalCache", "Local", "runtime")
		if matches, err := filepath.Glob(pattern); err == nil {
			for _, match := range matches {
				add(match, runtimeScanDepth)
			}
		}
	}

	if appData := strings.TrimSpace(getenv("APPDATA")); appData != "" {
		add(filepath.Join(appData, ".minecraft", "runtime"), runtimeScanDepth)
	}

	add(filepath.Join(programFilesX86, "Minecraft Launcher", "runtime"), runtimeScanDepth)
	add(filepath.Join(programFiles, "Minecraft Launcher", "runtime"), runtimeScanDepth)
	return out
}

// windowsHomeDir 取 Windows 用户目录：优先 USERPROFILE，取不到时退回 os.UserHomeDir。
func windowsHomeDir(getenv func(string) string) string {
	if home := strings.TrimSpace(getenv("USERPROFILE")); home != "" {
		return home
	}
	return homeDir()
}

// unixJavaBaseDirs 返回类 Unix 平台（goos 为 "darwin" 或其它）上需要扫描的 Java 目录。
//
// 目录来源对齐 HMCL JavaManager：macOS 看 /Library/Java/JavaVirtualMachines 与
// Homebrew，其它平台看 /usr/java 与 /usr/lib*/jvm；两边都看用户目录下的 .jdks /
// .sdkman/candidates/java / .gradle/jdks，以及官方启动器的运行时
// （macOS 是 ~/Library/Application Support/minecraft/runtime，Linux 是 ~/.minecraft/runtime）。
func unixJavaBaseDirs(goos, home string) []scanBase {
	out := make([]scanBase, 0, 12)
	if goos == "darwin" {
		out = append(out,
			scanBase{dir: "/Library/Java/JavaVirtualMachines", depth: vendorScanDepth},
			scanBase{dir: "/opt/homebrew/opt", depth: vendorScanDepth},
			scanBase{dir: "/opt/homebrew/Cellar", depth: vendorScanDepth},
		)
		if home != "" {
			out = append(out,
				scanBase{dir: filepath.Join(home, "Library", "Java", "JavaVirtualMachines"), depth: vendorScanDepth},
				scanBase{dir: filepath.Join(home, "Library", "Application Support", "minecraft", "runtime"), depth: runtimeScanDepth},
			)
		}
	} else {
		out = append(out,
			scanBase{dir: "/usr/java", depth: vendorScanDepth},
			scanBase{dir: "/usr/lib/jvm", depth: vendorScanDepth},
			scanBase{dir: "/usr/lib32/jvm", depth: vendorScanDepth},
			scanBase{dir: "/usr/lib64/jvm", depth: vendorScanDepth},
		)
		if home != "" {
			out = append(out, scanBase{dir: filepath.Join(home, ".minecraft", "runtime"), depth: runtimeScanDepth})
		}
	}
	if home != "" {
		out = append(out,
			scanBase{dir: filepath.Join(home, ".jdks"), depth: vendorScanDepth},
			scanBase{dir: filepath.Join(home, ".sdkman", "candidates", "java"), depth: vendorScanDepth},
			scanBase{dir: filepath.Join(home, ".gradle", "jdks"), depth: vendorScanDepth},
		)
	}
	return out
}

// unixDirectJavaCandidates 返回类 Unix 平台上不需要扫描目录、直接给出的 java 可执行文件。
func unixDirectJavaCandidates(goos string) []string {
	if goos == "darwin" {
		return []string{"/Library/Internet Plug-Ins/JavaAppletPlugin.plugin/Contents/Home/bin/java"}
	}
	return nil
}
