//go:build windows

package config

import "golang.org/x/sys/windows"

// hidePath 给目录加上隐藏属性（资源管理器默认不显示）。
func hidePath(path string) error {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return err
	}
	return windows.SetFileAttributes(ptr, attrs|windows.FILE_ATTRIBUTE_HIDDEN)
}
