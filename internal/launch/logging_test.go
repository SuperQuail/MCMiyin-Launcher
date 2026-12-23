package launch

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// 日志配置的测试常量：官方 1.12 起的日志配置叫 client-1.12.xml。
const (
	testLogConfigID  = "client-1.12.xml"
	testLogConfigArg = "-Dlog4j.configurationFile=${path}"
)

// logConfigVersion 在 modernVersion1201 的基础上加上 logging.client 段。
func logConfigVersion() map[string]any {
	v := modernVersion1201()
	v["logging"] = map[string]any{
		"client": map[string]any{
			"argument": testLogConfigArg,
			"type":     "log4j2-xml",
			"file": map[string]any{
				"id":   testLogConfigID,
				"url":  "https://launcher.mojang.com/v1/objects/aaa/client-1.12.xml",
				"sha1": strings.Repeat("a", 40),
				"size": 128,
			},
		},
	}
	return v
}

// prepareModernGame 搭一个 1.20.1 的假游戏目录（含 natives 包），返回它。
func prepareModernGame(t *testing.T, version map[string]any) *fakeGameDir {
	t.Helper()
	g := newFakeGameDir(t)
	g.writeVersion("1.20.1", version)
	g.writeClientJar("1.20.1")
	g.writeAssetIndex("5")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{
		"windows/x64/org/lwjgl/lwjgl.dll": "fake dll",
	})
	return g
}

// TestPrepareAppliesLogConfigArgument 检查版本 JSON 的 logging.client.argument 会被
// 追加进 JVM 参数，${path} 替换成 assets/log_configs/<id> 的绝对路径。
func TestPrepareAppliesLogConfigArgument(t *testing.T) {
	g := prepareModernGame(t, logConfigVersion())
	g.writeFile("assets/log_configs/"+testLogConfigID, []byte("<Configuration/>"))
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}

	wantPath := filepath.Join(g.root, "assets", "log_configs", testLogConfigID)
	if plan.LogConfig != wantPath {
		t.Errorf("Plan.LogConfig = %q，期望 %q", plan.LogConfig, wantPath)
	}

	wantArg := "-Dlog4j.configurationFile=" + wantPath
	joined := strings.Join(plan.Arguments, "\n")
	if !strings.Contains(joined, wantArg) {
		t.Errorf("参数里缺少 %q\n实际参数: %v", wantArg, plan.Arguments)
	}
	if got := strings.Count(joined, "-Dlog4j.configurationFile="); got != 1 {
		t.Errorf("-Dlog4j.configurationFile 出现了 %d 次，期望 1 次", got)
	}
	if strings.Contains(joined, "${path}") {
		t.Errorf("参数里不该残留 ${path}: %v", plan.Arguments)
	}
	// 日志配置参数是 JVM 参数：必须排在主类之前。
	if idx := indexOfArg(plan.Arguments, wantArg); idx < 0 {
		t.Errorf("找不到日志配置参数")
	} else if mainIdx := indexOfArg(plan.Arguments, plan.MainClass); mainIdx >= 0 && idx > mainIdx {
		t.Errorf("日志配置参数应当排在主类之前（%d > %d）", idx, mainIdx)
	}
}

// TestPrepareMissingLogConfig 检查日志配置文件缺失时不阻断启动：跳过日志配置参数并记进
// Plan.Warnings（补全流程会在能联网时把文件下载回来）。
func TestPrepareMissingLogConfig(t *testing.T) {
	g := prepareModernGame(t, logConfigVersion())
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1",
		Account:    Account{Name: "Alex"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err != nil {
		t.Fatalf("日志配置文件缺失不该阻断启动: %v", err)
	}

	wantPath := filepath.Join(g.root, "assets", "log_configs", testLogConfigID)
	if plan.LogConfig != wantPath {
		t.Errorf("Plan.LogConfig = %q，期望 %q", plan.LogConfig, wantPath)
	}
	if joined := strings.Join(plan.Arguments, "\n"); strings.Contains(joined, "log4j.configurationFile") {
		t.Errorf("日志配置文件缺失时不该追加日志配置参数: %v", plan.Arguments)
	}

	found := false
	for _, w := range plan.Warnings {
		if strings.Contains(w, wantPath) {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("Warnings 里应当提示日志配置文件缺失，实际: %v", plan.Warnings)
	}
}

// TestPrepareLogConfigDedupedByVersionJSON 检查版本 JSON 的 jvm 参数里已经写了
// -Dlog4j.configurationFile 时不再重复追加日志配置参数。
func TestPrepareLogConfigDedupedByVersionJSON(t *testing.T) {
	v := logConfigVersion()
	args := v["arguments"].(map[string]any)
	args["jvm"] = []any{"-Dlog4j.configurationFile=/custom/log4j2.xml"}
	g := prepareModernGame(t, v)
	g.writeFile("assets/log_configs/"+testLogConfigID, []byte("<Configuration/>"))
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1",
		Account:    Account{Name: "Alex"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	joined := strings.Join(plan.Arguments, "\n")
	if got := strings.Count(joined, "-Dlog4j.configurationFile="); got != 1 {
		t.Errorf("-Dlog4j.configurationFile 出现了 %d 次，期望 1 次: %v", got, plan.Arguments)
	}
	if !strings.Contains(joined, "-Dlog4j.configurationFile=/custom/log4j2.xml") {
		t.Errorf("应当保留版本 JSON 自己写的日志配置参数: %v", plan.Arguments)
	}
}

// TestPrepareChildPatchDisablesLogConfig 检查子版本用空的 logging 段关闭父版本的日志配置。
func TestPrepareChildPatchDisablesLogConfig(t *testing.T) {
	g := prepareModernGame(t, logConfigVersion())
	g.writeFile("assets/log_configs/"+testLogConfigID, []byte("<Configuration/>"))
	// 加载器补丁：继承 1.20.1，自己写一个空的 logging 段。
	g.writeVersion("1.20.1-patch", map[string]any{
		"id":           "1.20.1-patch",
		"inheritsFrom": "1.20.1",
		"logging":      map[string]any{},
	})
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1-patch",
		Account:    Account{Name: "Alex"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.LogConfig != "" {
		t.Errorf("空的 logging 段应当关闭日志配置，实际 %q", plan.LogConfig)
	}
	if joined := strings.Join(plan.Arguments, "\n"); strings.Contains(joined, "log4j.configurationFile") {
		t.Errorf("不该追加日志配置参数: %v", plan.Arguments)
	}
}

// TestResolveLogConfigRejectsTraversal 检查日志配置文件名里的路径穿越会被拒绝。
func TestResolveLogConfigRejectsTraversal(t *testing.T) {
	v := versionJSON{Logging: map[string]loggingInfo{
		"client": {Argument: testLogConfigArg, File: logConfigFile{ID: "../evil.xml"}},
	}}
	if _, _, err := resolveLogConfig(t.TempDir(), v); err == nil {
		t.Fatal("文件名含 .. 时应当报错")
	}
}

// TestPrepareDefaultJVMArgs 检查默认 JVM 参数：客户端 jar 属性、崩溃日志保真、
// 以及按 Java 主版本选择的输出编码属性。
func TestPrepareDefaultJVMArgs(t *testing.T) {
	cases := []struct {
		name      string
		javaMajor int
		want      []string
		notWant   []string
	}{
		{
			name:      "Java 8 用 sun.stdout.encoding",
			javaMajor: 8,
			want:      []string{"-Dsun.stdout.encoding=UTF-8", "-Dsun.stderr.encoding=UTF-8"},
			notWant:   []string{"-Dstdout.encoding=UTF-8"},
		},
		{
			name:      "Java 17 用 sun.stdout.encoding",
			javaMajor: 17,
			want:      []string{"-Dsun.stdout.encoding=UTF-8"},
			notWant:   []string{"-Dstdout.encoding=UTF-8"},
		},
		{
			name:      "Java 21 用 stdout.encoding",
			javaMajor: 21,
			want:      []string{"-Dstdout.encoding=UTF-8", "-Dstderr.encoding=UTF-8"},
			notWant:   []string{"-Dsun.stdout.encoding=UTF-8"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := prepareModernGame(t, modernVersion1201())
			stubJava(t, java.Java{Path: `C:\jdk\bin\java.exe`, Version: "x", Major: c.javaMajor, Arch: "x86_64"})
			// javaVersion 决定要求的 Java 主版本，与选中的 Java 主版本保持一致。
			plan, err := Prepare(&Options{
				GameDir:    g.root,
				InstanceID: "1.20.1",
				Account:    Account{Name: "Alex"},
				OS:         "windows",
				Arch:       "x86_64",
			})
			if err != nil {
				t.Fatalf("Prepare 失败: %v", err)
			}

			joined := strings.Join(plan.Arguments, "\n")
			for _, want := range c.want {
				if !strings.Contains(joined, want) {
					t.Errorf("参数里缺少 %q\n实际参数: %v", want, plan.Arguments)
				}
			}
			for _, notWant := range c.notWant {
				if strings.Contains(joined, notWant) {
					t.Errorf("参数里不该出现 %q: %v", notWant, plan.Arguments)
				}
			}
			if !strings.Contains(joined, "-XX:-OmitStackTraceInFastThrow") {
				t.Errorf("参数里缺少 -XX:-OmitStackTraceInFastThrow: %v", plan.Arguments)
			}
			if !strings.Contains(joined, "-Dminecraft.client.jar="+plan.ClientJar) {
				t.Errorf("参数里缺少 -Dminecraft.client.jar: %v", plan.Arguments)
			}
			// 默认参数都在主类之前。
			mainIdx := indexOfArg(plan.Arguments, plan.MainClass)
			for _, opt := range append(c.want, "-XX:-OmitStackTraceInFastThrow", "-Dminecraft.client.jar="+plan.ClientJar) {
				idx := indexOfArg(plan.Arguments, opt)
				if idx < 0 || idx > mainIdx {
					t.Errorf("%q 应当排在主类之前（%d > %d）", opt, idx, mainIdx)
				}
			}
		})
	}
}

// TestPrepareUserSuppressesFastThrowOption 检查用户自己写了 OmitStackTraceInFastThrow
// 时不再追加默认值。
func TestPrepareUserSuppressesFastThrowOption(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1",
		Account:    Account{Name: "Alex"},
		JVMArgs:    []string{"-XX:+OmitStackTraceInFastThrow"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	joined := strings.Join(plan.Arguments, "\n")
	if strings.Contains(joined, "-XX:-OmitStackTraceInFastThrow") {
		t.Errorf("用户已指定 OmitStackTraceInFastThrow 时不该再追加默认值: %v", plan.Arguments)
	}
}
