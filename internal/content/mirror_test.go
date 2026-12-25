package content

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMirrorURLRules 断言镜像改写规则与 HMCL HMCLDownloadProvider 的规则表一致。
func TestMirrorURLRules(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://api.modrinth.com/v2/search?query=sodium", "https://mod.mcimirror.top/modrinth/v2/search?query=sodium"},
		{"https://api.curseforge.com/v1/mods/search", "https://mod.mcimirror.top/curseforge/v1/mods/search"},
		{"https://cdn.modrinth.com/data/abc/sodium.jar", "https://mod.mcimirror.top/data/abc/sodium.jar"},
		{"https://edge.forgecdn.net/files/1/2/3/jei.jar", "https://mod.mcimirror.top/files/1/2/3/jei.jar"},
		// 其它地址不改写。
		{"https://example.com/x.jar", "https://example.com/x.jar"},
		{"http://127.0.0.1:8080/search", "http://127.0.0.1:8080/search"},
		// 已经是镜像地址时不再套一层。
		{"https://mod.mcimirror.top/modrinth/v2/search", "https://mod.mcimirror.top/modrinth/v2/search"},
	}
	for _, tc := range cases {
		if got := MirrorURL(tc.in); got != tc.want {
			t.Errorf("MirrorURL(%q) = %q，期望 %q", tc.in, got, tc.want)
		}
	}
}

// TestClientMirrorsToggle 断言 SetMirrors 控制候选地址的先后。
func TestClientMirrorsToggle(t *testing.T) {
	client := NewClient(nil)
	if !client.MirrorsEnabled() {
		t.Error("NewClient 应当默认开启镜像")
	}
	got := client.candidateURLs("https://api.modrinth.com/v2/search")
	if len(got) != 2 || !strings.HasPrefix(got[0], "https://mod.mcimirror.top") {
		t.Errorf("开启镜像时应当先镜像后官方，实际 %v", got)
	}

	client.SetMirrors(false)
	got = client.candidateURLs("https://api.modrinth.com/v2/search")
	if len(got) != 1 || got[0] != "https://api.modrinth.com/v2/search" {
		t.Errorf("关闭镜像时只走官方，实际 %v", got)
	}
	if client.MirrorsEnabled() {
		t.Error("SetMirrors(false) 之后应当返回 false")
	}

	// 不可镜像的地址只有一个候选。
	client.SetMirrors(true)
	if got := client.candidateURLs("http://127.0.0.1:8080/search"); len(got) != 1 {
		t.Errorf("不可镜像的地址应当只有一个候选，实际 %v", got)
	}
}

// rewriteTransport 把对官方内容源与镜像主机的请求改写到测试服务器，用来在单测里
// 观察「先镜像后官方」的候选顺序。
type rewriteTransport struct {
	// server 是测试服务器地址（不含结尾斜杠）。
	server string
}

// RoundTrip 实现 http.RoundTripper。
func (rt rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	raw := clone.URL.String()
	switch {
	case strings.HasPrefix(raw, "https://api.modrinth.com/v2"):
		rest := strings.TrimPrefix(raw, "https://api.modrinth.com/v2")
		clone.URL, _ = clone.URL.Parse(rt.server + "/official" + rest)
	case strings.HasPrefix(raw, "https://mod.mcimirror.top/modrinth/v2"):
		rest := strings.TrimPrefix(raw, "https://mod.mcimirror.top/modrinth/v2")
		clone.URL, _ = clone.URL.Parse(rt.server + "/mirror" + rest)
	}
	return http.DefaultTransport.RoundTrip(clone)
}

// TestSearchFallsBackToOfficial 断言镜像失败时回退到官方地址。
func TestSearchFallsBackToOfficial(t *testing.T) {
	var hits []string
	mux := http.NewServeMux()
	mux.HandleFunc("/mirror/search", func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, "mirror")
		w.WriteHeader(http.StatusBadGateway)
	})
	mux.HandleFunc("/official/search", func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, "official")
		_ = json.NewEncoder(w).Encode(map[string]any{"hits": []any{}, "total_hits": 0})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := NewClient(server.Client())
	client.ModrinthBase = "https://api.modrinth.com/v2"
	client.HTTP = &http.Client{Transport: rewriteTransport{server: server.URL}}

	if _, err := client.Search(context.Background(), SearchRequest{Source: SourceModrinth, Kind: KindMod}); err != nil {
		t.Fatalf("镜像失败时应当回退官方，实际: %v", err)
	}
	if len(hits) != 2 || hits[0] != "mirror" || hits[1] != "official" {
		t.Errorf("候选顺序 = %v，期望 [mirror official]", hits)
	}
}

// TestCurseForgeFallsBackToOfficial 断言 CurseForge 同样先镜像后官方。
func TestCurseForgeFallsBackToOfficial(t *testing.T) {
	var hits []string
	mux := http.NewServeMux()
	mux.HandleFunc("/curseforge/mods/search", func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, "mirror")
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	mux.HandleFunc("/official/mods/search", func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, "official")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data":       []any{},
			"pagination": map[string]any{"totalCount": 0},
		})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := NewClient(server.Client())
	client.CurseForgeBase = "https://api.curseforge.com/v1"
	client.HTTP = &http.Client{Transport: funcRoundTripper(func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		raw := clone.URL.String()
		switch {
		case strings.HasPrefix(raw, "https://api.curseforge.com/v1"):
			rest := strings.TrimPrefix(raw, "https://api.curseforge.com/v1")
			clone.URL, _ = clone.URL.Parse(server.URL + "/official" + rest)
		case strings.HasPrefix(raw, "https://mod.mcimirror.top/curseforge/v1"):
			rest := strings.TrimPrefix(raw, "https://mod.mcimirror.top/curseforge/v1")
			clone.URL, _ = clone.URL.Parse(server.URL + "/curseforge" + rest)
		}
		return http.DefaultTransport.RoundTrip(clone)
	})}

	if _, err := client.Search(context.Background(), SearchRequest{Source: SourceCurseForge, Kind: KindMod}); err != nil {
		t.Fatalf("镜像失败时应当回退官方，实际: %v", err)
	}
	if len(hits) != 2 || hits[0] != "mirror" || hits[1] != "official" {
		t.Errorf("候选顺序 = %v，期望 [mirror official]", hits)
	}
}

// funcRoundTripper 把函数适配成 http.RoundTripper。
type funcRoundTripper func(*http.Request) (*http.Response, error)

// RoundTrip 实现 http.RoundTripper。
func (f funcRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// TestFetchFallbackUsesCandidates 断言文件下载在镜像失败时回退官方地址。
func TestFetchFallbackUsesCandidates(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "sodium.jar")
	fetcher := &fakeFetcher{
		files: map[string][]byte{
			"https://cdn.modrinth.com/data/abc/sodium.jar": []byte("official-bytes"),
		},
	}
	client := NewClient(nil)
	client.Fetcher = fetcher

	file := VersionFile{
		URL:      "https://cdn.modrinth.com/data/abc/sodium.jar",
		FileName: "sodium.jar",
		SHA1:     strings.Repeat("a", 40),
	}
	if err := client.fetchWithFallback(context.Background(), file, dest); err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	// 镜像地址先试（假下载器里没有它，必然失败），再回退官方地址。
	if len(fetcher.calls) != 2 {
		t.Fatalf("候选调用次数 = %d，期望 2（镜像 + 官方）: %v", len(fetcher.calls), fetcher.calls)
	}
	if !strings.HasPrefix(fetcher.calls[0], "https://mod.mcimirror.top") {
		t.Errorf("应当先试镜像，实际 %q", fetcher.calls[0])
	}
	if fetcher.calls[1] != file.URL {
		t.Errorf("回退地址 = %q，期望官方地址 %q", fetcher.calls[1], file.URL)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("目标文件不存在: %v", err)
	}
	if string(data) != "official-bytes" {
		t.Errorf("目标文件内容 = %q", data)
	}

	// 关闭镜像时只请求官方地址。
	fetcher2 := &fakeFetcher{files: fetcher.files}
	client.SetMirrors(false)
	client.Fetcher = fetcher2
	if err := client.fetchWithFallback(context.Background(), file, dest); err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if len(fetcher2.calls) != 1 || fetcher2.calls[0] != file.URL {
		t.Errorf("关闭镜像时应当只请求官方地址，实际 %v", fetcher2.calls)
	}
}

// TestFetchFallbackBothFail 断言两个候选都失败时返回错误并清掉半成品。
func TestFetchFallbackBothFail(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "sodium.jar")
	if err := os.WriteFile(dest, []byte("stale"), 0o644); err != nil {
		t.Fatalf("准备半成品失败: %v", err)
	}
	client := NewClient(nil)
	client.Fetcher = &fakeFetcher{files: map[string][]byte{}}

	err := client.fetchWithFallback(context.Background(), VersionFile{
		URL: "https://cdn.modrinth.com/data/abc/sodium.jar",
	}, dest)
	if err == nil {
		t.Fatal("两个候选都失败时应当报错")
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Error("换源时应当清掉上一份半成品")
	}
}
