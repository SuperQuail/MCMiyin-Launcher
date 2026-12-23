//go:build windows

package launch

import (
	"os/exec"
	"syscall"
)

// hideWindow 让游戏进程不弹出额外的控制台窗口。
//
// 启动器本身是 GUI 程序（WebView2），若不设置 HideWindow，java.exe 会先弹出控制台窗口，
// 随后才被游戏窗口覆盖，影响观感（HMCL 通过 javaw.exe 达到同样效果；此处不依赖 javaw，
// 直接使用 CreateProcess 的隐藏窗口标志）。
func hideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
}
