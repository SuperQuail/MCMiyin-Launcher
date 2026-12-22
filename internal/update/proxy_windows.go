//go:build windows

package update

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

// systemProxy 读 Windows 系统代理（Internet Settings）。
func systemProxy() *detectedProxy {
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
	if err != nil {
		return nil
	}
	picked := strings.TrimSpace(pickProxyServer(strings.TrimSpace(server)))
	if picked == "" {
		return nil
	}
	return &detectedProxy{URL: normalizeProxy(picked), Source: "Windows 系统代理"}
}
