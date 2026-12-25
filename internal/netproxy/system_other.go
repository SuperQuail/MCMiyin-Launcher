//go:build !windows

package netproxy

import "net/url"

// systemProxyURL 在非 Windows 平台不读取系统代理（环境变量已由 autoProxy 处理）。
func systemProxyURL() *url.URL { return nil }
