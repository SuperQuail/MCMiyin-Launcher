package launcherlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// readLog 读出日志文件内容。
func readLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取日志失败: %v", err)
	}
	return string(data)
}

// TestOpenCreatesDirAndAppends 断言打开日志时自动建目录、写入带时间戳与级别的行、
// 再次打开时追加而不是覆盖。
func TestOpenCreatesDirAndAppends(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	if want := filepath.Join(dir, "logs", FileName); l.Path() != want {
		t.Errorf("Path = %q，期望 %q", l.Path(), want)
	}
	fixed := time.Date(2026, 12, 25, 10, 45, 37, 0, time.Local)
	l.now = func() time.Time { return fixed }
	l.Info("启动器启动（版本 %s）", "0.2.0")
	l.Error("启动失败：%s", "缺少 Java")
	if err := l.Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}

	got := readLog(t, l.Path())
	for _, want := range []string{
		"2026-12-25 10:45:37 [INFO] 启动器启动（版本 0.2.0）",
		"2026-12-25 10:45:37 [ERROR] 启动失败：缺少 Java",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("日志缺少 %q: %q", want, got)
		}
	}
	if lines := strings.Count(got, "\n"); lines != 2 {
		t.Errorf("日志行数 = %d，期望 2: %q", lines, got)
	}

	// 再次打开：追加，不覆盖。
	l2, err := Open(dir)
	if err != nil {
		t.Fatalf("再次 Open 失败: %v", err)
	}
	l2.Info("第二次启动")
	_ = l2.Close()
	got = readLog(t, l.Path())
	if !strings.Contains(got, "启动器启动") || !strings.Contains(got, "第二次启动") {
		t.Errorf("再次打开应追加而不是覆盖: %q", got)
	}
}

// TestNilLoggerIsSafe 断言 nil 日志器上的调用不 panic。
func TestNilLoggerIsSafe(t *testing.T) {
	var l *Logger
	l.Info("忽略")
	l.Error("忽略")
	if err := l.Close(); err != nil {
		t.Errorf("nil Close = %v", err)
	}
	if l.Path() != "" {
		t.Errorf("nil Path = %q", l.Path())
	}
}

// TestOpenRejectsEmptyDataDir 断言没有数据目录时报错。
func TestOpenRejectsEmptyDataDir(t *testing.T) {
	if _, err := Open(""); err == nil {
		t.Fatal("空数据目录应报错")
	}
}

// TestRotateWhenTooLarge 断言日志超过上限时轮转到 launcher.log.1 并重新开始写。
func TestRotateWhenTooLarge(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	// 先写入超过上限的内容（绕过 write 直接写文件，避免大量格式化）。
	big := strings.Repeat("x", maxLogBytes+1)
	if err := os.WriteFile(l.Path(), []byte(big), 0o644); err != nil {
		t.Fatalf("写入大文件失败: %v", err)
	}
	_ = l.Close()

	l2, err := Open(dir)
	if err != nil {
		t.Fatalf("重新 Open 失败: %v", err)
	}
	l2.Info("轮转后的第一行")
	_ = l2.Close()

	rotated := l2.Path() + ".1"
	if info, err := os.Stat(rotated); err != nil || info.Size() < maxLogBytes {
		t.Fatalf("轮转文件 %s 不存在或过小: %v", rotated, err)
	}
	if got := readLog(t, l2.Path()); !strings.Contains(got, "轮转后的第一行") || strings.Contains(got, "xxxx") {
		t.Errorf("轮转后新文件只应有新日志: %q", got)
	}
}

// TestConcurrentWrites 断言并发写入不丢行。
func TestConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	const workers, perWorker = 8, 20
	done := make(chan struct{}, workers)
	for w := 0; w < workers; w++ {
		go func() {
			for i := 0; i < perWorker; i++ {
				l.Info("并发日志")
			}
			done <- struct{}{}
		}()
	}
	for w := 0; w < workers; w++ {
		<-done
	}
	_ = l.Close()
	got := readLog(t, l.Path())
	if n := strings.Count(got, "并发日志"); n != workers*perWorker {
		t.Errorf("日志行数 = %d，期望 %d", n, workers*perWorker)
	}
}
