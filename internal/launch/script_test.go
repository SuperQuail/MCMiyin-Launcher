package launch

import (
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

func TestGenerateScriptWindowsBatch(t *testing.T) {
	plan := &Plan{
		InstanceID: "1.20.1",
		GameDir:    `D:\My Games\.minecraft`,
		Java:       java.Java{Path: `C:\Program Files\Java\jdk-17\bin\java.exe`, Version: "17.0.9", Major: 17},
		MainClass:  "net.minecraft.client.main.Main",
		OS:         "windows",
		Arguments: []string{
			"-Xmx2048m",
			`-Djava.library.path=D:\My Games\.minecraft\versions\1.20.1\natives`,
			"-cp",
			`D:\My Games\.minecraft\libraries\a.jar;D:\My Games\.minecraft\versions\1.20.1\1.20.1.jar`,
			"net.minecraft.client.main.Main",
			"--username",
			"Steve Jobs",
			"--versionType",
			`say "hi"`,
		},
	}

	script, err := GenerateScript(plan)
	if err != nil {
		t.Fatalf("GenerateScript 失败: %v", err)
	}

	// 开头三行：关回显、切 UTF-8 代码页、切到游戏目录。
	wantPrefix := "@echo off\r\nchcp 65001>nul\r\ncd /d \"D:\\My Games\\.minecraft\"\r\n"
	if !strings.HasPrefix(script, wantPrefix) {
		t.Errorf("脚本开头不对:\n%q", script)
	}

	mustContain := []string{
		// 含空格的 java 路径整体加引号。
		`"C:\Program Files\Java\jdk-17\bin\java.exe"`,
		// 纯参数不加引号。
		" -Xmx2048m ",
		// 含空格的 -D 参数整体加引号。
		`"-Djava.library.path=D:\My Games\.minecraft\versions\1.20.1\natives"`,
		// classpath 含空格，整体加引号。
		`"D:\My Games\.minecraft\libraries\a.jar;D:\My Games\.minecraft\versions\1.20.1\1.20.1.jar"`,
		// 主类不加引号。
		" net.minecraft.client.main.Main ",
		// 含空格的用户名加引号。
		`"Steve Jobs"`,
		// 内部的引号被转义。
		`"say \"hi\""`,
	}
	for _, want := range mustContain {
		if !strings.Contains(script, want) {
			t.Errorf("脚本里缺少 %q\n实际:\n%s", want, script)
		}
	}
	if strings.Contains(script, "${") {
		t.Errorf("脚本里不该残留占位符:\n%s", script)
	}
	// 结尾是 pause：双击运行时窗口不会一闪而过（对齐 HMCL 生成的批处理）。
	if !strings.HasSuffix(script, "pause\r\n") {
		t.Errorf("脚本应以 pause 结尾:\n%s", script)
	}
}

func TestGenerateScriptUnixShell(t *testing.T) {
	plan := &Plan{
		InstanceID: "1.20.1",
		GameDir:    "/home/steve/.minecraft",
		Java:       java.Java{Path: "/usr/lib/jvm/java-17/bin/java", Version: "17.0.9", Major: 17},
		OS:         "linux",
		Arguments:  []string{"-Xmx2048m", "-Djava.library.path=/home/steve/.minecraft/versions/1.20.1/natives", "Main", "--username", "Steve Jobs"},
	}

	script, err := GenerateScript(plan)
	if err != nil {
		t.Fatalf("GenerateScript 失败: %v", err)
	}
	if !strings.HasPrefix(script, "#!/usr/bin/env bash\n") {
		t.Errorf("sh 脚本应以 shebang 开头:\n%s", script)
	}
	if !strings.Contains(script, "cd /home/steve/.minecraft || exit 1") {
		t.Errorf("sh 脚本应切到游戏目录:\n%s", script)
	}
	if !strings.Contains(script, "'Steve Jobs'") {
		t.Errorf("含空格的参数应被单引号包住:\n%s", script)
	}
}

func TestGenerateScriptTooLong(t *testing.T) {
	args := make([]string, 0, 400)
	for i := 0; i < 400; i++ {
		args = append(args, strings.Repeat("x", 100))
	}
	plan := &Plan{
		GameDir:   `D:\mc`,
		Java:      java.Java{Path: `C:\java\bin\java.exe`},
		OS:        "windows",
		Arguments: args,
	}
	if _, err := GenerateScript(plan); err == nil {
		t.Error("超过 Windows 批处理长度上限时应当报错")
	}
}

func TestBatchQuote(t *testing.T) {
	cases := map[string]string{
		"":               `""`,
		"-Xmx2048m":      "-Xmx2048m",
		"C:\\a\\b.jar":   "C:\\a\\b.jar",
		"C:\\a b\\c.jar": `"C:\a b\c.jar"`,
		"a&b":            `"a&b"`,
		"a|b":            `"a|b"`,
		`say "hi"`:       `"say \"hi\""`,
		"-Dfoo=bar":      "-Dfoo=bar",
		"a;b;c":          "a;b;c",
		"D:\\我的 游戏\\mc":  `"D:\我的 游戏\mc"`,
	}
	for in, want := range cases {
		if got := batchQuote(in); got != want {
			t.Errorf("batchQuote(%q) = %q，期望 %q", in, got, want)
		}
	}
}
