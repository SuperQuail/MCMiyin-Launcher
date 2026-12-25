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

// 微软登录（OAuth 2.0 授权 + Xbox Live 认证链）的常量。
const (
	// DefaultMicrosoftClientID 是内置的 Azure 应用（客户端）ID，取自 HMCL 官方包的
	// hmcl.microsoft.auth.id（公共 native 客户端，不含机密）。
	DefaultMicrosoftClientID = "6a3728d6-27a3-4180-99bb-479895b8f88e"
	// microsoftScope 是授权与刷新令牌请求的 scope：XboxLive.signin 用于换取
	// Xbox Live 令牌，offline_access 用于拿到 refresh_token。
	microsoftScope = "XboxLive.signin offline_access"
	// authorizationCodeGrant 是授权码换取令牌时的 grant_type。
	authorizationCodeGrant = "authorization_code"
	// deviceCodeGrant 是设备码轮询换令牌时的 grant_type。
	deviceCodeGrant = "urn:ietf:params:oauth:grant-type:device_code"
	// refreshTokenGrant 是刷新令牌时的 grant_type。
	refreshTokenGrant = "refresh_token"
	// defaultMicrosoftTimeout 是单次请求的超时。
	defaultMicrosoftTimeout = 20 * time.Second
	// microsoftMaxAttempts 是单次调用遇到瞬时网络错误或 5xx 时的最多尝试次数。
	// 对齐 HMCL OAuth / MicrosoftService 的 .retry(5)。
	microsoftMaxAttempts = 5
	// defaultPollInterval 是设备码轮询的默认间隔（接口未给出 interval 时使用）。
	defaultPollInterval = 5 * time.Second
	// slowDownIncrement 是接口返回 slow_down 时增加的轮询间隔（秒）。
	slowDownIncrement = 5
	// maxDeviceCodeWaitSeconds 是等待用户在设备码页面上完成授权的最长秒数
	// （对齐 HMCL：取 expires_in 与 900 的较小值）。
	maxDeviceCodeWaitSeconds = 900
	// maxMicrosoftResponseBytes 是响应体读取上限。
	maxMicrosoftResponseBytes = 1 << 20
	// defaultMinecraftTokenTTL 是 Minecraft 访问令牌的默认有效期（接口未给 expires_in 时）。
	defaultMinecraftTokenTTL = 24 * time.Hour
)

// 设备码流程的验证页地址。验证页是该地址时，二维码与跳转链接要带上用户码
// （对齐 HMCL 的 scanUri）。
const microsoftDeviceLinkBase = "https://www.microsoft.com/link"

// Xbox Live 认证失败的常见错误码（对齐 HMCL MicrosoftService.XboxAuthorizationException）。
const (
	xerrBanned             = 2148916227 // 账号已被 Xbox Live 封禁
	xerrMissingXboxAccount = 2148916233 // 没有 Xbox 账户
	xerrCountryUnavailable = 2148916235 // 所在国家/地区不支持 Xbox Live
	xerrMinorVerification  = 2148916236 // 未成年账号需要完成成年验证
	xerrMinorVerification2 = 2148916237 // 未成年账号需要完成成年验证
	xerrAddFamily          = 2148916238 // 未成年账号需要加入家庭组
)

// MicrosoftEndpoints 是微软登录链路各步骤的接口地址。
//
// 默认值是官方地址；单测把它们指向 httptest 假服务。
type MicrosoftEndpoints struct {
	// Authorize 是浏览器授权页地址（授权码流程）。
	Authorize string
	// LiveToken 是授权码换取令牌的接口（授权码流程）。
	LiveToken string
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
	// MinecraftEntitlements 是查询游戏拥有权（购买记录）的接口。
	MinecraftEntitlements string
	// MinecraftProfile 是查询 Minecraft 档案（UUID 与玩家名）的接口。
	MinecraftProfile string
	// MinecraftLicense 是查询许可证（拥有权明细）的接口；空时用官方地址。
	MinecraftLicense string
	// MinecraftSkinUpload 是上传皮肤（multipart）的接口；空时用官方地址。
	MinecraftSkinUpload string
}

// DefaultMicrosoftEndpoints 返回微软登录链路的官方接口地址。
func DefaultMicrosoftEndpoints() MicrosoftEndpoints {
	return MicrosoftEndpoints{
		Authorize:             "https://login.live.com/oauth20_authorize.srf",
		LiveToken:             "https://login.live.com/oauth20_token.srf",
		DeviceCode:            "https://login.microsoftonline.com/consumers/oauth2/v2.0/devicecode",
		Token:                 "https://login.microsoftonline.com/consumers/oauth2/v2.0/token",
		XboxLive:              "https://user.auth.xboxlive.com/user/authenticate",
		XSTS:                  "https://xsts.auth.xboxlive.com/xsts/authorize",
		MinecraftLogin:        "https://api.minecraftservices.com/authentication/login_with_xbox",
		MinecraftEntitlements: "https://api.minecraftservices.com/entitlements/mcstore",
		MinecraftProfile:      "https://api.minecraftservices.com/minecraft/profile",
		MinecraftLicense:      defaultMinecraftLicenseURL,
		MinecraftSkinUpload:   minecraftSkinUploadURL,
	}
}

// MicrosoftClient 执行微软账号登录：授权码或设备码换取微软令牌，再走 Xbox Live
// 认证链取到 Minecraft 会话。
//
// 登录成功后得到的 Minecraft 访问令牌、refresh_token、过期时间与玩家档案由调用方
// 以 Account 的形式写回 accounts.json。
type MicrosoftClient struct {
	// HTTP 发请求用的客户端；nil 时用带超时的默认客户端。
	HTTP *http.Client
	// Endpoints 各步骤的接口地址。
	Endpoints MicrosoftEndpoints
	// ClientID 是 Azure 应用（客户端）ID；为空时用 DefaultMicrosoftClientID。
	ClientID string
	// Timeout 是单次请求的超时，<= 0 时用 defaultMicrosoftTimeout。
	Timeout time.Duration
	// CallbackPorts 是浏览器授权流程按顺序尝试的本地回调端口；为空时用
	// DefaultCallbackPorts（29111–29115）。端口 0 表示由系统分配空闲端口。
	CallbackPorts []int

	// intervalUnit 是 DeviceCode.Interval 的时间单位（正常为秒），单测里调小以加快轮询。
	intervalUnit time.Duration
	// expiryUnit 是设备码最长等待时间的时间单位（正常为秒），单测里调小以加快超时测试。
	expiryUnit time.Duration
}

// effectiveClientID 返回实际使用的客户端 ID：显式配置优先，否则用内置的公共客户端 ID。
func (c *MicrosoftClient) effectiveClientID() string {
	if id := strings.TrimSpace(c.ClientID); id != "" {
		return id
	}
	return DefaultMicrosoftClientID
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

// ScanURL 返回二维码与跳转链接使用的地址：验证页是微软的通用链接页时带上用户码，
// 其它情况就是验证页地址本身（对齐 HMCL 的 scanUri）。
func (d DeviceCode) ScanURL() string {
	if strings.TrimSpace(d.VerificationURI) == microsoftDeviceLinkBase {
		return microsoftDeviceLinkBase + "?otc=" + url.QueryEscape(strings.TrimSpace(d.UserCode))
	}
	return d.VerificationURI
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
	form := url.Values{}
	form.Set("client_id", c.effectiveClientID())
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
func (c *MicrosoftClient) WaitForLogin(ctx context.Context, code DeviceCode) (MicrosoftSession, error) {
	return c.WaitForDeviceLogin(ctx, code, nil)
}

// WaitForDeviceLogin 按设备码的间隔轮询令牌接口，直到用户在浏览器里完成授权。
//
// 接口返回 authorization_pending 时继续等待；slow_down 时加长间隔；
// expired_token / authorization_declined 结束并返回中文错误。等待超过
// min(expires_in, 900) 秒按过期处理。onAuthorized 在拿到微软令牌后、进入 Xbox Live
// 认证链前调用（可为 nil），用来告知调用方用户已完成设备码授权。ctx 取消时返回
// ctx.Err()。
func (c *MicrosoftClient) WaitForDeviceLogin(ctx context.Context, code DeviceCode, onAuthorized func()) (MicrosoftSession, error) {
	if strings.TrimSpace(code.DeviceCode) == "" {
		return MicrosoftSession{}, errors.New("缺少设备码，请重新开始微软账号登录")
	}

	interval := c.pollInterval(code.Interval)
	deadline := time.Now().Add(c.deviceCodeWait(code.ExpiresIn))
	for {
		if err := sleepContext(ctx, interval); err != nil {
			return MicrosoftSession{}, err
		}
		if time.Now().After(deadline) {
			return MicrosoftSession{}, errors.New("微软登录码已过期，请重新开始登录")
		}

		accessToken, refreshToken, err := c.pollToken(ctx, code.DeviceCode)
		if err != nil {
			var pending *deviceCodePendingError
			if errors.As(err, &pending) {
				if pending.slowDown {
					interval += c.unit() * slowDownIncrement
				}
				continue
			}
			return MicrosoftSession{}, err
		}
		if onAuthorized != nil {
			onAuthorized()
		}
		return c.Authenticate(ctx, accessToken, refreshToken)
	}
}

// Refresh 用 refresh_token 重新换取微软令牌，再走一遍 Xbox Live 认证链。
//
// 刷新失败（refresh_token 已失效）时返回可操作的错误，提示用户重新登录。
func (c *MicrosoftClient) Refresh(ctx context.Context, refreshToken string) (MicrosoftSession, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return MicrosoftSession{}, errors.New("微软账号登录已过期，请重新登录")
	}

	form := url.Values{}
	form.Set("client_id", c.effectiveClientID())
	form.Set("grant_type", refreshTokenGrant)
	form.Set("refresh_token", refreshToken)
	// 对齐 HMCL OAuth.refresh：刷新请求只带 client_id / refresh_token / grant_type，
	// 不重复带 scope；并像 HMCL 一样请求 JSON 响应。
	status, body, err := c.do(ctx, http.MethodPost, c.Endpoints.Token,
		"application/x-www-form-urlencoded", []byte(form.Encode()),
		map[string]string{"Accept": "application/json"})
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
	xstsToken, err := c.authorizeXSTS(ctx, xboxToken, uhs)
	if err != nil {
		return MicrosoftSession{}, err
	}
	accessToken, expiresIn, err := c.loginWithXbox(ctx, uhs, xstsToken)
	if err != nil {
		return MicrosoftSession{}, err
	}
	if err := c.checkEntitlements(ctx, accessToken); err != nil {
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
	form.Set("client_id", c.effectiveClientID())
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
	if resp.XErr != 0 && (status != http.StatusOK || strings.TrimSpace(resp.Token) == "") {
		return "", "", xboxError(resp.XErr)
	}
	if status != http.StatusOK || strings.TrimSpace(resp.Token) == "" {
		if status == http.StatusBadRequest {
			return "", "", errors.New("Xbox Live 验证方式不受支持，请改用其他方式登录（错误码 400）")
		}
		return "", "", fmt.Errorf("Xbox Live 认证失败：%s", describeXboxError(status, body))
	}
	if len(resp.DisplayClaims.XUI) == 0 || strings.TrimSpace(resp.DisplayClaims.XUI[0].UHS) == "" {
		return "", "", errors.New("Xbox Live 认证响应缺少用户信息，请稍后重试")
	}
	return resp.Token, resp.DisplayClaims.XUI[0].UHS, nil
}

// authorizeXSTS 用 Xbox Live 令牌换 XSTS 令牌，并校验它与 Xbox Live 步骤给出的用户哈希一致。
//
// 对齐 HMCL MicrosoftService：XSTS 未授权时返回 401 且响应体里带 XErr，因此 401 也要
// 先按 XErr 翻译（否则用户只看到一句 HTTP 401）；XSTS 响应里的 uhs 必须与 Xbox Live
// 步骤一致，否则视为响应异常。
func (c *MicrosoftClient) authorizeXSTS(ctx context.Context, xboxToken, uhs string) (string, error) {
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
	if resp.XErr != 0 && (status != http.StatusOK || strings.TrimSpace(resp.Token) == "") {
		// 401 与 200 都可能带 XErr（401 是 XSTS 拒绝授权）。
		return "", xboxError(resp.XErr)
	}
	if status != http.StatusOK || strings.TrimSpace(resp.Token) == "" {
		if status == http.StatusBadRequest {
			return "", errors.New("Xbox Live 验证方式不受支持，请改用其他方式登录（错误码 400）")
		}
		return "", fmt.Errorf("XSTS 授权失败：%s", describeXboxError(status, body))
	}
	if len(resp.DisplayClaims.XUI) > 0 {
		if got := strings.TrimSpace(resp.DisplayClaims.XUI[0].UHS); got != "" && uhs != "" && got != uhs {
			return "", errors.New("XSTS 授权响应的用户信息与 Xbox Live 不一致，请稍后重试")
		}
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

// checkEntitlements 检查账号是否拥有 Minecraft Java 版（对齐 HMCL 的拥有权检查）。
//
// 接口非 200 表示该账号没有购买记录（或尚未创建游戏档案），给出可操作的中文提示。
func (c *MicrosoftClient) checkEntitlements(ctx context.Context, accessToken string) error {
	status, _, err := c.do(ctx, http.MethodGet, c.Endpoints.MinecraftEntitlements, "", nil,
		map[string]string{
			"Accept":        "application/json",
			"Authorization": "Bearer " + accessToken,
		})
	if err != nil {
		return fmt.Errorf("查询 Minecraft 拥有权失败：%w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("未找到 Minecraft 购买记录，请确认已购买游戏或已创建游戏档案（HTTP %d）", status)
	}
	return nil
}

// minecraftProfile 查询 Minecraft 档案，返回玩家 UUID 与玩家名。
//
// 该账号尚未创建游戏档案时接口返回 404，这里给出可操作的中文提示。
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
		// 对齐 HMCL MicrosoftService.getMinecraftProfile：档案 404 时再查一次许可证
		// 列表，区分「没有 Java 版拥有权」与「有拥有权但还没创建游戏档案」。
		hasLicense, licErr := c.hasMinecraftLicense(ctx, accessToken)
		if licErr != nil {
			return "", "", fmt.Errorf("该微软账号尚未创建游戏档案，请先到 minecraft.net 创建档案（查询拥有权失败：%v）", licErr)
		}
		if !hasLicense {
			return "", "", errors.New("该微软账号没有 Minecraft Java 版的拥有权，请先购买游戏")
		}
		return "", "", errors.New("该微软账号尚未创建游戏档案，请先到 minecraft.net 创建档案")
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
		return "", "", errors.New("该微软账号尚未创建游戏档案，请先到 minecraft.net 创建档案")
	}
	return strings.TrimSpace(resp.ID), strings.TrimSpace(resp.Name), nil
}

// hasMinecraftLicense 查询 entitlements/license，判断账号是否拥有 Minecraft Java 版。
//
// 对齐 HMCL MicrosoftService 的许可证检查：items 里出现 name 为 game_minecraft（或
// game_minecraft_java / product_minecraft 等同义项）即表示拥有游戏。
func (c *MicrosoftClient) hasMinecraftLicense(ctx context.Context, accessToken string) (bool, error) {
	endpoint := strings.TrimSpace(c.Endpoints.MinecraftLicense)
	if endpoint == "" {
		endpoint = defaultMinecraftLicenseURL
	}
	status, body, err := c.do(ctx, http.MethodGet, endpoint, "", nil,
		map[string]string{
			"Accept":        "application/json",
			"Authorization": "Bearer " + accessToken,
		})
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, fmt.Errorf("HTTP %d", status)
	}
	var resp struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return false, fmt.Errorf("解析拥有权响应失败：%w", err)
	}
	for _, item := range resp.Items {
		switch strings.ToLower(strings.TrimSpace(item.Name)) {
		case "game_minecraft", "game_minecraft_java", "product_minecraft":
			return true, nil
		}
	}
	return false, nil
}

// xboxError 把 Xbox Live 错误码翻译成中文提示。
// 文案按 HMCL 的 account.methods.microsoft.error.* 书面化重写。
func xboxError(code int64) error {
	switch code {
	case xerrMissingXboxAccount:
		return fmt.Errorf("请确认已购买 Minecraft，并在 minecraft.net 创建游戏档案后重试（错误码 %d）", code)
	case xerrMinorVerification, xerrMinorVerification2:
		return fmt.Errorf("该微软账号需要完成成年验证，请先完成验证后重试（错误码 %d）", code)
	case xerrAddFamily:
		return fmt.Errorf("该微软账号是未成年账号，需要由成年账号将其加入微软家庭组（错误码 %d）", code)
	case xerrCountryUnavailable:
		return fmt.Errorf("该微软账号所在的国家或地区不支持 Xbox Live（错误码 %d）", code)
	case xerrBanned:
		return fmt.Errorf("该微软账号已被 Xbox Live 封禁，可在 enforcement.xbox.com 查询封禁状态（错误码 %d）", code)
	default:
		return fmt.Errorf("Xbox Live 认证失败，未知错误（错误码 %d）", code)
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

// deviceCodeWait 返回等待用户完成设备码授权的最长时长：取 expires_in 与 900 秒的较小值。
func (c *MicrosoftClient) deviceCodeWait(expiresIn int) time.Duration {
	seconds := expiresIn
	if seconds <= 0 || seconds > maxDeviceCodeWaitSeconds {
		seconds = maxDeviceCodeWaitSeconds
	}
	unit := time.Second
	if c.expiryUnit > 0 {
		unit = c.expiryUnit
	}
	return time.Duration(seconds) * unit
}

// do 发一次 HTTP 请求并读回响应体（最多 maxMicrosoftResponseBytes 字节）。
// microsoftRetryBaseDelay 是重试前的退避基数；测试里可调小。
var microsoftRetryBaseDelay = 300 * time.Millisecond

func (c *MicrosoftClient) do(ctx context.Context, method, rawURL, contentType string, body []byte, headers map[string]string) (int, []byte, error) {
	if strings.TrimSpace(rawURL) == "" {
		return 0, nil, errors.New("接口地址为空")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultMicrosoftTimeout
	}

	var lastErr error
	for attempt := 1; attempt <= microsoftMaxAttempts; attempt++ {
		if attempt > 1 {
			delay := microsoftRetryBaseDelay << (attempt - 2)
			if delay > 5*time.Second {
				delay = 5 * time.Second
			}
			if err := sleepContext(ctx, delay); err != nil {
				return 0, nil, err
			}
		}

		// 每次尝试单独计时：单次超时不会占用后续重试的机会；总时长仍受调用方 ctx 约束。
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(attemptCtx, method, rawURL, reader)
		if err != nil {
			cancel()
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
			cancel()
			if ctx.Err() != nil {
				return 0, nil, ctx.Err()
			}
			lastErr = err
			if attempt < microsoftMaxAttempts && retryableNetworkError(err) {
				continue
			}
			return 0, nil, err
		}

		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxMicrosoftResponseBytes))
		status := resp.StatusCode
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			if ctx.Err() != nil {
				return 0, nil, ctx.Err()
			}
			lastErr = readErr
			if attempt < microsoftMaxAttempts && retryableNetworkError(readErr) {
				continue
			}
			return 0, nil, readErr
		}
		if attempt < microsoftMaxAttempts && retryableHTTPStatus(status) {
			lastErr = fmt.Errorf("HTTP %d", status)
			continue
		}
		return status, data, nil
	}
	if lastErr == nil {
		lastErr = errors.New("请求失败")
	}
	return 0, nil, lastErr
}

// retryableNetworkError 判断是否值得重试：调用方取消不重试，其余网络层错误
// （EOF、连接重置、超时等）对齐 HMCL 的重试策略。
func retryableNetworkError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	return true
}

// retryableHTTPStatus 判断服务端临时故障是否重试（5xx、408、425、429）。
func retryableHTTPStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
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
