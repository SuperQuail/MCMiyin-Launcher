// Package modloader 拉取各加载器（Fabric / Quilt / LegacyFabric / Forge / NeoForge）
// 的版本清单与安装所需的元数据。
//
// 版本清单直接来自各家的官方接口（没有国内镜像）：
//
//	Fabric        https://meta.fabricmc.net/v2/versions/loader/<游戏版本>
//	Quilt         https://meta.quiltmc.org/v3/versions/loader/<游戏版本>
//	LegacyFabric  https://meta.legacyfabric.net/v2/versions/loader/<游戏版本>
//	Forge         https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json
//	              https://maven.minecraftforge.net/net/minecraftforge/forge/maven-metadata.xml
//	NeoForge      https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml
//	              （1.20.1 的 NeoForge 在 net/neoforged/forge 下，见 neoforgeGameVersion）
//
// Fabric / Quilt / LegacyFabric 的安装走 meta 的 profile JSON 接口，直接得到一份
// 继承原版的版本 JSON；Forge / NeoForge 没有该接口，由安装流程下载并运行安装器。
//
// 本包只做元数据获取与解析，不下载依赖库、不写游戏目录。
package modloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// 加载器种类取值（LoaderOption.Kind 与 InstallGame 的 Loader 参数）。
const (
	KindVanilla      = "vanilla"
	KindFabric       = "fabric"
	KindQuilt        = "quilt"
	KindLegacyFabric = "legacyfabric"
	KindForge        = "forge"
	KindNeoForge     = "neoforge"
)

// Kinds 是安装向导列出的加载器种类（原版在前）。
var Kinds = []string{KindVanilla, KindFabric, KindQuilt, KindLegacyFabric, KindForge, KindNeoForge}

// MaxLoaderVersions 是每个加载器最多返回的版本数（最新在前）。
const MaxLoaderVersions = 30

// 元数据请求的默认参数。
const (
	defaultMetaTimeout = 20 * time.Second
	defaultCacheTTL    = 10 * time.Minute
	maxMetaBytes       = 8 << 20
	userAgent          = "MCMiyin-Launcher"
)

// LoaderOption 是一种加载器在某个游戏版本下的可选版本列表。
type LoaderOption struct {
	// Kind 加载器种类。
	Kind string `json:"kind"`
	// Available 是否可用（能取到该游戏版本下的加载器版本）。
	Available bool `json:"available"`
	// Versions 加载器版本列表，最新在前，最多 MaxLoaderVersions 个；
	// 原版（vanilla）永远可用且列表为空。
	Versions []string `json:"versions"`
}

// Endpoints 是各加载器元数据的地址，默认指向官方源（单测里替换成假服务）。
type Endpoints struct {
	// FabricMeta / QuiltMeta / LegacyFabricMeta 是 meta 服务根地址（不带结尾斜杠）。
	FabricMeta       string
	QuiltMeta        string
	LegacyFabricMeta string
	// ForgePromotions 是 Forge 的推荐版本表，ForgeMetadata 是 Forge 的 maven 元数据。
	ForgePromotions string
	ForgeMetadata   string
	// ForgeMaven 是 Forge 的 maven 仓库根地址（拼安装器 jar 的路径）。
	ForgeMaven string
	// NeoForgeMetadata / NeoForgeMaven 是 NeoForge（1.20.2 起）的元数据与仓库。
	NeoForgeMetadata string
	NeoForgeMaven    string
	// NeoForgeLegacyMetadata / NeoForgeLegacyMaven 是 1.20.1 的 NeoForge
	// （net.neoforged:forge）的元数据与仓库。
	NeoForgeLegacyMetadata string
	NeoForgeLegacyMaven    string
}

// DefaultEndpoints 返回官方元数据地址。
func DefaultEndpoints() Endpoints {
	return Endpoints{
		FabricMeta:             "https://meta.fabricmc.net",
		QuiltMeta:              "https://meta.quiltmc.org",
		LegacyFabricMeta:       "https://meta.legacyfabric.net",
		ForgePromotions:        "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json",
		ForgeMetadata:          "https://maven.minecraftforge.net/net/minecraftforge/forge/maven-metadata.xml",
		ForgeMaven:             "https://maven.minecraftforge.net/net/minecraftforge/forge",
		NeoForgeMetadata:       "https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml",
		NeoForgeMaven:          "https://maven.neoforged.net/releases/net/neoforged/neoforge",
		NeoForgeLegacyMetadata: "https://maven.neoforged.net/releases/net/neoforged/forge/maven-metadata.xml",
		NeoForgeLegacyMaven:    "https://maven.neoforged.net/releases/net/neoforged/forge",
	}
}

// Client 拉取加载器元数据。
//
// HTTP 为空时使用带超时的默认客户端；调用方可以注入带代理的客户端。
// CacheTTL 为 0 时不缓存（默认缓存 10 分钟，避免切换游戏版本时反复下载几 MB 的
// Forge 元数据）。
type Client struct {
	HTTP      *http.Client
	Endpoints Endpoints
	// Timeout 是单次元数据请求的超时，<=0 时用 defaultMetaTimeout。
	Timeout time.Duration
	// CacheTTL 是元数据缓存有效期，<=0 时不缓存。
	CacheTTL time.Duration

	cacheMu sync.Mutex
	cache   map[string]cacheEntry
}

// cacheEntry 是一条缓存的元数据。
type cacheEntry struct {
	text    string
	expires time.Time
}

// NewClient 创建使用官方地址的客户端。httpClient 可以为 nil。
func NewClient(httpClient *http.Client) *Client {
	return &Client{
		HTTP:      httpClient,
		Endpoints: DefaultEndpoints(),
		Timeout:   defaultMetaTimeout,
		CacheTTL:  defaultCacheTTL,
		cache:     map[string]cacheEntry{},
	}
}

// ListLoaders 返回某个游戏版本下各加载器的可选版本。
//
// 原版（vanilla）永远可用且版本列表为空；其余加载器并行拉取，单个加载器失败
// （网络错误、接口变更等）只把该加载器标记为不可用，不影响其它加载器，也不返回错误。
// 游戏版本为空时返回错误。
func (c *Client) ListLoaders(ctx context.Context, mcVersion string) ([]LoaderOption, error) {
	mc := strings.TrimSpace(mcVersion)
	if mc == "" {
		return nil, errors.New("未指定游戏版本")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	options := make([]LoaderOption, len(Kinds))
	var wg sync.WaitGroup
	for i, kind := range Kinds {
		if kind == KindVanilla {
			options[i] = LoaderOption{Kind: KindVanilla, Available: true, Versions: []string{}}
			continue
		}
		wg.Add(1)
		go func(i int, kind string) {
			defer wg.Done()
			option := LoaderOption{Kind: kind, Versions: []string{}}
			versions, err := c.loaderVersions(ctx, kind, mc)
			if err == nil && len(versions) > 0 {
				option.Available = true
				option.Versions = capVersions(versions)
			}
			options[i] = option
		}(i, kind)
	}
	wg.Wait()
	return options, nil
}

// loaderVersions 拉取一种加载器在某个游戏版本下的版本列表（最新在前）。
func (c *Client) loaderVersions(ctx context.Context, kind, mc string) ([]string, error) {
	switch kind {
	case KindFabric:
		return c.fabricLikeVersions(ctx, c.Endpoints.FabricMeta, "v2", mc)
	case KindQuilt:
		return c.fabricLikeVersions(ctx, c.Endpoints.QuiltMeta, "v3", mc)
	case KindLegacyFabric:
		return c.fabricLikeVersions(ctx, c.Endpoints.LegacyFabricMeta, "v2", mc)
	case KindForge:
		return c.forgeVersions(ctx, mc)
	case KindNeoForge:
		return c.neoforgeVersions(ctx, mc)
	default:
		return nil, fmt.Errorf("不支持的加载器：%s", kind)
	}
}

// fabricLikeVersions 拉取 Fabric / Quilt / LegacyFabric 的加载器版本列表。
func (c *Client) fabricLikeVersions(ctx context.Context, metaBase, apiVersion, mc string) ([]string, error) {
	base := strings.TrimRight(strings.TrimSpace(metaBase), "/")
	if base == "" {
		return nil, errors.New("未配置 meta 地址")
	}
	endpoint := base + "/" + apiVersion + "/versions/loader/" + url.PathEscape(mc)
	text, err := c.fetchText(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	return parseFabricLoaderVersions(text)
}

// forgeVersions 拉取 Forge 在某个游戏版本下的版本列表。
//
// 主数据来自 maven 元数据（列出全部版本），promotions_slim.json 里的 latest /
// recommended 排在前面；元数据拿不到时只用推荐版本表。
func (c *Client) forgeVersions(ctx context.Context, mc string) ([]string, error) {
	var versions []string
	var firstErr error

	if text, err := c.fetchText(ctx, c.Endpoints.ForgeMetadata); err == nil {
		parsed, perr := parseForgeMetadata(text, mc)
		if perr != nil {
			firstErr = perr
		} else {
			versions = parsed
		}
	} else {
		firstErr = err
	}

	if text, err := c.fetchText(ctx, c.Endpoints.ForgePromotions); err == nil {
		promos, perr := parseForgePromotions(text, mc)
		if perr != nil && firstErr == nil {
			firstErr = perr
		}
		versions = mergeVersions(promos, versions)
	} else if firstErr == nil {
		firstErr = err
	}

	if len(versions) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return versions, nil
}

// neoforgeVersions 拉取 NeoForge 在某个游戏版本下的版本列表。
func (c *Client) neoforgeVersions(ctx context.Context, mc string) ([]string, error) {
	if mc == neoforgeLegacyGameVersion {
		text, err := c.fetchText(ctx, c.Endpoints.NeoForgeLegacyMetadata)
		if err != nil {
			return nil, err
		}
		return parseNeoForgeLegacyMetadata(text, mc)
	}
	text, err := c.fetchText(ctx, c.Endpoints.NeoForgeMetadata)
	if err != nil {
		return nil, err
	}
	return parseNeoForgeMetadata(text, mc)
}

// FetchProfile 拉取 Fabric / Quilt / LegacyFabric 的安装 profile（一份完整的版本 JSON）。
//
// Forge / NeoForge 没有 profile 接口（它们的版本 JSON 由安装器生成），调用会返回错误。
func (c *Client) FetchProfile(ctx context.Context, kind, mcVersion, loaderVersion string) ([]byte, error) {
	mc := strings.TrimSpace(mcVersion)
	loader := strings.TrimSpace(loaderVersion)
	if mc == "" || loader == "" {
		return nil, errors.New("未指定游戏版本或加载器版本")
	}

	var base, apiVersion string
	switch kind {
	case KindFabric:
		base, apiVersion = c.Endpoints.FabricMeta, "v2"
	case KindQuilt:
		base, apiVersion = c.Endpoints.QuiltMeta, "v3"
	case KindLegacyFabric:
		base, apiVersion = c.Endpoints.LegacyFabricMeta, "v2"
	default:
		return nil, fmt.Errorf("加载器 %s 没有 profile 接口", kind)
	}

	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil, errors.New("未配置 meta 地址")
	}
	endpoint := base + "/" + apiVersion + "/versions/loader/" + url.PathEscape(mc) + "/" +
		url.PathEscape(loader) + "/profile/json"
	data, err := c.fetchBytes(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	if _, err := ParseProfile(data); err != nil {
		return nil, err
	}
	return data, nil
}

// InstallerURL 返回 Forge / NeoForge 安装器 jar 的下载地址。
func (c *Client) InstallerURL(kind, mcVersion, loaderVersion string) (string, error) {
	mc := strings.TrimSpace(mcVersion)
	loader := strings.TrimSpace(loaderVersion)
	if mc == "" || loader == "" {
		return "", errors.New("未指定游戏版本或加载器版本")
	}
	switch kind {
	case KindForge:
		base := strings.TrimRight(strings.TrimSpace(c.Endpoints.ForgeMaven), "/")
		full := mc + "-" + loader
		return base + "/" + full + "/forge-" + full + "-installer.jar", nil
	case KindNeoForge:
		full := neoforgeFullVersion(mc, loader)
		base := strings.TrimRight(strings.TrimSpace(c.Endpoints.NeoForgeMaven), "/")
		artifact := "neoforge"
		if isNeoForgeLegacy(mc) {
			base = strings.TrimRight(strings.TrimSpace(c.Endpoints.NeoForgeLegacyMaven), "/")
			artifact = "forge"
		}
		return base + "/" + full + "/" + artifact + "-" + full + "-installer.jar", nil
	default:
		return "", fmt.Errorf("加载器 %s 没有安装器", kind)
	}
}

// fetchText 拉取一个文本资源（带缓存）。
func (c *Client) fetchText(ctx context.Context, rawURL string) (string, error) {
	if text, ok := c.cached(rawURL); ok {
		return text, nil
	}
	data, err := c.fetchBytes(ctx, rawURL)
	if err != nil {
		return "", err
	}
	text := string(data)
	c.store(rawURL, text)
	return text, nil
}

// fetchBytes 拉取一个资源的原始字节（不缓存）。
func (c *Client) fetchBytes(ctx context.Context, rawURL string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultMetaTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("请求 %s 失败：%w", rawURL, err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		return nil, fmt.Errorf("请求 %s 失败：%w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("请求 %s 失败：HTTP %s", rawURL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMetaBytes))
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败：%w", rawURL, err)
	}
	return data, nil
}

// httpClient 返回实际使用的 HTTP 客户端。
func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{}
}

// cached 取缓存里的元数据。
func (c *Client) cached(rawURL string) (string, bool) {
	if c.CacheTTL <= 0 {
		return "", false
	}
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	entry, ok := c.cache[rawURL]
	if !ok || time.Now().After(entry.expires) {
		return "", false
	}
	return entry.text, true
}

// store 把元数据放进缓存。
func (c *Client) store(rawURL, text string) {
	if c.CacheTTL <= 0 {
		return
	}
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	if c.cache == nil {
		c.cache = map[string]cacheEntry{}
	}
	c.cache[rawURL] = cacheEntry{text: text, expires: time.Now().Add(c.CacheTTL)}
}

// capVersions 截取前 MaxLoaderVersions 个版本。
func capVersions(versions []string) []string {
	if len(versions) <= MaxLoaderVersions {
		return versions
	}
	return versions[:MaxLoaderVersions]
}
