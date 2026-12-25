// Package netproxy 把启动器的网络代理设置转成 net/http 使用的代理函数。
//
// 对齐 HMCL 的 ProxyManager：auto（对应 SYSTEM）先看环境变量，再看 Windows
// 系统代理（Internet Settings）；manual 使用设置里的代理地址；off 强制直连。
// 回环地址始终直连，避免本地回调/认证服务被代理。
package netproxy

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Func 按代理模式返回 net/http 的 Proxy 函数。
//
// mode 取值：auto（缺省）/ off / manual；proxyURL 只在 manual 时使用。
func Func(mode, proxyURL string) func(*http.Request) (*url.URL, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "off":
		return direct
	case "manual":
		if parsed := ParseProxyURL(proxyURL); parsed != nil {
			return staticProxy(parsed)
		}
		return direct
	default:
		return autoProxy
	}
}

func direct(*http.Request) (*url.URL, error) { return nil, nil }

func staticProxy(proxyURL *url.URL) func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		if isLoopbackRequest(req) {
			return nil, nil
		}
		copied := *proxyURL
		return &copied, nil
	}
}

// autoProxy 先读环境变量（保留 NO_PROXY 语义），没有时回退到系统代理。
func autoProxy(req *http.Request) (*url.URL, error) {
	if isLoopbackRequest(req) {
		return nil, nil
	}
	if envProxy, err := http.ProxyFromEnvironment(req); err != nil || envProxy != nil {
		return envProxy, err
	}
	return systemProxyURL(), nil
}

func isLoopbackRequest(req *http.Request) bool {
	if req == nil || req.URL == nil {
		return false
	}
	host := strings.TrimSpace(req.URL.Hostname())
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ParseProxyURL 解析设置里的代理地址；没写协议时按 http 处理。
// 地址为空或不合法时返回 nil。
func ParseProxyURL(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return nil
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil
	}
	return parsed
}

// ParseWindowsProxyServer 从 Windows Internet Settings 的 ProxyServer 值里取
// 可用的代理地址。该值可能是 host:port，也可能是 http=...;https=...;socks=... 的
// 分协议写法；按 https、http、socks 的顺序选择。
func ParseWindowsProxyServer(server string) *url.URL {
	server = strings.TrimSpace(server)
	if server == "" {
		return nil
	}
	if !strings.Contains(server, "=") {
		return ParseProxyURL(server)
	}
	var httpAddr, httpsAddr, socksAddr string
	for _, part := range strings.Split(server, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			if httpAddr == "" {
				httpAddr = part
			}
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "https":
			httpsAddr = value
		case "http":
			httpAddr = value
		case "socks":
			socksAddr = value
		}
	}
	for _, candidate := range []struct {
		value  string
		scheme string
	}{
		{httpsAddr, ""},
		{httpAddr, ""},
		{socksAddr, "socks5://"},
	} {
		if candidate.value == "" {
			continue
		}
		value := candidate.value
		if candidate.scheme != "" && !strings.Contains(value, "://") {
			value = candidate.scheme + value
		}
		if parsed := ParseProxyURL(value); parsed != nil {
			return parsed
		}
	}
	return nil
}
