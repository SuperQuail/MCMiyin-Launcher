//go:build windows

package update

import (
	"os/exec"
	"syscall"
)

// createNoWindow 让子进程不弹黑框（CREATE_NO_WINDOW）。
const createNoWindow = 0x08000000

// launchScript 用 cmd /c 起一个独立进程：主程序退出后它继续跑。
//
// 它要弹黑框跑脚本，但那个框跳出来又关掉，观感很差，所以藏起来。
func launchScript(script, dir string) error {
	command := exec.Command("cmd", "/c", script)
	command.Dir = dir
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return command.Start()
}
