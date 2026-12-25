package auth

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/version"
)

// 外置登录（authlib-injector）相关的常量。
const (
	// authServersFileName 是认证服务器列表的文件名（位于启动器数据目录下）。
	authServersFileName = "authlib_servers.json"
	// injectorFileName 是 authlib-injector 的 jar 文件名（位于启动器数据目录下）。
	injectorFileName = "authlib-injector.jar"
	// injectorArtifactPath 是 authlib-injector 版本清单的路径（拼在镜像根地址后面）。
	injectorArtifactPath = "/artifact/latest.json"
	// authlibTimeout 是单次请求的超时。
	authlibTimeout = 20 * time.Second
	// maxAuthlibResponseBytes 是响应体读取上限。
	maxAuthlibResponseBytes = 4 << 20
	// maxInjectorBytes 是 authlib-injector jar 的大小上限。
	maxInjectorBytes = 32 << 20
	// yggdrasilAgentName / Version 是 Yggdrasil 认证请求里的 agent 字段。
	yggdrasilAgentName    = "Minecraft"
	yggdrasilAgentVersion = 1
)

// userAgent 是请求头 User-Agent 的取值。
var userAgent = "MCMiyin-Launcher/" + version.Version

// AuthServer 是一个外置登录（authlib-injector）认证服务器。
type AuthServer struct {
	// URL 认证服务器根地址（Yggdrasil API root，带结尾斜杠）。
	URL string `json:"url"`
	// Name 服务器展示名（取自元数据的 meta.serverName，缺失时退回 URL）。
	Name string `json:"name"`
	// RegisterURL 注册页面地址（取自元数据的 meta.links.register，缺失时为空）。
	RegisterURL string `json:"register_url"`
}

// AuthProfile 是 Yggdrasil 认证服务器上的一个角色（游戏档案）。
type AuthProfile struct {
	// ID 角色 UUID，8-4-4-4-12 小写带连字符。
	ID string `json:"id"`
	// Name 角色名。
	Name string `json:"name"`
}

// AuthlibSession 是一次 Yggdrasil 认证（登录或刷新）的结果。
type AuthlibSession struct {
	// ServerURL 认证服务器根地址（带结尾斜杠）。
	ServerURL string
	// AccessToken 访问令牌。
	AccessToken string
	// ClientToken 客户端令牌（服务器没返回时用请求里的取值）。
	ClientToken string
	// SelectedProfile 服务器选定的角色；nil 表示还没有选定角色。
	SelectedProfile *AuthProfile
	// AvailableProfiles 账号下可用的角色列表（刷新请求的响应里通常为空）。
	AvailableProfiles []AuthProfile
	// UserProperties 用户属性（响应 user.properties 的 name → value）。
	UserProperties map[string]string
}

// AuthlibLoginResult 是外置账号登录的结果：直接得到账号，或需要先选角色。
type AuthlibLoginResult struct {
	// Account 已经选好角色的账号并保存、设为选中项；需要选角时为 nil。
	Account *Account `json:"account,omitempty"`
	// Profiles 待选角色列表；已直接得到账号时为空。
	Profiles []AuthProfile `json:"profiles,omitempty"`
	// Ticket 待选角色会话的票据，选角时回传给 CompleteAuthlibLogin。
	Ticket string `json:"ticket,omitempty"`
}

// canonicalUUID 把 Yggdrasil 的紧凑 UUID 或带连字符的 UUID 规整成账号记录约定形式：
// 8-4-4-4-12 小写带连字符。无法识别时返回去掉首尾空白的小写原值。
func canonicalUUID(value string) string {
	cleaned := strings.ToLower(strings.TrimSpace(value))
	if cleaned == "" {
		return ""
	}
	compact := strings.ReplaceAll(cleaned, "-", "")
	if len(compact) != 32 {
		return cleaned
	}
	for _, r := range compact {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return cleaned
		}
	}
	return compact[0:8] + "-" + compact[8:12] + "-" + compact[12:16] + "-" + compact[16:20] + "-" + compact[20:32]
}

// compactUUID 去掉 UUID 里的连字符（Yggdrasil 请求体里的角色 id 用 32 位紧凑写法）。
func compactUUID(value string) string {
	return strings.ReplaceAll(canonicalUUID(value), "-", "")
}

// AuthServersPath 返回认证服务器列表文件路径 <dataDir>/authlib_servers.json。
func AuthServersPath(dataDir string) string {
	return filepath.Join(dataDir, authServersFileName)
}

// ListAuthServers 读取 <dataDir>/authlib_servers.json 里的认证服务器列表。
//
// 文件不存在时返回空切片（不是 nil）且不报错。
func ListAuthServers(dataDir string) ([]AuthServer, error) {
	path := AuthServersPath(dataDir)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []AuthServer{}, nil
		}
		return nil, fmt.Errorf("auth: 读取认证服务器列表 %q 失败: %w", path, err)
	}

	var servers []AuthServer
	if err := json.Unmarshal(data, &servers); err != nil {
		return nil, fmt.Errorf("auth: 解析认证服务器列表 %q 失败: %w", path, err)
	}
	if servers == nil {
		servers = []AuthServer{}
	}
	return servers, nil
}

// SaveAuthServer 新增或更新一个认证服务器（按 URL 去重），返回保存后的列表。
func SaveAuthServer(dataDir string, server AuthServer) ([]AuthServer, error) {
	servers, err := ListAuthServers(dataDir)
	if err != nil {
		return nil, err
	}
	replaced := false
	for i := range servers {
		if sameAuthServer(servers[i].URL, server.URL) {
			servers[i] = server
			replaced = true
			break
		}
	}
	if !replaced {
		servers = append(servers, server)
	}
	if err := writeAuthServers(dataDir, servers); err != nil {
		return nil, err
	}
	return servers, nil
}

// RemoveAuthServer 删除指定 URL 的认证服务器；不存在时返回包装了 ErrAccountNotFound 的错误。
func RemoveAuthServer(dataDir, rawURL string) error {
	servers, err := ListAuthServers(dataDir)
	if err != nil {
		return err
	}
	out := make([]AuthServer, 0, len(servers))
	for _, server := range servers {
		if sameAuthServer(server.URL, rawURL) {
			continue
		}
		out = append(out, server)
	}
	if len(out) == len(servers) {
		return fmt.Errorf("auth: 删除认证服务器失败: %w: %s", ErrAccountNotFound, rawURL)
	}
	return writeAuthServers(dataDir, out)
}

// writeAuthServers 原子写入认证服务器列表。
func writeAuthServers(dataDir string, servers []AuthServer) error {
	if servers == nil {
		servers = []AuthServer{}
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("auth: 创建数据目录 %q 失败: %w", dataDir, err)
	}
	data, err := json.MarshalIndent(servers, "", "  ")
	if err != nil {
		return fmt.Errorf("auth: 序列化认证服务器列表失败: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(AuthServersPath(dataDir), data)
}

// SameAuthServerURL 判断两个认证服务器地址是否指向同一台服务器（忽略结尾斜杠）。
func SameAuthServerURL(a, b string) bool {
	return sameAuthServer(a, b)
}

// sameAuthServer 判断两个认证服务器地址是否指向同一台服务器（忽略结尾斜杠）。
func sameAuthServer(a, b string) bool {
	return normalizeServerURL(a) == normalizeServerURL(b)
}

// normalizeServerURL 规整认证服务器地址：去空白、缺 scheme 时补 https、
// 去掉查询串与片段、补结尾斜杠。地址非法时返回空串。
func normalizeServerURL(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return ""
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.User = nil
	out := parsed.String()
	if !strings.HasSuffix(out, "/") {
		out += "/"
	}
	return out
}

// AuthlibClient 与 authlib-injector 认证服务器交互：解析服务器元数据、
// 用用户名密码登录、刷新令牌，以及准备 authlib-injector 的 jar。
type AuthlibClient struct {
	// HTTP 发请求用的客户端；nil 时用带超时的默认客户端。
	HTTP *http.Client
	// InjectorMetaURLs 是 authlib-injector 版本清单的候选地址：第一个是官方源，
	// 第二个是 BMCLAPI 镜像。
	InjectorMetaURLs []string
	// PreferMirror 为 true 时优先走 BMCLAPI 镜像（对应启动器的「优先使用镜像源」设置）。
	PreferMirror bool
	// Timeout 是单次请求的超时，<= 0 时用 authlibTimeout。
	Timeout time.Duration
}

// DefaultInjectorMetaURLs 返回 authlib-injector 版本清单的候选地址（官方源在前，
// BMCLAPI 镜像兜底）。
func DefaultInjectorMetaURLs() []string {
	return []string{
		"https://authlib-injector.yushi.moe" + injectorArtifactPath,
		"https://bmclapi2.bangbang93.com/mirrors/authlib-injector" + injectorArtifactPath,
	}
}

// injectorOfficialHost / injectorMirrorHost 是 authlib-injector 的官方源与 BMCLAPI 镜像。
const (
	injectorOfficialHost = "https://authlib-injector.yushi.moe/"
	injectorMirrorHost   = "https://bmclapi2.bangbang93.com/mirrors/authlib-injector/"
)

// injectorDownloadTimeout 是下载 authlib-injector jar 的单次超时。
// 官方源在部分网络下较慢（几百 KB 也可能要二十多秒），这里给足时间。
const injectorDownloadTimeout = 2 * time.Minute

// NewAuthlibClient 创建使用官方地址的 authlib-injector 客户端。
func NewAuthlibClient(httpClient *http.Client) *AuthlibClient {
	return &AuthlibClient{
		HTTP:             httpClient,
		InjectorMetaURLs: DefaultInjectorMetaURLs(),
		Timeout:          authlibTimeout,
	}
}

// LocateServer 请求认证服务器根地址的元数据，解析出展示名与注册地址。
//
// 对齐 authlib-injector 规范：GET <url>/ 返回 Yggdrasil API root 元数据，
// meta.serverName 是服务器名，meta.links.register 是注册页面；响应头
// x-authlib-injector-api-location 给出规范地址时改用它。
func (c *AuthlibClient) LocateServer(ctx context.Context, rawURL string) (AuthServer, error) {
	server, _, err := c.LocateServerWithMetadata(ctx, rawURL)
	return server, err
}

// LocateServerWithMetadata 与 LocateServer 行为相同，同时返回元数据原文。
//
// 元数据原文用于启动外置账号时的 -Dauthlibinjector.yggdrasil.prefetched 参数
// （对齐 HMCL 保存并预取认证服务器元数据的做法），调用方可以把它写入缓存。
func (c *AuthlibClient) LocateServerWithMetadata(ctx context.Context, rawURL string) (AuthServer, []byte, error) {
	serverURL := normalizeServerURL(rawURL)
	if serverURL == "" {
		return AuthServer{}, nil, errors.New("认证服务器地址无效，请填写 http/https 开头的地址")
	}

	serverURL, body, err := c.fetchRoot(ctx, serverURL)
	if err != nil {
		return AuthServer{}, nil, err
	}

	var meta struct {
		Meta struct {
			ServerName string `json:"serverName"`
			Links      struct {
				Register string `json:"register"`
			} `json:"links"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(body, &meta); err != nil {
		return AuthServer{}, nil, errors.New("无法连接认证服务器：返回的不是 authlib-injector 元数据")
	}

	name := strings.TrimSpace(meta.Meta.ServerName)
	if name == "" {
		name = strings.TrimRight(serverURL, "/")
	}
	return AuthServer{
		URL:         serverURL,
		Name:        name,
		RegisterURL: strings.TrimSpace(meta.Meta.Links.Register),
	}, body, nil
}

// FetchMetadata 取认证服务器的元数据原文（Yggdrasil API root 响应）。
func (c *AuthlibClient) FetchMetadata(ctx context.Context, rawURL string) ([]byte, error) {
	serverURL := normalizeServerURL(rawURL)
	if serverURL == "" {
		return nil, errors.New("认证服务器地址无效")
	}
	_, body, err := c.fetchRoot(ctx, serverURL)
	if err != nil {
		return nil, err
	}
	return body, nil
}

// fetchRoot 请求认证服务器根地址的元数据，并按响应头 x-authlib-injector-api-location
// 给出的规范地址重新请求；返回最终地址与元数据原文。
func (c *AuthlibClient) fetchRoot(ctx context.Context, serverURL string) (string, []byte, error) {
	status, body, header, err := c.get(ctx, serverURL)
	if err != nil {
		return "", nil, fmt.Errorf("无法连接认证服务器：%w", err)
	}
	if status != http.StatusOK {
		return "", nil, fmt.Errorf("无法连接认证服务器：HTTP %d", status)
	}

	// 服务器给出的规范地址（例如省略了结尾斜杠或做了重定向）：按它再取一次元数据。
	if location := strings.TrimSpace(header.Get("x-authlib-injector-api-location")); location != "" {
		if resolved := resolveLocation(serverURL, location); resolved != "" && !sameAuthServer(resolved, serverURL) {
			status, body, _, err = c.get(ctx, resolved)
			if err != nil {
				return "", nil, fmt.Errorf("无法连接认证服务器：%w", err)
			}
			if status != http.StatusOK {
				return "", nil, fmt.Errorf("无法连接认证服务器：HTTP %d", status)
			}
			serverURL = resolved
		}
	}
	if !isJSONObject(body) {
		return "", nil, errors.New("无法连接认证服务器：返回的不是 authlib-injector 元数据")
	}
	return serverURL, body, nil
}

// MetadataCachePath 返回认证服务器元数据缓存的路径：
// <dataDir>/cache/authlib-metadata/<sha256(规范化地址)>.json。
func MetadataCachePath(dataDir, serverURL string) string {
	sum := sha256.Sum256([]byte(normalizeServerURL(serverURL)))
	return filepath.Join(dataDir, "cache", "authlib-metadata", hex.EncodeToString(sum[:])+".json")
}

// SaveMetadataCache 把元数据原文写入缓存（临时文件 + rename 原子写）。
func SaveMetadataCache(dataDir, serverURL string, data []byte) error {
	if normalizeServerURL(serverURL) == "" {
		return errors.New("认证服务器地址无效")
	}
	if !isJSONObject(data) {
		return errors.New("认证服务器元数据不是合法的 JSON 对象")
	}
	path := MetadataCachePath(dataDir, serverURL)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("auth: 创建元数据缓存目录失败: %w", err)
	}
	return writeFileAtomic(path, data)
}

// LoadMetadataCache 读取认证服务器的元数据缓存；文件缺失或内容损坏时返回 false。
func LoadMetadataCache(dataDir, serverURL string) ([]byte, bool) {
	if normalizeServerURL(serverURL) == "" {
		return nil, false
	}
	data, err := os.ReadFile(MetadataCachePath(dataDir, serverURL))
	if err != nil || !isJSONObject(data) {
		return nil, false
	}
	return data, true
}

// isJSONObject 判断字节串是否是合法的 JSON 对象。
func isJSONObject(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return false
	}
	return obj != nil
}

// resolveLocation 把响应头里的地址解析成绝对地址（忽略非法值）。
func resolveLocation(base, location string) string {
	baseURL, err := url.Parse(base)
	if err != nil {
		return ""
	}
	ref, err := url.Parse(location)
	if err != nil {
		return ""
	}
	return normalizeServerURL(baseURL.ResolveReference(ref).String())
}

// AuthenticateSession 用用户名密码登录外置认证服务器，返回完整认证会话。
//
// 请求体对齐 Yggdrasil 协议：agent 为 Minecraft/1、requestUser 为 true。
// 认证失败（凭证错误、账号被封禁等）时返回中文提示。会话里可能还没有选定角色，
// 需要让用户在可用角色里选一个再用 RefreshWithProfile 选定。
func (c *AuthlibClient) AuthenticateSession(ctx context.Context, serverURL, username, password string) (AuthlibSession, error) {
	server := normalizeServerURL(serverURL)
	if server == "" {
		return AuthlibSession{}, errors.New("认证服务器地址无效")
	}
	if strings.TrimSpace(username) == "" {
		return AuthlibSession{}, errors.New("请填写外置账号的用户名（邮箱）")
	}
	if password == "" {
		return AuthlibSession{}, errors.New("请填写外置账号的密码")
	}

	clientToken := newClientToken()
	payload := map[string]any{
		"agent": map[string]any{
			"name":    yggdrasilAgentName,
			"version": yggdrasilAgentVersion,
		},
		"username":    username,
		"password":    password,
		"clientToken": clientToken,
		"requestUser": true,
	}
	session, err := c.authenticateRequest(ctx, server+"authserver/authenticate", payload, clientToken)
	if err != nil {
		return AuthlibSession{}, err
	}
	return session.authlibSession(server, clientToken), nil
}

// Authenticate 用用户名密码登录外置认证服务器，返回待保存的账号记录。
//
// 服务器已经选定角色时直接用该角色；没有选定角色时取第一个可用角色。
func (c *AuthlibClient) Authenticate(ctx context.Context, serverURL, username, password string) (Account, error) {
	session, err := c.AuthenticateSession(ctx, serverURL, username, password)
	if err != nil {
		return Account{}, err
	}
	profile := session.ChosenProfile()
	if profile == nil {
		return Account{}, errors.New("认证服务器没有返回可用的角色，请先在服务器上创建角色")
	}
	return session.AccountFor(*profile, strings.TrimSpace(username)), nil
}

// Refresh 用 accessToken + clientToken 刷新外置账号的登录令牌。
func (c *AuthlibClient) Refresh(ctx context.Context, serverURL, accessToken, clientToken string) (Account, error) {
	session, err := c.refreshSession(ctx, serverURL, accessToken, clientToken, nil)
	if err != nil {
		return Account{}, err
	}
	profile := session.ChosenProfile()
	if profile == nil {
		return Account{}, errors.New("认证服务器没有返回可用的角色，请先在服务器上创建角色")
	}
	return session.AccountFor(*profile, ""), nil
}

// RefreshWithProfile 用 accessToken + clientToken 刷新会话并指定角色。
//
// 首次登录时服务器还没有选定角色，请求体里带上 selectedProfile 让服务器选定
// （对齐 HMCL YggdrasilAccount 先选角色再 refresh 的做法）。响应里的 selectedProfile
// 必须与请求的角色一致，否则返回「选择角色失败」。
func (c *AuthlibClient) RefreshWithProfile(ctx context.Context, serverURL, accessToken, clientToken string, profile AuthProfile) (Account, error) {
	if strings.TrimSpace(profile.ID) == "" {
		return Account{}, errors.New("选择角色失败，请重新登录")
	}
	session, err := c.refreshSession(ctx, serverURL, accessToken, clientToken, &profile)
	if err != nil {
		return Account{}, err
	}
	chosen := session.SelectedProfile
	if chosen == nil || compactUUID(chosen.ID) != compactUUID(profile.ID) {
		return Account{}, errors.New("选择角色失败，请重新登录")
	}
	return session.AccountFor(*chosen, ""), nil
}

// refreshSession 发一次 Yggdrasil 刷新请求；profile 非 nil 时请求里指定角色。
func (c *AuthlibClient) refreshSession(ctx context.Context, serverURL, accessToken, clientToken string, profile *AuthProfile) (AuthlibSession, error) {
	server := normalizeServerURL(serverURL)
	if server == "" {
		return AuthlibSession{}, errors.New("认证服务器地址无效")
	}
	if strings.TrimSpace(accessToken) == "" || strings.TrimSpace(clientToken) == "" {
		return AuthlibSession{}, errors.New("外置账号登录已过期，请重新登录")
	}

	payload := map[string]any{
		"accessToken": accessToken,
		"clientToken": clientToken,
		"requestUser": true,
	}
	if profile != nil {
		payload["selectedProfile"] = map[string]any{
			"id":   compactUUID(profile.ID),
			"name": profile.Name,
		}
	}
	session, err := c.authenticateRequest(ctx, server+"authserver/refresh", payload, clientToken)
	if err != nil {
		return AuthlibSession{}, err
	}
	return session.authlibSession(server, clientToken), nil
}

// ChosenProfile 返回会话里可以直接使用的角色：优先服务器选定的角色，
// 其次是第一个可用角色；都没有时返回 nil。
func (s AuthlibSession) ChosenProfile() *AuthProfile {
	if s.SelectedProfile != nil {
		profile := *s.SelectedProfile
		return &profile
	}
	if len(s.AvailableProfiles) > 0 {
		profile := s.AvailableProfiles[0]
		return &profile
	}
	return nil
}

// AccountFor 把会话与选定的角色转成账号记录；loginName 是登录时用的用户名。
func (s AuthlibSession) AccountFor(profile AuthProfile, loginName string) Account {
	uuid := canonicalUUID(profile.ID)
	acc := Account{
		ID:             uuid,
		Type:           TypeAuthlib,
		Name:           strings.TrimSpace(profile.Name),
		UUID:           uuid,
		AccessToken:    strings.TrimSpace(s.AccessToken),
		AuthServer:     s.ServerURL,
		ClientToken:    strings.TrimSpace(s.ClientToken),
		LoginName:      strings.TrimSpace(loginName),
		UserProperties: s.UserProperties,
	}
	return acc
}

// UploadSkin 把皮肤 PNG 上传到外置账号所在认证服务器。
//
// 对齐 HMCL AuthlibInjectorProvider.getSkinUploadURL 与 YggdrasilService.uploadSkin：
// PUT <认证服务器根地址>api/user/profile/<角色紧凑 UUID>/skin，Bearer 访问令牌，
// multipart 里带 model（slim / 空）与 file 两部分。文件按 HMCL 上传前的规则校验尺寸。
func (c *AuthlibClient) UploadSkin(ctx context.Context, serverURL, accessToken, profileID, skinPath, model string) error {
	server := normalizeServerURL(serverURL)
	if server == "" {
		return errors.New("认证服务器地址无效")
	}
	if strings.TrimSpace(accessToken) == "" {
		return errors.New("外置账号登录已过期，请重新登录")
	}
	id := compactUUID(profileID)
	if id == "" {
		return errors.New("外置账号缺少角色 UUID，请重新选择角色")
	}
	data, name, err := readSkinFile(skinPath)
	if err != nil {
		return err
	}
	if _, err := SkinInfoFromPNG(data); err != nil {
		return err
	}

	// 与 HMCL 不同的一份约定：纤细模型传 "slim"，宽型传空串（Yggdrasil 的 model 参数）。
	modelValue := ""
	if SkinModel(model) == SkinModelSlim {
		modelValue = "slim"
	}

	var body bytes.Buffer
	if err := writeMultipart(&body, map[string]string{"model": modelValue}, "file", name, "image/png", data); err != nil {
		return fmt.Errorf("构造皮肤上传请求失败：%w", err)
	}

	endpoint := server + "api/user/profile/" + id + "/skin"
	reqCtx, cancel := context.WithTimeout(ctx, c.requestTimeout())
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPut, endpoint, bytes.NewReader(body.Bytes()))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+multipartBoundary)
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		return fmt.Errorf("上传皮肤失败：%w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxAuthlibResponseBytes))
	if resp.StatusCode/100 == 2 {
		return nil
	}
	var remote yggdrasilError
	if err := json.Unmarshal(respBody, &remote); err == nil && remote.Error != "" {
		return fmt.Errorf("上传皮肤失败：%s（HTTP %d）", remote.describe(), resp.StatusCode)
	}
	return fmt.Errorf("上传皮肤失败：HTTP %d", resp.StatusCode)
}

// requestTimeout 返回单次请求的超时。
func (c *AuthlibClient) requestTimeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return authlibTimeout
}

// ProfileProperties 查询外置账号角色的档案属性（CompleteGameProfile 的 properties）。
//
// 对齐 HMCL AuthlibInjectorProvider.getProfilePropertiesURL：
// GET <认证服务器根地址>sessionserver/session/minecraft/profile/<角色紧凑 UUID>，
// 响应的 properties 数组转成 name → value 的 map。服务器上说这个角色不存在时返回
// 空 map 与「该角色在认证服务器上不存在」错误。
func (c *AuthlibClient) ProfileProperties(ctx context.Context, serverURL, profileID string) (map[string]string, error) {
	server := normalizeServerURL(serverURL)
	if server == "" {
		return nil, errors.New("认证服务器地址无效")
	}
	id := compactUUID(profileID)
	if id == "" {
		return nil, errors.New("角色 UUID 无效")
	}

	endpoint := server + "sessionserver/session/minecraft/profile/" + id
	status, body, _, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("查询角色档案属性失败：%w", err)
	}
	if status == http.StatusNotFound || status == http.StatusNoContent {
		return map[string]string{}, errors.New("该角色在认证服务器上不存在")
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("查询角色档案属性失败：HTTP %d", status)
	}

	var resp struct {
		Properties []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("解析角色档案属性失败：%w", err)
	}
	out := make(map[string]string, len(resp.Properties))
	for _, property := range resp.Properties {
		name := strings.TrimSpace(property.Name)
		if name == "" {
			continue
		}
		out[name] = property.Value
	}
	return out, nil
}

// CanUploadSkin 判断外置账号的角色是否允许上传皮肤。
//
// 对齐 HMCL AuthlibInjectorAccount.getUploadableTextures：档案属性里的
// uploadableTextures 是逗号分隔的清单（如 "skin,cape"），含 SKIN 表示可以上传皮肤。
// 属性缺失或查询出错时按「不能上传」处理（不让用户在会被服务器拒绝的地方走一遍流程）。
func (c *AuthlibClient) CanUploadSkin(ctx context.Context, serverURL, profileID string) bool {
	properties, err := c.ProfileProperties(ctx, serverURL, profileID)
	if err != nil {
		return false
	}
	return uploadableTexturesHas(properties["uploadableTextures"], "SKIN")
}

// uploadableTexturesHas 判断 uploadableTextures 属性值是否包含指定类型。
func uploadableTexturesHas(value, textureType string) bool {
	for _, item := range strings.Split(value, ",") {
		if strings.EqualFold(strings.TrimSpace(item), textureType) {
			return true
		}
	}
	return false
}

// Validate 校验外置账号的访问令牌是否仍然有效。
//
// 服务器返回 ForbiddenOperationException 时有效标志为 false 且不报错；网络错误、
// 服务端异常等返回错误，由调用方决定是否继续启动。
func (c *AuthlibClient) Validate(ctx context.Context, serverURL, accessToken, clientToken string) (bool, error) {
	server := normalizeServerURL(serverURL)
	if server == "" {
		return false, errors.New("认证服务器地址无效")
	}
	if strings.TrimSpace(accessToken) == "" {
		return false, nil
	}
	payload := map[string]any{
		"accessToken": accessToken,
		"clientToken": clientToken,
	}
	status, body, err := c.postJSON(ctx, server+"authserver/validate", payload)
	if err != nil {
		return false, fmt.Errorf("校验外置账号登录状态失败：%w", err)
	}
	if status == http.StatusNoContent || status == http.StatusOK {
		return true, nil
	}
	var remote yggdrasilError
	if err := json.Unmarshal(body, &remote); err == nil && remote.Error != "" {
		if remote.Error == "ForbiddenOperationException" {
			return false, nil
		}
		return false, fmt.Errorf("校验外置账号登录状态失败：%s", remote.describe())
	}
	return false, fmt.Errorf("校验外置账号登录状态失败：HTTP %d", status)
}

// yggdrasilSession 是 Yggdrasil authenticate / refresh 的成功响应。
type yggdrasilSession struct {
	AccessToken   string          `json:"accessToken"`
	ClientToken   string          `json:"clientToken"`
	SelectedRole  *yggdrasilRole  `json:"selectedProfile"`
	AvailableRole []yggdrasilRole `json:"availableProfiles"`
	User          *yggdrasilUser  `json:"user"`
}

// yggdrasilRole 是 Yggdrasil 返回的角色（id 为不带横线的 UUID）。
type yggdrasilRole struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// yggdrasilUser 是 Yggdrasil 响应里的 user 字段（requestUser 为 true 时返回）。
type yggdrasilUser struct {
	Properties []yggdrasilProperty `json:"properties"`
}

// yggdrasilProperty 是用户属性的一项（name → value）。
type yggdrasilProperty struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// profile 把角色转成带连字符小写 UUID 的 AuthProfile。
func (r yggdrasilRole) profile() AuthProfile {
	return AuthProfile{ID: canonicalUUID(r.ID), Name: strings.TrimSpace(r.Name)}
}

// authlibSession 把响应转成认证会话（令牌、角色与用户属性）。
func (s yggdrasilSession) authlibSession(serverURL, fallbackClientToken string) AuthlibSession {
	clientToken := strings.TrimSpace(s.ClientToken)
	if clientToken == "" {
		clientToken = fallbackClientToken
	}
	out := AuthlibSession{
		ServerURL:      serverURL,
		AccessToken:    strings.TrimSpace(s.AccessToken),
		ClientToken:    clientToken,
		UserProperties: s.userProperties(),
	}
	if s.SelectedRole != nil {
		profile := s.SelectedRole.profile()
		out.SelectedProfile = &profile
	}
	for _, role := range s.AvailableRole {
		out.AvailableProfiles = append(out.AvailableProfiles, role.profile())
	}
	return out
}

// userProperties 把响应里的 user.properties 数组转成 map；没有时返回 nil。
func (s yggdrasilSession) userProperties() map[string]string {
	if s.User == nil || len(s.User.Properties) == 0 {
		return nil
	}
	out := make(map[string]string, len(s.User.Properties))
	for _, property := range s.User.Properties {
		name := strings.TrimSpace(property.Name)
		if name == "" {
			continue
		}
		out[name] = property.Value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// yggdrasilError 是 Yggdrasil 的错误响应。
type yggdrasilError struct {
	Error        string `json:"error"`
	ErrorMessage string `json:"errorMessage"`
}

// describe 返回中文错误说明。
//
// 对齐 HMCL Accounts.localizeErrorMessage：Yggdrasil 的 ForbiddenOperationException
// 要按 errorMessage 细分（凭证错误 / 令牌无效 / 用户名或密码错误），ResourceException
// 带「The requested resource is no longer available」表示账号已迁移到微软账号。
// 其它情况保留服务器返回的说明。
func (e yggdrasilError) describe() string {
	message := strings.TrimSpace(e.ErrorMessage)
	switch e.Error {
	case "ForbiddenOperationException":
		switch {
		case message == "":
			return "用户名或密码错误，或登录次数过多被暂时禁止登录"
		case containsFold(message, "Invalid credentials"):
			return "用户名或密码错误，或登录次数过多被暂时禁止登录"
		case containsFold(message, "Invalid token"):
			return "登录令牌已失效，请重新登录"
		case containsFold(message, "Invalid username or password"):
			return "用户名或密码错误"
		default:
			return message
		}
	case "ResourceException":
		if containsFold(message, "The requested resource is no longer available") {
			return "该账号需要迁移到微软账号，请使用迁移后的微软账号登录"
		}
		if message != "" {
			return message
		}
		return "账号不可用"
	case "IllegalArgumentException":
		return "请求参数不合法"
	}
	if message != "" {
		return message
	}
	if e.Error != "" {
		return e.Error
	}
	return "认证失败"
}

// containsFold 判断 s 是否包含 substr（忽略大小写）。
func containsFold(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

// authenticateRequest 发一次 Yggdrasil 认证（登录或刷新）请求并解析响应。
func (c *AuthlibClient) authenticateRequest(ctx context.Context, endpoint string, payload map[string]any, clientToken string) (yggdrasilSession, error) {
	status, body, err := c.postJSON(ctx, endpoint, payload)
	if err != nil {
		return yggdrasilSession{}, fmt.Errorf("无法连接认证服务器：%w", err)
	}

	var session yggdrasilSession
	if status == http.StatusOK {
		if err := json.Unmarshal(body, &session); err != nil {
			return yggdrasilSession{}, fmt.Errorf("解析认证服务器响应失败：%w", err)
		}
		if strings.TrimSpace(session.AccessToken) == "" {
			return yggdrasilSession{}, errors.New("认证服务器响应缺少访问令牌，请重新登录")
		}
		if strings.TrimSpace(session.ClientToken) == "" {
			session.ClientToken = clientToken
		}
		return session, nil
	}

	var remote yggdrasilError
	if err := json.Unmarshal(body, &remote); err == nil && remote.Error != "" {
		return yggdrasilSession{}, fmt.Errorf("%s（%s）", remote.describe(), remote.Error)
	}
	return yggdrasilSession{}, fmt.Errorf("认证服务器返回 HTTP %d", status)
}

// postJSON 向认证服务器发一次 JSON POST 请求。
func (c *AuthlibClient) postJSON(ctx context.Context, endpoint string, payload any) (int, []byte, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	status, body, _, err := c.request(ctx, http.MethodPost, endpoint, data)
	return status, body, err
}

// get 发一次 GET 请求。
func (c *AuthlibClient) get(ctx context.Context, endpoint string) (int, []byte, http.Header, error) {
	return c.request(ctx, http.MethodGet, endpoint, nil)
}

// request 发一次请求并读回响应体。
func (c *AuthlibClient) request(ctx context.Context, method, endpoint string, body []byte) (int, []byte, http.Header, error) {
	return c.requestWithTimeout(ctx, method, endpoint, body, 0)
}

// requestWithTimeout 发一次请求并读回响应体；timeout <= 0 时用客户端默认超时。
func (c *AuthlibClient) requestWithTimeout(ctx context.Context, method, endpoint string, body []byte, timeout time.Duration) (int, []byte, http.Header, error) {
	if timeout <= 0 {
		timeout = c.Timeout
	}
	if timeout <= 0 {
		timeout = authlibTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, endpoint, reader)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return 0, nil, nil, cerr
		}
		return 0, nil, nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAuthlibResponseBytes))
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, data, resp.Header, nil
}

// httpClient 返回实际使用的 HTTP 客户端。
func (c *AuthlibClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{}
}

// newClientToken 生成一个随机的 clientToken（32 位十六进制）。
func newClientToken() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "0"
	}
	return hex.EncodeToString(buf)
}

// injectorArtifact 是 authlib-injector 版本清单（artifact/latest.json）的内容。
type injectorArtifact struct {
	BuildNumber int    `json:"build_number"`
	Version     string `json:"version"`
	DownloadURL string `json:"download_url"`
	Checksums   struct {
		SHA256 string `json:"sha256"`
	} `json:"checksums"`
}

// EnsureInjector 确保 <dataDir>/authlib-injector.jar 是最新版本，返回它的绝对路径。
//
// 已存在的 jar 的 Build-Number 与清单一致时跳过下载；否则下载并校验 sha256 后原子替换。
// 版本清单获取、下载或校验失败时，如果本地 jar 仍是可用的 authlib-injector（能读到
// Build-Number）就沿用它，离线也能启动外置账号。
func (c *AuthlibClient) EnsureInjector(ctx context.Context, dataDir string) (string, error) {
	if strings.TrimSpace(dataDir) == "" {
		return "", errors.New("未指定启动器数据目录")
	}
	artifact, err := c.fetchInjectorArtifact(ctx)
	if err != nil {
		if existing, ok := usableInjectorAt(dataDir); ok {
			return existing, nil
		}
		return "", err
	}

	dir, err := filepath.Abs(dataDir)
	if err != nil {
		dir = dataDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建数据目录失败：%w", err)
	}
	dest := filepath.Join(dir, injectorFileName)

	if build, err := injectorBuildNumber(dest); err == nil && artifact.BuildNumber > 0 && build == artifact.BuildNumber {
		return dest, nil
	}

	if strings.TrimSpace(artifact.DownloadURL) == "" {
		if existing, ok := usableInjector(dest); ok {
			return existing, nil
		}
		return "", errors.New("authlib-injector 版本清单缺少下载地址")
	}

	data, err := c.downloadInjector(ctx, artifact.DownloadURL)
	if err != nil {
		if existing, ok := usableInjector(dest); ok {
			return existing, nil
		}
		return "", err
	}
	if want := strings.ToLower(strings.TrimSpace(artifact.Checksums.SHA256)); want != "" {
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != want {
			if existing, ok := usableInjector(dest); ok {
				return existing, nil
			}
			return "", fmt.Errorf("authlib-injector 校验失败：期望 %s，实际 %s", want, got)
		}
	}
	if err := writeFileAtomic(dest, data); err != nil {
		return "", fmt.Errorf("保存 authlib-injector 失败：%w", err)
	}
	return dest, nil
}

// usableInjectorAt 返回数据目录里已有的可用注入器 jar 的绝对路径。
func usableInjectorAt(dataDir string) (string, bool) {
	dir, err := filepath.Abs(dataDir)
	if err != nil {
		dir = dataDir
	}
	return usableInjector(filepath.Join(dir, injectorFileName))
}

// usableInjector 判断本地文件是否是可用的 authlib-injector（能读到 MANIFEST 的 Build-Number）。
func usableInjector(path string) (string, bool) {
	if _, err := injectorBuildNumber(path); err != nil {
		return "", false
	}
	return path, true
}

// downloadInjector 按候选地址下载 authlib-injector 的 jar。
//
// 官方源与 BMCLAPI 镜像互为备份：PreferMirror 为 true 时先试镜像，否则先试清单里
// 给出的地址；前一个失败再试另一个。
func (c *AuthlibClient) downloadInjector(ctx context.Context, downloadURL string) ([]byte, error) {
	candidates := []string{downloadURL}
	if mirrored := mirrorInjectorURL(downloadURL); mirrored != "" && mirrored != downloadURL {
		if c.PreferMirror {
			candidates = []string{mirrored, downloadURL}
		} else {
			candidates = []string{downloadURL, mirrored}
		}
	}

	var firstErr error
	for _, endpoint := range candidates {
		status, data, _, err := c.requestWithTimeout(ctx, http.MethodGet, endpoint, nil, injectorDownloadTimeout)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if status != http.StatusOK {
			if firstErr == nil {
				firstErr = fmt.Errorf("HTTP %d", status)
			}
			continue
		}
		return data, nil
	}
	if firstErr == nil {
		firstErr = errors.New("没有可用的下载地址")
	}
	return nil, fmt.Errorf("下载 authlib-injector 失败：%w", firstErr)
}

// mirrorInjectorURL 把官方下载地址改写成 BMCLAPI 镜像地址；不是官方地址时返回空串。
func mirrorInjectorURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(trimmed, injectorOfficialHost) {
		return ""
	}
	return injectorMirrorHost + strings.TrimPrefix(trimmed, injectorOfficialHost)
}

// metaCandidates 返回版本清单的候选地址顺序（按 PreferMirror 决定先后）。
func (c *AuthlibClient) metaCandidates() []string {
	candidates := make([]string, 0, len(c.InjectorMetaURLs))
	for _, endpoint := range c.InjectorMetaURLs {
		if strings.TrimSpace(endpoint) != "" {
			candidates = append(candidates, endpoint)
		}
	}
	if len(candidates) == 0 {
		candidates = DefaultInjectorMetaURLs()
	}
	if c.PreferMirror && len(candidates) > 1 {
		for i, j := 0, len(candidates)-1; i < j; i, j = i+1, j-1 {
			candidates[i], candidates[j] = candidates[j], candidates[i]
		}
	}
	return candidates
}

// fetchInjectorArtifact 依次尝试各候选地址，取 authlib-injector 的版本清单。
func (c *AuthlibClient) fetchInjectorArtifact(ctx context.Context) (injectorArtifact, error) {
	candidates := c.metaCandidates()

	var firstErr error
	for _, endpoint := range candidates {
		status, body, _, err := c.request(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if status != http.StatusOK {
			if firstErr == nil {
				firstErr = fmt.Errorf("HTTP %d", status)
			}
			continue
		}
		var artifact injectorArtifact
		if err := json.Unmarshal(body, &artifact); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("解析版本清单失败：%w", err)
			}
			continue
		}
		if strings.TrimSpace(artifact.DownloadURL) == "" {
			if firstErr == nil {
				firstErr = errors.New("版本清单缺少下载地址")
			}
			continue
		}
		return artifact, nil
	}
	if firstErr == nil {
		firstErr = errors.New("没有可用的下载地址")
	}
	return injectorArtifact{}, fmt.Errorf("获取 authlib-injector 版本清单失败：%w", firstErr)
}

// injectorBuildNumber 读取 jar 里 META-INF/MANIFEST.MF 的 Build-Number。
func injectorBuildNumber(jarPath string) (int, error) {
	zr, err := zip.OpenReader(jarPath)
	if err != nil {
		return 0, err
	}
	defer zr.Close()

	for _, file := range zr.File {
		if file.Name != "META-INF/MANIFEST.MF" {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return 0, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		if err != nil {
			return 0, err
		}
		for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
			key, value, ok := strings.Cut(line, ":")
			if !ok || strings.TrimSpace(key) != "Build-Number" {
				continue
			}
			var build int
			if _, err := fmt.Sscanf(strings.TrimSpace(value), "%d", &build); err != nil {
				return 0, err
			}
			return build, nil
		}
		return 0, errors.New("清单里没有 Build-Number")
	}
	return 0, errors.New("jar 里没有 META-INF/MANIFEST.MF")
}
