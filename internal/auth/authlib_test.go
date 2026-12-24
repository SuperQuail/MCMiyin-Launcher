package auth

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// buildInjectorJar 构造一个带 MANIFEST.MF 的假 authlib-injector jar。
func buildInjectorJar(t *testing.T, build int) []byte {
	t.Helper()
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	writer, err := zw.Create("META-INF/MANIFEST.MF")
	if err != nil {
		t.Fatalf("创建 zip 条目失败: %v", err)
	}
	manifest := "Manifest-Version: 1.0\r\nImplementation-Title: authlib-injector\r\nImplementation-Version: 1.2.8\r\nBuild-Number: " +
		itoa(build) + "\r\n\r\n"
	if _, err := writer.Write([]byte(manifest)); err != nil {
		t.Fatalf("写清单失败: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	return buf.Bytes()
}

// itoa 把整数转成十进制字符串。
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}

// TestLocateServer 断言认证服务器元数据解析（名称、注册地址与规范地址头）。
func TestLocateServer(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"meta": map[string]any{
				"serverName": "示例认证服",
				"links":      map[string]string{"register": "https://example.test/register"},
			},
			"skinDomains": []string{"example.test"},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	got, err := client.LocateServer(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("LocateServer 失败: %v", err)
	}
	if got.Name != "示例认证服" {
		t.Errorf("名称 = %q", got.Name)
	}
	if got.RegisterURL != "https://example.test/register" {
		t.Errorf("注册地址 = %q", got.RegisterURL)
	}
	if !strings.HasSuffix(got.URL, "/") {
		t.Errorf("服务器地址应带结尾斜杠: %q", got.URL)
	}
}

// TestLocateServerAPILocation 断言响应头给出规范地址时按它重新取元数据。
func TestLocateServerAPILocation(t *testing.T) {
	var canonical string
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("x-authlib-injector-api-location", "/api/yggdrasil")
			writeJSON(w, map[string]any{"meta": map[string]string{"serverName": "旧地址"}})
			return
		}
		writeJSON(w, map[string]any{"meta": map[string]string{"serverName": "规范地址"}})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	canonical = server.URL + "/api/yggdrasil/"

	client := NewAuthlibClient(server.Client())
	got, err := client.LocateServer(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("LocateServer 失败: %v", err)
	}
	if got.Name != "规范地址" || got.URL != canonical {
		t.Errorf("未按规范地址解析: %+v（期望 %q）", got, canonical)
	}
}

// TestLocateServerInvalidURL 断言非法地址与连不上的服务器给出中文错误。
func TestLocateServerInvalidURL(t *testing.T) {
	client := NewAuthlibClient(nil)
	if _, err := client.LocateServer(context.Background(), "ftp://example.test"); err == nil {
		t.Fatal("非 http/https 地址应报错")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	if _, err := client.LocateServer(context.Background(), server.URL); err == nil ||
		!strings.Contains(err.Error(), "无法连接认证服务器") {
		t.Fatalf("服务端错误时应报无法连接，实际: %v", err)
	}
}

// TestAuthlibAuthenticate 断言外置账号登录成功时取到令牌与角色。
func TestAuthlibAuthenticate(t *testing.T) {
	var gotPath string
	var payload map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/authserver/authenticate", func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&payload)
		writeJSON(w, map[string]any{
			"accessToken": "ygg-token",
			"clientToken": "client-token",
			"selectedProfile": map[string]string{
				"id":   "069a79f444e94726a5befca90e38aaf5",
				"name": "Alex",
			},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	account, err := client.Authenticate(context.Background(), server.URL, "user@example.test", "secret")
	if err != nil {
		t.Fatalf("Authenticate 失败: %v", err)
	}
	if gotPath != "/authserver/authenticate" {
		t.Errorf("请求路径 = %q", gotPath)
	}
	if account.Type != TypeAuthlib || account.AccessToken != "ygg-token" || account.Name != "Alex" {
		t.Errorf("账号记录不符: %+v", account)
	}
	if account.UUID != "069a79f4-44e9-4726-a5be-fca90e38aaf5" || account.ID != account.UUID {
		t.Errorf("角色 UUID 不符: %+v", account)
	}
	if account.ClientToken != "client-token" || account.AuthServer != server.URL+"/" {
		t.Errorf("clientToken 或认证服务器不符: %+v", account)
	}
	if payload["username"] != "user@example.test" || payload["password"] != "secret" {
		t.Errorf("请求体不符: %+v", payload)
	}
	agent, _ := payload["agent"].(map[string]any)
	if agent["name"] != "Minecraft" || agent["version"] != float64(1) {
		t.Errorf("agent 不符: %+v", agent)
	}
	if payload["requestUser"] != true {
		t.Errorf("requestUser 应为 true: %+v", payload)
	}
}

// TestAuthlibAuthenticateBadCredentials 断言凭证错误时给出中文提示。
func TestAuthlibAuthenticateBadCredentials(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/authserver/authenticate", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		writeJSON(w, map[string]any{
			"error":        "ForbiddenOperationException",
			"errorMessage": "Invalid credentials. Invalid username or password.",
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	if _, err := client.Authenticate(context.Background(), server.URL, "user", "bad"); err == nil ||
		!strings.Contains(err.Error(), "用户名或密码错误") {
		t.Fatalf("凭证错误时应报用户名或密码错误，实际: %v", err)
	}
}

// TestAuthlibRefreshAndValidate 断言令牌刷新与校验。
func TestAuthlibRefreshAndValidate(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/authserver/validate", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload["accessToken"] == "good-token" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		writeJSON(w, map[string]any{"error": "ForbiddenOperationException"})
	})
	mux.HandleFunc("/authserver/refresh", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"accessToken":     "new-token",
			"clientToken":     "client-token",
			"selectedProfile": map[string]string{"id": "uuid-1", "name": "Alex"},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	ctx := context.Background()

	valid, err := client.Validate(ctx, server.URL, "good-token", "client-token")
	if err != nil || !valid {
		t.Fatalf("有效令牌应校验通过: valid=%v err=%v", valid, err)
	}
	valid, err = client.Validate(ctx, server.URL, "bad-token", "client-token")
	if err != nil || valid {
		t.Fatalf("失效令牌应校验失败: valid=%v err=%v", valid, err)
	}

	refreshed, err := client.Refresh(ctx, server.URL, "bad-token", "client-token")
	if err != nil {
		t.Fatalf("Refresh 失败: %v", err)
	}
	if refreshed.AccessToken != "new-token" || refreshed.Name != "Alex" {
		t.Errorf("刷新结果不符: %+v", refreshed)
	}
}

// TestAuthServersStorage 断言认证服务器列表的保存、去重与删除。
func TestAuthServersStorage(t *testing.T) {
	dir := t.TempDir()
	servers, err := ListAuthServers(dir)
	if err != nil || len(servers) != 0 {
		t.Fatalf("空目录应返回空列表: %v %v", servers, err)
	}

	if _, err := SaveAuthServer(dir, AuthServer{URL: "https://a.test/", Name: "A"}); err != nil {
		t.Fatalf("SaveAuthServer 失败: %v", err)
	}
	// 同一个地址（不带结尾斜杠）应更新而不是新增。
	if _, err := SaveAuthServer(dir, AuthServer{URL: "https://a.test", Name: "A2"}); err != nil {
		t.Fatalf("SaveAuthServer 失败: %v", err)
	}
	servers, err = ListAuthServers(dir)
	if err != nil {
		t.Fatalf("ListAuthServers 失败: %v", err)
	}
	if len(servers) != 1 || servers[0].Name != "A2" {
		t.Fatalf("去重失败: %+v", servers)
	}

	if err := RemoveAuthServer(dir, "https://a.test/"); err != nil {
		t.Fatalf("RemoveAuthServer 失败: %v", err)
	}
	servers, _ = ListAuthServers(dir)
	if len(servers) != 0 {
		t.Errorf("删除后列表应为空: %+v", servers)
	}
	if err := RemoveAuthServer(dir, "https://a.test/"); err == nil {
		t.Error("删除不存在的服务器应报错")
	}
}

// TestEnsureInjectorDownloadsAndCaches 断言 authlib-injector 的下载、校验与缓存。
func TestEnsureInjectorDownloadsAndCaches(t *testing.T) {
	jar := buildInjectorJar(t, 56)
	sum := sha256.Sum256(jar)

	var downloads atomic.Int32
	var metaCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/artifact/latest.json", func(w http.ResponseWriter, r *http.Request) {
		metaCalls.Add(1)
		writeJSON(w, map[string]any{
			"build_number": 56,
			"version":      "1.2.8",
			"download_url": "http://" + r.Host + "/artifact/56/authlib-injector-1.2.8.jar",
			"checksums":    map[string]string{"sha256": hex.EncodeToString(sum[:])},
		})
	})
	mux.HandleFunc("/artifact/56/authlib-injector-1.2.8.jar", func(w http.ResponseWriter, r *http.Request) {
		downloads.Add(1)
		_, _ = w.Write(jar)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	dir := t.TempDir()
	client := NewAuthlibClient(server.Client())
	client.InjectorMetaURLs = []string{server.URL + "/artifact/latest.json"}

	path, err := client.EnsureInjector(context.Background(), dir)
	if err != nil {
		t.Fatalf("EnsureInjector 失败: %v", err)
	}
	if filepath.Base(path) != injectorFileName {
		t.Errorf("注入器文件名 = %q", filepath.Base(path))
	}
	if downloads.Load() != 1 {
		t.Errorf("首次应下载 1 次，实际 %d 次", downloads.Load())
	}

	// 第二次：版本清单里的 Build-Number 与本地 jar 一致，不再下载。
	if _, err := client.EnsureInjector(context.Background(), dir); err != nil {
		t.Fatalf("第二次 EnsureInjector 失败: %v", err)
	}
	if downloads.Load() != 1 {
		t.Errorf("版本一致时不应重复下载，实际下载 %d 次", downloads.Load())
	}
	if metaCalls.Load() < 2 {
		t.Errorf("每次都应检查版本清单，实际 %d 次", metaCalls.Load())
	}

	// 清单里的 build 变了：重新下载并覆盖。
	mux.HandleFunc("/artifact/latest2.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"build_number": 57,
			"version":      "1.2.9",
			"download_url": "http://" + r.Host + "/artifact/56/authlib-injector-1.2.8.jar",
			"checksums":    map[string]string{"sha256": hex.EncodeToString(sum[:])},
		})
	})
	client.InjectorMetaURLs = []string{server.URL + "/artifact/latest2.json"}
	if _, err := client.EnsureInjector(context.Background(), dir); err != nil {
		t.Fatalf("版本更新后 EnsureInjector 失败: %v", err)
	}
	if downloads.Load() != 2 {
		t.Errorf("版本更新后应重新下载，实际下载 %d 次", downloads.Load())
	}
}

// TestEnsureInjectorChecksumMismatch 断言 sha256 不一致时报错且不留下文件。
func TestEnsureInjectorChecksumMismatch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/artifact/latest.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"build_number": 56,
			"download_url": "http://" + r.Host + "/jar",
			"checksums":    map[string]string{"sha256": strings.Repeat("0", 64)},
		})
	})
	mux.HandleFunc("/jar", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(buildInjectorJar(t, 56))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	dir := t.TempDir()
	client := NewAuthlibClient(server.Client())
	client.InjectorMetaURLs = []string{server.URL + "/artifact/latest.json"}
	if _, err := client.EnsureInjector(context.Background(), dir); err == nil ||
		!strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("校验不一致应报错，实际: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, injectorFileName)); err == nil {
		t.Error("校验失败时不应留下注入器文件")
	}
}

// TestMirrorInjectorURL 断言官方下载地址能改写成 BMCLAPI 镜像地址。
func TestMirrorInjectorURL(t *testing.T) {
	official := "https://authlib-injector.yushi.moe/artifact/56/authlib-injector-1.2.8.jar"
	want := "https://bmclapi2.bangbang93.com/mirrors/authlib-injector/artifact/56/authlib-injector-1.2.8.jar"
	if got := mirrorInjectorURL(official); got != want {
		t.Errorf("镜像地址 = %q，期望 %q", got, want)
	}
	if got := mirrorInjectorURL("https://example.test/artifact/1/x.jar"); got != "" {
		t.Errorf("非官方地址不应改写，实际 %q", got)
	}
}

// TestMetaCandidatesOrder 断言「优先使用镜像源」会改变版本清单的尝试顺序。
func TestMetaCandidatesOrder(t *testing.T) {
	client := NewAuthlibClient(nil)
	official := "https://authlib-injector.yushi.moe/artifact/latest.json"
	mirror := "https://bmclapi2.bangbang93.com/mirrors/authlib-injector/artifact/latest.json"

	if got := client.metaCandidates(); len(got) != 2 || got[0] != official || got[1] != mirror {
		t.Errorf("默认顺序应官方在前: %v", got)
	}
	client.PreferMirror = true
	if got := client.metaCandidates(); len(got) != 2 || got[0] != mirror || got[1] != official {
		t.Errorf("优先镜像时镜像应在前: %v", got)
	}
}

// TestEnsureInjectorMirrorFallback 断言官方源不可用时回退到镜像地址。
func TestEnsureInjectorMirrorFallback(t *testing.T) {
	jar := buildInjectorJar(t, 56)
	sum := sha256.Sum256(jar)

	mux := http.NewServeMux()
	mux.HandleFunc("/mirrors/authlib-injector/artifact/latest.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"build_number": 56,
			"download_url": "http://" + r.Host + "/jar",
			"checksums":    map[string]string{"sha256": hex.EncodeToString(sum[:])},
		})
	})
	mux.HandleFunc("/jar", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(jar)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	client.InjectorMetaURLs = []string{
		server.URL + "/broken/latest.json",
		server.URL + "/mirrors/authlib-injector/artifact/latest.json",
	}
	if _, err := client.EnsureInjector(context.Background(), t.TempDir()); err != nil {
		t.Fatalf("镜像回退失败: %v", err)
	}
}
