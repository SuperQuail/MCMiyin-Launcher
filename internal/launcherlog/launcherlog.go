// Package launcherlog 写启动器自己的文本日志。
//
// 日志固定落在 <dataDir>/logs/launcher.log，每行带本地时间与级别
// （形如 `2026-12-25 10:45:37 [INFO] 启动器启动（版本 0.2.0）`）。
// 文件按大小轮转：超过 maxLogBytes 时改名为 launcher.log.1（覆盖旧的 .1）后重新开始写。
// 所有方法都可以在 nil 接收者上安全调用，方便调用方在日志尚未就绪时直接写。
package launcherlog

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// 日志文件名与轮转上限。
const (
	// FileName 是日志文件名（放在 <dataDir>/logs 下）。
	FileName = "launcher.log"
	// maxLogBytes 是单个日志文件的大小上限（2 MiB），超过后轮转到 launcher.log.1。
	maxLogBytes = 2 << 20
	// timeLayout 是每行开头的时间格式。
	timeLayout = "2006-01-02 15:04:05"
)

// 级别名。
const (
	levelInfo  = "INFO"
	levelError = "ERROR"
)

// Logger 是启动器日志写入器（并发安全）。
type Logger struct {
	path string
	mu   sync.Mutex
	file *os.File
	// now 取当前时间；单测里可以替换成固定时钟。
	now func() time.Time
}

// Open 打开（或创建）<dataDir>/logs/launcher.log，返回追加写入的日志器。
func Open(dataDir string) (*Logger, error) {
	if dataDir == "" {
		return nil, fmt.Errorf("launcherlog: 未指定数据目录")
	}
	dir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("launcherlog: 创建日志目录失败: %w", err)
	}
	path := filepath.Join(dir, FileName)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("launcherlog: 打开日志文件失败: %w", err)
	}
	return &Logger{path: path, file: file, now: time.Now}, nil
}

// Path 返回日志文件的路径；日志器为 nil 时返回空串。
func (l *Logger) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Info 写一条信息级日志。
func (l *Logger) Info(format string, args ...any) {
	l.write(levelInfo, format, args...)
}

// Error 写一条错误级日志。
func (l *Logger) Error(format string, args ...any) {
	l.write(levelError, format, args...)
}

// Close 关闭日志文件；可以重复调用。
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

// write 追加一行日志；文件超过上限时先轮转。
func (l *Logger) write(level, format string, args ...any) {
	if l == nil {
		return
	}
	message := format
	if len(args) > 0 {
		message = fmt.Sprintf(format, args...)
	}
	now := time.Now
	if l.now != nil {
		now = l.now
	}
	line := fmt.Sprintf("%s [%s] %s\n", now().Format(timeLayout), level, message)

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return
	}
	l.rotateIfNeeded()
	_, _ = l.file.WriteString(line)
}

// rotateIfNeeded 在文件超过大小上限时把它改名为 <日志>.1 并重新打开。
// 调用方必须持有 l.mu。
func (l *Logger) rotateIfNeeded() {
	info, err := l.file.Stat()
	if err != nil || info.Size() < maxLogBytes {
		return
	}
	_ = l.file.Close()
	l.file = nil
	rotated := l.path + ".1"
	_ = os.Remove(rotated)
	if err := os.Rename(l.path, rotated); err != nil {
		// 改名失败（例如被其它程序占用）时继续往原文件追加，不丢日志。
		_ = os.Remove(rotated)
	}
	file, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	l.file = file
}
