package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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
	// refreshExpired 为 true 时刷新令牌接口返回 invalid_grant。
	refreshExpired bool

	// 记录收到的请求，供断言。
	lastXboxRps    string
	lastIdentity   string
	lastProfileKey string
	tokenCalls     atomic.Int32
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

	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		stub.tokenCalls.Add(1)
		_ = r.ParseForm()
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
		writeJSON(w, map[string]any{
			"Token":         "xsts-token",
			"DisplayClaims": map[string]any{"xui": []map[string]string{{"uhs": "uhs-1"}}},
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
		DeviceCode:       stub.server.URL + "/devicecode",
		Token:            stub.server.URL + "/token",
		XboxLive:         stub.server.URL + "/user/authenticate",
		XSTS:             stub.server.URL + "/xsts/authorize",
		MinecraftLogin:   stub.server.URL + "/login_with_xbox",
		MinecraftProfile: stub.server.URL + "/minecraft/profile",
	}
	client.intervalUnit = time.Millisecond
	return stub, client
}

// writeJSON 往响应写一段 JSON。
func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// TestMicrosoftDeviceCodeRequiresClientID 断言未配置客户端 ID 时不能开始登录。
func TestMicrosoftDeviceCodeRequiresClientID(t *testing.T) {
	client := NewMicrosoftClient(nil)
	if _, err := client.StartDeviceCode(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "未配置微软登录客户端 ID") {
		t.Fatalf("缺少客户端 ID 时应报错，实际: %v", err)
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
		{xerrMissingXboxAccount, "没有 Xbox 账户"},
		{xerrAddFamily, "家庭组"},
		{xerrBanned, "封禁"},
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

// TestMicrosoftNoProfile 断言没有 Minecraft Java 版档案时报出明确原因。
func TestMicrosoftNoProfile(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.pending.Store(0)
	stub.noProfile = true

	if _, err := client.Authenticate(context.Background(), "ms-access", "ms-refresh"); err == nil ||
		!strings.Contains(err.Error(), "没有 Minecraft Java 版档案") {
		t.Fatalf("没有档案时应报错，实际: %v", err)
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
	_, client := newMicrosoftStub(t)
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
