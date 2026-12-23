//go:build !windows

package launch

import "os/exec"

// configureProcess 在非 Windows 平台上无需处理控制台窗口。
func configureProcess(cmd *exec.Cmd, guiBinary bool) {}
