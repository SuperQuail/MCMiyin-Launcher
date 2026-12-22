//go:build !windows

package config

// hidePath 在非 Windows 平台上是空操作：目录名以点开头，本来就是隐藏的。
func hidePath(string) error {
	return nil
}
