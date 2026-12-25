package launch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// TestHelperProcess 不是真正的测试：Start 把它当成「假游戏进程」启动，按环境变量
// 决定打印什么日志、写不写 crash-report、以什么退出码结束。这样进程相关的逻辑
// （逐行日志、退出码、crash-report 发现、用户结束）可以完全离线、跨平台地测。
func TestHelperProcess(t *testing.T) {
	if os.Getenv("LAUNCH_TEST_HELPER") != "1" {
		return
	}
	switch os.Getenv("LAUNCH_TEST_MODE") {
	case "echo":
		fmt.Println("LWJGL Version: 2.9.4")
		fmt.Println("Setting user: Steve")
		fmt.Fprintln(os.Stderr, "stderr line")
		os.Exit(0)
	case "crash":
		fmt.Println("Sound engine started")
		writeHelperCrashReport("java.lang.OutOfMemoryError: Java heap space")
		os.Exit(3)
	case "fail":
		fmt.Fprintln(os.Stderr, `Exception in thread "main" java.lang.NoClassDefFoundError: org/lwjgl/glfw/GLFW`)
		os.Exit(1)
	case "sleep":
		fmt.Println("ready")
		time.Sleep(60 * time.Second)
		os.Exit(0)
	case "longline":
		fmt.Println(strings.Repeat("x", maxLogLineBytes*2))
		os.Exit(0)
	}
	os.Exit(0)
}

// writeHelperCrashReport 在进程的工作目录（= 假游戏目录）下写一份 crash-report。
func writeHelperCrashReport(content string) {
	dir := filepath.Join(".", "crash-reports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "crash-2024-01-01_12.00.00-client.txt"), []byte(content), 0o644)
}

// logCollector 收集 OnLog 回调里的日志行（回调可能在别的 goroutine 里）。
type logCollector struct {
	mu    sync.Mutex
	lines []string
}

func (c *logCollector) add(line string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines = append(c.lines, line)
}

func (c *logCollector) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.lines))
	copy(out, c.lines)
	return out
}

// startHelper 用当前测试二进制当「假 java」启动一个会话。
func startHelper(t *testing.T, mode string) (*Session, *logCollector, chan Result) {
	t.Helper()
	t.Setenv("LAUNCH_TEST_HELPER", "1")
	t.Setenv("LAUNCH_TEST_MODE", mode)

	plan := &Plan{
		InstanceID: "1.20.1",
		GameDir:    t.TempDir(),
		Java:       java.Java{Path: os.Args[0], Version: "17.0.9", Major: 17},
		MainClass:  "test.HelperProcess",
		OS:         hostOS(),
		Arguments:  []string{"-test.run=TestHelperProcess", "--"},
	}

	collector := &logCollector{}
	done := make(chan Result, 1)
	sink := Sink{
		OnLog:  collector.add,
		OnDone: func(r Result) { done <- r },
	}

	session, err := Start(context.Background(), plan, sink)
	if err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	return session, collector, done
}

// waitResult 等会话结束（最多 30 秒）。
func waitResult(t *testing.T, done chan Result) Result {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(30 * time.Second):
		t.Fatal("等进程结束超时")
		return Result{}
	}
}

func TestStartLogsAndExitCode(t *testing.T) {
	session, collector, done := startHelper(t, "echo")
	if session.PID() <= 0 {
		t.Errorf("PID 应当 > 0，实际 %d", session.PID())
	}

	result := waitResult(t, done)

	lines := collector.all()
	for _, want := range []string{"LWJGL Version: 2.9.4", "Setting user: Steve", "stderr line"} {
		found := false
		for _, line := range lines {
			if line == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("日志里缺少 %q，实际: %v", want, lines)
		}
	}
	// 每行都不应带结尾换行。
	for _, line := range lines {
		if strings.HasSuffix(line, "\n") || strings.HasSuffix(line, "\r") {
			t.Errorf("日志行不应带结尾换行: %q", line)
		}
	}

	if result.ExitCode != 0 {
		t.Errorf("ExitCode = %d，期望 0", result.ExitCode)
	}
	if !result.Launched {
		t.Errorf("出现 LWJGL Version / Setting user 后 Launched 应为 true")
	}
	if result.Crashed || result.UserStopped {
		t.Errorf("正常退出不该判成崩溃: %+v", result)
	}
	if result.Reason != "" {
		t.Errorf("正常退出 reason 应为空，实际 %q", result.Reason)
	}
	if result.InstanceID != "1.20.1" {
		t.Errorf("InstanceID = %q", result.InstanceID)
	}
	if result.CrashReportPath != "" || result.CrashReport != "" {
		t.Errorf("没有 crash-report 时这两个字段应为空: %+v", result)
	}

	// 会话结束后 Done 已关闭，Result 可读。
	select {
	case <-session.Done():
	default:
		t.Error("会话结束后 Done 应当已关闭")
	}
	if got := session.Result(); got.ExitCode != 0 {
		t.Errorf("Session.Result() = %+v", got)
	}
}

func TestStartFindsCrashReport(t *testing.T) {
	_, _, done := startHelper(t, "crash")
	result := waitResult(t, done)

	if result.ExitCode != 3 {
		t.Errorf("ExitCode = %d，期望 3", result.ExitCode)
	}
	if !result.Launched {
		t.Errorf("出现 Sound engine started 后 Launched 应为 true")
	}
	if !result.Crashed {
		t.Errorf("非零退出码应判成崩溃: %+v", result)
	}
	if result.UserStopped {
		t.Errorf("不是用户结束")
	}
	if result.CrashReportPath == "" || !strings.HasSuffix(result.CrashReportPath, "crash-2024-01-01_12.00.00-client.txt") {
		t.Errorf("CrashReportPath = %q", result.CrashReportPath)
	}
	if !strings.Contains(result.CrashReport, "OutOfMemoryError") {
		t.Errorf("CrashReport 内容不对: %q", result.CrashReport)
	}
	if !strings.Contains(result.Reason, "内存不足") {
		t.Errorf("Reason = %q，期望内存不足提示", result.Reason)
	}
}

func TestStartCrashReasonFromLogTail(t *testing.T) {
	_, _, done := startHelper(t, "fail")
	result := waitResult(t, done)

	if result.ExitCode != 1 {
		t.Errorf("ExitCode = %d，期望 1", result.ExitCode)
	}
	if !result.Crashed {
		t.Errorf("应当判成崩溃")
	}
	if result.CrashReportPath != "" {
		t.Errorf("没有写 crash-report，路径应为空: %q", result.CrashReportPath)
	}
	if !strings.Contains(result.Reason, "缺少依赖类：org/lwjgl/glfw/GLFW") {
		t.Errorf("Reason = %q，期望从日志里分析出缺少依赖类", result.Reason)
	}
	if result.Launched {
		t.Errorf("没出现启动标记时 Launched 应为 false")
	}
}

func TestStopMarksUserStopped(t *testing.T) {
	session, collector, done := startHelper(t, "sleep")

	// 等待进程真正启动（打印 ready）。
	deadline := time.Now().Add(20 * time.Second)
	for {
		ready := false
		for _, line := range collector.all() {
			if line == "ready" {
				ready = true
				break
			}
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("等进程启动超时，已收到日志: %v", collector.all())
		}
		time.Sleep(20 * time.Millisecond)
	}

	session.Stop()
	result := waitResult(t, done)

	if !result.UserStopped {
		t.Errorf("用户结束的会话应当带 UserStopped=true: %+v", result)
	}
	if result.Crashed {
		t.Errorf("用户结束不算崩溃: %+v", result)
	}
	if result.Reason != "" {
		t.Errorf("用户结束时 reason 应为空，实际 %q", result.Reason)
	}
	if result.ExitCode == 0 {
		t.Errorf("被结束的进程退出码不应是 0")
	}

	// 再调用一次 Stop 不应该 panic 或卡住。
	session.Stop()
}

func TestStartLongLine(t *testing.T) {
	_, collector, done := startHelper(t, "longline")
	waitResult(t, done)

	// 超长行会被切成多段吐出来，不能把内存吃光，也不能丢内容。
	total := 0
	for _, line := range collector.all() {
		total += len(line)
	}
	if total < maxLogLineBytes*2 {
		t.Errorf("超长行内容丢失: 收到 %d 字节", total)
	}
}

func TestLineWriterSplitsLines(t *testing.T) {
	var got []string
	w := newLineWriter(func(line string) { got = append(got, line) })

	// 一行被拆成多次写入，还带 Windows 换行。
	for _, chunk := range []string{"hello", " world\r\nsecond", " line\nthird", " line without newline"} {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatalf("Write 失败: %v", err)
		}
	}
	w.Flush()

	want := []string{"hello world", "second line", "third line without newline"}
	if len(got) != len(want) {
		t.Fatalf("切出来的行 = %v，期望 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("行 %d = %q，期望 %q", i, got[i], want[i])
		}
	}
}

func TestLooksLaunched(t *testing.T) {
	yes := []string{
		"[12:00:00] [Render thread/INFO]: Sound engine started",
		"[12:00:00] [Render thread/INFO]: Created: 2048x1024x4 minecraft:textures/atlas/blocks.png-atlas",
		"[12:00:00] [main/INFO]: LWJGL Version: 2.9.4",
		"[12:00:00] [Client thread/INFO]: Setting user: Steve",
	}
	for _, line := range yes {
		if !looksLaunched(line) {
			t.Errorf("应当识别为已启动: %q", line)
		}
	}
	no := []string{
		"",
		"[12:00:00] [main/INFO]: Loading Minecraft 1.7.10",
		"Exception in thread \"main\" java.lang.NoClassDefFoundError: foo",
	}
	for _, line := range no {
		if looksLaunched(line) {
			t.Errorf("不该识别为已启动: %q", line)
		}
	}
}

func TestStartRejectsBadPlan(t *testing.T) {
	if _, err := Start(context.Background(), nil, Sink{}); err == nil {
		t.Error("plan 为 nil 时应当报错")
	}
	if _, err := Start(context.Background(), &Plan{MainClass: "x"}, Sink{}); err == nil {
		t.Error("缺少 java 路径时应当报错")
	}
	if _, err := Start(context.Background(), &Plan{Java: java.Java{Path: "java"}}, Sink{}); err == nil {
		t.Error("缺少主类时应当报错")
	}
}

func TestStartReportsProcessCreationError(t *testing.T) {
	plan := &Plan{
		InstanceID: "x",
		GameDir:    t.TempDir(),
		Java:       java.Java{Path: filepath.Join(t.TempDir(), "no-such-java.exe")},
		MainClass:  "Main",
	}
	if _, err := Start(context.Background(), plan, Sink{}); err == nil {
		t.Error("可执行文件不存在时 Start 应当报错")
	}
}

func TestResolveJavaw(t *testing.T) {
	dir := t.TempDir()
	javaExe := filepath.Join(dir, "java.exe")
	javawExe := filepath.Join(dir, "javaw.exe")
	if err := os.WriteFile(javaExe, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := resolveJavaw(javaExe); ok {
		t.Fatal("同目录没有 javaw.exe 时不应命中")
	}
	if err := os.WriteFile(javawExe, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok := resolveJavaw(javaExe)
	if !ok || got != javawExe {
		t.Fatalf("resolveJavaw(java.exe) = (%q, %v)，期望 (%q, true)", got, ok, javawExe)
	}
	if _, ok := resolveJavaw(filepath.Join(dir, "custom.exe")); ok {
		t.Fatal("非 java.exe 的文件名不应被替换")
	}
	if _, ok := resolveJavaw(javawExe); ok {
		t.Fatal("javaw.exe 自身不应再次替换")
	}
}

// TestStartCanceledContext 断言已经取消的上下文不会启动进程，也不会执行前置命令。
func TestStartCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	plan := &Plan{
		InstanceID: "1.20.1",
		GameDir:    t.TempDir(),
		Java:       java.Java{Path: os.Args[0], Version: "17.0.9", Major: 17},
		MainClass:  "test.HelperProcess",
		OS:         hostOS(),
		Arguments:  []string{"-test.run=TestHelperProcess", "--"},
		PreCommand: "echo should-not-run",
	}
	if _, err := Start(ctx, plan, Sink{}); err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("取消的上下文应当返回 context canceled，实际: %v", err)
	}
}

// TestContextCancelKillsProcess 断言取消启动上下文会结束已经拉起的游戏进程。
func TestContextCancelKillsProcess(t *testing.T) {
	t.Setenv("LAUNCH_TEST_HELPER", "1")
	t.Setenv("LAUNCH_TEST_MODE", "sleep")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	plan := &Plan{
		InstanceID: "1.20.1",
		GameDir:    t.TempDir(),
		Java:       java.Java{Path: os.Args[0], Version: "17.0.9", Major: 17},
		MainClass:  "test.HelperProcess",
		OS:         hostOS(),
		Arguments:  []string{"-test.run=TestHelperProcess", "--"},
	}
	collector := &logCollector{}
	done := make(chan Result, 1)
	session, err := Start(ctx, plan, Sink{
		OnLog:  collector.add,
		OnDone: func(r Result) { done <- r },
	})
	if err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		ready := false
		for _, line := range collector.all() {
			if line == "ready" {
				ready = true
				break
			}
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("等进程启动超时，已收到日志: %v", collector.all())
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("取消上下文后进程没有结束，PID=%d", session.PID())
	}
}
