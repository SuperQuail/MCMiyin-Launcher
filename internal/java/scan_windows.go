//go:build windows

package java

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// registryRoots 是 Windows 上会记录 Java 安装位置的注册表键（对齐 HMCL
// JavaManager 的 queryJavaInRegistryKey 列表，再补上常见发行商的键）。
var registryRoots = []string{
	`HKLM\SOFTWARE\JavaSoft\Java Runtime Environment`,
	`HKLM\SOFTWARE\JavaSoft\Java Development Kit`,
	`HKLM\SOFTWARE\JavaSoft\JRE`,
	`HKLM\SOFTWARE\JavaSoft\JDK`,
	`HKLM\SOFTWARE\WOW6432Node\JavaSoft\Java Runtime Environment`,
	`HKLM\SOFTWARE\WOW6432Node\JavaSoft\Java Development Kit`,
	`HKLM\SOFTWARE\WOW6432Node\JavaSoft\JRE`,
	`HKLM\SOFTWARE\WOW6432Node\JavaSoft\JDK`,
	`HKLM\SOFTWARE\Eclipse Adoptium\JDK`,
	`HKLM\SOFTWARE\AdoptOpenJDK`,
	`HKLM\SOFTWARE\Microsoft\JDK`,
	`HKLM\SOFTWARE\Azul Systems\Zulu`,
	`HKLM\SOFTWARE\Amazon\Corretto`,
	`HKLM\SOFTWARE\BellSoft`,
	`HKLM\SOFTWARE\GraalVM`,
}

// registryQueryTimeout 是单条 reg query 的超时时间。
const registryQueryTimeout = 3 * time.Second

// candidatePaths 返回 Windows 上的全部候选 java 可执行文件（未校验，交给 probe 过滤）。
//
// 顺序对齐 HMCL：JAVA_HOME → PATH → 注册表 → 常见安装目录 → 用户目录。
func candidatePaths() []string {
	out := make([]string, 0, 48)
	out = append(out, commonCandidates()...)
	out = append(out, registryCandidates()...)
	out = append(out, windowsDirCandidates()...)
	return out
}

// registryCandidates 并发查询注册表里的 Java 安装位置。
//
// 只使用标准库：调用 `reg query`（不引入第三方注册表库），每条查询带超时，
// 键不存在时 reg 以非零状态退出，此处忽略。
func registryCandidates() []string {
	results := make([][]string, len(registryRoots))
	var wg sync.WaitGroup
	for i, root := range registryRoots {
		wg.Add(1)
		go func(idx int, key string) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), registryQueryTimeout)
			defer cancel()
			results[idx] = registryJavaPaths(runCapture(ctx, "reg", "query", key, "/s"))
		}(i, root)
	}
	wg.Wait()

	out := make([]string, 0, 8)
	for _, paths := range results {
		out = append(out, paths...)
	}
	return out
}

// registryJavaPaths 从 `reg query <key> /s` 的输出中提取 Java 安装路径，
// 展开成 `java.exe` 的候选路径。
func registryJavaPaths(output string) []string {
	paths := parseRegQueryPaths(output)
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if strings.HasSuffix(strings.ToLower(p), `\java.exe`) {
			out = append(out, p)
			continue
		}
		out = append(out, filepath.Join(p, "bin", javaExeName()))
	}
	return out
}

// parseRegQueryPaths 从 reg query 的输出中提取所有形似本地路径的 REG_SZ 值。
//
// 输出形如：
//
//	HKEY_LOCAL_MACHINE\SOFTWARE\JavaSoft\JRE
//	    CurrentVersion    REG_SZ    1.8
//	HKEY_LOCAL_MACHINE\SOFTWARE\JavaSoft\JRE\1.8
//	    JavaHome    REG_SZ    C:\Program Files\Java\jre1.8.0_431
//
// 只认 REG_SZ 且值里带盘符（`X:\`）或 UNC 前缀（`\\`）的行。
func parseRegQueryPaths(output string) []string {
	out := make([]string, 0, 4)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" {
			continue
		}
		idx := strings.Index(line, "REG_SZ")
		if idx < 0 {
			continue
		}
		value := strings.TrimSpace(line[idx+len("REG_SZ"):])
		if value == "" {
			continue
		}
		if !looksLikeWindowsPath(value) {
			continue
		}
		out = append(out, value)
	}
	return out
}

// looksLikeWindowsPath 判断字符串是不是一个 Windows 绝对路径（盘符或 UNC）。
func looksLikeWindowsPath(value string) bool {
	if strings.HasPrefix(value, `\\`) {
		return true
	}
	if len(value) >= 3 && value[1] == ':' && value[2] == '\\' {
		c := value[0]
		return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	}
	return false
}

// windowsDirCandidates 扫描 Windows 上的常见 Java 安装目录与官方运行时。
//
// 目录列表由 windowsJavaBaseDirs 给出：Program Files 与 Program Files (x86) 下各发行商
// （Java / Eclipse Adoptium / Eclipse Foundation / AdoptOpenJDK / Microsoft / Zulu /
// Amazon Corretto / BellSoft / GraalVM / Semeru）、用户目录下的 .jdks / .gradle\jdks /
// .sdkman\candidates\java、%LOCALAPPDATA%\Programs\Eclipse Adoptium，以及官方启动器的
// 运行时（MS Store 包、Minecraft Launcher\runtime、.minecraft\runtime）。
func windowsDirCandidates() []string {
	out := make([]string, 0, 16)
	for _, base := range windowsJavaBaseDirs(os.Getenv) {
		out = append(out, scanJavaDir(base.dir, base.depth)...)
	}
	return out
}
