//go:build !windows

package java

import (
	"path/filepath"
	"runtime"
)

// candidatePaths 返回类 Unix 平台上的全部候选 java 可执行文件（未校验，交给 probe 过滤）。
//
// 目录列表对齐 HMCL JavaManager：Linux 看 /usr/java 与 /usr/lib*/jvm，macOS 看
// /Library/Java/JavaVirtualMachines 与 Homebrew，两边都看用户目录下的 .jdks。
func candidatePaths() []string {
	out := make([]string, 0, 16)
	out = append(out, commonCandidates()...)

	bases := make([]string, 0, 8)
	if runtime.GOOS == "darwin" {
		bases = append(bases,
			"/Library/Java/JavaVirtualMachines",
			"/opt/homebrew/opt",
			"/opt/homebrew/Cellar",
		)
		if home := homeDir(); home != "" {
			bases = append(bases, filepath.Join(home, "Library", "Java", "JavaVirtualMachines"))
		}
		out = append(out, "/Library/Internet Plug-Ins/JavaAppletPlugin.plugin/Contents/Home/bin/java")
	} else {
		bases = append(bases, "/usr/java", "/usr/lib/jvm", "/usr/lib32/jvm", "/usr/lib64/jvm")
	}
	if home := homeDir(); home != "" {
		bases = append(bases,
			filepath.Join(home, ".jdks"),
			filepath.Join(home, ".sdkman", "candidates", "java"),
			filepath.Join(home, ".gradle", "jdks"),
		)
	}

	for _, base := range bases {
		out = append(out, scanJavaDir(base, 3)...)
	}
	return out
}
