//go:build !windows

package update

// systemProxy 在非 Windows 上不存在系统代理机制，一律直连。
func systemProxy() *detectedProxy {
	return nil
}
