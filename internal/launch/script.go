package launch

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// maxBatchCommandLength 是 Windows 批处理命令行长度上限（cmd.exe 限制 32767 字符，
// 对齐 HMCL CommandTooLongException 的判定）。
const maxBatchCommandLength = 32767

// GenerateScript 把启动方案生成可直接执行的启动脚本内容。
//
// Windows 生成 .bat（UTF-8 无 BOM，开头 chcp 65001 让中文路径可用），其它平台生成
// POSIX sh。脚本内容与 LaunchInstance 走的是同一套装配结果（Plan.Arguments、
// Plan.Env、Plan.PreCommand / PostCommand），只是不启动进程。
func GenerateScript(plan *Plan) (string, error) {
	if plan == nil {
		return "", errors.New("launch: 缺少启动方案")
	}
	if strings.TrimSpace(plan.Java.Path) == "" {
		return "", errors.New("launch: 未指定 Java 可执行文件")
	}
	if plan.OS == osWindows {
		return batchScript(plan)
	}
	return shellScript(plan)
}

// batchScript 生成 Windows .bat 的内容：
//
//	@echo off
//	chcp 65001>nul
//	set "INST_NAME=1.20.1"
//	...
//	cd /d "D:\path\to\.minecraft"
//	<启动前命令>
//	"D:\path\to\java.exe" -Xmx2048m ... MainClass ...
//	<退出后命令>
//	pause
//
// 参数按 HMCL CommandBuilder.toBatchStringLiteral 的思路加引号：含空格、制表符、
// 引号或 cmd 元字符（^&<>|）的参数整体包双引号，内部的 `"` 写成 `\"`。
// 结尾的 pause 对齐 HMCL 生成的批处理：双击运行时窗口不会一闪而过，能看清报错。
//
// 与 HMCL 的一处差异：HMCL 还会把 `\` 写成 `\\`，但 cmd.exe 本身不支持反斜杠转义，
// 只有 java.exe 的 MSVC 参数解析支持；把 Windows 路径中的 `\` 翻倍会让
// `-Djava.library.path=C:\\...` 这类参数带上多余的反斜杠，因此这里只转义 `"`。
func batchScript(plan *Plan) (string, error) {
	parts := make([]string, 0, len(plan.Arguments)+1)
	parts = append(parts, batchQuote(plan.Java.Path))
	for _, arg := range plan.Arguments {
		parts = append(parts, batchQuote(arg))
	}
	command := strings.Join(parts, " ")
	if len(command) > maxBatchCommandLength {
		return "", fmt.Errorf("启动命令过长（%d 字符，Windows 批处理上限 %d 字符），无法生成启动脚本",
			len(command), maxBatchCommandLength)
	}

	var b strings.Builder
	// .bat 用 CRLF，cmd.exe 对 LF 的兼容性不如 CRLF。
	b.WriteString("@echo off\r\n")
	// 切换到 UTF-8 代码页，避免脚本中的中文路径乱码。
	b.WriteString("chcp 65001>nul\r\n")
	for _, key := range sortedEnvKeys(plan.Env) {
		b.WriteString("set \"" + key + "=" + batchEnvValue(plan.Env[key]) + "\"\r\n")
	}
	b.WriteString("cd /d " + batchQuote(plan.GameDir) + "\r\n")
	if pre := strings.TrimSpace(plan.PreCommand); pre != "" {
		b.WriteString(pre + "\r\n")
	}
	b.WriteString(command + "\r\n")
	if post := strings.TrimSpace(plan.PostCommand); post != "" {
		b.WriteString(post + "\r\n")
	}
	b.WriteString("pause\r\n")
	return b.String(), nil
}

// shellScript 生成 POSIX sh 脚本（非 Windows 平台用，主要供测试与跨平台调试）。
func shellScript(plan *Plan) (string, error) {
	parts := make([]string, 0, len(plan.Arguments)+1)
	parts = append(parts, shellQuote(plan.Java.Path))
	for _, arg := range plan.Arguments {
		parts = append(parts, shellQuote(arg))
	}
	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\n")
	for _, key := range sortedEnvKeys(plan.Env) {
		b.WriteString("export " + key + "=" + shellQuote(plan.Env[key]) + "\n")
	}
	b.WriteString("cd " + shellQuote(plan.GameDir) + " || exit 1\n")
	if pre := strings.TrimSpace(plan.PreCommand); pre != "" {
		b.WriteString(pre + "\n")
	}
	b.WriteString(strings.Join(parts, " ") + "\n")
	if post := strings.TrimSpace(plan.PostCommand); post != "" {
		b.WriteString(post + "\n")
	}
	return b.String(), nil
}

// sortedEnvKeys 返回排好序的环境变量名，保证脚本内容稳定。
func sortedEnvKeys(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// batchEnvValue 转义批处理 set 里的取值：批处理把 % 当变量引用，需要写成 %%。
func batchEnvValue(value string) string {
	return strings.ReplaceAll(value, "%", "%%")
}

// batchQuote 按 cmd.exe 的规则给一个参数加引号。
//
// 只有含空白、引号或 cmd 元字符（^&<>|）时才加引号——纯参数（-Xmx2048m、
// 主类名）保持原样，以提升脚本可读性（对齐 HMCL toBatchStringLiteral）。
func batchQuote(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"^&<>|") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

// shellQuote 用单引号包住一个参数，参数内部的单引号按 POSIX sh 规则转义。
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, " \t\n\"'\\$`&|;<>()*?[]#~=%") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
