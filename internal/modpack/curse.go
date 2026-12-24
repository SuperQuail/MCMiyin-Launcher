package modpack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
)

// curseForgeAPIKey 是 CurseForge 官方接口的公共 API 密钥（与 HMCL 内置的一致）。
const curseForgeAPIKey = "$2a$10$o8pygPrhvKBHuuh5imL2W.LCNFhB15zBYAExXx/TqTx/Zp5px2lxu"

// CurseForge 接口的固定取值。
const (
	// curseForgeBase 是 CurseForge 官方接口根地址（不带结尾斜杠）。
	curseForgeBase = "https://api.curseforge.com/v1"
	// curseForgeTimeout 是单次接口请求的超时。
	curseForgeTimeout = 20 * time.Second
	// maxCurseForgeResponseBytes 是响应体读取上限。
	maxCurseForgeResponseBytes = 4 << 20
)

// curseManifest 是 CurseForge 整合包清单（manifest.json）。
type curseManifest struct {
	ManifestType    string `json:"manifestType"`
	ManifestVersion int    `json:"manifestVersion"`
	Name            string `json:"name"`
	Version         string `json:"version"`
	Author          string `json:"author"`
	Overrides       string `json:"overrides"`
	Minecraft       struct {
		Version    string           `json:"version"`
		ModLoaders []curseModLoader `json:"modLoaders"`
	} `json:"minecraft"`
	Files []curseFile `json:"files"`
}

// curseModLoader 是清单里声明的加载器（如 "fabric-0.15.11"）。
type curseModLoader struct {
	ID      string `json:"id"`
	Primary bool   `json:"primary"`
}

// curseFile 是清单里列出的一个待下载文件。
type curseFile struct {
	ProjectID int  `json:"projectID"`
	FileID    int  `json:"fileID"`
	Required  bool `json:"required"`
}

// parseCurseManifest 解析 CurseForge 整合包清单。
func parseCurseManifest(data []byte) (*curseManifest, error) {
	var manifest curseManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("整合包清单格式错误：%w", err)
	}
	if strings.TrimSpace(manifest.Minecraft.Version) == "" {
		return nil, errors.New("整合包清单缺少游戏版本（minecraft.version）")
	}
	for i, file := range manifest.Files {
		if file.ProjectID <= 0 || file.FileID <= 0 {
			return nil, fmt.Errorf("整合包清单第 %d 个文件缺少 projectID 或 fileID", i+1)
		}
	}
	return &manifest, nil
}

// preview 把清单转成预览信息。
func (m *curseManifest) preview() Preview {
	loader, loaderVersion := m.loader()
	return Preview{
		Name:             strings.TrimSpace(m.Name),
		Version:          strings.TrimSpace(m.Version),
		Format:           FormatCurseForge,
		MinecraftVersion: strings.TrimSpace(m.Minecraft.Version),
		Loader:           loader,
		LoaderVersion:    loaderVersion,
		FileCount:        len(m.Files),
		Description:      "",
	}
}

// loader 取清单里的加载器与版本（优先 primary 的那一项）。
//
// 加载器 id 形如 fabric-0.15.11、forge-47.2.0、neoforge-21.1.72。
func (m *curseManifest) loader() (loader, version string) {
	chosen := ""
	for _, item := range m.Minecraft.ModLoaders {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		if item.Primary {
			chosen = id
			break
		}
		if chosen == "" {
			chosen = id
		}
	}
	if chosen == "" {
		return "vanilla", ""
	}
	kind, ver, ok := strings.Cut(chosen, "-")
	if !ok {
		return "vanilla", ""
	}
	normalized := normalizeLoader(kind)
	if normalized == "" {
		return "vanilla", ""
	}
	return normalized, strings.TrimSpace(ver)
}

// CurseForgeFile 是 CurseForge 文件的下载信息。
type CurseForgeFile struct {
	// URL 下载地址；为空表示该文件不提供下载。
	URL string
	// FileName 文件名。
	FileName string
	// SHA1 文件 sha1（小写十六进制），未知时为空。
	SHA1 string
	// Size 文件大小（字节）。
	Size int64
}

// CurseForgeResolver 查询 CurseForge 整合包文件的下载信息。
type CurseForgeResolver interface {
	File(ctx context.Context, projectID, fileID string) (CurseForgeFile, error)
}

// CurseForgeClient 通过 CurseForge 官方接口查询文件的下载地址。
type CurseForgeClient struct {
	// HTTP 发请求用的客户端；nil 时用带超时的默认客户端。
	HTTP *http.Client
	// Base 接口根地址（不带结尾斜杠），默认官方地址。
	Base string
	// Timeout 是单次请求的超时，<= 0 时用 curseForgeTimeout。
	Timeout time.Duration
	// Cache 是磁盘缓存仓库（按 URL 记录 ETag / Last-Modified 并复用缓存内容）。
	// 为 nil 时使用 download 包的缺省缓存仓库；缺省也没有时不做磁盘缓存。
	Cache *download.CacheRepository
}

// File 查询一个 CurseForge 文件的下载信息。
//
// 接口没有给出下载地址时返回「该文件不提供下载」。
func (c *CurseForgeClient) File(ctx context.Context, projectID, fileID string) (CurseForgeFile, error) {
	base := strings.TrimRight(strings.TrimSpace(c.Base), "/")
	if base == "" {
		base = curseForgeBase
	}
	endpoint := base + "/mods/" + projectID + "/files/" + fileID

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = curseForgeTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return CurseForgeFile{}, err
	}
	req.Header.Set("x-api-key", curseForgeAPIKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	// 带缓存仓库时发条件请求：整合包里的文件查询结果可以跨次复用。
	cache := c.Cache
	if cache == nil {
		cache = download.DefaultCache()
	}
	resp, err := download.DoWithCache(cache, httpClient, req)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return CurseForgeFile{}, cerr
		}
		return CurseForgeFile{}, fmt.Errorf("查询 CurseForge 文件失败：%w", err)
	}
	defer resp.Body.Close()

	data, err := readLimitedBody(resp)
	if err != nil {
		return CurseForgeFile{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CurseForgeFile{}, fmt.Errorf("查询 CurseForge 文件失败：HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Data struct {
			FileName    string `json:"fileName"`
			FileLength  int64  `json:"fileLength"`
			DownloadURL string `json:"downloadUrl"`
			Hashes      []struct {
				Value string `json:"value"`
				Algo  int    `json:"algo"`
			} `json:"hashes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return CurseForgeFile{}, fmt.Errorf("解析 CurseForge 响应失败：%w", err)
	}

	file := CurseForgeFile{
		URL:      strings.TrimSpace(payload.Data.DownloadURL),
		FileName: strings.TrimSpace(payload.Data.FileName),
		Size:     payload.Data.FileLength,
	}
	for _, hash := range payload.Data.Hashes {
		// algo 1 是 SHA1（2 是 MD5）。
		if hash.Algo == 1 {
			file.SHA1 = strings.ToLower(strings.TrimSpace(hash.Value))
			break
		}
	}
	if file.URL == "" {
		return CurseForgeFile{}, fmt.Errorf("文件 %s 不提供下载（CurseForge 未给出下载地址）", file.FileName)
	}
	return file, nil
}

// readLimitedBody 读取响应体（最多 maxCurseForgeResponseBytes 字节）。
func readLimitedBody(resp *http.Response) ([]byte, error) {
	data, err := readAllLimit(resp.Body, maxCurseForgeResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("读取 CurseForge 响应失败：%w", err)
	}
	return data, nil
}
