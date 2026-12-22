package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// sha256Hex 算一段字节的 SHA-256（小写十六进制）。
func sha256Hex(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// clearProxyEnvironment 把六个代理环境变量都清掉，免得机器上的设置影响断言。
func clearProxyEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range proxyEnvKeys {
		t.Setenv(key, "")
	}
}

// 对应 net.rs 的 normalizes_proxy_addresses。
func TestNormalizeProxyAddresses(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:7897":           "http://127.0.0.1:7897",
		"http://127.0.0.1:7897/":   "http://127.0.0.1:7897",
		"socks5://127.0.0.1:1080":  "socks5://127.0.0.1:1080",
		"socks5://127.0.0.1:1080/": "socks5://127.0.0.1:1080",
	}
	for raw, want := range cases {
		if got := normalizeProxy(raw); got != want {
			t.Errorf("normalizeProxy(%q) = %q，期望 %q", raw, got, want)
		}
	}
}

// 对应 net.rs 的 manual_mode_uses_the_given_url。
func TestManualModeUsesGivenURL(t *testing.T) {
	settings := NetworkSettings{ProxyMode: "manual", ProxyURL: "127.0.0.1:7897"}
	found := detectProxy(settings)
	if found == nil {
		t.Fatal("应当探测到代理")
	}
	if found.URL != "http://127.0.0.1:7897" {
		t.Errorf("URL = %q", found.URL)
	}
	if found.Source != "手动设置" {
		t.Errorf("Source = %q", found.Source)
	}
}

// 对应 net.rs 的 off_mode_never_returns_a_proxy。
func TestOffModeNeverReturnsProxy(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7897")
	settings := NetworkSettings{ProxyMode: "off", ProxyURL: "http://127.0.0.1:7897"}
	if found := detectProxy(settings); found != nil {
		t.Errorf("off 模式不该返回代理，得到 %+v", found)
	}
}

// 对应 net.rs 的 empty_manual_url_falls_back_to_direct。
func TestEmptyManualURLFallsBackToDirect(t *testing.T) {
	settings := NetworkSettings{ProxyMode: "manual", ProxyURL: "   "}
	if found := detectProxy(settings); found != nil {
		t.Errorf("空的手动代理地址应当直连，得到 %+v", found)
	}
}

// 自动模式先看环境变量（大小写都认）。
func TestAutoModeReadsEnvironmentProxy(t *testing.T) {
	clearProxyEnvironment(t)
	t.Setenv("HTTPS_PROXY", " 127.0.0.1:7897 ")
	found := detectProxy(DefaultNetworkSettings())
	if found == nil {
		t.Fatal("自动模式应当读到环境变量里的代理")
	}
	if found.URL != "http://127.0.0.1:7897" || found.Source != "环境变量" {
		t.Errorf("探测结果 = %+v", found)
	}
}

func TestAutoModeReadsLowercaseEnvironmentProxy(t *testing.T) {
	clearProxyEnvironment(t)
	t.Setenv("all_proxy", "socks5://127.0.0.1:1080")
	found := detectProxy(DefaultNetworkSettings())
	if found == nil {
		t.Fatal("小写的代理环境变量也要认")
	}
	if found.URL != "socks5://127.0.0.1:1080" || found.Source != "环境变量" {
		t.Errorf("探测结果 = %+v", found)
	}
}

// 没有环境变量时自动模式不会凭空说"环境变量"（可能读到 Windows 系统代理，也可能是直连）。
func TestAutoModeWithoutEnvironmentNeverClaimsEnvProxy(t *testing.T) {
	clearProxyEnvironment(t)
	found := detectProxy(DefaultNetworkSettings())
	if found != nil && found.Source == "环境变量" {
		t.Errorf("环境变量都清空了，不该报环境变量代理：%+v", found)
	}
}

// 零值设置（mode 为空）按 auto 处理，不会拿 ProxyURL 当手动代理。
func TestEmptyModeIsTreatedAsAuto(t *testing.T) {
	clearProxyEnvironment(t)
	settings := NetworkSettings{ProxyURL: "http://127.0.0.1:7897"}
	found := detectProxy(settings)
	if found != nil && found.Source == "手动设置" {
		t.Errorf("空模式不该走手动代理：%+v", found)
	}
}

// 对应 check.rs 的 direct_retry_respects_network_mode。
func TestDirectRetryRespectsNetworkMode(t *testing.T) {
	proxy := &detectedProxy{URL: "http://127.0.0.1:9876", Source: "环境变量"}
	settings := DefaultNetworkSettings()
	if !retryDirect(settings, proxy) {
		t.Error("自动模式 + 探测到代理时应当改直连重试")
	}
	if retryDirect(settings, nil) {
		t.Error("本来就是直连时不该再重试直连")
	}
	settings.ProxyMode = "manual"
	if retryDirect(settings, proxy) {
		t.Error("手动代理失败不该偷偷改直连")
	}
	settings.ProxyMode = "off"
	if retryDirect(settings, nil) {
		t.Error("off 模式不该重试")
	}
}

// 直连时 Transport.Proxy 必须返回 nil,nil —— 不能被 HTTPS_PROXY 悄悄拉回代理。
func TestBuildClientDirectIgnoresEnvironmentProxy(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")

	client, err := buildClient(nil)
	if err != nil {
		t.Fatalf("buildClient: %v", err)
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport 类型 = %T", client.Transport)
	}
	request, err := http.NewRequest(http.MethodGet, "https://github.com/", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	proxied, err := transport.Proxy(request)
	if err != nil || proxied != nil {
		t.Fatalf("直连时 Transport.Proxy 必须返回 nil, nil，得到 %v err=%v", proxied, err)
	}
	if transport.DialContext == nil {
		t.Error("要有连接超时，DialContext 不该是 nil")
	}
	if client.Timeout != 0 {
		t.Errorf("下载不能设总超时（会掐断大包），得到 %v", client.Timeout)
	}
}

func TestBuildClientUsesTheChosenProxy(t *testing.T) {
	client, err := buildClient(&detectedProxy{URL: "http://127.0.0.1:7897", Source: "手动设置"})
	if err != nil {
		t.Fatalf("buildClient: %v", err)
	}
	transport := client.Transport.(*http.Transport)
	request, err := http.NewRequest(http.MethodGet, "https://github.com/", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	proxied, err := transport.Proxy(request)
	if err != nil || proxied == nil {
		t.Fatalf("应当走指定代理，得到 %v err=%v", proxied, err)
	}
	if proxied.String() != "http://127.0.0.1:7897" {
		t.Errorf("代理地址 = %q", proxied.String())
	}
}

func TestBuildClientStopsAfterTenRedirects(t *testing.T) {
	client, err := buildClient(nil)
	if err != nil {
		t.Fatalf("buildClient: %v", err)
	}
	if client.CheckRedirect == nil {
		t.Fatal("要限制重定向次数")
	}
	via := make([]*http.Request, 10)
	request, _ := http.NewRequest(http.MethodGet, "https://github.com/", nil)
	if err := client.CheckRedirect(request, via[:9]); err != nil {
		t.Errorf("第 9 次重定向应当继续跟：%v", err)
	}
	if err := client.CheckRedirect(request, via); err == nil {
		t.Error("第 10 次之后应当停下")
	}
}

// 对应 net.rs 的 progress_follows_the_fastest_racer_only。
func TestProgressFollowsFastestRacerOnly(t *testing.T) {
	var seen [][2]int64
	reporter := Reporter{Progress: func(done, total int64) {
		seen = append(seen, [2]int64{done, total})
	}}
	progress := newRaceProgress(reporter, 2)

	progress.advance(0, 100, 1000)
	progress.advance(1, 300, 1000)
	// 落后的那条往前挪一点：不是最快，不该再报
	progress.advance(0, 200, 1000)
	// 最快那条继续往前：报（total 未知时沿用已知的总量）
	progress.advance(1, 400, 0)

	want := [][2]int64{{100, 1000}, {300, 1000}, {400, 1000}}
	if len(seen) != len(want) {
		t.Fatalf("进度回调 = %v，期望 %v", seen, want)
	}
	for index := range want {
		if seen[index] != want[index] {
			t.Errorf("第 %d 次进度 = %v，期望 %v", index, seen[index], want[index])
		}
	}
}

// 对应 net.rs 的 part_paths_do_not_collide。
func TestPartPathsDoNotCollide(t *testing.T) {
	first := partPath(filepath.Join("C:", "tmp", "update.zip"), 0)
	second := partPath(filepath.Join("C:", "tmp", "update.zip"), 1)
	if first == second {
		t.Fatal("每个候选要有自己的临时文件")
	}
	if !strings.HasSuffix(first, "update.zip.part0") {
		t.Errorf("临时文件名 = %q", first)
	}
}

// 对应 net.rs 的 bad_mirror_response_does_not_qualify_as_a_download。
func TestVerifyCandidateRejectsMismatchedContent(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "candidate")
	digest := sha256Hex([]byte("abc"))

	if err := os.WriteFile(file, []byte("<html>unavailable</html>"), 0o644); err != nil {
		t.Fatalf("写文件: %v", err)
	}
	if err := verifyCandidate(file, digest); err == nil {
		t.Error("镜像返回的错误页不该通过校验")
	}
	if err := os.WriteFile(file, []byte("abc"), 0o644); err != nil {
		t.Fatalf("写文件: %v", err)
	}
	if err := verifyCandidate(file, digest); err != nil {
		t.Errorf("内容对得上就该通过：%v", err)
	}
	// 没有摘要时不校验（第三方镜像本来就不会带摘要）
	if err := verifyCandidate(file, ""); err != nil {
		t.Errorf("没有摘要时不该报错：%v", err)
	}
}

func TestRaceDownloadPicksTheFirstCompleteFile(t *testing.T) {
	payload := []byte("the launcher package")
	digest := sha256Hex(payload)
	slowGate := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			select {
			case <-slowGate:
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write(payload)
		case "/broken":
			http.Error(w, "boom", http.StatusBadGateway)
		default:
			if accept := r.Header.Get("Accept"); accept != "application/octet-stream" {
				t.Errorf("Accept = %q", accept)
			}
			if agent := r.Header.Get("User-Agent"); agent != UserAgent() {
				t.Errorf("User-Agent = %q", agent)
			}
			_, _ = w.Write(payload)
		}
	}))
	defer func() {
		close(slowGate)
		server.Close()
	}()

	client, err := buildClient(nil)
	if err != nil {
		t.Fatalf("buildClient: %v", err)
	}
	destination := filepath.Join(t.TempDir(), "package.zip")
	urls := []string{server.URL + "/broken", server.URL + "/slow", server.URL + "/good"}

	var mu sync.Mutex
	var progress [][2]int64
	reporter := Reporter{Progress: func(done, total int64) {
		mu.Lock()
		defer mu.Unlock()
		progress = append(progress, [2]int64{done, total})
	}}

	outcome, err := raceDownload(client, urls, destination, reporter, digest)
	if err != nil {
		t.Fatalf("raceDownload: %v", err)
	}
	if outcome.URL != server.URL+"/good" {
		t.Errorf("胜出的地址 = %q", outcome.URL)
	}
	if outcome.Bytes != int64(len(payload)) {
		t.Errorf("字节数 = %d，期望 %d", outcome.Bytes, len(payload))
	}

	written, err := os.ReadFile(destination)
	if err != nil {
		t.Fatalf("读下载结果: %v", err)
	}
	if string(written) != string(payload) {
		t.Errorf("下载内容 = %q", written)
	}

	// 临时文件都要清掉
	entries, err := os.ReadDir(filepath.Dir(destination))
	if err != nil {
		t.Fatalf("读目录: %v", err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".part") {
			t.Errorf("残留了临时文件 %s", entry.Name())
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(progress) == 0 {
		t.Error("应当报过下载进度")
	}
	last := int64(0)
	for _, point := range progress {
		if point[0] < last {
			t.Errorf("进度必须单调递增：%v", progress)
		}
		last = point[0]
	}
	if last != int64(len(payload)) {
		t.Errorf("最终进度 = %d，期望 %d", last, len(payload))
	}
}

func TestRaceDownloadRejectsUnverifiedContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>unavailable</html>"))
	}))
	defer server.Close()

	client, err := buildClient(nil)
	if err != nil {
		t.Fatalf("buildClient: %v", err)
	}
	destination := filepath.Join(t.TempDir(), "package.zip")
	expected := sha256Hex([]byte("abc"))

	_, err = raceDownload(client, []string{server.URL + "/a", server.URL + "/b"}, destination, Reporter{}, expected)
	if err == nil {
		t.Fatal("摘要对不上不该算下载成功")
	}
	if !strings.Contains(err.Error(), "SHA-256 校验失败") {
		t.Errorf("错误信息 = %v", err)
	}
	if _, statErr := os.Stat(destination); statErr == nil {
		t.Error("校验失败时不该留下目标文件")
	}
}

func TestRaceDownloadAggregatesFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/broken":
			http.Error(w, "boom", http.StatusBadGateway)
		case "/empty":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := buildClient(nil)
	if err != nil {
		t.Fatalf("buildClient: %v", err)
	}
	destination := filepath.Join(t.TempDir(), "package.zip")
	urls := []string{server.URL + "/broken", server.URL + "/missing", server.URL + "/empty"}

	_, err = raceDownload(client, urls, destination, Reporter{}, "")
	if err == nil {
		t.Fatal("所有地址都失败时应当报错")
	}
	message := err.Error()
	for _, want := range []string{"所有下载地址均失败：", "HTTP 502 Bad Gateway", "HTTP 404 Not Found", "下载到 0 字节"} {
		if !strings.Contains(message, want) {
			t.Errorf("错误信息缺少 %q：%s", want, message)
		}
	}
}

func TestRaceDownloadNeedsAtLeastOneURL(t *testing.T) {
	client, err := buildClient(nil)
	if err != nil {
		t.Fatalf("buildClient: %v", err)
	}
	destination := filepath.Join(t.TempDir(), "a.zip")
	for _, urls := range [][]string{nil, {}, {""}} {
		_, err := raceDownload(client, urls, destination, Reporter{}, "")
		if err == nil {
			t.Fatalf("没有候选地址（%v）时应当报错", urls)
		}
		if !strings.Contains(err.Error(), "没有可用的下载地址") {
			t.Errorf("urls=%v 时错误信息 = %v", urls, err)
		}
	}
}

func TestNormalizedFillsDefaults(t *testing.T) {
	if got := (NetworkSettings{}).Normalized(); got != DefaultNetworkSettings() {
		t.Errorf("零值设置的归一结果 = %+v，期望 %+v", got, DefaultNetworkSettings())
	}
	// 显式关掉镜像不该被"补默认"改回 true
	explicit := NetworkSettings{ProxyMode: "off", UseMirrors: false}
	if got := explicit.Normalized(); got.UseMirrors {
		t.Errorf("显式关掉的镜像被改回去了：%+v", got)
	}
	// 模式大小写与空白归一
	if got := (NetworkSettings{ProxyMode: " MANUAL ", ProxyURL: " 127.0.0.1:7897 "}).Normalized(); got.ProxyMode != "manual" || got.ProxyURL != "127.0.0.1:7897" {
		t.Errorf("归一结果 = %+v", got)
	}
	// 认不出来的模式按 auto
	if got := (NetworkSettings{ProxyMode: "whatever", UseMirrors: true}).Normalized(); got.ProxyMode != "auto" {
		t.Errorf("模式 = %q", got.ProxyMode)
	}
}

func TestDefaultNetworkSettingsAreStableOnly(t *testing.T) {
	settings := DefaultNetworkSettings()
	if settings.ProxyMode != "auto" {
		t.Errorf("ProxyMode = %q", settings.ProxyMode)
	}
	if settings.ProxyURL != "" {
		t.Errorf("ProxyURL = %q", settings.ProxyURL)
	}
	if !settings.UseMirrors {
		t.Error("镜像默认要开")
	}
	if settings.ReceivePrereleaseUpdates {
		t.Error("**默认只收正式版**")
	}
}

// JSON 反序列化到默认值上：显式写的 false 保留，缺字段用默认，旧键不许悄悄开启预发行。
func TestNetworkSettingsJSONKeepsDefaultsAndExplicitChoices(t *testing.T) {
	settings := DefaultNetworkSettings()
	if err := json.Unmarshal([]byte(`{"proxy_mode":"off","use_mirrors":false}`), &settings); err != nil {
		t.Fatalf("反序列化: %v", err)
	}
	if settings.ProxyMode != "off" {
		t.Errorf("ProxyMode = %q", settings.ProxyMode)
	}
	if settings.UseMirrors {
		t.Error("显式关掉的镜像不该被默认值盖掉")
	}
	if settings.ReceivePrereleaseUpdates {
		t.Error("缺字段时预发行保持关闭")
	}

	legacy := DefaultNetworkSettings()
	if err := json.Unmarshal([]byte(`{"include_prerelease":true,"receive_prerelease_updates":true}`), &legacy); err != nil {
		t.Fatalf("反序列化: %v", err)
	}
	if !legacy.ReceivePrereleaseUpdates {
		t.Error("显式开启的预发行要保留")
	}

	saved, err := json.Marshal(DefaultNetworkSettings())
	if err != nil {
		t.Fatalf("序列化: %v", err)
	}
	if !strings.Contains(string(saved), `"receive_prerelease_updates":false`) {
		t.Errorf("保存结果 = %s", saved)
	}
	if !strings.Contains(string(saved), `"use_mirrors":true`) {
		t.Errorf("保存结果 = %s", saved)
	}
}
