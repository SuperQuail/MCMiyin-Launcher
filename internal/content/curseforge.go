package content

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// CurseForge 接口的固定参数取值（官方 API 的枚举值）。
const (
	// curseForgeBase 是 CurseForge 接口的官方根地址。
	curseForgeBase = "https://api.curseforge.com/v1"
	// curseForgeGameID 是 Minecraft 的 gameId。
	curseForgeGameID = 432
	// CurseForge 的 classId：模组 6、资源包 12、世界 17、整合包 4471、光影 6552。
	curseForgeClassMod          = 6
	curseForgeClassResourcePack = 12
	curseForgeClassWorld        = 17
	curseForgeClassModpack      = 4471
	curseForgeClassShader       = 6552
	// CurseForge 的 modLoaderType：forge 1、fabric 4、quilt 5、neoforge 6。
	curseForgeLoaderForge    = 1
	curseForgeLoaderFabric   = 4
	curseForgeLoaderQuilt    = 5
	curseForgeLoaderNeoForge = 6
	// CurseForge 的 sortField：2 热度、3 最后更新、6 总下载量。
	curseForgeSortPopularity     = 2
	curseForgeSortLastUpdated    = 3
	curseForgeSortTotalDownloads = 6
	// curseForgeHashAlgoSHA1 是文件哈希列表里 SHA1 的 algo 取值（2 是 MD5）。
	curseForgeHashAlgoSHA1 = 1
)

// curseForgeMod 是 /v1/mods/search 的响应项。
type curseForgeMod struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Summary     string `json:"summary"`
	DownloadCnt int64  `json:"downloadCount"`
	DateMod     string `json:"dateModified"`
	Authors     []struct {
		Name string `json:"name"`
	} `json:"authors"`
	Logo *struct {
		ThumbnailURL string `json:"thumbnailUrl"`
		URL          string `json:"url"`
	} `json:"logo"`
	Categories []struct {
		Name string `json:"name"`
	} `json:"categories"`
}

// curseForgeSearchResponse 是 /v1/mods/search 的响应。
type curseForgeSearchResponse struct {
	Data       []curseForgeMod `json:"data"`
	Pagination struct {
		Index       int `json:"index"`
		PageSize    int `json:"pageSize"`
		ResultCount int `json:"resultCount"`
		TotalCount  int `json:"totalCount"`
	} `json:"pagination"`
}

// curseForgeFile 是 /v1/mods/{id}/files 的响应项。
type curseForgeFile struct {
	ID           int64    `json:"id"`
	DisplayName  string   `json:"displayName"`
	FileName     string   `json:"fileName"`
	FileDate     string   `json:"fileDate"`
	FileLength   int64    `json:"fileLength"`
	DownloadURL  string   `json:"downloadUrl"`
	ReleaseType  int      `json:"releaseType"`
	GameVersions []string `json:"gameVersions"`
	Hashes       []struct {
		Value string `json:"value"`
		Algo  int    `json:"algo"`
	} `json:"hashes"`
}

// curseForgeFilesResponse 是 /v1/mods/{id}/files 的响应。
type curseForgeFilesResponse struct {
	Data       []curseForgeFile `json:"data"`
	Pagination struct {
		Index       int `json:"index"`
		PageSize    int `json:"pageSize"`
		ResultCount int `json:"resultCount"`
		TotalCount  int `json:"totalCount"`
	} `json:"pagination"`
}

// curseForgeFileResponse 是 /v1/mods/{id}/files/{fileId} 的响应。
type curseForgeFileResponse struct {
	Data curseForgeFile `json:"data"`
}

// curseForgeClassID 把内容类型映射成 CurseForge 的 classId。
func curseForgeClassID(kind string) (int, error) {
	switch kind {
	case KindMod:
		return curseForgeClassMod, nil
	case KindResourcePack:
		return curseForgeClassResourcePack, nil
	case KindShader:
		return curseForgeClassShader, nil
	case KindWorld:
		return curseForgeClassWorld, nil
	case KindModpack:
		return curseForgeClassModpack, nil
	default:
		return 0, fmt.Errorf("不支持的内容类型：%s", kind)
	}
}

// curseForgeLoaderType 把加载器映射成 CurseForge 的 modLoaderType；未知时返回 0（不过滤）。
func curseForgeLoaderType(loader string) int {
	switch strings.ToLower(strings.TrimSpace(loader)) {
	case "forge":
		return curseForgeLoaderForge
	case "fabric":
		return curseForgeLoaderFabric
	case "quilt":
		return curseForgeLoaderQuilt
	case "neoforge":
		return curseForgeLoaderNeoForge
	default:
		return 0
	}
}

// curseForgeSortField 把排序方式映射成 CurseForge 的 sortField 与 sortOrder。
//
// relevance 用「热度」（Popularity），downloads 用「总下载量」，updated 用「最后更新」。
func curseForgeSortField(sort string) (field int, order string) {
	switch strings.ToLower(strings.TrimSpace(sort)) {
	case SortDownloads:
		return curseForgeSortTotalDownloads, "desc"
	case SortUpdated:
		return curseForgeSortLastUpdated, "desc"
	default:
		return curseForgeSortPopularity, "desc"
	}
}

// curseForgeHeaders 返回 CurseForge 接口需要的请求头；没有配置 API Key 时报错。
func (c *Client) curseForgeHeaders() (map[string]string, error) {
	key := strings.TrimSpace(c.CurseForgeAPIKey)
	if key == "" {
		return nil, errors.New("CurseForge 需要在设置中填写 API Key")
	}
	return map[string]string{"x-api-key": key}, nil
}

// searchCurseForge 在 CurseForge 上搜索内容。
func (c *Client) searchCurseForge(ctx context.Context, req SearchRequest, kind string, offset, limit int) (SearchResult, error) {
	headers, err := c.curseForgeHeaders()
	if err != nil {
		return SearchResult{}, err
	}
	classID, err := curseForgeClassID(kind)
	if err != nil {
		return SearchResult{}, err
	}

	if limit > curseForgeMaxPageSize {
		limit = curseForgeMaxPageSize
	}
	sortField, sortOrder := curseForgeSortField(req.Sort)

	params := url.Values{}
	params.Set("gameId", strconv.Itoa(curseForgeGameID))
	params.Set("classId", strconv.Itoa(classID))
	params.Set("index", strconv.Itoa(offset))
	params.Set("pageSize", strconv.Itoa(limit))
	params.Set("sortField", strconv.Itoa(sortField))
	params.Set("sortOrder", sortOrder)
	if query := strings.TrimSpace(req.Query); query != "" {
		params.Set("searchFilter", query)
	}
	if mc := strings.TrimSpace(req.GameVersion); mc != "" {
		params.Set("gameVersion", mc)
	}
	if loaderType := curseForgeLoaderType(req.Loader); loaderType > 0 {
		params.Set("modLoaderType", strconv.Itoa(loaderType))
	}

	endpoint := queryURL(baseURL(c.CurseForgeBase, curseForgeBase), "mods/search", params)
	var resp curseForgeSearchResponse
	if err := c.doJSON(ctx, endpoint, headers, &resp); err != nil {
		return SearchResult{}, fmt.Errorf("搜索 CurseForge 内容失败：%w", err)
	}

	items := make([]Project, 0, len(resp.Data))
	for _, mod := range resp.Data {
		items = append(items, convertCurseForgeMod(mod, kind))
	}
	return SearchResult{
		Items:   items,
		Total:   resp.Pagination.TotalCount,
		HasMore: offset+len(items) < resp.Pagination.TotalCount,
	}, nil
}

// versionsCurseForge 查询 CurseForge 项目的文件列表。
func (c *Client) versionsCurseForge(ctx context.Context, req VersionsRequest, projectID string) ([]Version, error) {
	headers, err := c.curseForgeHeaders()
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	params.Set("index", "0")
	params.Set("pageSize", strconv.Itoa(curseForgeMaxPageSize))
	if mc := strings.TrimSpace(req.GameVersion); mc != "" {
		params.Set("gameVersion", mc)
	}
	if loaderType := curseForgeLoaderType(req.Loader); loaderType > 0 {
		params.Set("modLoaderType", strconv.Itoa(loaderType))
	}

	endpoint := queryURL(baseURL(c.CurseForgeBase, curseForgeBase), "mods/"+url.PathEscape(projectID)+"/files", params)
	var resp curseForgeFilesResponse
	if err := c.doJSON(ctx, endpoint, headers, &resp); err != nil {
		return nil, fmt.Errorf("查询 CurseForge 文件列表失败：%w", err)
	}

	out := make([]Version, 0, len(resp.Data))
	for _, file := range resp.Data {
		out = append(out, convertCurseForgeFile(file))
	}
	return out, nil
}

// curseForgeVersionFile 取 CurseForge 某个文件的下载信息。
func (c *Client) curseForgeVersionFile(ctx context.Context, projectID, fileID string) (VersionFile, error) {
	headers, err := c.curseForgeHeaders()
	if err != nil {
		return VersionFile{}, err
	}
	if strings.TrimSpace(projectID) == "" {
		return VersionFile{}, errors.New("未指定项目 id")
	}

	endpoint := queryURL(baseURL(c.CurseForgeBase, curseForgeBase),
		"mods/"+url.PathEscape(projectID)+"/files/"+url.PathEscape(fileID), nil)
	var resp curseForgeFileResponse
	if err := c.doJSON(ctx, endpoint, headers, &resp); err != nil {
		return VersionFile{}, fmt.Errorf("查询 CurseForge 文件信息失败：%w", err)
	}
	return convertCurseForgeFile(resp.Data).Files[0], nil
}

// convertCurseForgeMod 把 CurseForge 的项目转成本包的 Project。
func convertCurseForgeMod(mod curseForgeMod, kind string) Project {
	project := Project{
		ID:          strconv.FormatInt(mod.ID, 10),
		Source:      SourceCurseForge,
		Kind:        kind,
		Slug:        mod.Slug,
		Title:       mod.Name,
		Description: mod.Summary,
		Downloads:   mod.DownloadCnt,
		Updated:     mod.DateMod,
		Categories:  make([]string, 0, len(mod.Categories)),
	}
	if len(mod.Authors) > 0 {
		project.Author = mod.Authors[0].Name
	}
	if mod.Logo != nil {
		if url := strings.TrimSpace(mod.Logo.ThumbnailURL); url != "" {
			project.IconURL = url
		} else {
			project.IconURL = strings.TrimSpace(mod.Logo.URL)
		}
	}
	for _, category := range mod.Categories {
		if name := strings.TrimSpace(category.Name); name != "" {
			project.Categories = append(project.Categories, name)
		}
	}
	return project
}

// convertCurseForgeFile 把 CurseForge 的文件项转成本包的 Version。
func convertCurseForgeFile(file curseForgeFile) Version {
	gameVersions := make([]string, 0, len(file.GameVersions))
	loaders := make([]string, 0, 2)
	for _, value := range file.GameVersions {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		// CurseForge 把加载器也放进 gameVersions（如 Fabric / Forge / Quilt / NeoForge）。
		if loader := normalizeCurseForgeLoader(trimmed); loader != "" {
			loaders = append(loaders, loader)
			continue
		}
		gameVersions = append(gameVersions, trimmed)
	}

	sha1 := ""
	for _, hash := range file.Hashes {
		if hash.Algo == curseForgeHashAlgoSHA1 {
			sha1 = strings.ToLower(strings.TrimSpace(hash.Value))
			break
		}
	}

	name := strings.TrimSpace(file.DisplayName)
	if name == "" {
		name = file.FileName
	}
	return Version{
		ID:            strconv.FormatInt(file.ID, 10),
		Name:          name,
		VersionNumber: file.FileName,
		GameVersions:  gameVersions,
		Loaders:       loaders,
		Files: []VersionFile{{
			URL:      strings.TrimSpace(file.DownloadURL),
			FileName: file.FileName,
			Size:     file.FileLength,
			SHA1:     sha1,
			Primary:  true,
		}},
		DatePublished: file.FileDate,
		Downloads:     0,
		VersionType:   curseForgeReleaseType(file.ReleaseType),
	}
}

// normalizeCurseForgeLoader 把 CurseForge 的加载器名规整成小写标识；不是加载器时返回空串。
func normalizeCurseForgeLoader(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "forge":
		return "forge"
	case "fabric":
		return "fabric"
	case "quilt":
		return "quilt"
	case "neoforge":
		return "neoforge"
	default:
		return ""
	}
}

// curseForgeReleaseType 把 CurseForge 的 releaseType 映射成版本类型字符串。
func curseForgeReleaseType(releaseType int) string {
	switch releaseType {
	case 2:
		return "beta"
	case 3:
		return "alpha"
	default:
		return "release"
	}
}
