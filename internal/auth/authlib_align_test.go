package auth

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

// yggdrasilUserPayload 是带 user.properties 的 Yggdrasil 响应片段。
func yggdrasilUserPayload() map[string]any {
	return map[string]any{
		"id": "user-1",
		"properties": []map[string]string{
			{"name": "preferredLanguage", "value": "zh_CN"},
			{"name": "twitch_access_token", "value": "twitch-token"},
		},
	}
}

// TestCanonicalUUID 断言 Yggdrasil 紧凑 UUID 与带连字符 UUID 的互相转换。
func TestCanonicalUUID(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"069a79f444e94726a5befca90e38aaf5", "069a79f4-44e9-4726-a5be-fca90e38aaf5"},
		{"069A79F4-44E9-4726-A5BE-FCA90E38AAF5", "069a79f4-44e9-4726-a5be-fca90e38aaf5"},
		{" 069a79f4-44e9-4726-a5be-fca90e38aaf5 ", "069a79f4-44e9-4726-a5be-fca90e38aaf5"},
		{"not-a-uuid", "not-a-uuid"},
		{"", ""},
	}
	for _, c := range cases {
		if got := canonicalUUID(c.in); got != c.want {
			t.Errorf("canonicalUUID(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
	if got := compactUUID("069a79f4-44e9-4726-a5be-fca90e38aaf5"); got != "069a79f444e94726a5befca90e38aaf5" {
		t.Errorf("compactUUID = %q", got)
	}
}

// TestAuthenticateSessionReturnsProfiles 断言登录会话带上待选角色与用户属性。
func TestAuthenticateSessionReturnsProfiles(t *testing.T) {
	var payload map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/authserver/authenticate", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&payload)
		writeJSON(w, map[string]any{
			"accessToken": "ygg-token",
			"clientToken": "client-token",
			"availableProfiles": []map[string]string{
				{"id": "069a79f444e94726a5befca90e38aaf5", "name": "Alex"},
				{"id": "11111111222233334444555555555555", "name": "Steve"},
			},
			"user": yggdrasilUserPayload(),
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	session, err := client.AuthenticateSession(context.Background(), server.URL, "user@example.test", "secret")
	if err != nil {
		t.Fatalf("AuthenticateSession 失败: %v", err)
	}
	if session.SelectedProfile != nil {
		t.Errorf("响应没有 selectedProfile，会话里不应有选定角色: %+v", session.SelectedProfile)
	}
	if len(session.AvailableProfiles) != 2 {
		t.Fatalf("可用角色数 = %d，期望 2", len(session.AvailableProfiles))
	}
	if session.AvailableProfiles[0].ID != "069a79f4-44e9-4726-a5be-fca90e38aaf5" ||
		session.AvailableProfiles[0].Name != "Alex" {
		t.Errorf("角色未按带连字符小写 UUID 返回: %+v", session.AvailableProfiles[0])
	}
	if session.AccessToken != "ygg-token" || session.ClientToken != "client-token" {
		t.Errorf("令牌不符: %+v", session)
	}
	if session.ServerURL != server.URL+"/" {
		t.Errorf("服务器地址 = %q", session.ServerURL)
	}
	if got := session.UserProperties["preferredLanguage"]; got != "zh_CN" {
		t.Errorf("用户属性未解析: %+v", session.UserProperties)
	}
	if payload["requestUser"] != true || payload["username"] != "user@example.test" {
		t.Errorf("请求体不符: %+v", payload)
	}
}

// TestAuthenticatePicksFirstProfileWhenNoneSelected 断言服务器没选定角色时取第一个可用角色。
func TestAuthenticatePicksFirstProfileWhenNoneSelected(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/authserver/authenticate", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"accessToken": "ygg-token",
			"clientToken": "client-token",
			"availableProfiles": []map[string]string{
				{"id": "069a79f444e94726a5befca90e38aaf5", "name": "Alex"},
				{"id": "11111111222233334444555555555555", "name": "Steve"},
			},
			"user": yggdrasilUserPayload(),
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	account, err := NewAuthlibClient(server.Client()).Authenticate(context.Background(), server.URL, "user", "secret")
	if err != nil {
		t.Fatalf("Authenticate 失败: %v", err)
	}
	if account.UUID != "069a79f4-44e9-4726-a5be-fca90e38aaf5" || account.ID != account.UUID {
		t.Errorf("应取第一个可用角色: %+v", account)
	}
	if account.LoginName != "user" {
		t.Errorf("登录名 = %q，期望 user", account.LoginName)
	}
	if account.UserProperties["twitch_access_token"] != "twitch-token" {
		t.Errorf("用户属性不符: %+v", account.UserProperties)
	}
}

// TestAuthenticateWithoutProfiles 断言没有可用角色时报中文错误。
func TestAuthenticateWithoutProfiles(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/authserver/authenticate", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"accessToken": "ygg-token", "clientToken": "client-token"})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	if _, err := NewAuthlibClient(server.Client()).Authenticate(context.Background(), server.URL, "user", "secret"); err == nil ||
		!strings.Contains(err.Error(), "认证服务器没有返回可用的角色") {
		t.Fatalf("没有角色时应报错，实际: %v", err)
	}
}

// TestRefreshWithProfileSelectsProfile 断言选角刷新在请求里带上 selectedProfile 并校验响应。
func TestRefreshWithProfileSelectsProfile(t *testing.T) {
	var payload map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/authserver/refresh", func(w http.ResponseWriter, r *http.Request) {
		payload = nil
		_ = json.NewDecoder(r.Body).Decode(&payload)
		writeJSON(w, map[string]any{
			"accessToken":     "new-token",
			"clientToken":     "client-token",
			"selectedProfile": map[string]string{"id": "069a79f444e94726a5befca90e38aaf5", "name": "Alex"},
			"user":            yggdrasilUserPayload(),
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	profile := AuthProfile{ID: "069a79f4-44e9-4726-a5be-fca90e38aaf5", Name: "Alex"}
	account, err := client.RefreshWithProfile(context.Background(), server.URL, "old-token", "client-token", profile)
	if err != nil {
		t.Fatalf("RefreshWithProfile 失败: %v", err)
	}
	if account.AccessToken != "new-token" || account.UUID != profile.ID || account.Name != "Alex" {
		t.Errorf("刷新结果不符: %+v", account)
	}
	if account.UserProperties["preferredLanguage"] != "zh_CN" {
		t.Errorf("刷新应带上用户属性: %+v", account.UserProperties)
	}

	selected, ok := payload["selectedProfile"].(map[string]any)
	if !ok {
		t.Fatalf("请求体缺少 selectedProfile: %+v", payload)
	}
	if selected["id"] != "069a79f444e94726a5befca90e38aaf5" || selected["name"] != "Alex" {
		t.Errorf("selectedProfile 应为紧凑 UUID + 角色名: %+v", selected)
	}
	if payload["requestUser"] != true {
		t.Errorf("刷新请求应带 requestUser: %+v", payload)
	}
}

// TestRefreshWithProfileRejectsMismatch 断言响应角色与请求不一致时报「选择角色失败」。
func TestRefreshWithProfileRejectsMismatch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/authserver/refresh", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"accessToken":     "new-token",
			"clientToken":     "client-token",
			"selectedProfile": map[string]string{"id": "11111111222233334444555555555555", "name": "Steve"},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	profile := AuthProfile{ID: "069a79f4-44e9-4726-a5be-fca90e38aaf5", Name: "Alex"}
	if _, err := client.RefreshWithProfile(context.Background(), server.URL, "old-token", "client-token", profile); err == nil ||
		!strings.Contains(err.Error(), "选择角色失败") {
		t.Fatalf("角色不一致应报选择角色失败，实际: %v", err)
	}

	mux2 := http.NewServeMux()
	mux2.HandleFunc("/authserver/refresh", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"accessToken": "new-token", "clientToken": "client-token"})
	})
	server2 := httptest.NewServer(mux2)
	defer server2.Close()
	if _, err := NewAuthlibClient(server2.Client()).RefreshWithProfile(
		context.Background(), server2.URL, "old-token", "client-token", profile); err == nil ||
		!strings.Contains(err.Error(), "选择角色失败") {
		t.Fatalf("响应缺少 selectedProfile 应报选择角色失败，实际: %v", err)
	}
}

// TestLocateServerWithMetadataReturnsRaw 断言元数据解析同时返回原文，并拒绝非对象响应。
func TestLocateServerWithMetadataReturnsRaw(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"meta":        map[string]any{"serverName": "示例认证服"},
			"skinDomains": []string{"example.test"},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	got, raw, err := client.LocateServerWithMetadata(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("LocateServerWithMetadata 失败: %v", err)
	}
	if got.Name != "示例认证服" {
		t.Errorf("名称 = %q", got.Name)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("元数据原文不是合法 JSON: %v", err)
	}
	if decoded["skinDomains"] == nil {
		t.Errorf("元数据原文应保留全部字段: %s", raw)
	}
	if meta, ok := decoded["meta"].(map[string]any); !ok || meta["serverName"] != "示例认证服" {
		t.Errorf("元数据原文内容不符: %s", raw)
	}

	metadata, err := client.FetchMetadata(context.Background(), server.URL)
	if err != nil || string(metadata) != string(raw) {
		t.Errorf("FetchMetadata 应与 LocateServerWithMetadata 返回同一份原文: %v", err)
	}
}

// TestFetchMetadataRejectsNonObject 断言响应不是 JSON 对象时报无法连接。
func TestFetchMetadataRejectsNonObject(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`["not","object"]`))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	if _, err := client.FetchMetadata(context.Background(), server.URL); err == nil ||
		!strings.Contains(err.Error(), "无法连接认证服务器") {
		t.Fatalf("非对象元数据应报错，实际: %v", err)
	}
}

// TestMetadataCacheRoundTrip 断言元数据缓存的读写、地址规整与损坏容错。
func TestMetadataCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	metadata := []byte(`{"meta":{"serverName":"示例认证服"}}`)

	if _, ok := LoadMetadataCache(dir, "https://a.test"); ok {
		t.Fatal("没有缓存时不应命中")
	}
	if err := SaveMetadataCache(dir, "https://a.test", metadata); err != nil {
		t.Fatalf("SaveMetadataCache 失败: %v", err)
	}
	// 带不带结尾斜杠是同一台服务器，共用一份缓存。
	for _, raw := range []string{"https://a.test", "https://a.test/", "  https://a.test  "} {
		got, ok := LoadMetadataCache(dir, raw)
		if !ok {
			t.Fatalf("地址 %q 应命中缓存", raw)
		}
		if string(got) != string(metadata) {
			t.Errorf("缓存内容 = %s", got)
		}
	}
	path := MetadataCachePath(dir, "https://a.test")
	if !strings.HasPrefix(path, filepath.Join(dir, "cache", "authlib-metadata")) {
		t.Errorf("缓存路径 = %q", path)
	}
	if _, ok := LoadMetadataCache(dir, "https://b.test"); ok {
		t.Error("不同服务器不应命中同一份缓存")
	}

	if err := SaveMetadataCache(dir, "https://a.test", []byte("not-json")); err == nil {
		t.Error("非 JSON 对象不应写入缓存")
	}
	if err := SaveMetadataCache(dir, "https://a.test", []byte(`[1,2]`)); err == nil {
		t.Error("JSON 数组不应写入缓存")
	}
	if err := SaveMetadataCache(dir, "ftp://a.test", metadata); err == nil {
		t.Error("非法地址不应写入缓存")
	}

	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatalf("写坏缓存失败: %v", err)
	}
	if _, ok := LoadMetadataCache(dir, "https://a.test"); ok {
		t.Error("损坏的缓存不应命中")
	}
}

// TestEnsureInjectorFallsBackToExistingJar 断言版本清单与下载失败时沿用本地已有 jar。
func TestEnsureInjectorFallsBackToExistingJar(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, injectorFileName)
	if err := os.WriteFile(existing, buildInjectorJar(t, 56), 0o644); err != nil {
		t.Fatalf("准备本地注入器失败: %v", err)
	}

	// 版本清单 500：沿用本地 jar。
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer broken.Close()
	client := NewAuthlibClient(broken.Client())
	client.InjectorMetaURLs = []string{broken.URL + "/artifact/latest.json"}
	got, err := client.EnsureInjector(context.Background(), dir)
	if err != nil {
		t.Fatalf("清单失败时应沿用本地 jar: %v", err)
	}
	if got != existing {
		t.Errorf("返回路径 = %q，期望 %q", got, existing)
	}

	// 清单正常但下载失败：同样沿用本地 jar。
	downloadFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/artifact/latest.json") {
			writeJSON(w, map[string]any{
				"build_number": 57,
				"download_url": "http://" + r.Host + "/artifact/57/authlib-injector-1.2.9.jar",
			})
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer downloadFail.Close()
	client = NewAuthlibClient(downloadFail.Client())
	client.InjectorMetaURLs = []string{downloadFail.URL + "/artifact/latest.json"}
	got, err = client.EnsureInjector(context.Background(), dir)
	if err != nil {
		t.Fatalf("下载失败时应沿用本地 jar: %v", err)
	}
	if got != existing {
		t.Errorf("返回路径 = %q，期望 %q", got, existing)
	}

	// 本地没有可用 jar 时仍然报错。
	empty := t.TempDir()
	if _, err := client.EnsureInjector(context.Background(), empty); err == nil {
		t.Fatal("没有本地 jar 且下载失败时应报错")
	}
}

// TestRemoveAuthlibAccountsForServer 断言删除认证服务器时清理它名下的账号。
func TestRemoveAuthlibAccountsForServer(t *testing.T) {
	dir := t.TempDir()
	accounts := []Account{
		{ID: "offline-1", Type: TypeOffline, Name: "Steve", UUID: "offline-1"},
		{ID: "uuid-a", Type: TypeAuthlib, Name: "Alex", UUID: "uuid-a", AuthServer: "https://a.test/", Selected: true},
		{ID: "uuid-a2", Type: TypeAuthlib, Name: "Alex2", UUID: "uuid-a2", AuthServer: "https://a.test/"},
		{ID: "uuid-b", Type: TypeAuthlib, Name: "Bob", UUID: "uuid-b", AuthServer: "https://b.test/"},
		{ID: "ms", Type: TypeMicrosoft, Name: "Carol", UUID: "ms"},
	}
	if err := save(dir, accounts); err != nil {
		t.Fatalf("准备账号失败: %v", err)
	}

	// 没有匹配账号的服务器：不改动文件。
	before, err := os.ReadFile(AccountsPath(dir))
	if err != nil {
		t.Fatalf("读账号文件失败: %v", err)
	}
	if err := RemoveAuthlibAccountsForServer(dir, "https://c.test/"); err != nil {
		t.Fatalf("没有匹配账号时不应报错: %v", err)
	}
	after, err := os.ReadFile(AccountsPath(dir))
	if err != nil {
		t.Fatalf("读账号文件失败: %v", err)
	}
	if string(before) != string(after) {
		t.Error("没有匹配账号时不应改写账号文件")
	}

	// 地址不带结尾斜杠也按同一台服务器处理。
	if err := RemoveAuthlibAccountsForServer(dir, "https://a.test"); err != nil {
		t.Fatalf("RemoveAuthlibAccountsForServer 失败: %v", err)
	}
	remaining, err := List(dir)
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if len(remaining) != 3 {
		t.Fatalf("应剩 3 个账号，实际 %d 个: %+v", len(remaining), remaining)
	}
	selected := 0
	for _, acc := range remaining {
		if acc.AuthServer == "https://a.test/" {
			t.Errorf("属于已删除服务器的账号应被移除: %+v", acc)
		}
		if acc.Selected {
			selected++
			if acc.ID != "offline-1" {
				t.Errorf("选中项应交给剩余列表的第一个账号，实际 %s", acc.ID)
			}
		}
	}
	if selected != 1 {
		t.Errorf("应恰有一个选中账号，实际 %d 个", selected)
	}
}

// TestAccountJSONCarriesAuthlibFields 断言新增字段的 JSON 契约与旧文件兼容。
func TestAccountJSONCarriesAuthlibFields(t *testing.T) {
	dir := t.TempDir()
	acc := Account{
		ID:             "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		Type:           TypeAuthlib,
		Name:           "Alex",
		UUID:           "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		AuthServer:     "https://a.test/",
		AccessToken:    "token",
		ClientToken:    "client",
		LoginName:      "user@example.test",
		UserProperties: map[string]string{"preferredLanguage": "zh_CN"},
	}
	if _, err := Upsert(dir, acc); err != nil {
		t.Fatalf("Upsert 失败: %v", err)
	}
	raw, err := os.ReadFile(AccountsPath(dir))
	if err != nil {
		t.Fatalf("读账号文件失败: %v", err)
	}
	if !strings.Contains(string(raw), `"login_name": "user@example.test"`) {
		t.Errorf("账号文件缺少 login_name: %s", raw)
	}
	if !strings.Contains(string(raw), `"user_properties"`) {
		t.Errorf("账号文件缺少 user_properties: %s", raw)
	}

	found, err := Find(dir, acc.ID)
	if err != nil {
		t.Fatalf("Find 失败: %v", err)
	}
	if found.LoginName != acc.LoginName || found.UserProperties["preferredLanguage"] != "zh_CN" {
		t.Errorf("往返后字段不符: %+v", found)
	}

	// 旧文件没有这两个字段：按空值读出，不影响其它字段。
	old := t.TempDir()
	writeAccountsRaw(t, old, `[{"id":"u1","type":"authlib","name":"Alex","uuid":"u1","auth_server":"https://a.test/","access_token":"t","client_token":"c"}]`)
	accounts, err := List(old)
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if len(accounts) != 1 || accounts[0].LoginName != "" || accounts[0].UserProperties != nil {
		t.Errorf("旧文件应读出空的登录名与用户属性: %+v", accounts)
	}
}
