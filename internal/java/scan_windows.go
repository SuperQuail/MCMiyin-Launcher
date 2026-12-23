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
// 只用标准库：直接调 `reg query`（不引第三方注册表库），每条查询带超时，
// 键不存在时 reg 会以非零状态退出，这里忽略即可。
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

// registryJavaPaths 从 `reg query <key> /s` 的输出里挑出 Java 安装路径，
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

// parseRegQueryPaths 从 reg query 的输出里抽出所有看起来像本地路径的 REG_SZ 值。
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

// windowsDirCandidates 扫描 Windows 上的常见 Java 安装目录。
//
// 覆盖 Oracle/OpenJDK 的 `Program Files\Java`、各家发行商（Adoptium / Microsoft /
// Zulu / Amazon Corretto / BellSoft / GraalVM），以及用户目录下的 .jdks 与 .gradle/jdks。
func windowsDirCandidates() []string {
	bases := make([]string, 0, 12)

	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		root := strings.TrimSpace(os.Getenv(env))
		if root == "" {
			continue
		}
		bases = append(bases,
			filepath.Join(root, "Java"),
			filepath.Join(root, "Eclipse Adoptium"),
			filepath.Join(root, "Eclipse Foundation"),
			filepath.Join(root, "Microsoft"),
			filepath.Join(root, "Zulu"),
			filepath.Join(root, "Amazon Corretto"),
			filepath.Join(root, "BellSoft"),
			filepath.Join(root, "GraalVM"),
		)
	}
	if home := homeDir(); home != "" {
		bases = append(bases,
			filepath.Join(home, ".jdks"),
			filepath.Join(home, ".gradle", "jdks"),
			filepath.Join(home, ".sdkman", "candidates", "java"),
		)
	}
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		bases = append(bases, filepath.Join(local, "Programs", "Eclipse Adoptium"))
	}

	out := make([]string, 0, 16)
	for _, base := range bases {
		out = append(out, scanJavaDir(base, 3)...)
	}
	return out
}
