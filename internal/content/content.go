// Package content 浏览与安装远程内容（模组、资源包、光影、世界、整合包）。
//
// 支持两个来源：
//
//	Modrinth     https://api.modrinth.com/v2（公开接口，不需要密钥）
//	CurseForge   https://api.curseforge.com/v1（请求头带内置的公共 API 密钥）
//
// 本包只做接口请求、结果映射与文件落盘，不关心实例目录布局：安装目标目录由调用方
// （app 层按实例的版本隔离设置解析）传入。下载委托给 Fetcher 接口（生产环境是
// internal/download 的下载管理器，单测里是假实现）。
package content

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/version"
)

// 内容来源取值（SearchRequest.Source）。
const (
	SourceModrinth   = "modrinth"
	SourceCurseForge = "curseforge"
)

// 内容类型取值（SearchRequest.Kind 与 InstallRequest.Kind）。
const (
	KindMod          = "mod"
	KindResourcePack = "resourcepack"
	KindShader       = "shader"
	KindWorld        = "world"
	KindModpack      = "modpack"
)

// 排序方式取值（SearchRequest.Sort）。
const (
	SortRelevance = "relevance"
	SortDownloads = "downloads"
	SortUpdated   = "updated"
	// SortFollows 按关注数排序（对齐 HMCL RemoteAddonRepository.SortType.POPULARITY）。
	// Modrinth 用 index=follows；CurseForge 用「热度」（sortField=2）。
	SortFollows = "follows"
	// SortNewest 按发布时间排序（对齐 HMCL SortType.DATE_CREATED）。
	// Modrinth 用 index=newest；CurseForge 用 sortField=11。
	SortNewest = "newest"
)

// 分页与超时常量。
const (
	// defaultLimit 是未指定 limit 时的每页条数。
	defaultLimit = 20
	// maxLimit 是每页条数上限（Modrinth 上限 100，CurseForge 上限 50，按来源再收紧）。
	maxLimit = 100
	// curseForgeMaxPageSize 是 CurseForge 的每页条数上限。
	curseForgeMaxPageSize = 50
	// defaultTimeout 是单次接口请求的超时。
	defaultTimeout = 20 * time.Second
	// maxResponseBytes 是响应体读取上限。
	maxResponseBytes = 8 << 20
)

// userAgent 是请求头 User-Agent 的取值。
var userAgent = "MCMiyin-Launcher/" + version.Version

// Fetcher 是下载器接口，由 internal/download 的下载管理器实现。
type Fetcher interface {
	Fetch(ctx context.Context, url, dest, sha1Hex string, onProgress func(done, total int64)) error
}

// SearchRequest 是内容搜索请求。
type SearchRequest struct {
	// Source 来源："modrinth" | "curseforge"。
	Source string `json:"source"`
	// Kind 内容类型："mod" | "resourcepack" | "shader" | "world" | "modpack"。
	Kind string `json:"kind"`
	// Query 搜索关键词，可为空（浏览热门内容）。
	Query string `json:"query"`
	// GameVersion 游戏版本筛选（如 1.20.1），为空不过滤。
	GameVersion string `json:"game_version"`
	// Loader 加载器筛选（fabric / quilt / forge / neoforge），为空不过滤。
	Loader string `json:"loader"`
	// Offset 分页偏移。
	Offset int `json:"offset"`
	// Limit 每页条数，<= 0 时取 20，超过上限按上限截断。
	Limit int `json:"limit"`
	// Sort 排序："relevance" | "downloads" | "updated" | "follows" | "newest"，缺省 relevance。
	Sort string `json:"sort"`
	// Category 分类/标签筛选（Modrinth 的 categories 标签或 CurseForge 的 categoryId），
	// 为空不过滤。取值来自 ListContentCategories。
	Category string `json:"category"`
}

// Project 是搜索结果里的一项。
type Project struct {
	// ID 项目 id（来源内的唯一标识）。
	ID string `json:"id"`
	// Source 来源（modrinth / curseforge）。
	Source string `json:"source"`
	// Kind 内容类型。
	Kind string `json:"kind"`
	// Slug 项目短名（Modrinth 的 slug；CurseForge 用项目名的小写形式）。
	Slug string `json:"slug"`
	// Title 标题。
	Title string `json:"title"`
	// Description 简介。
	Description string `json:"description"`
	// Author 作者名（取不到时为空）。
	Author string `json:"author"`
	// IconURL 图标地址（没有时为空）。
	IconURL string `json:"icon_url"`
	// Downloads 下载次数。
	Downloads int64 `json:"downloads"`
	// Updated 最后更新时间（来源返回的原始时间字符串）。
	Updated string `json:"updated"`
	// Categories 分类标签。
	Categories []string `json:"categories"`
}

// SearchResult 是搜索结果的完整返回。
type SearchResult struct {
	// Items 当前页的项目。
	Items []Project `json:"items"`
	// Total 匹配的项目总数。
	Total int `json:"total"`
	// HasMore 是否还有下一页。
	HasMore bool `json:"has_more"`
}

// VersionsRequest 是查询项目版本列表的请求。
type VersionsRequest struct {
	// Source 来源。
	Source string `json:"source"`
	// Kind 内容类型。
	Kind string `json:"kind"`
	// ProjectID 项目 id。
	ProjectID string `json:"project_id"`
	// GameVersion 游戏版本筛选，为空不过滤。
	GameVersion string `json:"game_version"`
	// Loader 加载器筛选，为空不过滤。
	Loader string `json:"loader"`
}

// VersionFile 是版本里的一个文件。
type VersionFile struct {
	// URL 下载地址（CurseForge 可能为空，表示该文件不提供第三方下载）。
	URL string `json:"url"`
	// FileName 文件名。
	FileName string `json:"file_name"`
	// Size 文件大小（字节）。
	Size int64 `json:"size"`
	// SHA1 文件 sha1（小写十六进制），未知时为空。
	SHA1 string `json:"sha1"`
	// Primary 是否是主文件。
	Primary bool `json:"primary"`
}

// Version 是项目的一个可用版本。
type Version struct {
	// ID 版本 id。
	ID string `json:"id"`
	// ProjectID 该版本所属的项目 id（Modrinth 的 /v2/version 响应里带）。
	ProjectID string `json:"project_id,omitempty"`
	// Name 版本展示名。
	Name string `json:"name"`
	// VersionNumber 版本号。
	VersionNumber string `json:"version_number"`
	// GameVersions 支持的游戏版本。
	GameVersions []string `json:"game_versions"`
	// Loaders 支持的加载器。
	Loaders []string `json:"loaders"`
	// Files 版本包含的文件。
	Files []VersionFile `json:"files"`
	// DatePublished 发布时间（来源返回的原始时间字符串）。
	DatePublished string `json:"date_published"`
	// Downloads 下载次数。
	Downloads int64 `json:"downloads"`
	// VersionType 版本类型：release / beta / alpha。
	VersionType string `json:"version_type"`
}

// InstallRequest 是安装远程内容的请求。
type InstallRequest struct {
	// Source 来源。
	Source string `json:"source"`
	// Kind 内容类型。
	Kind string `json:"kind"`
	// ProjectID 项目 id。
	ProjectID string `json:"project_id"`
	// VersionID 版本 id。
	VersionID string `json:"version_id"`
	// InstanceID 目标实例 id。
	InstanceID string `json:"instance_id"`
	// GameVersion 目标游戏版本（用来筛选必需依赖的版本），为空不过滤。
	GameVersion string `json:"game_version,omitempty"`
	// Loader 目标加载器（用来筛选必需依赖的版本），为空不过滤。
	Loader string `json:"loader,omitempty"`
	// SkipDependencies 为 true 时只装主内容，不自动解析必需依赖。
	// 缺省（false）会按 HMCL 的做法自动安装必需依赖。
	SkipDependencies bool `json:"skip_dependencies,omitempty"`
}

// Client 访问 Modrinth / CurseForge 接口并下载内容文件。
type Client struct {
	// HTTP 发接口请求用的客户端；nil 时用带超时的默认客户端。
	HTTP *http.Client
	// ModrinthBase 是 Modrinth 接口根地址（不带结尾斜杠）。
	ModrinthBase string
	// CurseForgeBase 是 CurseForge 接口根地址（不带结尾斜杠）。
	CurseForgeBase string
	// Fetcher 是下载器，安装内容文件时使用。
	Fetcher Fetcher
	// Timeout 是单次接口请求的超时，<= 0 时用 defaultTimeout。
	Timeout time.Duration
	// Cache 是磁盘缓存仓库（按 URL 记录 ETag / Last-Modified 并复用缓存内容）。
	// 为 nil 时使用 download 包的缺省缓存仓库；缺省也没有时不做磁盘缓存。
	// 搜索与版本列表的查询串参与缓存键，参数不同的请求各自缓存。
	Cache *download.CacheRepository

	// useMirrors 为 true 时用国内的 mcimirror 镜像（对齐 HMCL 的「优先使用镜像源」）。
	// 为 false 时一律走官方地址。由 SetMirrors 设置；NewClient 默认 true。
	useMirrors bool
}

// SetMirrors 设置「优先使用国内镜像源」：true 时 Modrinth / CurseForge 的接口与文件
// 下载优先走 mcimirror 镜像（失败回退官方），false 时只走官方地址。
func (c *Client) SetMirrors(enabled bool) {
	c.useMirrors = enabled
}

// MirrorsEnabled 返回当前是否优先使用国内镜像源。
func (c *Client) MirrorsEnabled() bool {
	return c.useMirrors
}

// NewClient 创建使用官方接口地址的客户端（默认优先使用国内镜像源）。
func NewClient(httpClient *http.Client) *Client {
	return &Client{
		HTTP:           httpClient,
		ModrinthBase:   "https://api.modrinth.com/v2",
		CurseForgeBase: "https://api.curseforge.com/v1",
		Timeout:        defaultTimeout,
		useMirrors:     true,
	}
}

// Search 按请求搜索远程内容。
func (c *Client) Search(ctx context.Context, req SearchRequest) (SearchResult, error) {
	source, err := normalizeSource(req.Source)
	if err != nil {
		return SearchResult{}, err
	}
	kind, err := normalizeKind(req.Kind)
	if err != nil {
		return SearchResult{}, err
	}
	limit := clampLimit(req.Limit, maxLimit)
	offset := max(req.Offset, 0)

	switch source {
	case SourceModrinth:
		return c.searchModrinth(ctx, req, kind, offset, limit)
	default:
		return c.searchCurseForge(ctx, req, kind, offset, limit)
	}
}

// Versions 查询一个项目的版本列表。
func (c *Client) Versions(ctx context.Context, req VersionsRequest) ([]Version, error) {
	source, err := normalizeSource(req.Source)
	if err != nil {
		return nil, err
	}
	kind, err := normalizeKind(req.Kind)
	if err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		return nil, errors.New("未指定项目 id")
	}

	switch source {
	case SourceModrinth:
		return c.versionsModrinth(ctx, req, kind, projectID)
	default:
		return c.versionsCurseForge(ctx, req, projectID)
	}
}

// Install 下载并安装一个远程内容的指定版本到 dir。
//
// dir 是目标目录：模组 / 资源包 / 光影是各自的目录，世界是 saves 目录（压缩包会被
// 解压到 dir/<存档名>）。文件已存在且 sha1 一致时下载器直接跳过。
//
// 模组的必需依赖会被自动解析并安装（对齐 HMCL 的依赖解析），找不到合适版本的依赖
// 记一条警告但不影响主内容，具体见 InstallDetailed。返回值保持原来的签名（只报错
// 时不变），需要依赖清单与警告的调用方用 InstallDetailed。
func (c *Client) Install(ctx context.Context, req InstallRequest, dir string) error {
	_, err := c.InstallDetailed(ctx, req, dir)
	return err
}

// InstallDetailed 与 Install 相同，但返回安装结果（落盘文件名、自动安装的依赖与警告）。
//
// 依赖解析流程（对齐 HMCL）：装主内容后，取它声明的必需依赖（Modrinth 的
// dependency_type=="required"、CurseForge 的 relationType==3），逐个解析出与目标
// 游戏版本/加载器兼容的版本并下载，再递归展开依赖自己的必需依赖。已经装过的项目
// （按目录里的安装记录与文件名判定）不重复下载；依赖环与超长依赖链会被截断
// （单次安装最多 maxResolvedDependencies 个依赖、递归深度最多 maxDependencyDepth 层）。
func (c *Client) InstallDetailed(ctx context.Context, req InstallRequest, dir string) (InstallResult, error) {
	source, err := normalizeSource(req.Source)
	if err != nil {
		return InstallResult{}, err
	}
	kind, err := normalizeKind(req.Kind)
	if err != nil {
		return InstallResult{}, err
	}
	if strings.TrimSpace(dir) == "" {
		return InstallResult{}, errors.New("未指定安装目录")
	}
	if strings.TrimSpace(req.VersionID) == "" {
		return InstallResult{}, errors.New("未指定要安装的版本")
	}
	if c.Fetcher == nil {
		return InstallResult{}, errors.New("下载器尚未就绪")
	}

	var file VersionFile
	var declared []Dependency
	// projectID 优先用版本响应里带的项目 id（请求里可能没填）。
	projectID := strings.TrimSpace(req.ProjectID)
	switch source {
	case SourceModrinth:
		if kind == KindWorld {
			return InstallResult{}, errors.New("该来源不支持世界安装")
		}
		item, derr := c.modrinthVersionDetail(ctx, req.VersionID)
		if derr != nil {
			return InstallResult{}, derr
		}
		file, derr = primaryFileFromModrinth(item)
		if derr != nil {
			return InstallResult{}, derr
		}
		declared = modrinthDependencies(item.Dependencies)
		if strings.TrimSpace(item.ProjectID) != "" {
			projectID = strings.TrimSpace(item.ProjectID)
		}
	default:
		detail, derr := c.curseForgeFileDetail(ctx, req.ProjectID, req.VersionID)
		if derr != nil {
			return InstallResult{}, derr
		}
		file = detail.file
		declared = curseForgeDependencies(detail.dependencies)
	}
	if strings.TrimSpace(file.URL) == "" {
		return InstallResult{}, errors.New("该文件未提供下载地址")
	}
	name := safeFileName(file.FileName, file.URL)
	if name == "" {
		return InstallResult{}, errors.New("该版本的文件名不合法，无法安装")
	}

	if kind == KindWorld {
		if err := c.installWorld(ctx, file, name, dir); err != nil {
			return InstallResult{}, err
		}
		return InstallResult{FileName: name, Source: source, Kind: kind}, nil
	}
	dest := joinUnder(dir, name)
	if dest == "" {
		return InstallResult{}, errors.New("该版本的文件名不合法，无法安装")
	}
	if err := c.fetchWithFallback(ctx, file, dest); err != nil {
		return InstallResult{}, fmt.Errorf("下载 %s 失败：%w", name, err)
	}

	result := InstallResult{FileName: name, Source: source, Kind: kind}
	// 安装记录：主内容本身也记上，后续依赖解析就不会重复装同一项目。
	ic := newInstallContext(source, kind, dir, req.GameVersion, req.Loader)
	ic.markInstalled(source, projectID, req.VersionID, name, file.SHA1)

	if !req.SkipDependencies && kind == KindMod && len(declared) > 0 {
		c.resolveDependencies(ctx, ic, declared, 0)
		result.Dependencies = ic.results
		result.Warnings = ic.warnings
	}
	if err := ic.persist(); err != nil {
		// 记录写不下去不影响已完成的安装，但给一条警告方便排查。
		result.Warnings = append(result.Warnings, fmt.Sprintf("写入安装记录失败：%v", err))
	}
	return result, nil
}

// normalizeSource 规整并校验来源。
func normalizeSource(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case SourceModrinth:
		return SourceModrinth, nil
	case SourceCurseForge, "curse", "cf":
		return SourceCurseForge, nil
	default:
		return "", fmt.Errorf("不支持的内容来源：%s", strings.TrimSpace(value))
	}
}

// normalizeKind 规整并校验内容类型。
func normalizeKind(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case KindMod, "mods":
		return KindMod, nil
	case KindResourcePack, "resourcepacks", "resource_pack":
		return KindResourcePack, nil
	case KindShader, "shaders", "shaderpack", "shaderpacks":
		return KindShader, nil
	case KindWorld, "worlds":
		return KindWorld, nil
	case KindModpack, "modpacks", "mod_pack":
		return KindModpack, nil
	default:
		return "", fmt.Errorf("不支持的内容类型：%s", strings.TrimSpace(value))
	}
}

// clampLimit 把每页条数夹到 [1, upper]。
func clampLimit(limit, upper int) int {
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > upper {
		limit = upper
	}
	return limit
}

// doJSON 发一次接口请求并把响应体解析到 out。
//
// 非 2xx 响应返回带状态码的中文错误（响应体里的错误说明尽量带上）。
func (c *Client) doJSON(ctx context.Context, rawURL string, headers map[string]string, out any) error {
	return c.doRequest(ctx, http.MethodGet, rawURL, headers, nil, out)
}

// doJSONBody 发一次带请求体的接口请求（POST），并把响应体解析到 out。
//
// 指纹查询这类接口是 POST + JSON 请求体，不能走磁盘缓存（缓存只对 GET 生效）。
func (c *Client) doJSONBody(ctx context.Context, rawURL string, headers map[string]string, body any, out any) error {
	var payload []byte
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("编码请求体失败：%w", err)
		}
		payload = data
	}
	return c.doRequest(ctx, http.MethodPost, rawURL, headers, payload, out)
}

// doRequest 发一次接口请求并把响应体解析到 out。
//
// 非 2xx 响应返回带状态码的中文错误（响应体里的错误说明尽量带上）。GET 请求会走
// 磁盘缓存的 ETag / Last-Modified 复用，带请求体的 POST 不缓存。
func (c *Client) doRequest(ctx context.Context, method, rawURL string, headers map[string]string, body []byte, out any) error {
	if strings.TrimSpace(rawURL) == "" {
		return errors.New("接口地址为空")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, rawURL, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	// 带缓存仓库时发条件请求：命中新鲜缓存或 304 时直接用缓存内容。
	resp, err := download.DoWithCache(c.cacheRepository(), c.httpClient(), req)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		return err
	}
	defer resp.Body.Close()

	data, err := readLimited(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("接口返回 HTTP %d：%s", resp.StatusCode, apiErrorText(data))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("解析接口响应失败：%w", err)
	}
	return nil
}

// readLimited 读取响应体（最多 maxResponseBytes 字节）。
func readLimited(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("读取接口响应失败：%w", err)
	}
	return data, nil
}

// apiErrorText 从错误响应体里提取可读说明。
func apiErrorText(data []byte) string {
	var payload struct {
		Error       string `json:"error"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(data, &payload); err == nil {
		for _, text := range []string{payload.Description, payload.Error} {
			if strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	text := strings.TrimSpace(string(data))
	if len(text) > 200 {
		text = text[:200]
	}
	if text == "" {
		return "无响应内容"
	}
	return text
}

// httpClient 返回实际使用的 HTTP 客户端。
func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{}
}

// cacheRepository 返回使用的磁盘缓存仓库：优先用客户端显式设置的，
// 否则用 download 包的缺省缓存仓库；都没有时返回 nil（不做磁盘缓存）。
func (c *Client) cacheRepository() *download.CacheRepository {
	if c.Cache != nil {
		return c.Cache
	}
	return download.DefaultCache()
}

// baseURL 返回去掉结尾斜杠的接口根地址。
func baseURL(base, fallback string) string {
	value := strings.TrimRight(strings.TrimSpace(base), "/")
	if value == "" {
		value = fallback
	}
	return value
}

// queryURL 把参数拼成完整的请求地址。
func queryURL(base, path string, params url.Values) string {
	full := strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
	if encoded := params.Encode(); encoded != "" {
		full += "?" + encoded
	}
	return full
}

// safeFileName 取一个可用的文件名：去掉路径部分、拒绝「..」与控制字符。
func safeFileName(name, rawURL string) string {
	candidate := strings.TrimSpace(name)
	if candidate == "" {
		if parsed, err := url.Parse(rawURL); err == nil {
			candidate = path.Base(parsed.Path)
		}
	}
	candidate = strings.ReplaceAll(candidate, "\\", "/")
	candidate = path.Base(strings.TrimSpace(candidate))
	if candidate == "." || candidate == ".." || candidate == "/" || candidate == "" {
		return ""
	}
	if strings.ContainsAny(candidate, `/\:`) {
		return ""
	}
	for _, r := range candidate {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return candidate
}

// joinUnder 把文件名拼到目录下，结果必须仍在目录内；非法时返回空串。
func joinUnder(dir, name string) string {
	clean := filepath.Clean(dir)
	target := filepath.Join(clean, name)
	if !strings.HasPrefix(target, clean+string(os.PathSeparator)) {
		return ""
	}
	return target
}
