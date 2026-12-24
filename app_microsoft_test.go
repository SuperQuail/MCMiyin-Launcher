package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
)

// microsoftRecordedEvent 是测试记录下来的一个事件。
type microsoftRecordedEvent struct {
	name    string
	payload any
}

// microsoftEventRecorder 记录 App 发出的事件，供测试等待与断言。
type microsoftEventRecorder struct {
	mu     sync.Mutex
	events []microsoftRecordedEvent
	signal chan struct{}
}

// newMicrosoftEventRecorder 创建事件记录器。
func newMicrosoftEventRecorder() *microsoftEventRecorder {
	return &microsoftEventRecorder{signal: make(chan struct{}, 64)}
}

// hook 是 App.emitHook 的实现。
func (r *microsoftEventRecorder) hook(name string, payload any) {
	r.mu.Lock()
	r.events = append(r.events, microsoftRecordedEvent{name: name, payload: payload})
	r.mu.Unlock()
	select {
	case r.signal <- struct{}{}:
	default:
	}
}

// count 返回名为 name 的事件条数。
func (r *microsoftEventRecorder) count(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	total := 0
	for _, ev := range r.events {
		if ev.name == name {
			total++
		}
	}
	return total
}

// wait 等待名为 name 的事件出现并返回其载荷。
func (r *microsoftEventRecorder) wait(t *testing.T, name string, timeout time.Duration) any {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		r.mu.Lock()
		for _, ev := range r.events {
			if ev.name == name {
				payload := ev.payload
				r.mu.Unlock()
				return payload
			}
		}
		r.mu.Unlock()
		select {
		case <-r.signal:
		case <-deadline.C:
			t.Fatalf("等待事件 %s 超时", name)
		}
	}
}

// microsoftTestStub 是微软登录链路的假服务。
type microsoftTestStub struct {
	server *httptest.Server
	// verificationURI 是设备码接口返回的验证页地址。
	verificationURI string
	// devicePending 为 true 时设备码轮询一直返回 authorization_pending。
	devicePending bool
	// pending 是设备码轮询前几次返回 authorization_pending 的次数。
	pending atomic.Int32
}

// newMicrosoftTestStub 启动假服务。
func newMicrosoftTestStub(t *testing.T) *microsoftTestStub {
	t.Helper()
	stub := &microsoftTestStub{verificationURI: "https://www.microsoft.com/link"}
	mux := http.NewServeMux()

	mux.HandleFunc("/devicecode", func(w http.ResponseWriter, r *http.Request) {
		stub.writeJSON(w, map[string]any{
			"device_code":      "device-1",
			"user_code":        "WXYZ-9876",
			"verification_uri": stub.verificationURI,
			"interval":         1,
			"expires_in":       900,
		})
	})

	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if stub.devicePending || stub.pending.Add(-1) >= 0 {
			w.WriteHeader(http.StatusBadRequest)
			stub.writeJSON(w, map[string]any{"error": "authorization_pending"})
			return
		}
		stub.writeJSON(w, map[string]any{
			"access_token":  "ms-access",
			"refresh_token": "ms-refresh",
			"expires_in":    3600,
		})
	})

	mux.HandleFunc("/livetoken", func(w http.ResponseWriter, r *http.Request) {
		stub.writeJSON(w, map[string]any{
			"access_token":  "ms-access-code",
			"refresh_token": "ms-refresh-code",
			"expires_in":    3600,
		})
	})

	mux.HandleFunc("/user/authenticate", func(w http.ResponseWriter, r *http.Request) {
		stub.writeJSON(w, map[string]any{
			"Token":         "xbox-token",
			"DisplayClaims": map[string]any{"xui": []map[string]string{{"uhs": "uhs-1"}}},
		})
	})

	mux.HandleFunc("/xsts/authorize", func(w http.ResponseWriter, r *http.Request) {
		stub.writeJSON(w, map[string]any{
			"Token":         "xsts-token",
			"DisplayClaims": map[string]any{"xui": []map[string]string{{"uhs": "uhs-1"}}},
		})
	})

	mux.HandleFunc("/login_with_xbox", func(w http.ResponseWriter, r *http.Request) {
		stub.writeJSON(w, map[string]any{"access_token": "mc-token", "expires_in": 86400})
	})

	mux.HandleFunc("/entitlements/mcstore", func(w http.ResponseWriter, r *http.Request) {
		stub.writeJSON(w, map[string]any{"items": []map[string]string{{"name": "game_minecraft"}}})
	})

	mux.HandleFunc("/minecraft/profile", func(w http.ResponseWriter, r *http.Request) {
		stub.writeJSON(w, map[string]any{"id": "069a79f444e94726a5befca90e38aaf5", "name": "Alex"})
	})

	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

// writeJSON 往响应写一段 JSON。
func (s *microsoftTestStub) writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// microsoftTestApp 构造使用假微软服务的 App。
//
// 假客户端使用系统分配的回调端口，避免与其它程序争用 29111–29115。
func microsoftTestApp(t *testing.T) (*App, *microsoftTestStub, *microsoftEventRecorder) {
	t.Helper()
	app, _, _ := newTestApp(t)
	stub := newMicrosoftTestStub(t)
	recorder := newMicrosoftEventRecorder()
	app.emitHook = recorder.hook
	app.microsoftNewClient = func(httpClient *http.Client) *auth.MicrosoftClient {
		client := auth.NewMicrosoftClient(httpClient)
		client.ClientID = "test-client-id"
		client.CallbackPorts = []int{0}
		client.Endpoints = auth.MicrosoftEndpoints{
			Authorize:             stub.server.URL + "/oauth20_authorize.srf",
			LiveToken:             stub.server.URL + "/livetoken",
			DeviceCode:            stub.server.URL + "/devicecode",
			Token:                 stub.server.URL + "/token",
			XboxLive:              stub.server.URL + "/user/authenticate",
			XSTS:                  stub.server.URL + "/xsts/authorize",
			MinecraftLogin:        stub.server.URL + "/login_with_xbox",
			MinecraftEntitlements: stub.server.URL + "/entitlements/mcstore",
			MinecraftProfile:      stub.server.URL + "/minecraft/profile",
		}
		return client
	}
	return app, stub, recorder
}

// testHTTPClient 是不走代理、带超时的 HTTP 客户端，用来请求本地回调服务器。
func testHTTPClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second}
}

// getCallback 请求浏览器回调地址（带中文语言偏好），返回状态码与响应体。
func getCallback(t *testing.T, target string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatalf("构造回调请求失败: %v", err)
	}
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	resp, err := testHTTPClient().Do(req)
	if err != nil {
		t.Fatalf("请求回调地址失败: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取回调响应失败: %v", err)
	}
	return resp.StatusCode, string(body)
}

// waitCallbackClosed 等待回调服务器停止监听。
func waitCallbackClosed(t *testing.T, target string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		resp, err := testHTTPClient().Get(target)
		if err != nil {
			return
		}
		_ = resp.Body.Close()
		if time.Now().After(deadline) {
			t.Fatal("回调服务器仍在监听")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestStartMicrosoftLoginRejectsUnknownFlow 断言未知登录方式被拒绝。
func TestStartMicrosoftLoginRejectsUnknownFlow(t *testing.T) {
	app, _, _ := microsoftTestApp(t)
	if _, err := app.StartMicrosoftLogin("password"); err == nil ||
		!strings.Contains(err.Error(), "不支持的微软登录方式") {
		t.Fatalf("未知登录方式应报错，实际: %v", err)
	}
}

// TestStartMicrosoftLoginBrowserFlow 断言浏览器授权码流程的返回契约、事件与账号保存。
func TestStartMicrosoftLoginBrowserFlow(t *testing.T) {
	app, _, recorder := microsoftTestApp(t)
	login, err := app.StartMicrosoftLogin("")
	if err != nil {
		t.Fatalf("StartMicrosoftLogin 失败: %v", err)
	}
	if login.Flow != "browser" {
		t.Fatalf("flow = %q，期望 browser", login.Flow)
	}
	if login.UserCode != "" || login.VerificationURI != "" || login.QRData != "" {
		t.Errorf("浏览器流程不应返回设备码字段: %+v", login)
	}

	authorize, err := url.Parse(login.URL)
	if err != nil {
		t.Fatalf("解析授权页地址失败: %v", err)
	}
	if !strings.HasSuffix(authorize.Path, "/oauth20_authorize.srf") {
		t.Errorf("授权页地址 = %q", login.URL)
	}
	query := authorize.Query()
	if got := query.Get("client_id"); got != "test-client-id" {
		t.Errorf("client_id = %q", got)
	}
	if got := query.Get("code_challenge_method"); got != "S256" {
		t.Errorf("code_challenge_method = %q", got)
	}

	redirect := query.Get("redirect_uri")
	state := query.Get("state")
	status, page := getCallback(t, redirect+"?code=app-code&state="+url.QueryEscape(state))
	if status != http.StatusOK || !strings.Contains(page, "授权") {
		t.Errorf("回调页面不符（状态码 %d）: %s", status, page)
	}

	payload := recorder.wait(t, "auth:microsoft-login", 10*time.Second)
	event, ok := payload.(microsoftLoginEvent)
	if !ok {
		t.Fatalf("事件载荷类型 = %T", payload)
	}
	if !event.OK || event.Error != "" {
		t.Fatalf("登录应成功: %+v", event)
	}
	if event.Account == nil || event.Account.Name != "Alex" ||
		event.Account.Type != auth.TypeMicrosoft ||
		event.Account.UUID != "069a79f444e94726a5befca90e38aaf5" {
		t.Fatalf("账号不符: %+v", event.Account)
	}

	progress := recorder.wait(t, "auth:microsoft-progress", time.Second)
	if ev, ok := progress.(microsoftProgressEvent); !ok || ev.Flow != "browser" || ev.Stage != "browser-authorized" {
		t.Errorf("进度事件不符: %+v", progress)
	}

	accounts, err := auth.List(app.dataDir)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if len(accounts) != 1 || !accounts[0].Selected || accounts[0].RefreshToken != "ms-refresh-code" {
		t.Fatalf("账号未保存或未选中: %+v", accounts)
	}
}

// TestStartMicrosoftLoginDeviceFlow 断言设备码流程的返回契约、二维码内容与事件。
func TestStartMicrosoftLoginDeviceFlow(t *testing.T) {
	app, _, recorder := microsoftTestApp(t)
	login, err := app.StartMicrosoftLogin("device")
	if err != nil {
		t.Fatalf("StartMicrosoftLogin 失败: %v", err)
	}
	if login.Flow != "device" || login.URL != "https://www.microsoft.com/link" ||
		login.VerificationURI != "https://www.microsoft.com/link" || login.UserCode != "WXYZ-9876" {
		t.Fatalf("设备码登录信息不符: %+v", login)
	}
	if login.QRData != "https://www.microsoft.com/link?otc=WXYZ-9876" {
		t.Errorf("二维码内容 = %q", login.QRData)
	}
	if login.Interval != 1 || login.ExpiresIn != 900 {
		t.Errorf("间隔或有效期不符: %+v", login)
	}

	payload := recorder.wait(t, "auth:microsoft-login", 15*time.Second)
	event, ok := payload.(microsoftLoginEvent)
	if !ok || !event.OK || event.Account == nil {
		t.Fatalf("登录结果不符: %+v", payload)
	}
	progress := recorder.wait(t, "auth:microsoft-progress", time.Second)
	if ev, ok := progress.(microsoftProgressEvent); !ok || ev.Flow != "device" || ev.Stage != "device-authorized" {
		t.Errorf("进度事件不符: %+v", progress)
	}
}

// TestCancelMicrosoftLoginClosesCallback 断言取消浏览器登录会关闭回调服务器且不发事件。
func TestCancelMicrosoftLoginClosesCallback(t *testing.T) {
	app, _, recorder := microsoftTestApp(t)
	login, err := app.StartMicrosoftLogin("browser")
	if err != nil {
		t.Fatalf("StartMicrosoftLogin 失败: %v", err)
	}
	authorize, err := url.Parse(login.URL)
	if err != nil {
		t.Fatalf("解析授权页地址失败: %v", err)
	}
	redirect := authorize.Query().Get("redirect_uri")
	state := authorize.Query().Get("state")

	app.CancelMicrosoftLogin()
	waitCallbackClosed(t, redirect+"?code=late&state="+url.QueryEscape(state))

	time.Sleep(100 * time.Millisecond)
	if n := recorder.count("auth:microsoft-login"); n != 0 {
		t.Fatalf("取消后不应发送结果事件，实际 %d 条", n)
	}
}

// TestStartMicrosoftLoginReplacesPrevious 断言再次开始登录会取消上一次登录。
func TestStartMicrosoftLoginReplacesPrevious(t *testing.T) {
	app, _, _ := microsoftTestApp(t)
	first, err := app.StartMicrosoftLogin("browser")
	if err != nil {
		t.Fatalf("第一次 StartMicrosoftLogin 失败: %v", err)
	}
	firstURL, err := url.Parse(first.URL)
	if err != nil {
		t.Fatalf("解析授权页地址失败: %v", err)
	}

	if _, err := app.StartMicrosoftLogin("browser"); err != nil {
		t.Fatalf("第二次 StartMicrosoftLogin 失败: %v", err)
	}
	waitCallbackClosed(t, firstURL.Query().Get("redirect_uri")+"?code=old&state=old")
	app.CancelMicrosoftLogin()
}
