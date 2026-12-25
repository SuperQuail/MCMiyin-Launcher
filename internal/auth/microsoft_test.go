package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// microsoftStub 是一套微软登录链路的假服务。
type microsoftStub struct {
	server *httptest.Server
	// pending 是设备码轮询前几次返回 authorization_pending 的次数。
	pending atomic.Int32
	// xerr 非 0 时 XSTS 接口返回该错误码（HTTP 401）。
	xerr int64
	// noProfile 为 true 时 Minecraft 档案接口返回 404。
	noProfile bool
	// licenseItems 是 /entitlements/license 返回的条目标识（空表示没有拥有权）。
	licenseItems []string
	// xstsUHS 非空时 XSTS 响应返回这个 uhs（默认与 Xbox Live 一致）。
	xstsUHS string
	// noLicense 为 true 时拥有权接口返回 404。
	noLicense bool
	// refreshExpired 为 true 时刷新令牌接口返回 invalid_grant。
	refreshExpired bool
	// authExpired 为 true 时授权码换令牌接口返回 AADSTS70000。
	authExpired bool

	// 记录收到的请求，供断言。
	lastXboxRps    string
	lastIdentity   string
	lastProfileKey string
	tokenCalls     atomic.Int32
	xboxCalls      atomic.Int32

	mu        sync.Mutex
	authForm  url.Values
	tokenForm url.Values
}

// lastTokenForm 返回最近一次刷新令牌请求的表单（副本）。
func (s *microsoftStub) lastTokenForm() url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tokenForm == nil {
		return nil
	}
	clone := url.Values{}
	for k, v := range s.tokenForm {
		clone[k] = append([]string(nil), v...)
	}
	return clone
}

// lastAuthForm 返回最近一次授权码换令牌请求的表单（副本）。
func (s *microsoftStub) lastAuthForm() url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.authForm == nil {
		return nil
	}
	clone := url.Values{}
	for k, v := range s.authForm {
		clone[k] = append([]string(nil), v...)
	}
	return clone
}

// newMicrosoftStub 启动假服务并返回它的客户端。
func newMicrosoftStub(t *testing.T) (*microsoftStub, *MicrosoftClient) {
	t.Helper()
	stub := &microsoftStub{}
	mux := http.NewServeMux()

	mux.HandleFunc("/devicecode", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("client_id") == "" || r.Form.Get("scope") != microsoftScope {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{
			"device_code":      "device-1",
			"user_code":        "ABCD-1234",
			"verification_uri": "https://example.test/device",
			"interval":         1,
			"expires_in":       900,
		})
	})

	mux.HandleFunc("/livetoken", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		stub.mu.Lock()
		stub.authForm = r.PostForm
		stub.mu.Unlock()
		if stub.authExpired {
			w.WriteHeader(http.StatusBadRequest)
			writeJSON(w, map[string]any{
				"error":             "invalid_grant",
				"error_description": "AADSTS70000: The provided value for the 'code' is not valid.",
			})
			return
		}
		writeJSON(w, map[string]any{
			"access_token":  "ms-access-code",
			"refresh_token": "ms-refresh-code",
			"expires_in":    3600,
		})
	})

	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		stub.tokenCalls.Add(1)
		_ = r.ParseForm()
		if r.Form.Get("grant_type") == refreshTokenGrant {
			stub.mu.Lock()
			stub.tokenForm = r.PostForm
			stub.mu.Unlock()
		}
		switch r.Form.Get("grant_type") {
		case deviceCodeGrant:
			if stub.pending.Add(-1) >= 0 {
				w.WriteHeader(http.StatusBadRequest)
				writeJSON(w, map[string]any{"error": "authorization_pending"})
				return
			}
			writeJSON(w, map[string]any{
				"access_token":  "ms-access",
				"refresh_token": "ms-refresh",
				"expires_in":    3600,
			})
		case refreshTokenGrant:
			if stub.refreshExpired {
				w.WriteHeader(http.StatusBadRequest)
				writeJSON(w, map[string]any{"error": "invalid_grant", "error_description": "token expired"})
				return
			}
			writeJSON(w, map[string]any{
				"access_token":  "ms-access-2",
				"refresh_token": "ms-refresh-2",
				"expires_in":    3600,
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})

	mux.HandleFunc("/user/authenticate", func(w http.ResponseWriter, r *http.Request) {
		stub.xboxCalls.Add(1)
		var payload struct {
			Properties struct {
				RpsTicket string `json:"RpsTicket"`
			} `json:"Properties"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		stub.lastXboxRps = payload.Properties.RpsTicket
		writeJSON(w, map[string]any{
			"Token":         "xbox-token",
			"DisplayClaims": map[string]any{"xui": []map[string]string{{"uhs": "uhs-1"}}},
		})
	})

	mux.HandleFunc("/xsts/authorize", func(w http.ResponseWriter, r *http.Request) {
		if stub.xerr != 0 {
			w.WriteHeader(http.StatusUnauthorized)
			writeJSON(w, map[string]any{"Identity": "0", "XErr": stub.xerr, "Message": ""})
			return
		}
		uhs := stub.xstsUHS
		if uhs == "" {
			uhs = "uhs-1"
		}
		writeJSON(w, map[string]any{
			"Token":         "xsts-token",
			"DisplayClaims": map[string]any{"xui": []map[string]string{{"uhs": uhs}}},
		})
	})

	mux.HandleFunc("/login_with_xbox", func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			IdentityToken string `json:"identityToken"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		stub.lastIdentity = payload.IdentityToken
		writeJSON(w, map[string]any{"access_token": "mc-token", "expires_in": 86400})
	})

	mux.HandleFunc("/entitlements/mcstore", func(w http.ResponseWriter, r *http.Request) {
		if stub.noLicense {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, map[string]any{"items": []map[string]string{{"name": "game_minecraft"}}})
	})

	mux.HandleFunc("/entitlements/license", func(w http.ResponseWriter, r *http.Request) {
		items := make([]map[string]string, 0, len(stub.licenseItems))
		for _, name := range stub.licenseItems {
			items = append(items, map[string]string{"name": name})
		}
		writeJSON(w, map[string]any{"items": items})
	})

	mux.HandleFunc("/minecraft/profile", func(w http.ResponseWriter, r *http.Request) {
		stub.lastProfileKey = r.Header.Get("Authorization")
		if stub.noProfile {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, map[string]any{"id": "069a79f444e94726a5befca90e38aaf5", "name": "Alex"})
	})

	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)

	client := NewMicrosoftClient(stub.server.Client())
	client.ClientID = "client-id"
	client.Endpoints = MicrosoftEndpoints{
		Authorize:             stub.server.URL + "/oauth20_authorize.srf",
		LiveToken:             stub.server.URL + "/livetoken",
		DeviceCode:            stub.server.URL + "/devicecode",
		Token:                 stub.server.URL + "/token",
		XboxLive:              stub.server.URL + "/user/authenticate",
		XSTS:                  stub.server.URL + "/xsts/authorize",
		MinecraftLogin:        stub.server.URL + "/login_with_xbox",
		MinecraftEntitlements: stub.server.URL + "/entitlements/mcstore",
		MinecraftProfile:      stub.server.URL + "/minecraft/profile",
		MinecraftLicense:      stub.server.URL + "/entitlements/license",
	}
	client.intervalUnit = time.Millisecond
	return stub, client
}

// writeJSON 往响应写一段 JSON。
func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// TestMicrosoftDefaultClientID 断言未显式配置客户端 ID 时使用内置的公共客户端 ID。
func TestMicrosoftDefaultClientID(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.pending.Store(0)
	client.ClientID = ""

	if _, err := client.StartDeviceCode(context.Background()); err != nil {
		t.Fatalf("按内置客户端 ID 申请设备码失败: %v", err)
	}
	if _, err := client.Refresh(context.Background(), "ms-refresh"); err != nil {
		t.Fatalf("按内置客户端 ID 刷新令牌失败: %v", err)
	}
	if got := client.effectiveClientID(); got != DefaultMicrosoftClientID {
		t.Fatalf("默认客户端 ID = %q，期望内置常量", got)
	}

	// 显式配置的客户端 ID 优先。
	client.ClientID = "custom-id"
	if got := client.effectiveClientID(); got != "custom-id" {
		t.Fatalf("显式客户端 ID 未生效: %q", got)
	}
}

// TestMicrosoftLoginFlow 断言设备码 → 轮询（先 pending 再成功）→ Xbox Live →
// XSTS → Minecraft 登录 → 档案查询的全链路。
func TestMicrosoftLoginFlow(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.pending.Store(2)

	ctx := context.Background()
	code, err := client.StartDeviceCode(ctx)
	if err != nil {
		t.Fatalf("StartDeviceCode 失败: %v", err)
	}
	if code.UserCode != "ABCD-1234" || code.VerificationURI != "https://example.test/device" {
		t.Fatalf("设备码信息不符: %+v", code)
	}

	session, err := client.WaitForLogin(ctx, code)
	if err != nil {
		t.Fatalf("WaitForLogin 失败: %v", err)
	}
	if session.AccessToken != "mc-token" || session.RefreshToken != "ms-refresh" {
		t.Errorf("令牌不符: %+v", session)
	}
	if session.UUID != "069a79f444e94726a5befca90e38aaf5" || session.Name != "Alex" {
		t.Errorf("档案不符: %+v", session)
	}
	if session.ExpiresAt <= time.Now().UnixMilli() {
		t.Errorf("过期时间应在将来: %d", session.ExpiresAt)
	}
	if stub.lastXboxRps != "d=ms-access" {
		t.Errorf("Xbox Live RpsTicket = %q", stub.lastXboxRps)
	}
	if stub.lastIdentity != "XBL3.0 x=uhs-1;xsts-token" {
		t.Errorf("Minecraft 登录的 identityToken = %q", stub.lastIdentity)
	}
	if stub.lastProfileKey != "Bearer mc-token" {
		t.Errorf("档案查询的 Authorization = %q", stub.lastProfileKey)
	}
	if calls := stub.tokenCalls.Load(); calls != 3 {
		t.Errorf("令牌接口被调用 %d 次，期望 3 次（2 次 pending + 1 次成功）", calls)
	}

	account := session.Account()
	if account.Type != TypeMicrosoft || account.ID != session.UUID || account.RefreshToken != "ms-refresh" {
		t.Errorf("账号记录不符: %+v", account)
	}
}

// TestMicrosoftXErrMessage 断言 XSTS 的常见错误码给出可操作的中文提示。
func TestMicrosoftXErrMessage(t *testing.T) {
	cases := []struct {
		code int64
		want string
	}{
		{xerrMissingXboxAccount, "创建游戏档案"},
		{xerrAddFamily, "家庭组"},
		{xerrBanned, "封禁"},
		{xerrCountryUnavailable, "不支持 Xbox Live"},
		{xerrMinorVerification, "成年验证"},
		{xerrMinorVerification2, "成年验证"},
		{2148916299, "未知错误（错误码 2148916299）"},
	}
	for _, tc := range cases {
		stub, client := newMicrosoftStub(t)
		stub.pending.Store(0)
		stub.xerr = tc.code

		code, err := client.StartDeviceCode(context.Background())
		if err != nil {
			t.Fatalf("StartDeviceCode 失败: %v", err)
		}
		if _, err := client.WaitForLogin(context.Background(), code); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Errorf("XErr %d 的错误应包含 %q，实际: %v", tc.code, tc.want, err)
		}
	}
}

// TestMicrosoftNoProfile 断言有 Java 版拥有权但没有 Minecraft 档案时报出明确原因。
func TestMicrosoftNoProfile(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.pending.Store(0)
	stub.noProfile = true
	stub.licenseItems = []string{"game_minecraft"}

	if _, err := client.Authenticate(context.Background(), "ms-access", "ms-refresh"); err == nil ||
		!strings.Contains(err.Error(), "尚未创建游戏档案") {
		t.Fatalf("没有档案时应报错，实际: %v", err)
	}
}

// TestMicrosoftNoLicense 断言拥有权检查失败时给出可操作的中文提示。
func TestMicrosoftNoLicense(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.pending.Store(0)
	stub.noLicense = true

	if _, err := client.Authenticate(context.Background(), "ms-access", "ms-refresh"); err == nil ||
		!strings.Contains(err.Error(), "未找到 Minecraft 购买记录") ||
		!strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("没有购买记录时应报错，实际: %v", err)
	}
}

// TestMicrosoftWaitForLoginCanceled 断言取消后轮询立即结束并返回取消错误。
func TestMicrosoftWaitForLoginCanceled(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.pending.Store(1 << 20) // 一直 pending

	ctx, cancel := context.WithCancel(context.Background())
	code := DeviceCode{DeviceCode: "device-1", UserCode: "ABCD-1234", Interval: 1}
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	if _, err := client.WaitForLogin(ctx, code); err == nil {
		t.Fatal("取消后应返回错误")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("取消后等待过久: %s", elapsed)
	}
}

// TestMicrosoftRefresh 断言用 refresh_token 换新令牌并重走认证链。
func TestMicrosoftRefresh(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	session, err := client.Refresh(context.Background(), "ms-refresh")
	if err != nil {
		t.Fatalf("Refresh 失败: %v", err)
	}
	if session.RefreshToken != "ms-refresh-2" {
		t.Errorf("刷新后的 refresh_token = %q", session.RefreshToken)
	}
	if session.AccessToken != "mc-token" {
		t.Errorf("刷新后的 Minecraft 令牌 = %q", session.AccessToken)
	}
	// 对齐 HMCL OAuth.refresh：刷新表单只带 client_id / grant_type / refresh_token。
	form := stub.lastTokenForm()
	if form.Get("scope") != "" {
		t.Errorf("刷新请求不应带 scope，实际 %q", form.Get("scope"))
	}
	if form.Get("client_id") == "" || form.Get("refresh_token") != "ms-refresh" {
		t.Errorf("刷新表单缺少必要字段：%v", form)
	}
}

// TestMicrosoftRetriesTransientStatus 断言服务端临时 5xx 会按 HMCL 的 retry(5) 重试。
func TestMicrosoftRetriesTransientStatus(t *testing.T) {
	oldBase := microsoftRetryBaseDelay
	microsoftRetryBaseDelay = time.Millisecond
	t.Cleanup(func() { microsoftRetryBaseDelay = oldBase })

	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"mc-token","expires_in":3600}`))
	}))
	defer server.Close()
	client := &MicrosoftClient{
		HTTP:    server.Client(),
		Timeout: time.Second,
		Endpoints: MicrosoftEndpoints{
			MinecraftLogin: server.URL,
		},
	}
	token, _, err := client.loginWithXbox(context.Background(), "uhs", "xsts")
	if err != nil {
		t.Fatalf("重试后仍失败: %v", err)
	}
	if token != "mc-token" || attempts.Load() != 3 {
		t.Fatalf("token=%q attempts=%d，期望 mc-token / 3", token, attempts.Load())
	}
}

// TestMicrosoftRefreshExpired 断言 refresh_token 失效时给出可操作的错误。
func TestMicrosoftRefreshExpired(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.refreshExpired = true

	if _, err := client.Refresh(context.Background(), "ms-refresh"); err == nil ||
		!strings.Contains(err.Error(), "请重新登录") {
		t.Fatalf("刷新失效时应提示重新登录，实际: %v", err)
	}
}

// TestMicrosoftRefreshWithoutToken 断言没有 refresh_token 时直接提示重新登录。
func TestMicrosoftRefreshWithoutToken(t *testing.T) {
	_, client := newMicrosoftStub(t)
	if _, err := client.Refresh(context.Background(), ""); err == nil ||
		!strings.Contains(err.Error(), "请重新登录") {
		t.Fatalf("缺少 refresh_token 时应提示重新登录，实际: %v", err)
	}
}

// TestMicrosoftDeviceLoginOnAuthorized 断言拿到微软令牌后、进入 Xbox Live 认证链前
// 调用授权完成回调。
func TestMicrosoftDeviceLoginOnAuthorized(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.pending.Store(0)

	code, err := client.StartDeviceCode(context.Background())
	if err != nil {
		t.Fatalf("StartDeviceCode 失败: %v", err)
	}
	authorized := false
	session, err := client.WaitForDeviceLogin(context.Background(), code, func() {
		authorized = true
		if calls := stub.xboxCalls.Load(); calls != 0 {
			t.Errorf("授权完成回调应在 Xbox Live 认证之前调用，此时已调用 %d 次", calls)
		}
	})
	if err != nil {
		t.Fatalf("WaitForDeviceLogin 失败: %v", err)
	}
	if !authorized {
		t.Fatal("未调用授权完成回调")
	}
	if session.AccessToken != "mc-token" {
		t.Errorf("Minecraft 令牌 = %q", session.AccessToken)
	}
}

// TestMicrosoftDeviceLoginTimeout 断言等待超过设备码有效期时按过期处理。
func TestMicrosoftDeviceLoginTimeout(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.pending.Store(1 << 20) // 一直 pending
	client.intervalUnit = time.Millisecond
	client.expiryUnit = time.Millisecond

	code := DeviceCode{DeviceCode: "device-1", UserCode: "ABCD-1234", Interval: 1, ExpiresIn: 3}
	start := time.Now()
	if _, err := client.WaitForLogin(context.Background(), code); err == nil ||
		!strings.Contains(err.Error(), "已过期") {
		t.Fatalf("超时后应报过期，实际: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("超时判断过久: %s", elapsed)
	}
}

// TestMicrosoftDeviceScanURL 断言验证页是通用链接页时二维码地址带上用户码。
func TestMicrosoftDeviceScanURL(t *testing.T) {
	link := DeviceCode{UserCode: "ABCD-1234", VerificationURI: "https://www.microsoft.com/link"}
	if got := link.ScanURL(); got != "https://www.microsoft.com/link?otc=ABCD-1234" {
		t.Errorf("通用链接页的扫码地址 = %q", got)
	}
	other := DeviceCode{UserCode: "ABCD-1234", VerificationURI: "https://example.test/device"}
	if got := other.ScanURL(); got != "https://example.test/device" {
		t.Errorf("其它验证页的扫码地址 = %q", got)
	}
}

// TestMicrosoftDefaultEndpoints 断言默认接口地址齐全且都是官方的 https 地址，
// 内置客户端 ID 形态正确。
func TestMicrosoftDefaultEndpoints(t *testing.T) {
	endpoints := DefaultMicrosoftEndpoints()
	values := map[string]string{
		"Authorize":             endpoints.Authorize,
		"LiveToken":             endpoints.LiveToken,
		"DeviceCode":            endpoints.DeviceCode,
		"Token":                 endpoints.Token,
		"XboxLive":              endpoints.XboxLive,
		"XSTS":                  endpoints.XSTS,
		"MinecraftLogin":        endpoints.MinecraftLogin,
		"MinecraftEntitlements": endpoints.MinecraftEntitlements,
		"MinecraftProfile":      endpoints.MinecraftProfile,
	}
	for name, value := range values {
		if !strings.HasPrefix(value, "https://") {
			t.Errorf("%s = %q，期望 https 地址", name, value)
		}
	}
	if want := "https://login.live.com/oauth20_authorize.srf"; endpoints.Authorize != want {
		t.Errorf("Authorize = %q，期望 %q", endpoints.Authorize, want)
	}
	if want := "https://login.live.com/oauth20_token.srf"; endpoints.LiveToken != want {
		t.Errorf("LiveToken = %q，期望 %q", endpoints.LiveToken, want)
	}
	if want := "https://api.minecraftservices.com/entitlements/mcstore"; endpoints.MinecraftEntitlements != want {
		t.Errorf("MinecraftEntitlements = %q，期望 %q", endpoints.MinecraftEntitlements, want)
	}
	if len(DefaultMicrosoftClientID) != 36 {
		t.Errorf("内置客户端 ID 形态不符: %q", DefaultMicrosoftClientID)
	}
}

// TestMicrosoftProfileNotFoundWithoutLicense 断言档案 404 且没有 Java 版拥有权时给出许可证提示。
//
// 对齐 HMCL MicrosoftService.getMinecraftProfile：档案 404 时再查 entitlements/license，
// 区分「没有 Java 版拥有权」与「有拥有权但没创建档案」。
func TestMicrosoftProfileNotFoundWithoutLicense(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.noProfile = true
	stub.licenseItems = nil

	if _, err := client.Authenticate(context.Background(), "ms-access", "ms-refresh"); err == nil ||
		!strings.Contains(err.Error(), "拥有权") {
		t.Fatalf("没有 Java 版拥有权时应报拥有权提示，实际: %v", err)
	}
}

// TestMicrosoftProfileNotFoundWithLicense 断言档案 404 但拥有 game_minecraft 时仍报「未创建档案」。
func TestMicrosoftProfileNotFoundWithLicense(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.noProfile = true
	stub.licenseItems = []string{"game_minecraft"}

	if _, err := client.Authenticate(context.Background(), "ms-access", "ms-refresh"); err == nil ||
		!strings.Contains(err.Error(), "尚未创建游戏档案") {
		t.Fatalf("有拥有权但没档案时应报未创建游戏档案，实际: %v", err)
	}
}

// TestMicrosoftXstsUHSMismatch 断言 XSTS 返回的 uhs 与 Xbox Live 不一致时按响应异常处理。
func TestMicrosoftXstsUHSMismatch(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.xstsUHS = "uhs-other"

	if _, err := client.Authenticate(context.Background(), "ms-access", "ms-refresh"); err == nil ||
		!strings.Contains(err.Error(), "不一致") {
		t.Fatalf("uhs 不一致时应报响应异常，实际: %v", err)
	}
}

// TestMicrosoftXstsXErrOnUnauthorized 断言 XSTS 的 401 按 XErr 翻译（不是笼统的 HTTP 401）。
func TestMicrosoftXstsXErrOnUnauthorized(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.xerr = xerrAddFamily

	_, err := client.Authenticate(context.Background(), "ms-access", "ms-refresh")
	if err == nil {
		t.Fatal("XSTS 拒绝授权时应当报错")
	}
	if !strings.Contains(err.Error(), "家庭组") {
		t.Errorf("401 带 XErr 时应当翻译成家庭组提示，实际: %v", err)
	}
	if strings.Contains(err.Error(), "HTTP 401") {
		t.Errorf("不该只给出 HTTP 401，实际: %v", err)
	}
}
