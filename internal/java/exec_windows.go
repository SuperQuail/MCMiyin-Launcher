//go:build windows

package java

import (
	"context"
	"os/exec"
	"syscall"
)

// hiddenCmd 构造一个不会弹出控制台窗口的命令。
//
// 启动器是 GUI 程序（WebView2），探测 Java 时如果直接起控制台进程，屏幕上会闪黑框，
// 所以 Windows 上一律带上 HideWindow。
func hiddenCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
