package auth

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// callbackClient 是不走代理的 HTTP 客户端，用来请求本地回调服务器。
func callbackClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second}
}

// browserLoginForTest 启动一个使用系统分配端口的浏览器登录。
func browserLoginForTest(t *testing.T, client *MicrosoftClient) *BrowserLogin {
	t.Helper()
	client.CallbackPorts = []int{0}
	login, err := client.StartBrowserLogin(context.Background())
	if err != nil {
		t.Fatalf("StartBrowserLogin 失败: %v", err)
	}
	t.Cleanup(login.Close)
	return login
}

// callback 向本地回调地址发请求，返回响应体。
func callback(t *testing.T, target string, form url.Values, headers map[string]string) (int, string) {
	t.Helper()
	var req *http.Request
	var err error
	if form != nil {
		req, err = http.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	} else {
		req, err = http.NewRequest(http.MethodGet, target, nil)
	}
	if err != nil {
		t.Fatalf("构造回调请求失败: %v", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := callbackClient().Do(req)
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

// TestBrowserLoginFlow 断言浏览器授权码流程：授权页参数、回调页面、授权码换令牌与
// 到 Minecraft 会话的完整链路。
func TestBrowserLoginFlow(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	login := browserLoginForTest(t, client)

	authorize, err := url.Parse(login.URL)
	if err != nil {
		t.Fatalf("解析授权页地址失败: %v", err)
	}
	if authorize.Scheme+"://"+authorize.Host+authorize.Path != stub.server.URL+"/oauth20_authorize.srf" {
		t.Errorf("授权页地址 = %q", login.URL)
	}
	query := authorize.Query()
	if got := query.Get("client_id"); got != "client-id" {
		t.Errorf("client_id = %q", got)
	}
	if got := query.Get("response_type"); got != "code" {
		t.Errorf("response_type = %q", got)
	}
	if got := query.Get("redirect_uri"); got != login.RedirectURI {
		t.Errorf("redirect_uri = %q，期望 %q", got, login.RedirectURI)
	}
	if got := query.Get("scope"); got != microsoftScope {
		t.Errorf("scope = %q", got)
	}
	// 对齐 HMCL OAuth.authenticateAuthorizationCode：授权页带 prompt=select_account。
	if got := query.Get("prompt"); got != "select_account" {
		t.Errorf("prompt = %q，期望 select_account", got)
	}
	if got := query.Get("state"); got != login.State {
		t.Errorf("state = %q，期望 %q", got, login.State)
	}
	if got := query.Get("code_challenge"); got != codeChallenge(login.CodeVerifier) {
		t.Errorf("code_challenge = %q", got)
	}
	if got := query.Get("code_challenge_method"); got != "S256" {
		t.Errorf("code_challenge_method = %q", got)
	}
	if !strings.HasPrefix(login.RedirectURI, "http://localhost:") ||
		!strings.HasSuffix(login.RedirectURI, "/auth-response") {
		t.Errorf("redirect_uri 形态不符: %q", login.RedirectURI)
	}

	// state 用 32 字节、code_verifier 用 64 字节随机数做 base64url（无填充）。
	if raw, err := base64.RawURLEncoding.DecodeString(login.State); err != nil || len(raw) != 32 {
		t.Errorf("state 不是 32 字节的 base64url: %q", login.State)
	}
	if raw, err := base64.RawURLEncoding.DecodeString(login.CodeVerifier); err != nil || len(raw) != 64 {
		t.Errorf("code_verifier 不是 64 字节的 base64url")
	}

	// 非回调路径返回 404。
	base := strings.TrimSuffix(login.RedirectURI, "/auth-response")
	if status, _ := callback(t, base+"/other", nil, nil); status != http.StatusNotFound {
		t.Errorf("未知路径的状态码 = %d", status)
	}

	// 浏览器回调带回授权码，页面提示可以关闭。
	status, page := callback(t, login.RedirectURI+"?code=auth-code&state="+url.QueryEscape(login.State),
		nil, map[string]string{"Accept-Language": "zh-CN,zh;q=0.9"})
	if status != http.StatusOK || !strings.Contains(page, "授权已完成") ||
		!strings.Contains(page, "请关闭此页面") {
		t.Errorf("回调页面不符（状态码 %d）: %s", status, page)
	}

	authorized := false
	login.OnAuthorized = func() { authorized = true }
	session, err := login.Wait(context.Background())
	if err != nil {
		t.Fatalf("Wait 失败: %v", err)
	}
	if !authorized {
		t.Error("未调用授权完成回调")
	}
	if session.AccessToken != "mc-token" || session.RefreshToken != "ms-refresh-code" {
		t.Errorf("会话令牌不符: %+v", session)
	}
	if session.UUID != "069a79f444e94726a5befca90e38aaf5" || session.Name != "Alex" {
		t.Errorf("会话档案不符: %+v", session)
	}

	form := stub.lastAuthForm()
	if form == nil {
		t.Fatal("未收到授权码换令牌请求")
	}
	want := map[string]string{
		"client_id":     "client-id",
		"code":          "auth-code",
		"grant_type":    authorizationCodeGrant,
		"code_verifier": login.CodeVerifier,
		"redirect_uri":  login.RedirectURI,
		"scope":         microsoftScope,
	}
	for key, value := range want {
		if got := form.Get(key); got != value {
			t.Errorf("换令牌表单 %s = %q，期望 %q", key, got, value)
		}
	}
}

// TestBrowserLoginPOSTCallback 断言回调也接受 POST 表单，且英文浏览器看到英文页面。
func TestBrowserLoginPOSTCallback(t *testing.T) {
	_, client := newMicrosoftStub(t)
	login := browserLoginForTest(t, client)

	form := url.Values{}
	form.Set("code", "auth-code")
	form.Set("state", login.State)
	status, page := callback(t, login.RedirectURI, form, map[string]string{"Accept-Language": "en-US,en;q=0.9"})
	if status != http.StatusOK || !strings.Contains(page, "Authorization complete") {
		t.Fatalf("英文回调页面不符（状态码 %d）: %s", status, page)
	}

	if _, err := login.Wait(context.Background()); err != nil {
		t.Fatalf("POST 回调后 Wait 失败: %v", err)
	}
}

// TestBrowserLoginStateMismatch 断言 state 不匹配时登录失败并给出中文提示。
func TestBrowserLoginStateMismatch(t *testing.T) {
	_, client := newMicrosoftStub(t)
	login := browserLoginForTest(t, client)

	status, page := callback(t, login.RedirectURI+"?code=auth-code&state=wrong", nil,
		map[string]string{"Accept-Language": "zh-CN"})
	if status != http.StatusOK || !strings.Contains(page, "授权失败") {
		t.Errorf("失败页面不符（状态码 %d）: %s", status, page)
	}
	if _, err := login.Wait(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "状态校验失败") {
		t.Fatalf("state 不匹配时应报错，实际: %v", err)
	}
}

// TestBrowserLoginMissingParams 断言缺少授权码或 state 时登录失败。
func TestBrowserLoginMissingParams(t *testing.T) {
	cases := []struct {
		name  string
		query string
		want  string
	}{
		{"缺少授权码", "?state=%s", "缺少授权码"},
		{"缺少 state", "?code=auth-code", "状态校验失败"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := newMicrosoftStub(t)
			login := browserLoginForTest(t, client)
			query := tc.query
			if strings.Contains(query, "%s") {
				query = strings.Replace(query, "%s", url.QueryEscape(login.State), 1)
			}
			callback(t, login.RedirectURI+query, nil, nil)
			if _, err := login.Wait(context.Background()); err == nil ||
				!strings.Contains(err.Error(), tc.want) {
				t.Fatalf("期望错误包含 %q，实际: %v", tc.want, err)
			}
		})
	}
}

// TestBrowserLoginTokenExpired 断言授权码失效（AADSTS70000）时提示重新登录。
func TestBrowserLoginTokenExpired(t *testing.T) {
	stub, client := newMicrosoftStub(t)
	stub.authExpired = true
	login := browserLoginForTest(t, client)

	callback(t, login.RedirectURI+"?code=old-code&state="+url.QueryEscape(login.State), nil, nil)
	if _, err := login.Wait(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "登录凭证已过期，请重新登录") {
		t.Fatalf("授权码失效时应提示重新登录，实际: %v", err)
	}
}

// TestBrowserLoginCanceled 断言取消上下文后 Wait 立即返回。
func TestBrowserLoginCanceled(t *testing.T) {
	_, client := newMicrosoftStub(t)
	client.CallbackPorts = []int{0}
	ctx, cancel := context.WithCancel(context.Background())
	login, err := client.StartBrowserLogin(ctx)
	if err != nil {
		t.Fatalf("StartBrowserLogin 失败: %v", err)
	}

	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err = login.Wait(ctx)
	if err == nil {
		t.Fatal("取消后应返回错误")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("取消后等待过久: %s", elapsed)
	}
}

// TestBrowserLoginCloseUnblocksWait 断言 Close 解除 Wait 的阻塞。
func TestBrowserLoginCloseUnblocksWait(t *testing.T) {
	_, client := newMicrosoftStub(t)
	login := browserLoginForTest(t, client)

	done := make(chan error, 1)
	go func() {
		_, err := login.Wait(context.Background())
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	login.Close()
	login.Close() // 可重复调用

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "已取消") {
			t.Fatalf("Close 后 Wait 应返回取消，实际: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close 未能解除 Wait 的阻塞")
	}
}

// TestBrowserLoginPortOccupied 断言回调端口被占用时按顺序改用下一个端口。
func TestBrowserLoginPortOccupied(t *testing.T) {
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("占用端口失败: %v", err)
	}
	defer busy.Close()
	busyPort := busy.Addr().(*net.TCPAddr).Port

	_, client := newMicrosoftStub(t)
	client.CallbackPorts = []int{busyPort, 0}
	login, err := client.StartBrowserLogin(context.Background())
	if err != nil {
		t.Fatalf("改用下一个端口失败: %v", err)
	}
	defer login.Close()
	addr, err := url.Parse(login.RedirectURI)
	if err != nil {
		t.Fatalf("解析回调地址失败: %v", err)
	}
	if addr.Port() == strconv.Itoa(busyPort) {
		t.Errorf("回调地址仍指向被占用的端口: %q", login.RedirectURI)
	}
	if addr.Hostname() != "localhost" {
		t.Errorf("回调地址的主机名 = %q", addr.Hostname())
	}

	// 全部端口都被占用时报错。
	client.CallbackPorts = []int{busyPort}
	if _, err := client.StartBrowserLogin(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "无法启动微软登录回调服务器") {
		t.Fatalf("端口全部被占用时应报错，实际: %v", err)
	}
}

// TestBrowserLoginDefaultClientID 断言未配置客户端 ID 时授权页使用内置的公共客户端 ID。
func TestBrowserLoginDefaultClientID(t *testing.T) {
	_, client := newMicrosoftStub(t)
	client.ClientID = ""
	login := browserLoginForTest(t, client)

	authorize, err := url.Parse(login.URL)
	if err != nil {
		t.Fatalf("解析授权页地址失败: %v", err)
	}
	if got := authorize.Query().Get("client_id"); got != DefaultMicrosoftClientID {
		t.Fatalf("授权页 client_id = %q，期望内置常量", got)
	}
}
