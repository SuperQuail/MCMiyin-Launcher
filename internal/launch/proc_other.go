//go:build !windows

package launch

import "os/exec"

// hideWindow 在非 Windows 平台上没有「隐藏控制台窗口」的概念，什么也不做。
func hideWindow(cmd *exec.Cmd) {}
