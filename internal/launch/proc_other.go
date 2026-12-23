//go:build !windows

package launch

import "os/exec"

// hideWindow 在非 Windows 平台上不存在「隐藏控制台窗口」概念，不做任何处理。
func hideWindow(cmd *exec.Cmd) {}
