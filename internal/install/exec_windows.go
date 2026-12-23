//go:build windows

package install

import (
	"context"
	"os/exec"
	"syscall"
)

// hiddenCmd 构造一个不会弹出控制台窗口的命令。
//
// 启动器是 GUI 程序，运行 Forge / NeoForge 安装器时若弹出控制台窗口会打断界面，
// 因此 Windows 上一律设置 HideWindow。
func hiddenCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
