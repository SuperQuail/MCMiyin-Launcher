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
// OptiFine 的版本列表与安装器优先来自 OptiFine 元数据服务，不可用时回退 BMCLAPI
// （optifine.net 没有稳定的版本清单接口）：
//
//	https://hmcl.glavo.site/metadata/optifine/
//	https://bmclapi2.bangbang93.com/optifine/<游戏版本>
//	https://bmclapi2.bangbang93.com/optifine/<游戏版本>/<type>/<patch>
//
// Fabric / Quilt / LegacyFabric 的安装走 meta 的 profile JSON 接口，直接得到一份
// 继承原版的版本 JSON；Forge / NeoForge 没有该接口，由安装流程下载并运行安装器；
// OptiFine 由安装流程下载安装器 jar 后生成补丁（见 internal/install）。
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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
)

// 加载器种类取值（LoaderOption.Kind 与 InstallGame 的 Loader 参数）。
const (
	KindVanilla      = "vanilla"
	KindFabric       = "fabric"
	KindQuilt        = "quilt"
	KindLegacyFabric = "legacyfabric"
	KindForge        = "forge"
	KindNeoForge     = "neoforge"
	KindOptiFine     = "optifine"
)

// Kinds 是安装向导列出的加载器种类（原版在前）。
//
// OptiFine 也在列表里（提供版本列表供组合安装选择），但它不能单独作为主加载器：
// 安装时通过 InstallGameRequest.OptifineVersion 与原版、Forge 或 NeoForge 一起装。
var Kinds = []string{KindVanilla, KindFabric, KindQuilt, KindLegacyFabric, KindForge, KindNeoForge, KindOptiFine}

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
	// OptiFineBMCL 是 BMCLAPI 根地址（不带结尾斜杠），OptiFine 的版本列表与
	// 安装器都从它下载。
	OptiFineBMCL string
	// OptiFineMetadata 是 OptiFine 版本清单与镜像地址（HMCL 元数据服务），
	// 优先于 BMCLAPI 使用。
	OptiFineMetadata string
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
		OptiFineBMCL:           "https://bmclapi2.bangbang93.com",
		OptiFineMetadata:       "https://hmcl.glavo.site/metadata/optifine/",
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
	// Cache 是磁盘缓存仓库（按 URL 记录 ETag / Last-Modified 并复用缓存内容）。
	// 为 nil 时使用 download 包的缺省缓存仓库；缺省也没有时不做磁盘缓存。
	Cache *download.CacheRepository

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
				option.Versions = capVersions(sortVersionList(versions))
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
	case KindOptiFine:
		entries, err := c.optiFineEntries(ctx, mc)
		if err != nil {
			return nil, err
		}
		versions := make([]string, 0, len(entries))
		for _, entry := range entries {
			versions = append(versions, entry.SelfVersion)
		}
		return versions, nil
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

// OptiFineVersion 是 BMCLAPI 返回的一条 OptiFine 版本。
type OptiFineVersion struct {
	// SelfVersion 是 OptiFine 的版本号（type_patch，如 HD_U_G5、HD_U_I5_pre1）。
	SelfVersion string
	// Forge 是列表里的 forge 字段（如 "Forge #2847"、"Forge N/A"），空表示该版本
	// 没有标注 Forge 兼容信息。
	Forge string
	// Filename 是安装器文件名（来自 OptiFine 元数据服务，BMCLAPI 列表可能为空）。
	Filename string
}

// SupportsForge 判断这条 OptiFine 版本能否与 Forge 组合安装。
//
// 列表里明确标注 "Forge N/A" 的版本不支持 Forge；其余（含未标注）视为支持。
func (v OptiFineVersion) SupportsForge() bool {
	forge := strings.TrimSpace(v.Forge)
	if forge == "" {
		return true
	}
	return !strings.EqualFold(forge, "Forge N/A")
}

// optiFineEntries 拉取 OptiFine 版本列表：优先使用 OptiFine 元数据服务，
// 不可用时回退 BMCLAPI。
func (c *Client) optiFineEntries(ctx context.Context, mc string) ([]OptiFineVersion, error) {
	if strings.TrimSpace(c.Endpoints.OptiFineMetadata) != "" {
		entries, err := c.optiFineMetadataEntries(ctx, mc)
		if err == nil && len(entries) > 0 {
			return entries, nil
		}
	}
	base := strings.TrimRight(strings.TrimSpace(c.Endpoints.OptiFineBMCL), "/")
	if base == "" {
		return nil, errors.New("未配置 OptiFine 下载源地址")
	}
	endpoint := base + "/optifine/" + url.PathEscape(optiFineLookupVersion(mc))
	text, err := c.fetchText(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	return parseOptiFineVersions(text, mc)
}

// FindOptiFineVersion 在某个游戏版本的 OptiFine 列表里查找指定版本。
//
// 第二个返回值为 false 表示该游戏版本下没有这个 OptiFine 版本。
func (c *Client) FindOptiFineVersion(ctx context.Context, mcVersion, selfVersion string) (OptiFineVersion, bool, error) {
	mc := strings.TrimSpace(mcVersion)
	self := strings.TrimSpace(selfVersion)
	if mc == "" || self == "" {
		return OptiFineVersion{}, false, errors.New("未指定游戏版本或 OptiFine 版本")
	}
	entries, err := c.optiFineEntries(ctx, mc)
	if err != nil {
		return OptiFineVersion{}, false, err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.SelfVersion, self) {
			return entry, true, nil
		}
	}
	return OptiFineVersion{}, false, nil
}

// OptiFineInstallerURL 返回 OptiFine 安装器 jar 的下载地址。
//
// 地址形如 <BMCLAPI 根>/optifine/<查询版本>/<type>/<patch>（如
// .../optifine/1.12.2/HD_U/G5），请求会 302 到实际的 jar，下载器需跟随重定向。
func (c *Client) OptiFineInstallerURL(mcVersion, selfVersion string) (string, error) {
	mc := strings.TrimSpace(mcVersion)
	self := strings.TrimSpace(selfVersion)
	if mc == "" || self == "" {
		return "", errors.New("未指定游戏版本或 OptiFine 版本")
	}
	kind, patch, ok := splitOptiFineVersion(self)
	if !ok {
		return "", fmt.Errorf("OptiFine 版本号 %q 无法解析", selfVersion)
	}
	base := strings.TrimRight(strings.TrimSpace(c.Endpoints.OptiFineBMCL), "/")
	if base == "" {
		return "", errors.New("未配置 OptiFine 下载源地址")
	}
	return base + "/optifine/" + optiFineLookupVersion(mc) + "/" + kind + "/" + patch, nil
}

// OptiFineInstallerURLs 返回 OptiFine 安装器 jar 的候选下载地址。
//
// 顺序为：OptiFine 元数据服务给出的镜像地址（带安装器文件名），随后是 BMCLAPI
// 地址。元数据服务不可用时只返回 BMCLAPI 地址。
func (c *Client) OptiFineInstallerURLs(ctx context.Context, mcVersion, selfVersion string) ([]string, error) {
	mc := strings.TrimSpace(mcVersion)
	self := strings.TrimSpace(selfVersion)
	if mc == "" || self == "" {
		return nil, errors.New("未指定游戏版本或 OptiFine 版本")
	}
	var urls []string
	if doc, err := c.fetchOptiFineMeta(ctx); err == nil {
		lookup := optiFineLookupVersion(mc)
		for _, item := range doc.File {
			itemMC := strings.TrimSpace(item.MCVersion)
			if itemMC != mc && itemMC != lookup {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(item.Name), self) || strings.TrimSpace(item.Filename) == "" {
				continue
			}
			for _, base := range doc.Download {
				if strings.TrimSpace(base) == "" {
					continue
				}
				urls = append(urls, strings.TrimRight(base, "/")+"/"+strings.TrimSpace(item.Filename))
			}
			break
		}
	}
	if bmcl, err := c.OptiFineInstallerURL(mc, self); err == nil {
		urls = append(urls, bmcl)
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("没有可用的 OptiFine %s 下载地址", self)
	}
	return urls, nil
}

// forgeLegacyCoordinate 判断 Forge 是否使用带游戏版本后缀的旧 maven 坐标。
func forgeLegacyCoordinate(mc string) bool {
	parts := strings.Split(strings.TrimSpace(mc), ".")
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	if major != 1 {
		return major < 1
	}
	if minor != 8 {
		return minor < 8
	}
	patch := 0
	if len(parts) >= 3 {
		// 1.8.9 只取主数字部分（忽略 -pre 等后缀）。
		digits := parts[2]
		for i := 0; i < len(digits); i++ {
			if digits[i] < '0' || digits[i] > '9' {
				digits = digits[:i]
				break
			}
		}
		patch, _ = strconv.Atoi(digits)
	}
	return patch <= 9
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
		if forgeLegacyCoordinate(mc) {
			// 1.8.9 及更早的 Forge 使用 <游戏版本>-<Forge 版本>-<游戏版本> 的坐标。
			full = full + "-" + mc
		}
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

	// 带缓存仓库时发条件请求：命中新鲜缓存或 304 时直接用缓存内容，
	// 未设置缓存仓库时退化为普通请求。
	resp, err := download.DoWithCache(c.cacheRepository(), c.httpClient(), req)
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

// cacheRepository 返回使用的磁盘缓存仓库：优先用客户端显式设置的，
// 否则用 download 包的缺省缓存仓库；都没有时返回 nil（不做磁盘缓存）。
func (c *Client) cacheRepository() *download.CacheRepository {
	if c.Cache != nil {
		return c.Cache
	}
	return download.DefaultCache()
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
