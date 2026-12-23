//go:build !windows

package install

import (
	"context"
	"os/exec"
)

// hiddenCmd 在非 Windows 平台上不存在「隐藏控制台窗口」概念，返回普通命令。
func hiddenCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}
