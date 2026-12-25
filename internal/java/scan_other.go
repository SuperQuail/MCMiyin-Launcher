//go:build !windows

package java

import "runtime"

// candidatePaths 返回类 Unix 平台上的全部候选 java 可执行文件（未校验，交给 probe 过滤）。
//
// 目录列表由 unixJavaBaseDirs 给出（对齐 HMCL JavaManager）：macOS 看
// /Library/Java/JavaVirtualMachines 与 Homebrew，其它平台看 /usr/java 与 /usr/lib*/jvm，
// 两边都看用户目录下的 .jdks / .sdkman / .gradle 与官方启动器的运行时。
func candidatePaths() []string {
	out := make([]string, 0, 16)
	out = append(out, commonCandidates()...)
	out = append(out, unixDirectJavaCandidates(runtime.GOOS)...)
	for _, base := range unixJavaBaseDirs(runtime.GOOS, homeDir()) {
		out = append(out, scanJavaDir(base.dir, base.depth)...)
	}
	return out
}
