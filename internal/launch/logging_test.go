package launch

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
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

// prepareLegacyVersionAt 搭一个任意版本号的 legacy（minecraftArguments）假游戏目录。
func prepareLegacyVersionAt(t *testing.T, id string) *fakeGameDir {
	t.Helper()
	g := newFakeGameDir(t)
	v := legacyVersion1710()
	v["id"] = id
	v["assets"] = id
	v["assetIndex"] = map[string]any{"id": id}
	g.writeVersion(id, v)
	g.writeClientJar(id)
	g.writeAssetIndex(id)
	g.writeLibrary("com/mojang/netty/1.8.8/netty-1.8.8.jar")
	g.writeLibrary("org/lwjgl/lwjgl/lwjgl/2.9.1/lwjgl-2.9.1.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-natives-windows.jar", map[string]string{
		"lwjgl64.dll": "fake dll",
	})
	return g
}

// prepareLegacyAt 对 prepareLegacyVersionAt 搭的目录执行 Prepare。
func prepareLegacyAt(t *testing.T, g *fakeGameDir, id string, edit func(*Options)) *Plan {
	t.Helper()
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})
	opts := &Options{
		GameDir:         g.root,
		InstanceID:      id,
		Account:         Account{Name: "Alex"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	}
	if edit != nil {
		edit(opts)
	}
	plan, err := Prepare(opts)
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	return plan
}

// assertWellFormedXML 断言日志配置是格式正确的 XML。
func assertWellFormedXML(t *testing.T, content string) {
	t.Helper()
	decoder := xml.NewDecoder(strings.NewReader(content))
	for {
		if _, err := decoder.Token(); err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			t.Fatalf("日志配置不是合法 XML: %v", err)
		}
	}
}

// TestPrepareWritesLog4jConfig 检查 1.7 及以上的版本由启动器写自己的 log4j2.xml 到
// 实例目录，并把 -Dlog4j.configurationFile 指向它（不再使用 assets/log_configs 的官方配置）。
func TestPrepareWritesLog4jConfig(t *testing.T) {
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

	wantPath := filepath.Join(g.root, "versions", "1.20.1", "log4j2.xml")
	if plan.LogConfig != wantPath {
		t.Errorf("Plan.LogConfig = %q，期望 %q", plan.LogConfig, wantPath)
	}

	data, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("应当写出 log4j2.xml: %v", err)
	}
	content := string(data)
	assertWellFormedXML(t, content)
	for _, want := range []string{
		`pattern="[%d{HH:mm:ss}] [%t/%level]: %msg{nolookups}%n"`,
		`MarkerFilter marker="NETWORK_PACKETS" onMatch="DENY" onMismatch="NEUTRAL"`,
		`target="SYSTEM_OUT"`,
		`fileName="logs/latest.log"`,
		`<Root level="info">`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("log4j2.xml 缺少 %q\n实际内容:\n%s", want, content)
		}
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

// TestPrepareLog4jLayoutByVersion 检查按基础版本选用日志布局：1.7–1.11 不带
// {nolookups} 与 NETWORK_PACKETS 过滤，1.12 起带；快照与未知版本号按现代版本处理。
func TestPrepareLog4jLayoutByVersion(t *testing.T) {
	cases := []struct {
		id        string
		want112   bool
		wantWrite bool
	}{
		{id: "1.7.10", want112: false, wantWrite: true},
		{id: "1.8.9", want112: false, wantWrite: true},
		{id: "1.11.2", want112: false, wantWrite: true},
		{id: "1.12", want112: true, wantWrite: true},
		{id: "1.12.2", want112: true, wantWrite: true},
		{id: "24w14a", want112: true, wantWrite: true},
		{id: "1.20.1-forge-47.4.0", want112: true, wantWrite: true},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			g := prepareLegacyVersionAt(t, c.id)
			plan := prepareLegacyAt(t, g, c.id, nil)

			path := filepath.Join(g.root, "versions", c.id, "log4j2.xml")
			if plan.LogConfig != path {
				t.Fatalf("Plan.LogConfig = %q，期望 %q", plan.LogConfig, path)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("应当写出 log4j2.xml: %v", err)
			}
			content := string(data)
			assertWellFormedXML(t, content)

			if c.want112 {
				if !strings.Contains(content, "%msg{nolookups}%n") || !strings.Contains(content, `MarkerFilter marker="NETWORK_PACKETS"`) {
					t.Errorf("1.12 布局应当带 {nolookups} 与 NETWORK_PACKETS 过滤:\n%s", content)
				}
			} else {
				if strings.Contains(content, "nolookups") || strings.Contains(content, "NETWORK_PACKETS") {
					t.Errorf("1.7 布局不该带 {nolookups} / NETWORK_PACKETS:\n%s", content)
				}
				if !strings.Contains(content, `pattern="[%d{HH:mm:ss}] [%t/%level]: %msg%n"`) {
					t.Errorf("1.7 布局的 pattern 不对:\n%s", content)
				}
			}
			if !containsArg(plan.Arguments, "-Dlog4j.configurationFile="+path) {
				t.Errorf("参数里缺少指向 %s 的日志配置参数: %v", path, plan.Arguments)
			}
		})
	}
}

// TestPrepareLegacyBefore17KeepsOfficialLogConfig 检查 1.6.4 及更早的版本不写
// log4j2.xml，仍使用版本 JSON 的 logging.client（assets/log_configs/<id>）。
func TestPrepareLegacyBefore17KeepsOfficialLogConfig(t *testing.T) {
	g := prepareLegacyVersionAt(t, "1.6.4")
	v := legacyVersion1710()
	v["id"] = "1.6.4"
	v["assets"] = "1.6.4"
	v["assetIndex"] = map[string]any{"id": "1.6.4"}
	v["logging"] = logConfigVersion()["logging"]
	g.writeVersion("1.6.4", v)
	g.writeFile("assets/log_configs/"+testLogConfigID, []byte("<Configuration/>"))

	plan := prepareLegacyAt(t, g, "1.6.4", nil)

	wantPath := filepath.Join(g.root, "assets", "log_configs", testLogConfigID)
	if plan.LogConfig != wantPath {
		t.Errorf("Plan.LogConfig = %q，期望 %q", plan.LogConfig, wantPath)
	}
	if !containsArg(plan.Arguments, "-Dlog4j.configurationFile="+wantPath) {
		t.Errorf("参数里缺少指向 %s 的日志配置参数: %v", wantPath, plan.Arguments)
	}
	if _, err := os.Stat(filepath.Join(g.root, "versions", "1.6.4", "log4j2.xml")); !os.IsNotExist(err) {
		t.Errorf("1.6.4 不该写 log4j2.xml（stat 错误: %v）", err)
	}
}

// TestPrepareLegacyBefore17KeepsOwnLog4jFile 检查 1.6.4 不会覆盖实例目录里已有的
// log4j2.xml（这类版本不由启动器生成日志配置）。
func TestPrepareLegacyBefore17KeepsOwnLog4jFile(t *testing.T) {
	g := prepareLegacyVersionAt(t, "1.6.4")
	g.writeFile("versions/1.6.4/log4j2.xml", []byte("<custom/>"))

	plan := prepareLegacyAt(t, g, "1.6.4", nil)

	if plan.LogConfig != "" {
		t.Errorf("Plan.LogConfig = %q，期望为空", plan.LogConfig)
	}
	if joined := strings.Join(plan.Arguments, "\n"); strings.Contains(joined, "log4j.configurationFile") {
		t.Errorf("1.6.4 不该追加日志配置参数: %v", plan.Arguments)
	}
	data, err := os.ReadFile(filepath.Join(g.root, "versions", "1.6.4", "log4j2.xml"))
	if err != nil || string(data) != "<custom/>" {
		t.Errorf("已有的 log4j2.xml 应当保持不变（内容 %q，错误 %v）", string(data), err)
	}
}

// TestPrepareLegacyChildDisablesLogConfig 检查老版本用空的 logging 段关闭父版本的日志配置。
func TestPrepareLegacyChildDisablesLogConfig(t *testing.T) {
	g := prepareLegacyVersionAt(t, "1.6.4")
	root := legacyVersion1710()
	root["id"] = "1.6.4"
	root["assets"] = "1.6.4"
	root["assetIndex"] = map[string]any{"id": "1.6.4"}
	root["logging"] = logConfigVersion()["logging"]
	g.writeVersion("1.6.4", root)
	g.writeFile("assets/log_configs/"+testLogConfigID, []byte("<Configuration/>"))
	// 加载器补丁：继承 1.6.4，自己写一个空的 logging 段。
	g.writeVersion("1.6.4-patch", map[string]any{
		"id":           "1.6.4-patch",
		"inheritsFrom": "1.6.4",
		"logging":      map[string]any{},
	})
	g.writeClientJar("1.6.4-patch")

	plan := prepareLegacyAt(t, g, "1.6.4-patch", nil)

	if plan.LogConfig != "" {
		t.Errorf("空的 logging 段应当关闭日志配置，实际 %q", plan.LogConfig)
	}
	if joined := strings.Join(plan.Arguments, "\n"); strings.Contains(joined, "log4j.configurationFile") {
		t.Errorf("不该追加日志配置参数: %v", plan.Arguments)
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
	if want := filepath.Join(g.root, "versions", "1.20.1", "log4j2.xml"); plan.LogConfig != want {
		t.Errorf("Plan.LogConfig = %q，期望 %q", plan.LogConfig, want)
	}
	if _, err := os.Stat(plan.LogConfig); err != nil {
		t.Errorf("log4j2.xml 应当照常写出: %v", err)
	}
}

// TestPrepareUserLogConfigWins 检查用户 JVM 参数里的 -Dlog4j.configurationFile
// 不被启动器的默认值覆盖，也不重复追加。
func TestPrepareUserLogConfigWins(t *testing.T) {
	g := prepareModernGame(t, logConfigVersion())
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1",
		Account:    Account{Name: "Alex"},
		JVMArgs:    []string{"-Dlog4j.configurationFile=/user/log4j2.xml"},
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
	if !strings.Contains(joined, "-Dlog4j.configurationFile=/user/log4j2.xml") {
		t.Errorf("应当保留用户写的日志配置参数: %v", plan.Arguments)
	}
}

// TestPrepareLogConfigWriteFailureFallsBack 检查写入 log4j2.xml 失败时不阻断启动：
// 退回版本 JSON 的日志配置，并记进 Plan.Warnings。
func TestPrepareLogConfigWriteFailureFallsBack(t *testing.T) {
	g := prepareModernGame(t, logConfigVersion())
	g.writeFile("assets/log_configs/"+testLogConfigID, []byte("<Configuration/>"))
	// 把目标路径占成目录，写入必然失败。
	if err := os.MkdirAll(filepath.Join(g.root, "versions", "1.20.1", "log4j2.xml"), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1",
		Account:    Account{Name: "Alex"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err != nil {
		t.Fatalf("日志配置写入失败不该阻断启动: %v", err)
	}

	wantPath := filepath.Join(g.root, "assets", "log_configs", testLogConfigID)
	if plan.LogConfig != wantPath {
		t.Errorf("Plan.LogConfig = %q，期望回退到 %q", plan.LogConfig, wantPath)
	}
	if !containsArg(plan.Arguments, "-Dlog4j.configurationFile="+wantPath) {
		t.Errorf("回退后应当指向官方日志配置: %v", plan.Arguments)
	}
	found := false
	for _, w := range plan.Warnings {
		if strings.Contains(w, "写入日志配置") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("Warnings 里应当提示写入日志配置失败，实际: %v", plan.Warnings)
	}
	// 临时文件不应留下。
	entries, err := os.ReadDir(filepath.Join(g.root, "versions", "1.20.1"))
	if err != nil {
		t.Fatalf("读实例目录失败: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("留下了临时文件 %s", entry.Name())
		}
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
