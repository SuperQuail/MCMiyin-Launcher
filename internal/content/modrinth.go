package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// modrinthBase 是 Modrinth 接口的官方根地址。
const modrinthBase = "https://api.modrinth.com/v2"

// modrinthSearchResponse 是 /v2/search 的响应。
type modrinthSearchResponse struct {
	Hits      []modrinthHit `json:"hits"`
	Offset    int           `json:"offset"`
	Limit     int           `json:"limit"`
	TotalHits int           `json:"total_hits"`
}

// modrinthHit 是搜索结果里的一项。
type modrinthHit struct {
	ProjectID    string   `json:"project_id"`
	ProjectType  string   `json:"project_type"`
	Slug         string   `json:"slug"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	Author       string   `json:"author"`
	IconURL      string   `json:"icon_url"`
	Downloads    int64    `json:"downloads"`
	DateModified string   `json:"date_modified"`
	Categories   []string `json:"categories"`
}

// modrinthVersion 是 /v2/project/{id}/version 与 /v2/version/{id} 的响应项。
type modrinthVersion struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	VersionNumber string         `json:"version_number"`
	GameVersions  []string       `json:"game_versions"`
	Loaders       []string       `json:"loaders"`
	Files         []modrinthFile `json:"files"`
	DatePublished string         `json:"date_published"`
	Downloads     int64          `json:"downloads"`
	VersionType   string         `json:"version_type"`
}

// modrinthFile 是版本里的一个文件。
type modrinthFile struct {
	URL      string            `json:"url"`
	FileName string            `json:"filename"`
	Size     int64             `json:"size"`
	Hashes   map[string]string `json:"hashes"`
	Primary  bool              `json:"primary"`
}

// modrinthProjectType 把内容类型映射成 Modrinth 的 project_type 取值。
//
// Modrinth 只有 mod / resourcepack / shader / modpack 四类，没有世界。
func modrinthProjectType(kind string) (string, error) {
	switch kind {
	case KindMod:
		return "mod", nil
	case KindResourcePack:
		return "resourcepack", nil
	case KindShader:
		return "shader", nil
	case KindModpack:
		return "modpack", nil
	case KindWorld:
		return "", errors.New("该来源不支持世界搜索")
	default:
		return "", fmt.Errorf("不支持的内容类型：%s", kind)
	}
}

// modrinthIndex 把排序方式映射成 /v2/search 的 index 取值。
func modrinthIndex(sort string) string {
	switch strings.ToLower(strings.TrimSpace(sort)) {
	case SortDownloads:
		return "downloads"
	case SortUpdated:
		return "updated"
	default:
		return "relevance"
	}
}

// searchModrinth 在 Modrinth 上搜索内容。
func (c *Client) searchModrinth(ctx context.Context, req SearchRequest, kind string, offset, limit int) (SearchResult, error) {
	projectType, err := modrinthProjectType(kind)
	if err != nil {
		return SearchResult{}, err
	}

	facets := [][]string{{"project_type:" + projectType}}
	if mc := strings.TrimSpace(req.GameVersion); mc != "" {
		facets = append(facets, []string{"versions:" + mc})
	}
	if loader := strings.ToLower(strings.TrimSpace(req.Loader)); loader != "" && kind == KindMod {
		// 加载器只对模组有意义：资源包与光影在 Modrinth 上不按加载器分类。
		facets = append(facets, []string{"categories:" + loader})
	}
	facetsJSON, err := json.Marshal(facets)
	if err != nil {
		return SearchResult{}, err
	}

	params := url.Values{}
	params.Set("query", strings.TrimSpace(req.Query))
	params.Set("facets", string(facetsJSON))
	params.Set("index", modrinthIndex(req.Sort))
	params.Set("offset", strconv.Itoa(offset))
	params.Set("limit", strconv.Itoa(limit))

	endpoint := queryURL(baseURL(c.ModrinthBase, modrinthBase), "search", params)
	var resp modrinthSearchResponse
	if err := c.doJSON(ctx, endpoint, nil, &resp); err != nil {
		return SearchResult{}, fmt.Errorf("搜索 Modrinth 内容失败：%w", err)
	}

	items := make([]Project, 0, len(resp.Hits))
	for _, hit := range resp.Hits {
		items = append(items, Project{
			ID:          hit.ProjectID,
			Source:      SourceModrinth,
			Kind:        kind,
			Slug:        hit.Slug,
			Title:       hit.Title,
			Description: hit.Description,
			Author:      hit.Author,
			IconURL:     hit.IconURL,
			Downloads:   hit.Downloads,
			Updated:     hit.DateModified,
			Categories:  nonNilStrings(hit.Categories),
		})
	}
	return SearchResult{
		Items:   items,
		Total:   resp.TotalHits,
		HasMore: offset+len(items) < resp.TotalHits,
	}, nil
}

// versionsModrinth 查询 Modrinth 项目的版本列表。
func (c *Client) versionsModrinth(ctx context.Context, req VersionsRequest, kind, projectID string) ([]Version, error) {
	if kind == KindWorld {
		return nil, errors.New("该来源不支持世界搜索")
	}
	params := url.Values{}
	if mc := strings.TrimSpace(req.GameVersion); mc != "" {
		params.Set("game_versions", jsonStringArray([]string{mc}))
	}
	if loader := strings.ToLower(strings.TrimSpace(req.Loader)); loader != "" {
		params.Set("loaders", jsonStringArray([]string{loader}))
	}

	endpoint := queryURL(baseURL(c.ModrinthBase, modrinthBase), "project/"+url.PathEscape(projectID)+"/version", params)
	var raw []modrinthVersion
	if err := c.doJSON(ctx, endpoint, nil, &raw); err != nil {
		return nil, fmt.Errorf("查询 Modrinth 版本列表失败：%w", err)
	}

	out := make([]Version, 0, len(raw))
	for _, item := range raw {
		out = append(out, convertModrinthVersion(item))
	}
	return out, nil
}

// modrinthVersionFile 取一个 Modrinth 版本的安装文件（优先主文件）。
func (c *Client) modrinthVersionFile(ctx context.Context, versionID string) (VersionFile, error) {
	endpoint := queryURL(baseURL(c.ModrinthBase, modrinthBase), "version/"+url.PathEscape(versionID), nil)
	var item modrinthVersion
	if err := c.doJSON(ctx, endpoint, nil, &item); err != nil {
		return VersionFile{}, fmt.Errorf("查询 Modrinth 版本信息失败：%w", err)
	}
	if len(item.Files) == 0 {
		return VersionFile{}, errors.New("该版本没有可下载的文件")
	}
	chosen := item.Files[0]
	for _, file := range item.Files {
		if file.Primary {
			chosen = file
			break
		}
	}
	return convertModrinthFile(chosen), nil
}

// convertModrinthVersion 把 Modrinth 的版本响应转成本包的 Version。
func convertModrinthVersion(item modrinthVersion) Version {
	files := make([]VersionFile, 0, len(item.Files))
	for _, file := range item.Files {
		files = append(files, convertModrinthFile(file))
	}
	return Version{
		ID:            item.ID,
		Name:          item.Name,
		VersionNumber: item.VersionNumber,
		GameVersions:  nonNilStrings(item.GameVersions),
		Loaders:       nonNilStrings(item.Loaders),
		Files:         files,
		DatePublished: item.DatePublished,
		Downloads:     item.Downloads,
		VersionType:   item.VersionType,
	}
}

// convertModrinthFile 把 Modrinth 的文件项转成本包的 VersionFile。
func convertModrinthFile(file modrinthFile) VersionFile {
	return VersionFile{
		URL:      file.URL,
		FileName: file.FileName,
		Size:     file.Size,
		SHA1:     strings.ToLower(strings.TrimSpace(file.Hashes["sha1"])),
		Primary:  file.Primary,
	}
}

// jsonStringArray 把字符串切片编码成 JSON 数组（Modrinth 的查询参数格式）。
func jsonStringArray(values []string) string {
	data, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(data)
}

// nonNilStrings 保证返回的切片不是 nil（JSON 序列化成 [] 而不是 null）。
func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
