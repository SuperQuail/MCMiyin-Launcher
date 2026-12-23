//go:build !windows

package java

import (
	"context"
	"os/exec"
)

// hiddenCmd 在非 Windows 平台上没有「隐藏控制台窗口」的概念，直接返回普通命令。
func hiddenCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}
