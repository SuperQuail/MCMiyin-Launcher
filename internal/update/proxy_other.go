//go:build !windows

package update

// systemProxy 在非 Windows 上没有系统代理这一说，一律直连。
func systemProxy() *detectedProxy {
	return nil
}
