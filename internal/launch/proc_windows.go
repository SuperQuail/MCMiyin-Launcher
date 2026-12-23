//go:build windows

package launch

import (
	"os/exec"
	"syscall"
)

// hideWindow 让游戏进程不弹出额外的控制台窗口。
//
// 启动器自己是 GUI 程序（WebView2），如果不带 HideWindow，java.exe 会先弹一个黑框
// 再被游戏窗口盖住，观感很差（HMCL 靠 javaw.exe 达到同样效果；这里不依赖 javaw，
// 直接用 CreateProcess 的隐藏窗口标志）。
func hideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
}
