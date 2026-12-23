//go:build !windows

package update

import "errors"

// launchScript 在非 Windows 上不存在 cmd，替换脚本无法执行。
func launchScript(_, _ string) error {
	return errors.New("自动更新只在 Windows 上可用")
}
