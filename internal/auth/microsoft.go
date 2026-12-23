package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 微软登录（OAuth 2.0 设备码流程 + Xbox Live 认证链）的常量。
const (
	// microsoftScope 是设备码与刷新令牌请求的 scope：XboxLive.signin 用于换取
	// Xbox Live 令牌，offline_access 用于拿到 refresh_token。
	microsoftScope = "XboxLive.signin offline_access"
	// deviceCodeGrant 是设备码轮询换令牌时的 grant_type。
	deviceCodeGrant = "urn:ietf:params:oauth:grant-type:device_code"
	// refreshTokenGrant 是刷新令牌时的 grant_type。
	refreshTokenGrant = "refresh_token"
	// defaultMicrosoftTimeout 是单次请求的超时。
	defaultMicrosoftTimeout = 20 * time.Second
	// defaultPollInterval 是设备码轮询的默认间隔（接口未给出 interval 时使用）。
	defaultPollInterval = 5 * time.Second
	// slowDownIncrement 是接口返回 slow_down 时增加的轮询间隔。
	slowDownIncrement = 5 * time.Second
	// maxMicrosoftResponseBytes 是响应体读取上限。
	maxMicrosoftResponseBytes = 1 << 20
	// defaultMinecraftTokenTTL 是 Minecraft 访问令牌的默认有效期（接口未给 expires_in 时）。
	defaultMinecraftTokenTTL = 24 * time.Hour
)

// Xbox Live 认证失败的常见错误码（对齐 HMCL MicrosoftService.XboxAuthorizationException）。
const (
	xerrBanned             = 2148916227 // 账号已被 Xbox Live 封禁
	xerrMissingXboxAccount = 2148916233 // 没有 Xbox 账户
	xerrCountryUnavailable = 2148916235 // 所在国家/地区不支持 Xbox Live
	xerrAddFamily          = 2148916238 // 未成年账号需要加入家庭组
)

// MicrosoftEndpoints 是微软登录链路各步骤的接口地址。
//
// 默认值是官方地址；单测把它们指向 httptest 假服务。
type MicrosoftEndpoints struct {
	// DeviceCode 是设备码申请接口。
	DeviceCode string
	// Token 是设备码轮询与刷新令牌共用的令牌接口。
	Token string
	// XboxLive 是 Xbox Live 用户认证接口。
	XboxLive string
	// XSTS 是 XSTS 授权接口。
	XSTS string
	// MinecraftLogin 是用 XSTS 令牌换 Minecraft 访问令牌的接口。
	MinecraftLogin string
	// MinecraftProfile 是查询 Minecraft 档案（UUID 与玩家名）的接口。
	MinecraftProfile string
}

// DefaultMicrosoftEndpoints 返回微软登录链路的官方接口地址。
func DefaultMicrosoftEndpoints() MicrosoftEndpoints {
	return MicrosoftEndpoints{
		DeviceCode:       "https://login.microsoftonline.com/consumers/oauth2/v2.0/devicecode",
		Token:            "https://login.microsoftonline.com/consumers/oauth2/v2.0/token",
		XboxLive:         "https://user.auth.xboxlive.com/user/authenticate",
		XSTS:             "https://xsts.auth.xboxlive.com/xsts/authorize",
		MinecraftLogin:   "https://api.minecraftservices.com/authentication/login_with_xbox",
		MinecraftProfile: "https://api.minecraftservices.com/minecraft/profile",
	}
}

// MicrosoftClient 执行微软账号登录：设备码申请、轮询换令牌、Xbox Live 认证链。
//
// 登录成功后得到的 Minecraft 访问令牌、refresh_token、过期时间与玩家档案由调用方
// 以 Account 的形式写回 accounts.json。
type MicrosoftClient struct {
	// HTTP 发请求用的客户端；nil 时用带超时的默认客户端。
	HTTP *http.Client
	// Endpoints 各步骤的接口地址。
	Endpoints MicrosoftEndpoints
	// ClientID 是 Azure 应用（客户端）ID，来自启动器设置。
	ClientID string
	// Timeout 是单次请求的超时，<= 0 时用 defaultMicrosoftTimeout。
	Timeout time.Duration

	// intervalUnit 是 DeviceCode.Interval 的时间单位（正常为秒），单测里调小以加快轮询。
	intervalUnit time.Duration
}

// NewMicrosoftClient 创建使用官方接口地址的微软登录客户端。
func NewMicrosoftClient(httpClient *http.Client) *MicrosoftClient {
	return &MicrosoftClient{
		HTTP:      httpClient,
		Endpoints: DefaultMicrosoftEndpoints(),
		Timeout:   defaultMicrosoftTimeout,
	}
}

// DeviceCode 是设备码登录第一步的返回结果：用户在浏览器里输入 UserCode 完成授权，
// 启动器同时按 Interval 轮询令牌接口。
type DeviceCode struct {
	// DeviceCode 设备码（轮询令牌接口时使用，不展示给用户）。
	DeviceCode string `json:"device_code"`
	// UserCode 用户在验证页面输入的短码。
	UserCode string `json:"user_code"`
	// VerificationURI 用户要打开的验证页面地址。
	VerificationURI string `json:"verification_uri"`
	// Interval 轮询间隔（秒）。
	Interval int `json:"interval"`
	// ExpiresIn 设备码的有效期（秒）。
	ExpiresIn int `json:"expires_in"`
}

// MicrosoftSession 是一次微软登录得到的 Minecraft 会话。
type MicrosoftSession struct {
	// AccessToken Minecraft 访问令牌。
	AccessToken string
	// RefreshToken 微软账号的 refresh_token，用于过期后重新换取令牌。
	RefreshToken string
	// ExpiresAt Minecraft 访问令牌的过期时间（unix 毫秒）。
	ExpiresAt int64
	// UUID Minecraft 档案的玩家 UUID（不带横线的 32 位十六进制，与官方接口一致）。
	UUID string
	// Name 玩家名。
	Name string
}

// Account 把会话转成账号记录（类型 microsoft，id 用玩家 UUID）。
func (s MicrosoftSession) Account() Account {
	return Account{
		ID:           s.UUID,
		Type:         TypeMicrosoft,
		Name:         s.Name,
		UUID:         s.UUID,
		AccessToken:  s.AccessToken,
		RefreshToken: s.RefreshToken,
		ExpiresAt:    s.ExpiresAt,
	}
}

// StartDeviceCode 申请设备码：返回用户要输入的口令与验证页面地址。
func (c *MicrosoftClient) StartDeviceCode(ctx context.Context) (DeviceCode, error) {
	if strings.TrimSpace(c.ClientID) == "" {
		return DeviceCode{}, errors.New("未配置微软登录客户端 ID，请在设置中填写")
	}

	form := url.Values{}
	form.Set("client_id", c.ClientID)
	form.Set("scope", microsoftScope)

	status, body, err := c.do(ctx, http.MethodPost, c.Endpoints.DeviceCode,
		"application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	if err != nil {
		return DeviceCode{}, fmt.Errorf("申请微软登录设备码失败：%w", err)
	}
	if status != http.StatusOK {
		return DeviceCode{}, fmt.Errorf("申请微软登录设备码失败：%s", describeOAuthError(status, body))
	}

	var code DeviceCode
	if err := json.Unmarshal(body, &code); err != nil {
		return DeviceCode{}, fmt.Errorf("解析微软登录设备码响应失败：%w", err)
	}
	if strings.TrimSpace(code.DeviceCode) == "" || strings.TrimSpace(code.UserCode) == "" {
		return DeviceCode{}, errors.New("微软登录返回的设备码不完整，请稍后重试")
	}
	if code.Interval <= 0 {
		code.Interval = int(defaultPollInterval / time.Second)
	}
	return code, nil
}

// WaitForLogin 按设备码的间隔轮询令牌接口，直到用户在浏览器里完成授权。
//
// 接口返回 authorization_pending 时继续等待；slow_down 时加长间隔；
// expired_token / authorization_declined 结束并返回中文错误。ctx 取消时返回 ctx.Err()。
func (c *MicrosoftClient) WaitForLogin(ctx context.Context, code DeviceCode) (MicrosoftSession, error) {
	if strings.TrimSpace(c.ClientID) == "" {
		return MicrosoftSession{}, errors.New("未配置微软登录客户端 ID，请在设置中填写")
	}
	if strings.TrimSpace(code.DeviceCode) == "" {
		return MicrosoftSession{}, errors.New("缺少设备码，请重新开始微软账号登录")
	}

	interval := c.pollInterval(code.Interval)
	for {
		if err := sleepContext(ctx, interval); err != nil {
			return MicrosoftSession{}, err
		}

		accessToken, refreshToken, err := c.pollToken(ctx, code.DeviceCode)
		if err != nil {
			var pending *deviceCodePendingError
			if errors.As(err, &pending) {
				if pending.slowDown {
					interval += c.unit() * 5
				}
				continue
			}
			return MicrosoftSession{}, err
		}
		return c.Authenticate(ctx, accessToken, refreshToken)
	}
}

// Refresh 用 refresh_token 重新换取微软令牌，再走一遍 Xbox Live 认证链。
//
// 刷新失败（refresh_token 已失效）时返回可操作的错误，提示用户重新登录。
func (c *MicrosoftClient) Refresh(ctx context.Context, refreshToken string) (MicrosoftSession, error) {
	if strings.TrimSpace(c.ClientID) == "" {
		return MicrosoftSession{}, errors.New("未配置微软登录客户端 ID，请在设置中填写")
	}
	if strings.TrimSpace(refreshToken) == "" {
		return MicrosoftSession{}, errors.New("微软账号登录已过期，请重新登录")
	}

	form := url.Values{}
	form.Set("client_id", c.ClientID)
	form.Set("grant_type", refreshTokenGrant)
	form.Set("refresh_token", refreshToken)
	form.Set("scope", microsoftScope)

	status, body, err := c.do(ctx, http.MethodPost, c.Endpoints.Token,
		"application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	if err != nil {
		return MicrosoftSession{}, fmt.Errorf("刷新微软账号登录失败：%w", err)
	}
	if status != http.StatusOK {
		return MicrosoftSession{}, fmt.Errorf("微软账号登录已过期，请重新登录（%s）", describeOAuthError(status, body))
	}

	var token tokenResponse
	if err := json.Unmarshal(body, &token); err != nil {
		return MicrosoftSession{}, fmt.Errorf("解析微软登录响应失败：%w", err)
	}
	if strings.TrimSpace(token.AccessToken) == "" {
		return MicrosoftSession{}, errors.New("微软账号登录已过期，请重新登录")
	}
	return c.Authenticate(ctx, token.AccessToken, token.RefreshToken)
}

// Authenticate 用微软账号的访问令牌走完 Xbox Live → XSTS → Minecraft 认证链，
// 取到 Minecraft 访问令牌与玩家档案。
func (c *MicrosoftClient) Authenticate(ctx context.Context, msAccessToken, refreshToken string) (MicrosoftSession, error) {
	if strings.TrimSpace(msAccessToken) == "" {
		return MicrosoftSession{}, errors.New("缺少微软账号访问令牌，请重新登录")
	}

	xboxToken, uhs, err := c.authenticateXboxLive(ctx, msAccessToken)
	if err != nil {
		return MicrosoftSession{}, err
	}
	xstsToken, err := c.authorizeXSTS(ctx, xboxToken)
	if err != nil {
		return MicrosoftSession{}, err
	}
	accessToken, expiresIn, err := c.loginWithXbox(ctx, uhs, xstsToken)
	if err != nil {
		return MicrosoftSession{}, err
	}
	profileID, profileName, err := c.minecraftProfile(ctx, accessToken)
	if err != nil {
		return MicrosoftSession{}, err
	}

	ttl := time.Duration(expiresIn) * time.Second
	if ttl <= 0 {
		ttl = defaultMinecraftTokenTTL
	}
	return MicrosoftSession{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresAt:    time.Now().Add(ttl).UnixMilli(),
		UUID:         profileID,
		Name:         profileName,
	}, nil
}

// tokenResponse 是微软令牌接口的成功响应。
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

// pollToken 用设备码换一次令牌。
//
// 用户还没完成授权时返回 deviceCodePendingError（由 WaitForLogin 继续轮询），
// 其余情况返回中文错误。
func (c *MicrosoftClient) pollToken(ctx context.Context, deviceCode string) (accessToken, refreshToken string, err error) {
	form := url.Values{}
	form.Set("client_id", c.ClientID)
	form.Set("grant_type", deviceCodeGrant)
	form.Set("device_code", deviceCode)

	status, body, err := c.do(ctx, http.MethodPost, c.Endpoints.Token,
		"application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	if err != nil {
		return "", "", fmt.Errorf("微软登录轮询失败：%w", err)
	}

	var token tokenResponse
	parseErr := json.Unmarshal(body, &token)
	if status == http.StatusOK && parseErr == nil && strings.TrimSpace(token.AccessToken) != "" {
		return token.AccessToken, token.RefreshToken, nil
	}

	switch token.Error {
	case "authorization_pending":
		return "", "", &deviceCodePendingError{}
	case "slow_down":
		return "", "", &deviceCodePendingError{slowDown: true}
	case "expired_token", "code_expired":
		return "", "", errors.New("微软登录码已过期，请重新开始登录")
	case "authorization_declined":
		return "", "", errors.New("已取消微软账号登录")
	case "bad_verification_code":
		return "", "", errors.New("微软登录码无效，请重新开始登录")
	case "":
		return "", "", fmt.Errorf("微软登录失败：%s", describeOAuthError(status, body))
	default:
		return "", "", fmt.Errorf("微软登录失败：%s", describeOAuthError(status, body))
	}
}

// deviceCodePendingError 表示用户还没有在浏览器里完成授权（继续轮询）。
type deviceCodePendingError struct {
	slowDown bool
}

func (e *deviceCodePendingError) Error() string { return "等待用户完成微软账号授权" }

// xboxResponse 是 Xbox Live 与 XSTS 认证接口的响应。
type xboxResponse struct {
	Token         string `json:"Token"`
	DisplayClaims struct {
		XUI []struct {
			UHS string `json:"uhs"`
			XID string `json:"xid"`
		} `json:"xui"`
	} `json:"DisplayClaims"`
	XErr     int64  `json:"XErr"`
	Message  string `json:"Message"`
	Redirect string `json:"Redirect"`
}

// authenticateXboxLive 用微软账号访问令牌换 Xbox Live 令牌与用户哈希（uhs）。
func (c *MicrosoftClient) authenticateXboxLive(ctx context.Context, msAccessToken string) (token, uhs string, err error) {
	payload := map[string]any{
		"Properties": map[string]any{
			"AuthMethod": "RPS",
			"SiteName":   "user.auth.xboxlive.com",
			"RpsTicket":  "d=" + msAccessToken,
		},
		"RelyingParty": "http://auth.xboxlive.com",
		"TokenType":    "JWT",
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", "", err
	}
	status, body, err := c.do(ctx, http.MethodPost, c.Endpoints.XboxLive, "application/json", data,
		map[string]string{"Accept": "application/json"})
	if err != nil {
		return "", "", fmt.Errorf("Xbox Live 认证失败：%w", err)
	}

	var resp xboxResponse
	_ = json.Unmarshal(body, &resp)
	if status != http.StatusOK || strings.TrimSpace(resp.Token) == "" {
		if resp.XErr != 0 {
			return "", "", xboxError(resp.XErr)
		}
		return "", "", fmt.Errorf("Xbox Live 认证失败：%s", describeXboxError(status, body))
	}
	if len(resp.DisplayClaims.XUI) == 0 || strings.TrimSpace(resp.DisplayClaims.XUI[0].UHS) == "" {
		return "", "", errors.New("Xbox Live 认证响应缺少用户信息，请稍后重试")
	}
	return resp.Token, resp.DisplayClaims.XUI[0].UHS, nil
}

// authorizeXSTS 用 Xbox Live 令牌换 XSTS 令牌。
func (c *MicrosoftClient) authorizeXSTS(ctx context.Context, xboxToken string) (string, error) {
	payload := map[string]any{
		"Properties": map[string]any{
			"SandboxId":  "RETAIL",
			"UserTokens": []string{xboxToken},
		},
		"RelyingParty": "rp://api.minecraftservices.com/",
		"TokenType":    "JWT",
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	status, body, err := c.do(ctx, http.MethodPost, c.Endpoints.XSTS, "application/json", data,
		map[string]string{"Accept": "application/json"})
	if err != nil {
		return "", fmt.Errorf("XSTS 授权失败：%w", err)
	}

	var resp xboxResponse
	_ = json.Unmarshal(body, &resp)
	if status != http.StatusOK || strings.TrimSpace(resp.Token) == "" {
		if resp.XErr != 0 {
			return "", xboxError(resp.XErr)
		}
		return "", fmt.Errorf("XSTS 授权失败：%s", describeXboxError(status, body))
	}
	return resp.Token, nil
}

// loginWithXbox 用 XSTS 令牌换 Minecraft 访问令牌。
func (c *MicrosoftClient) loginWithXbox(ctx context.Context, uhs, xstsToken string) (string, int, error) {
	payload := map[string]any{
		"identityToken": "XBL3.0 x=" + uhs + ";" + xstsToken,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", 0, err
	}
	status, body, err := c.do(ctx, http.MethodPost, c.Endpoints.MinecraftLogin, "application/json", data,
		map[string]string{"Accept": "application/json"})
	if err != nil {
		return "", 0, fmt.Errorf("Minecraft 登录失败：%w", err)
	}
	if status != http.StatusOK {
		return "", 0, fmt.Errorf("Minecraft 登录失败：%s", describeXboxError(status, body))
	}

	var resp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", 0, fmt.Errorf("解析 Minecraft 登录响应失败：%w", err)
	}
	if strings.TrimSpace(resp.AccessToken) == "" {
		return "", 0, errors.New("Minecraft 登录响应缺少访问令牌，请稍后重试")
	}
	return resp.AccessToken, resp.ExpiresIn, nil
}

// minecraftProfile 查询 Minecraft 档案，返回玩家 UUID 与玩家名。
//
// 该账号没有 Minecraft Java 版档案时接口返回 404，这里给出可操作的中文提示。
func (c *MicrosoftClient) minecraftProfile(ctx context.Context, accessToken string) (id, name string, err error) {
	status, body, err := c.do(ctx, http.MethodGet, c.Endpoints.MinecraftProfile, "", nil,
		map[string]string{
			"Accept":        "application/json",
			"Authorization": "Bearer " + accessToken,
		})
	if err != nil {
		return "", "", fmt.Errorf("查询 Minecraft 档案失败：%w", err)
	}
	if status == http.StatusNotFound {
		return "", "", errors.New("该微软账号没有 Minecraft Java 版档案")
	}
	if status != http.StatusOK {
		return "", "", fmt.Errorf("查询 Minecraft 档案失败：%s", describeXboxError(status, body))
	}

	var resp struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", "", fmt.Errorf("解析 Minecraft 档案响应失败：%w", err)
	}
	if strings.TrimSpace(resp.ID) == "" || strings.TrimSpace(resp.Name) == "" {
		return "", "", errors.New("该微软账号没有 Minecraft Java 版档案")
	}
	return strings.TrimSpace(resp.ID), strings.TrimSpace(resp.Name), nil
}

// xboxError 把 Xbox Live 错误码翻译成中文提示。
func xboxError(code int64) error {
	switch code {
	case xerrMissingXboxAccount:
		return fmt.Errorf("该微软账号没有 Xbox 账户，请先在 xbox.com 创建 Xbox 账户（错误码 %d）", code)
	case xerrAddFamily:
		return fmt.Errorf("该微软账号是未成年账号，需要由成年账号将其加入微软家庭组（错误码 %d）", code)
	case xerrCountryUnavailable:
		return fmt.Errorf("该微软账号所在的国家或地区不支持 Xbox Live（错误码 %d）", code)
	case xerrBanned:
		return fmt.Errorf("该微软账号已被 Xbox Live 封禁（错误码 %d）", code)
	default:
		return fmt.Errorf("Xbox Live 认证失败（错误码 %d）", code)
	}
}

// describeOAuthError 从 OAuth 错误响应里提取可读原因。
func describeOAuthError(status int, body []byte) string {
	var resp tokenResponse
	if err := json.Unmarshal(body, &resp); err == nil {
		reason := strings.TrimSpace(resp.ErrorDesc)
		if reason == "" {
			reason = strings.TrimSpace(resp.Error)
		}
		if reason != "" {
			return fmt.Sprintf("HTTP %d：%s", status, reason)
		}
	}
	return fmt.Sprintf("HTTP %d", status)
}

// describeXboxError 从 Xbox / Minecraft 服务的错误响应里提取可读原因。
func describeXboxError(status int, body []byte) string {
	var resp struct {
		Message     string `json:"Message"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"errorMessage"`
		DeveloperMe string `json:"developerMessage"`
	}
	if err := json.Unmarshal(body, &resp); err == nil {
		for _, text := range []string{resp.ErrorDesc, resp.DeveloperMe, resp.Message, resp.Error} {
			if strings.TrimSpace(text) != "" {
				return fmt.Sprintf("HTTP %d：%s", status, strings.TrimSpace(text))
			}
		}
	}
	return fmt.Sprintf("HTTP %d", status)
}

// pollInterval 把设备码的 interval（秒）换算成等待时长。
func (c *MicrosoftClient) pollInterval(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = int(defaultPollInterval / time.Second)
	}
	return time.Duration(seconds) * c.unit()
}

// unit 返回轮询间隔的时间单位（正常为秒）。
func (c *MicrosoftClient) unit() time.Duration {
	if c.intervalUnit > 0 {
		return c.intervalUnit
	}
	return time.Second
}

// do 发一次 HTTP 请求并读回响应体（最多 maxMicrosoftResponseBytes 字节）。
func (c *MicrosoftClient) do(ctx context.Context, method, rawURL, contentType string, body []byte, headers map[string]string) (int, []byte, error) {
	if strings.TrimSpace(rawURL) == "" {
		return 0, nil, errors.New("接口地址为空")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultMicrosoftTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, rawURL, reader)
	if err != nil {
		return 0, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("User-Agent", userAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return 0, nil, cerr
		}
		return 0, nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMicrosoftResponseBytes))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, data, nil
}

// httpClient 返回实际使用的 HTTP 客户端。
func (c *MicrosoftClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{}
}

// sleepContext 等待 d，期间 ctx 取消会立刻返回 ctx.Err()。
func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
