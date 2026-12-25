package content

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// curseForgeAPIKey 是 CurseForge 官方接口的公共 API 密钥（与 HMCL 内置的一致）。
const curseForgeAPIKey = "$2a$10$o8pygPrhvKBHuuh5imL2W.LCNFhB15zBYAExXx/TqTx/Zp5px2lxu"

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
	// CurseForge 的 sortField：2 热度、3 最后更新、6 总下载量、11 发布时间。
	curseForgeSortPopularity     = 2
	curseForgeSortLastUpdated    = 3
	curseForgeSortTotalDownloads = 6
	curseForgeSortDateCreated    = 11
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
	ModID        int64    `json:"modId"`
	DisplayName  string   `json:"displayName"`
	FileName     string   `json:"fileName"`
	FileDate     string   `json:"fileDate"`
	FileLength   int64    `json:"fileLength"`
	DownloadURL  string   `json:"downloadUrl"`
	ReleaseType  int      `json:"releaseType"`
	GameVersions []string `json:"gameVersions"`
	// Fingerprint 是 CurseForge 计算的文件指纹（接口有时会带上）。
	Fingerprint int64 `json:"fileFingerprint"`
	// Dependencies 是该文件声明的依赖（relationType 3 是必需依赖）。
	Dependencies []curseForgeDependency `json:"dependencies"`
	Hashes       []struct {
		Value string `json:"value"`
		Algo  int    `json:"algo"`
	} `json:"hashes"`
}

// curseForgeDependency 是 CurseForge 文件声明的一条依赖。
//
// relationType 取值：1 内嵌、2 可选、3 必需、4 工具（当可选处理）、5 不兼容、6 内嵌。
type curseForgeDependency struct {
	ModID        int64 `json:"modId"`
	RelationType int   `json:"relationType"`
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
// relevance 用「热度」（Popularity），downloads 用「总下载量」，updated 用「最后更新」；
// follows（POPULARITY）也映射到热度，newest（DATE_CREATED）映射到 sortField 11
// （对齐 HMCL CurseForgeRemoteAddonRepository.toModsSearchSortField）。
func curseForgeSortField(sort string) (field int, order string) {
	switch strings.ToLower(strings.TrimSpace(sort)) {
	case SortDownloads:
		return curseForgeSortTotalDownloads, "desc"
	case SortUpdated:
		return curseForgeSortLastUpdated, "desc"
	case SortNewest:
		return curseForgeSortDateCreated, "desc"
	case SortFollows:
		return curseForgeSortPopularity, "desc"
	default:
		return curseForgeSortPopularity, "desc"
	}
}

// curseForgeHeaders 返回 CurseForge 接口需要的请求头（内置的公共 API 密钥）。
func (c *Client) curseForgeHeaders() map[string]string {
	return map[string]string{"x-api-key": curseForgeAPIKey}
}

// searchCurseForge 在 CurseForge 上搜索内容。
func (c *Client) searchCurseForge(ctx context.Context, req SearchRequest, kind string, offset, limit int) (SearchResult, error) {
	headers := c.curseForgeHeaders()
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
	if categoryID, err := strconv.Atoi(strings.TrimSpace(req.Category)); err == nil && categoryID > 0 {
		// 分类 id（对齐 HMCL CurseForgeRemoteAddonRepository.search 的 categoryId）。
		params.Set("categoryId", strconv.Itoa(categoryID))
	}

	endpoint := queryURL(baseURL(c.CurseForgeBase, curseForgeBase), "mods/search", params)
	var resp curseForgeSearchResponse
	if err := c.doJSONCandidates(ctx, endpoint, headers, &resp); err != nil {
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
	headers := c.curseForgeHeaders()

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
	if err := c.doJSONCandidates(ctx, endpoint, headers, &resp); err != nil {
		return nil, fmt.Errorf("查询 CurseForge 文件列表失败：%w", err)
	}

	out := make([]Version, 0, len(resp.Data))
	for _, file := range resp.Data {
		version := convertCurseForgeFile(file)
		// 文件声明的依赖记进进程内的旁表：依赖解析递归展开时用它取回
		// （Version 结构里不放依赖字段，保持 JSON 契约不变）。
		rememberCurseForgeDependencies(Version{ProjectID: projectID, ID: version.ID}, file.Dependencies)
		out = append(out, version)
	}
	return out, nil
}

// curseForgeFileDetail 带回文件声明的依赖一起取 CurseForge 的文件信息。
//
// 安装时靠这份详情把依赖数组一起拿到（对齐 HMCL 的 CurseAddon.LatestFile.dependencies）。
type curseForgeFileDetail struct {
	// file 文件本身的下载信息。
	file VersionFile
	// dependencies 该文件声明的依赖（relationType 等原始字段）。
	dependencies []curseForgeDependency
}

// curseForgeFileDetail 取 CurseForge 某个文件的下载信息与依赖声明。
func (c *Client) curseForgeFileDetail(ctx context.Context, projectID, fileID string) (curseForgeFileDetail, error) {
	headers := c.curseForgeHeaders()
	if strings.TrimSpace(projectID) == "" {
		return curseForgeFileDetail{}, errors.New("未指定项目 id")
	}

	endpoint := queryURL(baseURL(c.CurseForgeBase, curseForgeBase),
		"mods/"+url.PathEscape(projectID)+"/files/"+url.PathEscape(fileID), nil)
	var resp curseForgeFileResponse
	if err := c.doJSONCandidates(ctx, endpoint, headers, &resp); err != nil {
		return curseForgeFileDetail{}, fmt.Errorf("查询 CurseForge 文件信息失败：%w", err)
	}
	version := convertCurseForgeFile(resp.Data)
	return curseForgeFileDetail{
		file:         version.Files[0],
		dependencies: resp.Data.Dependencies,
	}, nil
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
	projectID := ""
	if file.ModID > 0 {
		// 文件项自带 modId：把它当作版本的项目 id，依赖解析与去重要用到。
		projectID = strconv.FormatInt(file.ModID, 10)
	}
	return Version{
		ID:            strconv.FormatInt(file.ID, 10),
		ProjectID:     projectID,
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
