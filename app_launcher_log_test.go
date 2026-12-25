package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/launcherlog"
)

// TestExportLauncherLogReadsLauncherLog 断言启动器日志子系统写出的
// <dataDir>/logs/launcher.log 能被「导出日志」读到并原样复制出去。
func TestExportLauncherLogReadsLauncherLog(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	app.ctx = context.Background()

	logger, err := launcherlog.Open(dataDir)
	if err != nil {
		t.Fatalf("打开启动器日志失败：%v", err)
	}
	logger.Info("请求启动实例 %s", "1.20.1")
	logger.Error("安装 %s 失败：%s", "1.20.1", "缺少 Java")
	if err := logger.Close(); err != nil {
		t.Fatalf("关闭启动器日志失败：%v", err)
	}

	wantPath := filepath.Join(dataDir, "logs", "launcher.log")
	if got := app.launcherLogFile(); got != wantPath {
		t.Fatalf("launcherLogFile = %q，期望 %q", got, wantPath)
	}

	dest := filepath.Join(t.TempDir(), "exported.log")
	stubSaveFileDialog(t, dest, nil)

	saved, err := app.ExportLauncherLog()
	if err != nil {
		t.Fatalf("ExportLauncherLog 失败：%v", err)
	}
	if saved != dest {
		t.Errorf("ExportLauncherLog = %q，期望 %q", saved, dest)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取导出的日志失败：%v", err)
	}
	for _, want := range []string{
		"请求启动实例 1.20.1",
		"安装 1.20.1 失败：缺少 Java",
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("导出的日志缺少 %q：%q", want, data)
		}
	}
}

// TestOpenLogsDirPointsAtLogDirectory 断言「打开日志目录」指向 <dataDir>/logs 并会创建它。
func TestOpenLogsDirPointsAtLogDirectory(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	opened := stubOpenPath(t)

	if err := app.OpenLogsDir(); err != nil {
		t.Fatalf("OpenLogsDir 失败：%v", err)
	}
	want := filepath.Join(dataDir, "logs")
	if len(*opened) != 1 || (*opened)[0] != want {
		t.Fatalf("打开的目录 = %v，期望 [%s]", *opened, want)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Errorf("日志目录 %s 应已创建：%v", want, err)
	}
}

// TestAppLogNilIsSafe 断言窗口就绪前（日志器尚未打开）写日志不会 panic。
func TestAppLogNilIsSafe(t *testing.T) {
	app := &App{}
	app.appLog.Info("忽略")
	app.appLog.Error("忽略")
}
