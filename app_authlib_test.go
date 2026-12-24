package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
)

// authlibTestMetadata 是假认证服务器返回的元数据原文。
const authlibTestMetadata = `{"meta":{"serverName":"示例认证服","links":{"register":"https://example.test/register"}},"skinDomains":["example.test"]}`

// authlibTestStub 是外置认证服务器的假服务。
type authlibTestStub struct {
	server *httptest.Server

	mu sync.Mutex
	// selected 为 true 时 authenticate 直接返回选定角色。
	selected bool
	// profiles 是 authenticate 返回的可用角色（紧凑 UUID）。
	profiles []map[string]string
	// metadataCalls 是元数据请求次数。
	metadataCalls atomic.Int32
	// refreshPayload 记录最近一次 refresh 请求体。
	refreshPayload map[string]any
	// refreshCalls 是 refresh 请求次数。
	refreshCalls atomic.Int32
	// tokenValid 表示 validate 是否判定令牌有效。
	tokenValid bool
}

// newAuthlibTestStub 启动假认证服务器。
func newAuthlibTestStub(t *testing.T) *authlibTestStub {
	t.Helper()
	stub := &authlibTestStub{
		profiles: []map[string]string{
			{"id": "069a79f444e94726a5befca90e38aaf5", "name": "Alex"},
			{"id": "11111111222233334444555555555555", "name": "Steve"},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		stub.metadataCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(authlibTestMetadata))
	})
	mux.HandleFunc("/authserver/authenticate", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload["password"] != "secret" {
			w.WriteHeader(http.StatusForbidden)
			stub.writeJSON(w, map[string]any{
				"error":        "ForbiddenOperationException",
				"errorMessage": "Invalid credentials. Invalid username or password.",
			})
			return
		}
		response := map[string]any{
			"accessToken":       "ygg-token",
			"clientToken":       "client-token",
			"availableProfiles": stub.profiles,
			"user":              authlibTestUser(),
		}
		if stub.selected && len(stub.profiles) > 0 {
			response["selectedProfile"] = stub.profiles[0]
		}
		stub.writeJSON(w, response)
	})
	mux.HandleFunc("/authserver/validate", func(w http.ResponseWriter, r *http.Request) {
		if stub.tokenValid {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		stub.writeJSON(w, map[string]any{"error": "ForbiddenOperationException"})
	})
	mux.HandleFunc("/authserver/refresh", func(w http.ResponseWriter, r *http.Request) {
		stub.refreshCalls.Add(1)
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		stub.mu.Lock()
		stub.refreshPayload = payload
		stub.mu.Unlock()

		profile := stub.profiles[0]
		if selected, ok := payload["selectedProfile"].(map[string]any); ok {
			for _, candidate := range stub.profiles {
				if candidate["id"] == selected["id"] {
					profile = candidate
					break
				}
			}
		}
		stub.writeJSON(w, map[string]any{
			"accessToken":     "new-token",
			"clientToken":     "client-token",
			"selectedProfile": profile,
			"user":            authlibTestUser(),
		})
	})
	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

// writeJSON 往响应写一段 JSON。
func (s *authlibTestStub) writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// authlibTestUser 是 authenticate / refresh 响应里的 user 字段。
func authlibTestUser() map[string]any {
	return map[string]any{
		"id": "user-1",
		"properties": []map[string]string{
			{"name": "preferredLanguage", "value": "zh_CN"},
		},
	}
}

// authlibTestApp 构造一个外置登录客户端指向假服务的 App。
func authlibTestApp(t *testing.T) (*App, *authlibTestStub, string) {
	t.Helper()
	app, dataDir, _ := newTestApp(t)
	stub := newAuthlibTestStub(t)
	app.authlibNewClient = func(httpClient *http.Client) *auth.AuthlibClient {
		client := auth.NewAuthlibClient(httpClient)
		client.InjectorMetaURLs = []string{stub.server.URL + "/artifact/latest.json"}
		return client
	}
	return app, stub, dataDir
}

// writeInjectorJar 在数据目录写入一个带 Build-Number 的假 authlib-injector jar。
func writeInjectorJar(t *testing.T, dataDir string, build int) string {
	t.Helper()
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	writer, err := zw.Create("META-INF/MANIFEST.MF")
	if err != nil {
		t.Fatalf("创建 zip 条目失败: %v", err)
	}
	manifest := "Manifest-Version: 1.0\r\nImplementation-Title: authlib-injector\r\nBuild-Number: " +
		itoaTest(build) + "\r\n\r\n"
	if _, err := writer.Write([]byte(manifest)); err != nil {
		t.Fatalf("写清单失败: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	path := filepath.Join(dataDir, "authlib-injector.jar")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("写注入器失败: %v", err)
	}
	return path
}

// itoaTest 把整数转成十进制字符串。
func itoaTest(value int) string {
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

// writeAccountsFile 直接写 accounts.json，用于准备多账号场景。
func writeAccountsFile(t *testing.T, dataDir string, accounts []auth.Account) {
	t.Helper()
	data, err := json.MarshalIndent(accounts, "", "  ")
	if err != nil {
		t.Fatalf("序列化账号失败: %v", err)
	}
	if err := os.WriteFile(auth.AccountsPath(dataDir), data, 0o644); err != nil {
		t.Fatalf("写账号文件失败: %v", err)
	}
}

// TestBeginAuthlibLoginDirectAccount 断言服务器已选定角色时直接保存并选中账号。
func TestBeginAuthlibLoginDirectAccount(t *testing.T) {
	app, stub, dataDir := authlibTestApp(t)
	stub.selected = true

	result, err := app.BeginAuthlibLogin(stub.server.URL, "user@example.test", "secret")
	if err != nil {
		t.Fatalf("BeginAuthlibLogin 失败: %v", err)
	}
	if result.Account == nil {
		t.Fatalf("应直接返回账号: %+v", result)
	}
	if result.Ticket != "" || len(result.Profiles) != 0 {
		t.Errorf("直接登录不应返回票据或待选角色: %+v", result)
	}
	account := *result.Account
	if account.Type != auth.TypeAuthlib || account.Name != "Alex" ||
		account.UUID != "069a79f4-44e9-4726-a5be-fca90e38aaf5" || account.ID != account.UUID {
		t.Errorf("账号不符: %+v", account)
	}
	if account.AuthServer != stub.server.URL+"/" || account.ClientToken != "client-token" ||
		account.AccessToken != "ygg-token" {
		t.Errorf("令牌或服务器不符: %+v", account)
	}
	if account.LoginName != "user@example.test" {
		t.Errorf("登录名 = %q", account.LoginName)
	}
	if account.UserProperties["preferredLanguage"] != "zh_CN" {
		t.Errorf("用户属性不符: %+v", account.UserProperties)
	}
	if !account.Selected {
		t.Error("登录后账号应被选中")
	}

	accounts, err := auth.List(dataDir)
	if err != nil || len(accounts) != 1 || !accounts[0].Selected {
		t.Fatalf("账号未保存或未选中: %+v（%v）", accounts, err)
	}
	if app.settingsRaw().SelectedAccount != account.ID {
		t.Errorf("选中账号未同步到配置: %q", app.settingsRaw().SelectedAccount)
	}
}

// TestBeginAuthlibLoginSelectProfile 断言服务器没有选定角色时返回待选角色，
// 选角后按选定角色刷新令牌并保存账号。
func TestBeginAuthlibLoginSelectProfile(t *testing.T) {
	app, stub, dataDir := authlibTestApp(t)

	result, err := app.BeginAuthlibLogin(stub.server.URL, "user@example.test", "secret")
	if err != nil {
		t.Fatalf("BeginAuthlibLogin 失败: %v", err)
	}
	if result.Account != nil {
		t.Fatalf("需要选角时不应直接返回账号: %+v", result.Account)
	}
	if result.Ticket == "" || len(result.Profiles) != 2 {
		t.Fatalf("应返回票据与待选角色: %+v", result)
	}
	if result.Profiles[0].ID != "069a79f4-44e9-4726-a5be-fca90e38aaf5" {
		t.Errorf("角色 id 应为带连字符小写 UUID: %+v", result.Profiles[0])
	}
	if accounts, err := auth.List(dataDir); err != nil || len(accounts) != 0 {
		t.Fatalf("选角前不应保存账号: %+v（%v）", accounts, err)
	}

	// 选第二个角色（用紧凑 UUID 也能匹配）。
	account, err := app.CompleteAuthlibLogin(result.Ticket, "11111111222233334444555555555555")
	if err != nil {
		t.Fatalf("CompleteAuthlibLogin 失败: %v", err)
	}
	if account.UUID != "11111111-2222-3333-4444-555555555555" || account.Name != "Steve" {
		t.Errorf("选角结果不符: %+v", account)
	}
	if account.AccessToken != "new-token" || account.LoginName != "user@example.test" {
		t.Errorf("刷新后的账号字段不符: %+v", account)
	}
	if account.UserProperties["preferredLanguage"] != "zh_CN" {
		t.Errorf("刷新响应里的用户属性未保存: %+v", account.UserProperties)
	}
	if !account.Selected {
		t.Error("选角完成后账号应被选中")
	}

	stub.mu.Lock()
	payload := stub.refreshPayload
	stub.mu.Unlock()
	selected, ok := payload["selectedProfile"].(map[string]any)
	if !ok {
		t.Fatalf("刷新请求缺少 selectedProfile: %+v", payload)
	}
	if selected["id"] != "11111111222233334444555555555555" || selected["name"] != "Steve" {
		t.Errorf("selectedProfile 应为紧凑 UUID + 角色名: %+v", selected)
	}

	accounts, err := auth.List(dataDir)
	if err != nil || len(accounts) != 1 || accounts[0].UUID != account.UUID || !accounts[0].Selected {
		t.Fatalf("账号未保存或未选中: %+v（%v）", accounts, err)
	}

	// 票据用过后失效。
	if _, err := app.CompleteAuthlibLogin(result.Ticket, "11111111222233334444555555555555"); err == nil ||
		!strings.Contains(err.Error(), "登录会话已过期，请重新登录") {
		t.Fatalf("票据应失效，实际: %v", err)
	}
}

// TestCompleteAuthlibLoginErrors 断言无效票据与不存在的角色给出中文错误。
func TestCompleteAuthlibLoginErrors(t *testing.T) {
	app, stub, _ := authlibTestApp(t)

	if _, err := app.CompleteAuthlibLogin("no-such-ticket", "11111111-2222-3333-4444-555555555555"); err == nil ||
		!strings.Contains(err.Error(), "登录会话已过期，请重新登录") {
		t.Fatalf("未知票据应报过期，实际: %v", err)
	}

	result, err := app.BeginAuthlibLogin(stub.server.URL, "user", "secret")
	if err != nil {
		t.Fatalf("BeginAuthlibLogin 失败: %v", err)
	}
	if _, err := app.CompleteAuthlibLogin(result.Ticket, "99999999-9999-9999-9999-999999999999"); err == nil ||
		!strings.Contains(err.Error(), "所选角色不存在，请重新登录") {
		t.Fatalf("不存在的角色应报错，实际: %v", err)
	}
	// 选角失败不消耗票据：再选正确角色仍能成功。
	if _, err := app.CompleteAuthlibLogin(result.Ticket, "069a79f4-44e9-4726-a5be-fca90e38aaf5"); err != nil {
		t.Fatalf("同一票据再次选角应成功: %v", err)
	}
}

// TestAddAuthlibAccount 断言旧入口仍能登录、保存并带上登录名与用户属性。
func TestAddAuthlibAccount(t *testing.T) {
	app, stub, dataDir := authlibTestApp(t)
	stub.selected = true

	account, err := app.AddAuthlibAccount(stub.server.URL, "user@example.test", "secret")
	if err != nil {
		t.Fatalf("AddAuthlibAccount 失败: %v", err)
	}
	if account.Type != auth.TypeAuthlib || account.Name != "Alex" || !account.Selected {
		t.Errorf("账号不符: %+v", account)
	}
	if account.LoginName != "user@example.test" || account.UserProperties["preferredLanguage"] != "zh_CN" {
		t.Errorf("登录名或用户属性缺失: %+v", account)
	}
	accounts, err := auth.List(dataDir)
	if err != nil || len(accounts) != 1 || !accounts[0].Selected {
		t.Fatalf("账号未保存或未选中: %+v（%v）", accounts, err)
	}
}

// TestCompleteAuthlibLoginExpiredTicket 断言过期的待选会话报登录会话已过期。
func TestCompleteAuthlibLoginExpiredTicket(t *testing.T) {
	app, _, _ := authlibTestApp(t)
	app.authlibMu.Lock()
	if app.authlibPending == nil {
		app.authlibPending = make(map[string]pendingAuthlibLogin)
	}
	app.authlibPending["expired"] = pendingAuthlibLogin{
		serverURL: "https://a.test/",
		profiles:  []auth.AuthProfile{{ID: "069a79f4-44e9-4726-a5be-fca90e38aaf5", Name: "Alex"}},
		createdAt: time.Now().Add(-authlibPendingTTL - time.Minute),
	}
	app.authlibMu.Unlock()

	if _, err := app.CompleteAuthlibLogin("expired", "069a79f4-44e9-4726-a5be-fca90e38aaf5"); err == nil ||
		!strings.Contains(err.Error(), "登录会话已过期，请重新登录") {
		t.Fatalf("过期票据应报错，实际: %v", err)
	}
	app.authlibMu.Lock()
	_, still := app.authlibPending["expired"]
	app.authlibMu.Unlock()
	if still {
		t.Error("过期会话应被清理")
	}
}

// TestBeginAuthlibLoginErrors 断言没有角色与凭证错误的提示。
func TestBeginAuthlibLoginErrors(t *testing.T) {
	app, stub, _ := authlibTestApp(t)

	if _, err := app.BeginAuthlibLogin(stub.server.URL, "user", "wrong"); err == nil ||
		!strings.Contains(err.Error(), "用户名或密码错误") {
		t.Fatalf("凭证错误应报用户名或密码错误，实际: %v", err)
	}

	stub.profiles = nil
	if _, err := app.BeginAuthlibLogin(stub.server.URL, "user", "secret"); err == nil ||
		!strings.Contains(err.Error(), "认证服务器没有返回可用的角色") {
		t.Fatalf("没有角色时应报错，实际: %v", err)
	}
}

// TestRemoveAuthServerCleansAccounts 断言删除认证服务器时清理它名下的账号与待选会话。
func TestRemoveAuthServerCleansAccounts(t *testing.T) {
	app, stub, dataDir := authlibTestApp(t)

	if _, err := auth.SaveAuthServer(dataDir, auth.AuthServer{URL: stub.server.URL + "/", Name: "示例认证服"}); err != nil {
		t.Fatalf("保存认证服务器失败: %v", err)
	}
	writeAccountsFile(t, dataDir, []auth.Account{
		{ID: "offline-1", Type: auth.TypeOffline, Name: "Steve", UUID: "offline-1"},
		{ID: "uuid-a", Type: auth.TypeAuthlib, Name: "Alex", UUID: "uuid-a", AuthServer: stub.server.URL + "/", Selected: true},
		{ID: "uuid-other", Type: auth.TypeAuthlib, Name: "Bob", UUID: "uuid-other", AuthServer: "https://other.test/"},
	})
	pendingTicket, err := app.storeAuthlibPending(pendingAuthlibLogin{
		serverURL: stub.server.URL + "/",
		profiles:  []auth.AuthProfile{{ID: "uuid-a", Name: "Alex"}},
	})
	if err != nil {
		t.Fatalf("登记待选会话失败: %v", err)
	}

	if err := app.RemoveAuthServer(stub.server.URL); err != nil {
		t.Fatalf("RemoveAuthServer 失败: %v", err)
	}

	accounts, err := auth.List(dataDir)
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("应剩 2 个账号，实际 %d 个: %+v", len(accounts), accounts)
	}
	for _, account := range accounts {
		if account.ID == "uuid-a" {
			t.Errorf("属于被删服务器的账号应被移除: %+v", account)
		}
		if account.Selected && account.ID != "offline-1" {
			t.Errorf("选中项应交给剩余列表的第一个账号，实际 %s", account.ID)
		}
	}
	if app.settingsRaw().SelectedAccount != "offline-1" {
		t.Errorf("选中账号未同步到配置: %q", app.settingsRaw().SelectedAccount)
	}
	if _, ok := app.peekAuthlibPending(pendingTicket); ok {
		t.Error("被删服务器的待选会话应一并清理")
	}
	if err := app.RemoveAuthServer(stub.server.URL); err == nil {
		t.Error("删除不存在的服务器应报错")
	}
}

// TestAddAuthServerCachesMetadata 断言添加认证服务器时写入元数据缓存。
func TestAddAuthServerCachesMetadata(t *testing.T) {
	app, stub, dataDir := authlibTestApp(t)

	server, err := app.AddAuthServer(stub.server.URL)
	if err != nil {
		t.Fatalf("AddAuthServer 失败: %v", err)
	}
	if server.Name != "示例认证服" || server.RegisterURL != "https://example.test/register" {
		t.Errorf("服务器信息不符: %+v", server)
	}
	cached, ok := auth.LoadMetadataCache(dataDir, server.URL)
	if !ok {
		t.Fatal("应写入元数据缓存")
	}
	if string(cached) != authlibTestMetadata {
		t.Errorf("缓存内容 = %s", cached)
	}
}

// TestPrepareAccountAuthlibExtraArgs 断言外置账号的启动参数：注入器、side 与预取元数据。
func TestPrepareAccountAuthlibExtraArgs(t *testing.T) {
	app, stub, dataDir := authlibTestApp(t)
	stub.tokenValid = true
	jar := writeInjectorJar(t, dataDir, 56)

	account := auth.Account{
		ID:             "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		Type:           auth.TypeAuthlib,
		Name:           "Alex",
		UUID:           "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		AccessToken:    "ygg-token",
		ClientToken:    "client-token",
		AuthServer:     stub.server.URL + "/",
		LoginName:      "user@example.test",
		UserProperties: map[string]string{"preferredLanguage": "zh_CN"},
		Selected:       true,
	}
	if _, err := auth.Upsert(dataDir, account); err != nil {
		t.Fatalf("保存账号失败: %v", err)
	}

	launchAccount, agents, extra, err := app.prepareAccount(account)
	if err != nil {
		t.Fatalf("prepareAccount 失败: %v", err)
	}
	if launchAccount.Name != "Alex" || launchAccount.AccessToken != "ygg-token" || launchAccount.UserType != "msa" {
		t.Errorf("启动账号不符: %+v", launchAccount)
	}
	if launchAccount.UserProperties != `{"preferredLanguage":["zh_CN"]}` {
		t.Errorf("用户属性应为 {name:[value]} 形态的 JSON: %q", launchAccount.UserProperties)
	}
	if len(agents) != 1 || agents[0] != jar+"="+stub.server.URL+"/" {
		t.Errorf("注入器参数不符: %v", agents)
	}
	wantPrefetched := "-Dauthlibinjector.yggdrasil.prefetched=" + base64.StdEncoding.EncodeToString([]byte(authlibTestMetadata))
	if len(extra) != 2 || extra[0] != "-Dauthlibinjector.side=client" || extra[1] != wantPrefetched {
		t.Errorf("账号级 JVM 参数不符: %v", extra)
	}
	if stub.metadataCalls.Load() == 0 {
		t.Error("启动前应预取认证服务器元数据")
	}
	cached, ok := auth.LoadMetadataCache(dataDir, stub.server.URL)
	if !ok || string(cached) != authlibTestMetadata {
		t.Errorf("预取的元数据应写入缓存: %v", ok)
	}
}

// TestPrepareAccountAuthlibUsesMetadataCache 断言元数据请求失败时退回缓存。
func TestPrepareAccountAuthlibUsesMetadataCache(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	jar := writeInjectorJar(t, dataDir, 56)

	// 已经关掉的服务器：元数据与校验请求都会失败。
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	serverURL := closed.URL + "/"
	closed.Close()

	app.authlibNewClient = func(httpClient *http.Client) *auth.AuthlibClient {
		client := auth.NewAuthlibClient(httpClient)
		client.InjectorMetaURLs = []string{serverURL + "artifact/latest.json"}
		return client
	}
	if err := auth.SaveMetadataCache(dataDir, serverURL, []byte(authlibTestMetadata)); err != nil {
		t.Fatalf("准备元数据缓存失败: %v", err)
	}

	account := auth.Account{
		ID:          "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		Type:        auth.TypeAuthlib,
		Name:        "Alex",
		UUID:        "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		AccessToken: "ygg-token",
		ClientToken: "client-token",
		AuthServer:  serverURL,
	}
	launchAccount, agents, extra, err := app.prepareAccount(account)
	if err != nil {
		t.Fatalf("prepareAccount 失败: %v", err)
	}
	if launchAccount.AccessToken != "ygg-token" || len(agents) != 1 || agents[0] != jar+"="+serverURL {
		t.Errorf("启动账号或注入器参数不符: %+v %v", launchAccount, agents)
	}
	wantPrefetched := "-Dauthlibinjector.yggdrasil.prefetched=" + base64.StdEncoding.EncodeToString([]byte(authlibTestMetadata))
	if len(extra) != 2 || extra[1] != wantPrefetched {
		t.Errorf("应使用缓存里的元数据: %v", extra)
	}
}

// TestPrepareAccountAuthlibMetadataFailure 断言既取不到元数据也没有缓存时报错。
func TestPrepareAccountAuthlibMetadataFailure(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	writeInjectorJar(t, dataDir, 56)

	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	serverURL := closed.URL + "/"
	closed.Close()
	app.authlibNewClient = func(httpClient *http.Client) *auth.AuthlibClient {
		client := auth.NewAuthlibClient(httpClient)
		client.InjectorMetaURLs = []string{serverURL + "artifact/latest.json"}
		return client
	}

	account := auth.Account{
		ID:          "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		Type:        auth.TypeAuthlib,
		Name:        "Alex",
		UUID:        "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		AccessToken: "ygg-token",
		ClientToken: "client-token",
		AuthServer:  serverURL,
	}
	if _, _, _, err := app.prepareAccount(account); err == nil ||
		!strings.Contains(err.Error(), "获取认证服务器元数据失败") {
		t.Fatalf("没有元数据也没有缓存时应报错，实际: %v", err)
	}
}

// TestPrepareAccountAuthlibRefreshKeepsAccount 断言令牌失效时刷新并保留登录名等字段。
func TestPrepareAccountAuthlibRefreshKeepsAccount(t *testing.T) {
	app, stub, dataDir := authlibTestApp(t)
	stub.tokenValid = false
	writeInjectorJar(t, dataDir, 56)

	account := auth.Account{
		ID:             "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		Type:           auth.TypeAuthlib,
		Name:           "Alex",
		UUID:           "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		AccessToken:    "expired-token",
		ClientToken:    "client-token",
		AuthServer:     stub.server.URL + "/",
		LoginName:      "user@example.test",
		UserProperties: map[string]string{"preferredLanguage": "zh_CN"},
		Selected:       true,
	}
	if _, err := auth.Upsert(dataDir, account); err != nil {
		t.Fatalf("保存账号失败: %v", err)
	}

	launchAccount, _, _, err := app.prepareAccount(account)
	if err != nil {
		t.Fatalf("prepareAccount 失败: %v", err)
	}
	if launchAccount.AccessToken != "new-token" {
		t.Errorf("应使用刷新后的令牌: %+v", launchAccount)
	}
	if stub.refreshCalls.Load() != 1 {
		t.Errorf("应刷新一次，实际 %d 次", stub.refreshCalls.Load())
	}
	if launchAccount.UserProperties != `{"preferredLanguage":["zh_CN"]}` {
		t.Errorf("刷新后的用户属性不符: %q", launchAccount.UserProperties)
	}

	saved, err := auth.Find(dataDir, account.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if saved.AccessToken != "new-token" {
		t.Errorf("刷新后的令牌未写回账号: %+v", saved)
	}
	if saved.LoginName != "user@example.test" {
		t.Errorf("刷新后登录名应保留: %+v", saved)
	}
	if saved.UserProperties["preferredLanguage"] != "zh_CN" {
		t.Errorf("刷新后用户属性应保留: %+v", saved.UserProperties)
	}
}

// TestAuthlibUserPropertiesJSON 断言用户属性转成 HMCL 形态的 JSON。
func TestAuthlibUserPropertiesJSON(t *testing.T) {
	if got := authlibUserPropertiesJSON(nil); got != "{}" {
		t.Errorf("没有属性时应输出 {}，实际 %q", got)
	}
	if got := authlibUserPropertiesJSON(map[string]string{}); got != "{}" {
		t.Errorf("空属性时应输出 {}，实际 %q", got)
	}
	got := authlibUserPropertiesJSON(map[string]string{
		"preferredLanguage":   "zh_CN",
		"twitch_access_token": "token",
	})
	want := `{"preferredLanguage":["zh_CN"],"twitch_access_token":["token"]}`
	if got != want {
		t.Errorf("用户属性 JSON = %q，期望 %q", got, want)
	}
}
