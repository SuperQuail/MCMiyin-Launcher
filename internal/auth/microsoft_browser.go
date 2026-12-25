package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// 浏览器授权码流程的常量。
const (
	// callbackPath 是本地回调服务器处理的路径；其它路径返回 404。
	callbackPath = "/auth-response"
	// callbackHTMLCloseDelay 是回调页面写回后延迟关闭回调服务器的时间，
	// 留给浏览器把页面显示出来。
	callbackHTMLCloseDelay = time.Second
	// callbackShutdownTimeout 是关闭回调服务器时等待在途请求结束的超时。
	callbackShutdownTimeout = time.Second
	// callbackReadHeaderTimeout 是回调服务器读取请求头的超时。
	callbackReadHeaderTimeout = 10 * time.Second
)

// DefaultCallbackPorts 返回浏览器授权流程默认依次尝试的本地回调端口（对齐 HMCL）。
func DefaultCallbackPorts() []int {
	return []int{29111, 29112, 29113, 29114, 29115}
}

// BrowserLogin 是一次浏览器授权码登录：本地回调服务器与授权页地址。
//
// 调用方把 URL 交给用户在浏览器打开；用户在授权页完成登录后，微软把浏览器重定向到
// RedirectURI，Wait 取到授权码并换到 Minecraft 会话。
type BrowserLogin struct {
	// URL 浏览器授权页地址（带 client_id、PKCE 与 state 参数）。
	URL string
	// RedirectURI 本地回调地址 http://localhost:<port>/auth-response。
	RedirectURI string
	// State 本次登录的 state 参数，回调必须带回同样的值。
	State string
	// CodeVerifier 本次登录的 PKCE code_verifier。
	CodeVerifier string
	// OnAuthorized 在收到授权码后、换取令牌前调用；可为 nil。
	OnAuthorized func()

	client    *MicrosoftClient
	server    *http.Server
	listeners []net.Listener
	result    chan callbackResult
	done      chan struct{}
	closeOnce sync.Once
}

// callbackResult 是回调服务器交给 Wait 的结果：授权码或错误。
type callbackResult struct {
	code string
	err  error
}

// StartBrowserLogin 启动本地回调服务器并生成浏览器授权页地址。
//
// 回调端口按 CallbackPorts 顺序尝试（为空时用 DefaultCallbackPorts，端口 0 表示由系统
// 分配）。ctx 取消时回调服务器随之关闭，Wait 立即返回。
//
// 授权页按 HMCL OAuth.authenticateAuthorizationCode 的形态拼装（带 prompt=select_account）。
func (c *MicrosoftClient) StartBrowserLogin(ctx context.Context) (*BrowserLogin, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	state, err := randomURLToken(32)
	if err != nil {
		return nil, fmt.Errorf("生成微软登录状态串失败：%w", err)
	}
	verifier, err := randomURLToken(64)
	if err != nil {
		return nil, fmt.Errorf("生成微软登录校验串失败：%w", err)
	}
	listeners, port, err := c.listenCallback()
	if err != nil {
		return nil, fmt.Errorf("无法启动微软登录回调服务器：%w", err)
	}

	login := &BrowserLogin{
		RedirectURI:  fmt.Sprintf("http://localhost:%d%s", port, callbackPath),
		State:        state,
		CodeVerifier: verifier,
		client:       c,
		listeners:    listeners,
		result:       make(chan callbackResult, 1),
		done:         make(chan struct{}),
	}
	login.URL = c.authorizeURL(login.RedirectURI, codeChallenge(verifier), state)

	mux := http.NewServeMux()
	mux.HandleFunc(callbackPath, login.serveCallback)
	login.server = &http.Server{Handler: mux, ReadHeaderTimeout: callbackReadHeaderTimeout}
	for _, ln := range listeners {
		go func(l net.Listener) { _ = login.server.Serve(l) }(ln)
	}

	// ctx 取消时关闭回调服务器，让 Wait 立刻醒来。
	go func() {
		select {
		case <-ctx.Done():
			login.Close()
		case <-login.done:
		}
	}()
	return login, nil
}

// Wait 等待浏览器回调带回授权码，用授权码换微软令牌，再走完 Xbox Live 认证链。
//
// ctx 取消、Close 被调用、回调参数不合法或令牌接口报错时返回中文错误。
func (b *BrowserLogin) Wait(ctx context.Context) (MicrosoftSession, error) {
	defer b.Close()

	var result callbackResult
	select {
	case result = <-b.result:
	case <-b.done:
		if err := ctx.Err(); err != nil {
			return MicrosoftSession{}, err
		}
		return MicrosoftSession{}, errors.New("微软账号登录已取消")
	case <-ctx.Done():
		return MicrosoftSession{}, ctx.Err()
	}
	if result.err != nil {
		return MicrosoftSession{}, result.err
	}
	if b.OnAuthorized != nil {
		b.OnAuthorized()
	}

	accessToken, refreshToken, err := b.client.exchangeAuthorizationCode(ctx, result.code, b.CodeVerifier, b.RedirectURI)
	if err != nil {
		return MicrosoftSession{}, err
	}
	return b.client.Authenticate(ctx, accessToken, refreshToken)
}

// Close 关闭回调服务器并解除 Wait 的阻塞；可重复调用。
func (b *BrowserLogin) Close() {
	b.closeOnce.Do(func() {
		close(b.done)
		if b.server != nil {
			ctx, cancel := context.WithTimeout(context.Background(), callbackShutdownTimeout)
			defer cancel()
			_ = b.server.Shutdown(ctx)
			_ = b.server.Close()
		}
		for _, ln := range b.listeners {
			_ = ln.Close()
		}
	})
}

// serveCallback 处理浏览器的回调请求。
//
// GET 与 POST 表单都接受：权限参数从查询串与表单里取（ParseForm 会合并两者）。
// 处理结果先写回 HTML 页面，再交给 Wait，避免关闭服务器时截断页面。
func (b *BrowserLogin) serveCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "", http.StatusNotFound)
		return
	}
	_ = r.ParseForm()
	code := strings.TrimSpace(r.Form.Get("code"))
	state := strings.TrimSpace(r.Form.Get("state"))

	var result callbackResult
	switch {
	case code == "":
		result.err = errors.New("微软登录回调缺少授权码")
	case state == "":
		result.err = errors.New("微软登录回调状态校验失败，请重新登录")
	case state != b.State:
		result.err = errors.New("微软登录回调状态校验失败，请重新登录")
	default:
		result.code = code
	}

	detail := ""
	if result.err != nil {
		detail = result.err.Error()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, microsoftAuthPage(preferredLang(r.Header.Get("Accept-Language")), result.err == nil, detail))

	select {
	case b.result <- result:
	default:
	}
	go func() {
		select {
		case <-time.After(callbackHTMLCloseDelay):
			b.Close()
		case <-b.done:
		}
	}()
}

// authorizeURL 拼出浏览器授权页地址（对齐 HMCL OAuth.authenticateAuthorizationCode）。
func (c *MicrosoftClient) authorizeURL(redirectURI, challenge, state string) string {
	params := url.Values{}
	params.Set("client_id", c.effectiveClientID())
	params.Set("response_type", "code")
	params.Set("redirect_uri", redirectURI)
	params.Set("scope", microsoftScope)
	// 对齐 HMCL OAuth.authenticateAuthorizationCode：授权页要求重新选择账号。
	params.Set("prompt", "select_account")
	params.Set("code_challenge", challenge)
	params.Set("state", state)
	params.Set("code_challenge_method", "S256")

	base := strings.TrimSpace(c.Endpoints.Authorize)
	if base == "" {
		base = DefaultMicrosoftEndpoints().Authorize
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + params.Encode()
}

// exchangeAuthorizationCode 用授权码换微软账号的访问令牌与 refresh_token。
func (c *MicrosoftClient) exchangeAuthorizationCode(ctx context.Context, code, verifier, redirectURI string) (accessToken, refreshToken string, err error) {
	form := url.Values{}
	form.Set("client_id", c.effectiveClientID())
	form.Set("code", code)
	form.Set("grant_type", authorizationCodeGrant)
	form.Set("code_verifier", verifier)
	form.Set("redirect_uri", redirectURI)
	form.Set("scope", microsoftScope)

	status, body, err := c.do(ctx, http.MethodPost, c.Endpoints.LiveToken,
		"application/x-www-form-urlencoded", []byte(form.Encode()),
		map[string]string{"Accept": "application/json"})
	if err != nil {
		return "", "", fmt.Errorf("微软账号登录失败：%w", err)
	}

	var token tokenResponse
	parseErr := json.Unmarshal(body, &token)
	if status == http.StatusOK && parseErr == nil && strings.TrimSpace(token.AccessToken) != "" {
		return token.AccessToken, token.RefreshToken, nil
	}
	// 授权码已经用过或过期时，微软的错误描述里带 AADSTS70000。
	if token.Error == "invalid_grant" && strings.Contains(token.ErrorDesc, "AADSTS70000") {
		return "", "", errors.New("微软账号登录凭证已过期，请重新登录")
	}
	return "", "", fmt.Errorf("微软账号登录失败：%s", describeOAuthError(status, body))
}

// listenCallback 依次尝试回调端口，返回已建立的监听与端口。
//
// 同一端口上会同时监听 IPv4 与 IPv6 回环地址：浏览器的 localhost 可能解析到任一
// 地址，只监听其中一个会让回调连不上。IPv6 不可用时只用 IPv4。
func (c *MicrosoftClient) listenCallback() ([]net.Listener, int, error) {
	ports := c.CallbackPorts
	if len(ports) == 0 {
		ports = DefaultCallbackPorts()
	}
	var lastErr error
	for _, port := range ports {
		listeners, actual, err := listenLocalPort(port)
		if err != nil {
			lastErr = err
			continue
		}
		return listeners, actual, nil
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的回调端口")
	}
	return nil, 0, lastErr
}

// listenLocalPort 在指定端口的回环地址上建立监听：IPv4 必选，IPv6 可用时一并监听。
func listenLocalPort(port int) ([]net.Listener, int, error) {
	v4, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, 0, err
	}
	actual := v4.Addr().(*net.TCPAddr).Port
	listeners := []net.Listener{v4}
	if v6, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", actual)); err == nil {
		listeners = append(listeners, v6)
	}
	return listeners, actual, nil
}

// randomURLToken 生成 size 字节随机数的 base64url（无填充）字符串。
func randomURLToken(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// codeChallenge 按 RFC 7636 的 S256 方式计算 code_challenge。
func codeChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
