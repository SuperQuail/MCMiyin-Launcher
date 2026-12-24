package launch

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// TestPlanEnvVars 断言启动方案里的环境变量齐全（INST_* 一组），且版本隔离时
// INST_MC_DIR 指向实例目录。
func TestPlanEnvVars(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java17())
	stubHost(t, "10.0.22631", 8<<30)

	plan, err := Prepare(&Options{
		GameDir:          g.root,
		InstanceID:       "1.20.1",
		InstanceName:     "我的 1.20.1",
		Account:          Account{Name: "Alex"},
		OS:               "windows",
		Arch:             "x86_64",
		VersionIsolation: true,
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	want := map[string]string{
		"INST_NAME":   "我的 1.20.1",
		"INST_ID":     "1.20.1",
		"INST_DIR":    filepath.Join(g.root, "versions", "1.20.1"),
		"INST_MC_DIR": filepath.Join(g.root, "versions", "1.20.1"),
		"INST_JAVA":   plan.Java.Path,
	}
	for key, value := range want {
		if got := plan.Env[key]; got != value {
			t.Errorf("环境变量 %s = %q，期望 %q", key, got, value)
		}
	}
	if !strings.Contains(plan.Env["INST_CLASSPATH"], plan.ClientJar) {
		t.Errorf("INST_CLASSPATH 应包含客户端 jar: %q", plan.Env["INST_CLASSPATH"])
	}
}

// TestPlanEnvLoaderFlags 断言按依赖库设置加载器环境变量（对齐 HMCL 的 INST_* 标记）。
func TestPlanEnvLoaderFlags(t *testing.T) {
	libs := []library{
		{Name: "net.fabricmc:fabric-loader:0.16.10"},
		{Name: "optifine:OptiFine:1.20.1_HD_U_I6"},
		{Name: "net.minecraftforge:forge:1.20.1-47.2.0"},
	}
	env := loaderEnvVars(libs, "1.20.1")
	for _, key := range []string{"INST_FABRIC", "INST_OPTIFINE", "INST_FORGE"} {
		if !env[key] {
			t.Errorf("应设置 %s", key)
		}
	}
	if env["INST_LEGACYFABRIC"] {
		t.Error("1.20.1 的 fabric-loader 是普通 Fabric，不该标 INST_LEGACYFABRIC")
	}
	legacy := loaderEnvVars([]library{{Name: "net.fabricmc:fabric-loader:0.14.24"}}, "1.8.9")
	if !legacy["INST_LEGACYFABRIC"] || legacy["INST_FABRIC"] {
		t.Errorf("1.8.9 的 fabric-loader 应算 Legacy Fabric: %v", legacy)
	}
}

// TestPlanCommandSubstitution 断言前后置命令里的 ${...} 占位符替换成环境变量取值。
func TestPlanCommandSubstitution(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java17())
	stubHost(t, "10.0.22631", 8<<30)

	plan, err := Prepare(&Options{
		GameDir:     g.root,
		InstanceID:  "1.20.1",
		Account:     Account{Name: "Alex"},
		OS:          "windows",
		Arch:        "x86_64",
		PreCommand:  "echo ${INST_NAME} ${INST_ID}",
		PostCommand: "echo ${INST_MC_DIR}",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.PreCommand != "echo 1.20.1 1.20.1" {
		t.Errorf("前置命令占位符未替换: %q", plan.PreCommand)
	}
	if plan.PostCommand != "echo "+g.root {
		t.Errorf("后置命令占位符未替换: %q", plan.PostCommand)
	}
	if plan.ProcessPriority != priorityNormal {
		t.Errorf("默认优先级应是 normal，实际 %q", plan.ProcessPriority)
	}
}

// startHelperWithPlan 用给定的启动方案启动假游戏进程（helper 进程）。
func startHelperWithPlan(t *testing.T, plan *Plan) (*Session, *logCollector, chan Result) {
	t.Helper()
	if plan.Java.Path == "" {
		plan.Java = java.Java{Path: os.Args[0], Version: "17.0.9", Major: 17}
	}
	if len(plan.Arguments) == 0 {
		plan.Arguments = []string{"-test.run=TestHelperProcess", "--"}
	}
	if plan.MainClass == "" {
		plan.MainClass = "test.HelperProcess"
	}
	if plan.GameDir == "" {
		plan.GameDir = t.TempDir()
	}
	plan.OS = hostOS()

	collector := &logCollector{}
	done := make(chan Result, 1)
	session, err := Start(context.Background(), plan, Sink{
		OnLog:  collector.add,
		OnDone: func(r Result) { done <- r },
	})
	if err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	return session, collector, done
}

// TestStartRunsPreAndPostCommands 断言前置命令在进程启动前执行、后置命令在进程退出后执行。
//
// 命令用相对文件名（前后置命令的工作目录是游戏目录），避免在命令行里出现带空格的
// 绝对路径：cmd 与 sh 对引号的处理不同。
func TestStartRunsPreAndPostCommands(t *testing.T) {
	t.Setenv("LAUNCH_TEST_HELPER", "1")
	t.Setenv("LAUNCH_TEST_MODE", "echo")
	dir := t.TempDir()

	plan := &Plan{
		InstanceID:  "1.20.1",
		GameDir:     dir,
		PreCommand:  "echo pre > marker.txt",
		PostCommand: "echo post >> marker.txt",
	}
	session, _, done := startHelperWithPlan(t, plan)
	waitResult(t, done)
	if session.PID() <= 0 {
		t.Error("进程应已启动")
	}

	data, err := os.ReadFile(filepath.Join(dir, "marker.txt"))
	if err != nil {
		t.Fatalf("前后置命令未执行: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "pre") {
		t.Errorf("前置命令未执行: %q", content)
	}
	if !strings.Contains(content, "post") {
		t.Errorf("后置命令未执行: %q", content)
	}
	if strings.Index(content, "pre") > strings.Index(content, "post") {
		t.Errorf("前置命令应先于后置命令执行: %q", content)
	}
}

// TestStartPreCommandFailure 断言前置命令失败时启动失败并给出可操作错误。
func TestStartPreCommandFailure(t *testing.T) {
	t.Setenv("LAUNCH_TEST_HELPER", "1")
	t.Setenv("LAUNCH_TEST_MODE", "echo")
	plan := &Plan{
		InstanceID: "1.20.1",
		GameDir:    t.TempDir(),
		PreCommand: "exit 1",
		Java:       java.Java{Path: os.Args[0]},
		MainClass:  "test.HelperProcess",
		Arguments:  []string{"-test.run=TestHelperProcess", "--"},
	}
	if _, err := Start(context.Background(), plan, Sink{}); err == nil || !strings.Contains(err.Error(), "启动前命令执行失败") {
		t.Fatalf("前置命令失败时 Start 应报错，实际: %v", err)
	}
}

// TestStartPostCommandFailureOnlyLogs 断言后置命令失败只记日志，不改变退出状态。
func TestStartPostCommandFailureOnlyLogs(t *testing.T) {
	t.Setenv("LAUNCH_TEST_HELPER", "1")
	t.Setenv("LAUNCH_TEST_MODE", "echo")
	plan := &Plan{
		InstanceID:  "1.20.1",
		GameDir:     t.TempDir(),
		PostCommand: "exit 1",
	}
	_, collector, done := startHelperWithPlan(t, plan)
	result := waitResult(t, done)
	if result.ExitCode != 0 || result.Crashed {
		t.Errorf("后置命令失败不该影响退出结果: %+v", result)
	}
	found := false
	for _, line := range collector.all() {
		if strings.Contains(line, "退出后命令执行失败") {
			found = true
		}
	}
	if !found {
		t.Errorf("后置命令失败应写入日志，实际: %v", collector.all())
	}
}

// TestStartAppliesProcessPriority 断言进程创建后按优先级设置（Windows 走 API，
// 非 Windows 走 nice 前缀），并记录到 plan。
func TestStartAppliesProcessPriority(t *testing.T) {
	t.Setenv("LAUNCH_TEST_HELPER", "1")
	t.Setenv("LAUNCH_TEST_MODE", "echo")

	type call struct {
		pid      int
		priority string
	}
	calls := make(chan call, 1)
	old := applyPriorityOf
	applyPriorityOf = func(pid int, priority string) error {
		select {
		case calls <- call{pid: pid, priority: priority}:
		default:
		}
		return nil
	}
	t.Cleanup(func() { applyPriorityOf = old })

	plan := &Plan{InstanceID: "1.20.1", GameDir: t.TempDir(), ProcessPriority: priorityLow}
	session, _, done := startHelperWithPlan(t, plan)
	waitResult(t, done)

	select {
	case got := <-calls:
		if got.priority != priorityLow {
			t.Errorf("设置优先级 = %q，期望 %q", got.priority, priorityLow)
		}
		if got.pid != session.PID() {
			t.Errorf("设置优先级的 pid = %d，期望 %d", got.pid, session.PID())
		}
	case <-time.After(time.Second):
		t.Fatal("未调用优先级设置")
	}
}

// TestStartWritesLastPlayed 断言启动后实例目录写入游玩时间标记。
func TestStartWritesLastPlayed(t *testing.T) {
	t.Setenv("LAUNCH_TEST_HELPER", "1")
	t.Setenv("LAUNCH_TEST_MODE", "echo")
	versionDir := t.TempDir()

	plan := &Plan{InstanceID: "1.20.1", GameDir: t.TempDir(), VersionDir: versionDir}
	_, _, done := startHelperWithPlan(t, plan)
	waitResult(t, done)

	data, err := os.ReadFile(filepath.Join(versionDir, lastPlayedFileName))
	if err != nil {
		t.Fatalf("未写入游玩时间标记: %v", err)
	}
	stamp := strings.TrimSpace(string(data))
	if len(stamp) < 13 {
		t.Errorf("游玩时间标记应是 Unix 毫秒时间戳，实际 %q", stamp)
	}
}

// TestNiceArgs 断言非 Windows 平台的进程优先级包装（对齐 HMCL 的 nice 取值）。
func TestNiceArgs(t *testing.T) {
	cases := []struct {
		priority string
		osName   string
		want     []string
	}{
		{"high", "linux", []string{"nice", "-n", "-5"}},
		{"below_normal", "linux", []string{"nice", "-n", "1"}},
		{"low", "osx", []string{"nice", "-n", "5"}},
		{"normal", "linux", nil},
		{"low", "windows", nil},
	}
	for _, c := range cases {
		got := niceArgs(c.priority, c.osName)
		if len(got) != len(c.want) {
			t.Errorf("niceArgs(%q, %q) = %v，期望 %v", c.priority, c.osName, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("niceArgs(%q, %q) = %v，期望 %v", c.priority, c.osName, got, c.want)
			}
		}
	}
}

// TestLaunchExecutableUseJavaw 断言 javaw 开关：关闭时始终用传入的 java 路径。
func TestLaunchExecutableUseJavaw(t *testing.T) {
	dir := t.TempDir()
	javaPath := filepath.Join(dir, "java.exe")
	javawPath := filepath.Join(dir, "javaw.exe")
	for _, p := range []string{javaPath, javawPath} {
		if err := os.WriteFile(p, []byte("fake"), 0o644); err != nil {
			t.Fatalf("创建假 java 失败: %v", err)
		}
	}

	if exe, gui := launchExecutable(javaPath, false); exe != javaPath || gui {
		t.Errorf("关闭 javaw 开关时应使用 java 路径，实际 %q（gui=%v）", exe, gui)
	}
	exe, gui := launchExecutable(javaPath, true)
	if runtime.GOOS == "windows" {
		if exe != javawPath || !gui {
			t.Errorf("Windows 开启 javaw 开关时应使用 javaw.exe，实际 %q（gui=%v）", exe, gui)
		}
	} else if exe != javaPath || gui {
		t.Errorf("非 Windows 平台应使用 java 路径，实际 %q（gui=%v）", exe, gui)
	}
}

// TestPrepareRecordsExecutable 断言启动方案记录实际使用的可执行文件。
func TestPrepareRecordsExecutable(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	dir := t.TempDir()
	javaPath := filepath.Join(dir, "java.exe")
	if err := os.WriteFile(javaPath, []byte("fake"), 0o644); err != nil {
		t.Fatalf("创建假 java 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "javaw.exe"), []byte("fake"), 0o644); err != nil {
		t.Fatalf("创建假 javaw 失败: %v", err)
	}
	stubJava(t, java.Java{Path: javaPath, Version: "17.0.9", Major: 17, Arch: "x86_64"})
	stubHost(t, "10.0.22631", 8<<30)

	plan, err := Prepare(&Options{
		GameDir: g.root, InstanceID: "1.20.1", Account: Account{Name: "Alex"},
		OS: "windows", Arch: "x86_64", UseJavaw: false,
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.Executable != javaPath {
		t.Errorf("关闭 javaw 开关时 Executable = %q，期望 %q", plan.Executable, javaPath)
	}

	plan, err = Prepare(&Options{
		GameDir: g.root, InstanceID: "1.20.1", Account: Account{Name: "Alex"},
		OS: "windows", Arch: "x86_64", UseJavaw: true,
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Base(plan.Executable), "javaw.exe") {
		t.Errorf("开启 javaw 开关时应记录 javaw.exe，实际 %q", plan.Executable)
	}
}
