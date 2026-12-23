//go:build windows

package update

import (
	"os/exec"
	"syscall"
)

// createNoWindow 使子进程不弹出控制台窗口（CREATE_NO_WINDOW）。
const createNoWindow = 0x08000000

// launchScript 用 cmd /c 启动独立进程：主程序退出后它继续运行。
//
// 执行脚本会短暂弹出控制台窗口，影响观感，因此隐藏该窗口。
func launchScript(script, dir string) error {
	command := exec.Command("cmd", "/c", script)
	command.Dir = dir
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return command.Start()
}
