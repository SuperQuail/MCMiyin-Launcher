package java

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// probeTimeout 是执行 `java -version` 这类探测命令的超时时间：正常 100ms 内返回，
// 进程卡住（例如可执行文件损坏）时不应让启动流程无限等待。
const probeTimeout = 5 * time.Second

// javaExeName 返回当前平台上 java 可执行文件的名字。
func javaExeName() string {
	if runtime.GOOS == "windows" {
		return "java.exe"
	}
	return "java"
}

// runJavaVersion 执行 `<java> -XshowSettings:properties -version` 获取版本与架构；
// 取不到版本时退回 `<java> -version`。两条命令都把结果输出到 stderr，因此合并读取。
func runJavaVersion(javaPath string) (version, arch string) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()

	if out := runCapture(ctx, javaPath, "-XshowSettings:properties", "-version"); out != "" {
		v, a := ParsePropertiesOutput(out)
		if v != "" {
			return v, a
		}
		// 极早期的 JDK 不支持 -XshowSettings，输出中仅有 `version "..."`。
		if v := ParseVersionLine(out); v != "" {
			return v, a
		}
	}
	return ParseVersionLine(runCapture(ctx, javaPath, "-version")), ""
}

// runCapture 执行命令并把 stdout+stderr 一起返回；命令无法执行时返回空串。
func runCapture(ctx context.Context, name string, args ...string) string {
	cmd := hiddenCmd(ctx, name, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	// WaitDelay 保证 ctx 超时后不会因管道未关闭而无限等待。
	cmd.WaitDelay = time.Second
	_ = cmd.Run()
	return buf.String()
}

// commonCandidates 返回两个平台共用的候选路径：JAVA_HOME 与 PATH 上的 java。
func commonCandidates() []string {
	out := make([]string, 0, 8)

	if home := strings.TrimSpace(os.Getenv("JAVA_HOME")); home != "" {
		out = append(out, filepath.Join(home, "bin", javaExeName()))
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		// 对齐 HMCL：Oracle 在 PATH 中放置的 javapath 只是转发器，
		// 既非完整 JDK，也容易与真实安装重复，因此跳过。
		if runtime.GOOS == "windows" &&
			strings.Contains(strings.ToLower(dir), `\common files\oracle\java\`) {
			continue
		}
		out = append(out, filepath.Join(dir, javaExeName()))
	}
	return out
}

// scanJavaDir 在 base 下最多向下查找 depth 层，收集所有 `<dir>/bin/java(.exe)` 候选。
//
// 常见的厂商目录结构都是一层（Program Files\Java\jdk-17\bin\java.exe），macOS 的
// .jdk 包是三层（X.jdk/Contents/Home/bin/java），因此 depth 取 3 即可全覆盖。
// 目录不存在或无法读取时跳过，不报错；每层最多读取 64 个子目录，避免指向过大的目录。
func scanJavaDir(base string, depth int) []string {
	if depth <= 0 || strings.TrimSpace(base) == "" {
		return nil
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	out := make([]string, 0, 4)
	const maxEntries = 64
	for i, entry := range entries {
		if i >= maxEntries {
			break
		}
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(base, entry.Name())
		candidate := filepath.Join(dir, "bin", javaExeName())
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			out = append(out, candidate)
			continue
		}
		out = append(out, scanJavaDir(dir, depth-1)...)
	}
	return out
}

// homeDir 返回用户主目录；取不到时返回空串。
func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}
