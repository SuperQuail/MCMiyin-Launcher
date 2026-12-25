//go:build windows

package netproxy

import (
	"net/url"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// systemProxyURL 读取 Windows 系统代理（Internet Settings）。
//
// 对齐 HMCL 在 Windows 上使用系统 ProxySelector 的行为：系统代理开启时启动器
// 的登录、下载与内容请求都走它；没有开启或读不到时返回 nil（直连）。
func systemProxyURL() *url.URL {
	key, err := registry.OpenKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`,
		registry.QUERY_VALUE,
	)
	if err != nil {
		return nil
	}
	defer key.Close()

	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return nil
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil || strings.TrimSpace(server) == "" {
		return nil
	}
	return ParseWindowsProxyServer(server)
}
