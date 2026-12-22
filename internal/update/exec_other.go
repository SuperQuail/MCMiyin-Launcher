//go:build !windows

package update

import "errors"

// launchScript 在非 Windows 上没有 cmd，替换脚本跑不起来。
func launchScript(_, _ string) error {
	return errors.New("自动更新只在 Windows 上可用")
}
