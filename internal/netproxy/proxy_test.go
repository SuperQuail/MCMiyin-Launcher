package netproxy

import (
	"net/http"
	"net/url"
	"testing"
)

func TestFuncOffAlwaysDirect(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7897")
	req, _ := http.NewRequest(http.MethodPost, "https://login.microsoftonline.com/token", nil)
	got, err := Func("off", "")(req)
	if err != nil || got != nil {
		t.Fatalf("off 模式应直连，实际 %v %v", got, err)
	}
}

func TestFuncManual(t *testing.T) {
	proxy := Func("manual", "127.0.0.1:7897")
	req, _ := http.NewRequest(http.MethodPost, "https://login.microsoftonline.com/token", nil)
	got, err := proxy(req)
	if err != nil || got == nil || got.String() != "http://127.0.0.1:7897" {
		t.Fatalf("manual 代理 = %v %v，期望 http://127.0.0.1:7897", got, err)
	}

	// 回环地址不走代理，避免本地回调被代理。
	local, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:29111/callback", nil)
	if got, err := proxy(local); err != nil || got != nil {
		t.Fatalf("回环地址应直连，实际 %v %v", got, err)
	}

	// 空或非法手动地址按直连处理。
	for _, raw := range []string{"", "   ", "ftp://127.0.0.1:21", "://bad"} {
		req, _ := http.NewRequest(http.MethodGet, "https://api.minecraftservices.com/minecraft/profile", nil)
		if got, err := Func("manual", raw)(req); err != nil || got != nil {
			t.Fatalf("manual(%q) 应直连，实际 %v %v", raw, got, err)
		}
	}
}

func TestParseWindowsProxyServer(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"127.0.0.1:7897", "http://127.0.0.1:7897"},
		{"http=127.0.0.1:7890;https=127.0.0.1:7897", "http://127.0.0.1:7897"},
		{"socks=127.0.0.1:1080", "socks5://127.0.0.1:1080"},
		{"http://127.0.0.1:7897/", "http://127.0.0.1:7897/"},
		{"", ""},
		{"ftp://127.0.0.1:21", ""},
	}
	for _, c := range cases {
		got := ParseWindowsProxyServer(c.raw)
		gotStr := ""
		if got != nil {
			gotStr = got.String()
		}
		if gotStr != c.want {
			t.Errorf("ParseWindowsProxyServer(%q) = %q，期望 %q", c.raw, gotStr, c.want)
		}
	}
}

func TestParseProxyURLNormalizes(t *testing.T) {
	u := ParseProxyURL(" 127.0.0.1:7897 ")
	if u == nil || u.Scheme != "http" || u.Host != "127.0.0.1:7897" {
		t.Fatalf("ParseProxyURL = %v", u)
	}
	var _ *url.URL = u
}
