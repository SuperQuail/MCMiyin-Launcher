//go:build windows

package launch

import (
	"os/exec"
	"syscall"
)

// createNoWindow 是 Windows 的 CREATE_NO_WINDOW 进程创建标志。
const createNoWindow = 0x08000000

// configureProcess 设置游戏进程的窗口行为（Windows）。
//
// 使用 javaw.exe（GUI 子系统）时进程不会创建控制台窗口，游戏窗口正常显示，
// 与 HMCL 的行为一致；只能用 java.exe 时，以 CREATE_NO_WINDOW 隐藏控制台窗口。
// 不使用 STARTUPINFO 的 HideWindow：该标志会让 Java 创建的首个顶层窗口
// （即游戏窗口）也处于隐藏状态，进程存活但画面不可见。
func configureProcess(cmd *exec.Cmd, guiBinary bool) {
	if guiBinary {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
