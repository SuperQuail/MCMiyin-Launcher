package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Category 是一个筛选分类（对应 HMCL 的 RemoteAddonRepository.Category）。
type Category struct {
	// ID 分类标识：Modrinth 是标签名（如 optimization），CurseForge 是 categoryId 的十进制串。
	ID string `json:"id"`
	// Name 展示名。
	Name string `json:"name"`
	// Kind 该分类适用的内容类型（mod / resourcepack / shader / modpack）。
	Kind string `json:"kind"`
	// Children 子分类（只有 CurseForge 有层级）。
	Children []Category `json:"children,omitempty"`
}

// CategoriesRequest 是查询筛选分类的请求。
type CategoriesRequest struct {
	// Source 来源。
	Source string `json:"source"`
	// Kind 内容类型。
	Kind string `json:"kind"`
}

// ProjectDetail 是项目详情（对齐 HMCL RemoteAddon.IAddon 的展示字段）。
type ProjectDetail struct {
	Project
	// Body 项目正文（Modrinth 的 markdown 说明；CurseForge 没有对应字段时为空）。
	Body string `json:"body"`
	// GameVersions 支持的（或最新版本支持的）游戏版本列表。
	GameVersions []string `json:"game_versions"`
	// Loaders 支持的加载器列表。
	Loaders []string `json:"loaders"`
	// Updated 最后更新时间。
	Updated string `json:"updated"`
}

// Categories 返回某个来源某个内容类型的筛选项。
//
// Modrinth 取 /v2/tag/category 并按 project_type 过滤；CurseForge 取
// /v1/categories?gameId=432&classId=<classId> 并按 parentCategoryId 组成两级结构
// （对齐 HMCL CurseForgeRemoteAddonRepository.getCategories / reorganizeCategories）。
// 世界在 Modrinth 上没有分类，返回空切片。
func (c *Client) Categories(ctx context.Context, req CategoriesRequest) ([]Category, error) {
	source, err := normalizeSource(req.Source)
	if err != nil {
		return nil, err
	}
	kind, err := normalizeKind(req.Kind)
	if err != nil {
		return nil, err
	}
	switch source {
	case SourceModrinth:
		return c.categoriesModrinth(ctx, kind)
	default:
		return c.categoriesCurseForge(ctx, kind)
	}
}

// Project 查询一个项目的详情。
func (c *Client) Project(ctx context.Context, source, kind, projectID string) (ProjectDetail, error) {
	resolved, err := normalizeSource(source)
	if err != nil {
		return ProjectDetail{}, err
	}
	normalizedKind, err := normalizeKind(kind)
	if err != nil {
		return ProjectDetail{}, err
	}
	id := strings.TrimSpace(projectID)
	if id == "" {
		return ProjectDetail{}, errors.New("未指定项目 id")
	}
	switch resolved {
	case SourceModrinth:
		return c.projectModrinth(ctx, normalizedKind, id)
	default:
		return c.projectCurseForge(ctx, normalizedKind, id)
	}
}

// modrinthCategory 是 /v2/tag/category 的响应项。
type modrinthCategory struct {
	Icon        string `json:"icon"`
	Name        string `json:"name"`
	ProjectType string `json:"project_type"`
	Header      string `json:"header"`
}

// categoriesModrinth 查询 Modrinth 的分类标签。
func (c *Client) categoriesModrinth(ctx context.Context, kind string) ([]Category, error) {
	projectType, err := modrinthProjectType(kind)
	if err != nil {
		return []Category{}, nil
	}
	endpoint := queryURL(baseURL(c.ModrinthBase, modrinthBase), "tag/category", nil)
	var raw []modrinthCategory
	if err := c.doJSONCandidates(ctx, endpoint, nil, &raw); err != nil {
		return nil, fmt.Errorf("查询 Modrinth 分类失败：%w", err)
	}

	out := make([]Category, 0, len(raw))
	for _, item := range raw {
		if item.ProjectType != projectType {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		out = append(out, Category{ID: name, Name: name, Kind: kind})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// curseForgeCategory 是 /v1/categories 的响应项。
type curseForgeCategory struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	ParentCategoryID int64  `json:"parentCategoryId"`
	ClassID          int64  `json:"classId"`
}

// curseForgeCategoriesResponse 是 /v1/categories 的响应。
type curseForgeCategoriesResponse struct {
	Data []curseForgeCategory `json:"data"`
}

// categoriesCurseForge 查询 CurseForge 的分类并按层级重组。
func (c *Client) categoriesCurseForge(ctx context.Context, kind string) ([]Category, error) {
	classID, err := curseForgeClassID(kind)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("gameId", strconv.Itoa(curseForgeGameID))
	params.Set("classId", strconv.Itoa(classID))

	endpoint := queryURL(baseURL(c.CurseForgeBase, curseForgeBase), "categories", params)
	var resp curseForgeCategoriesResponse
	if err := c.doJSONCandidates(ctx, endpoint, c.curseForgeHeaders(), &resp); err != nil {
		return nil, fmt.Errorf("查询 CurseForge 分类失败：%w", err)
	}
	return reorganizeCurseForgeCategories(resp.Data, int64(classID), kind), nil
}

// reorganizeCurseForgeCategories 把平铺的分类列表按 parentCategoryId 组成两级结构：
// parentCategoryId 等于 classId 的是顶层，其余挂到各自的父分类下（对齐 HMCL
// reorganizeCategories）；父分类不存在的条目忽略。
func reorganizeCurseForgeCategories(items []curseForgeCategory, rootID int64, kind string) []Category {
	byID := make(map[int64]curseForgeCategory, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	out := make([]Category, 0, len(items))
	index := make(map[int64]int, len(items))
	for _, item := range items {
		if item.ParentCategoryID == rootID {
			index[item.ID] = len(out)
			out = append(out, Category{
				ID:   strconv.FormatInt(item.ID, 10),
				Name: strings.TrimSpace(item.Name),
				Kind: kind,
			})
		}
	}
	for _, item := range items {
		if item.ParentCategoryID == rootID {
			continue
		}
		at, ok := index[item.ParentCategoryID]
		if !ok {
			continue
		}
		out[at].Children = append(out[at].Children, Category{
			ID:   strconv.FormatInt(item.ID, 10),
			Name: strings.TrimSpace(item.Name),
			Kind: kind,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	for i := range out {
		sort.SliceStable(out[i].Children, func(a, b int) bool { return out[i].Children[a].Name < out[i].Children[b].Name })
	}
	return out
}

// modrinthProject 是 /v2/project/{id} 的响应。
type modrinthProject struct {
	ID           string   `json:"id"`
	Slug         string   `json:"slug"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	Body         string   `json:"body"`
	ProjectType  string   `json:"project_type"`
	IconURL      string   `json:"icon_url"`
	Downloads    int64    `json:"downloads"`
	DateModified string   `json:"date_modified"`
	Categories   []string `json:"categories"`
	GameVersions []string `json:"game_versions"`
	Loaders      []string `json:"loaders"`
}

// projectModrinth 查询 Modrinth 的项目详情。
func (c *Client) projectModrinth(ctx context.Context, kind, projectID string) (ProjectDetail, error) {
	endpoint := queryURL(baseURL(c.ModrinthBase, modrinthBase), "project/"+url.PathEscape(projectID), nil)
	var item modrinthProject
	if err := c.doJSONCandidates(ctx, endpoint, nil, &item); err != nil {
		return ProjectDetail{}, fmt.Errorf("查询 Modrinth 项目详情失败：%w", err)
	}
	if strings.TrimSpace(item.ID) == "" {
		return ProjectDetail{}, errors.New("该项目不存在")
	}
	return ProjectDetail{
		Project: Project{
			ID:          item.ID,
			Source:      SourceModrinth,
			Kind:        kind,
			Slug:        item.Slug,
			Title:       item.Title,
			Description: item.Description,
			IconURL:     item.IconURL,
			Downloads:   item.Downloads,
			Updated:     item.DateModified,
			Categories:  nonNilStrings(item.Categories),
		},
		Body:         item.Body,
		GameVersions: nonNilStrings(item.GameVersions),
		Loaders:      nonNilStrings(item.Loaders),
		Updated:      item.DateModified,
	}, nil
}

// curseForgeProjectResponse 是 /v1/mods/{id} 的响应。
type curseForgeProjectResponse struct {
	Data curseForgeModDetail `json:"data"`
}

// curseForgeModDetail 是 /v1/mods/{id} 的响应项（比搜索项多几个字段）。
type curseForgeModDetail struct {
	curseForgeMod
	LatestFiles []curseForgeFile `json:"latestFiles"`
}

// projectCurseForge 查询 CurseForge 的项目详情。
//
// 详情接口不返回支持的加载器与游戏版本列表，这里用 latestFiles 里的取值合并出来。
func (c *Client) projectCurseForge(ctx context.Context, kind, projectID string) (ProjectDetail, error) {
	endpoint := queryURL(baseURL(c.CurseForgeBase, curseForgeBase), "mods/"+url.PathEscape(projectID), nil)
	var resp curseForgeProjectResponse
	if err := c.doJSONCandidates(ctx, endpoint, c.curseForgeHeaders(), &resp); err != nil {
		return ProjectDetail{}, fmt.Errorf("查询 CurseForge 项目详情失败：%w", err)
	}
	detail := resp.Data
	if detail.ID == 0 {
		return ProjectDetail{}, errors.New("该项目不存在")
	}

	gameVersions := make([]string, 0, 8)
	loaders := make([]string, 0, 4)
	seenVersion := map[string]bool{}
	seenLoader := map[string]bool{}
	for _, file := range detail.LatestFiles {
		for _, value := range file.GameVersions {
			trimmed := strings.TrimSpace(value)
			if trimmed == "" {
				continue
			}
			if loader := normalizeCurseForgeLoader(trimmed); loader != "" {
				if !seenLoader[loader] {
					seenLoader[loader] = true
					loaders = append(loaders, loader)
				}
				continue
			}
			if !seenVersion[trimmed] {
				seenVersion[trimmed] = true
				gameVersions = append(gameVersions, trimmed)
			}
		}
	}

	project := convertCurseForgeMod(detail.curseForgeMod, kind)
	return ProjectDetail{
		Project:      project,
		GameVersions: gameVersions,
		Loaders:      loaders,
		Updated:      project.Updated,
	}, nil
}

// CurseForgeCategoryTree 把分类切片编码成 JSON（测试与调用方需要原始结构时使用）。
func CurseForgeCategoryTree(categories []Category) ([]byte, error) {
	return json.Marshal(categories)
}
