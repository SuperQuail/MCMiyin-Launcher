package content

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeFetcher 是假下载器：按 URL 写出预置内容并记录调用参数。
type fakeFetcher struct {
	mu      sync.Mutex
	files   map[string][]byte
	calls   []string
	sha1s   map[string]string
	dests   map[string]string
	failErr error
}

func (f *fakeFetcher) Fetch(_ context.Context, rawURL, dest, sha1Hex string, _ func(done, total int64)) error {
	f.mu.Lock()
	f.calls = append(f.calls, rawURL)
	if f.sha1s == nil {
		f.sha1s = map[string]string{}
	}
	if f.dests == nil {
		f.dests = map[string]string{}
	}
	f.sha1s[rawURL] = sha1Hex
	f.dests[rawURL] = dest
	content, ok := f.files[rawURL]
	failErr := f.failErr
	f.mu.Unlock()

	if failErr != nil {
		return failErr
	}
	if !ok {
		return os.ErrNotExist
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, content, 0o644)
}

// newModrinthServer 启动假的 Modrinth 接口，并返回客户端。
func newModrinthServer(t *testing.T, mux *http.ServeMux) (*httptest.Server, *Client) {
	t.Helper()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := NewClient(server.Client())
	client.ModrinthBase = server.URL
	client.CurseForgeBase = server.URL
	return server, client
}

// TestModrinthSearch 断言 Modrinth 搜索的查询参数与结果映射。
func TestModrinthSearch(t *testing.T) {
	var gotQuery url.Values
	var gotPath string
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "MCMiyin-Launcher/") {
			t.Errorf("User-Agent = %q", ua)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"hits": []map[string]any{{
				"project_id":    "AANobbMI",
				"slug":          "sodium",
				"title":         "Sodium",
				"description":   "性能优化模组",
				"author":        "jellysquid3",
				"icon_url":      "https://cdn.example.test/icon.webp",
				"downloads":     268415672,
				"date_modified": "2026-12-08T17:00:43.905879+00:00",
				"categories":    []string{"fabric", "optimization"},
			}},
			"offset":     20,
			"limit":      20,
			"total_hits": 119,
		})
	})
	_, client := newModrinthServer(t, mux)

	result, err := client.Search(context.Background(), SearchRequest{
		Source:      SourceModrinth,
		Kind:        KindMod,
		Query:       "sodium",
		GameVersion: "1.20.1",
		Loader:      "fabric",
		Offset:      20,
		Limit:       20,
		Sort:        SortDownloads,
	})
	if err != nil {
		t.Fatalf("Search 失败: %v", err)
	}
	if gotPath != "/search" {
		t.Errorf("请求路径 = %q", gotPath)
	}
	if gotQuery.Get("query") != "sodium" || gotQuery.Get("index") != "downloads" {
		t.Errorf("查询参数不符: %v", gotQuery)
	}
	if gotQuery.Get("offset") != "20" || gotQuery.Get("limit") != "20" {
		t.Errorf("分页参数不符: %v", gotQuery)
	}
	facets := gotQuery.Get("facets")
	for _, want := range []string{"project_type:mod", "versions:1.20.1", "categories:fabric"} {
		if !strings.Contains(facets, want) {
			t.Errorf("facets 里缺少 %q: %s", want, facets)
		}
	}

	if len(result.Items) != 1 {
		t.Fatalf("结果条数 = %d", len(result.Items))
	}
	item := result.Items[0]
	if item.ID != "AANobbMI" || item.Source != SourceModrinth || item.Kind != KindMod {
		t.Errorf("结果项不符: %+v", item)
	}
	if item.Title != "Sodium" || item.Author != "jellysquid3" || item.Downloads != 268415672 {
		t.Errorf("结果项字段不符: %+v", item)
	}
	if result.Total != 119 || !result.HasMore {
		t.Errorf("分页结果不符: total=%d has_more=%v", result.Total, result.HasMore)
	}
}

// TestModrinthSearchClampsLimit 断言 limit 超过上限时按上限请求。
func TestModrinthSearchClampsLimit(t *testing.T) {
	var gotLimit string
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		gotLimit = r.URL.Query().Get("limit")
		_ = json.NewEncoder(w).Encode(map[string]any{"hits": []any{}, "total_hits": 0})
	})
	_, client := newModrinthServer(t, mux)

	if _, err := client.Search(context.Background(), SearchRequest{
		Source: SourceModrinth, Kind: KindMod, Limit: 500,
	}); err != nil {
		t.Fatalf("Search 失败: %v", err)
	}
	if gotLimit != "100" {
		t.Errorf("limit 应被截到 100，实际 %q", gotLimit)
	}
}

// TestModrinthWorldUnsupported 断言 Modrinth 不支持世界搜索与安装。
func TestModrinthWorldUnsupported(t *testing.T) {
	mux := http.NewServeMux()
	_, client := newModrinthServer(t, mux)

	if _, err := client.Search(context.Background(), SearchRequest{
		Source: SourceModrinth, Kind: KindWorld,
	}); err == nil || !strings.Contains(err.Error(), "该来源不支持世界搜索") {
		t.Fatalf("世界搜索应报错，实际: %v", err)
	}
	if _, err := client.Versions(context.Background(), VersionsRequest{
		Source: SourceModrinth, Kind: KindWorld, ProjectID: "x",
	}); err == nil || !strings.Contains(err.Error(), "该来源不支持世界搜索") {
		t.Fatalf("世界版本列表应报错，实际: %v", err)
	}
}

// TestModrinthVersions 断言版本列表查询参数与字段映射。
func TestModrinthVersions(t *testing.T) {
	var gotQuery url.Values
	mux := http.NewServeMux()
	mux.HandleFunc("/project/AANobbMI/version", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id":             "OihdIimA",
			"name":           "Sodium 0.5.13 for Fabric",
			"version_number": "mc1.20.1-0.5.13-fabric",
			"game_versions":  []string{"1.20.1"},
			"loaders":        []string{"fabric", "quilt"},
			"date_published": "2025-03-03T17:45:49.132919Z",
			"downloads":      13221842,
			"version_type":   "release",
			"files": []map[string]any{{
				"url":      "https://cdn.example.test/sodium.jar",
				"filename": "sodium.jar",
				"size":     971552,
				"primary":  true,
				"hashes":   map[string]string{"sha1": "BCD"},
			}},
		}})
	})
	_, client := newModrinthServer(t, mux)

	versions, err := client.Versions(context.Background(), VersionsRequest{
		Source:      SourceModrinth,
		Kind:        KindMod,
		ProjectID:   "AANobbMI",
		GameVersion: "1.20.1",
		Loader:      "fabric",
	})
	if err != nil {
		t.Fatalf("Versions 失败: %v", err)
	}
	if !strings.Contains(gotQuery.Get("loaders"), "fabric") || !strings.Contains(gotQuery.Get("game_versions"), "1.20.1") {
		t.Errorf("查询参数不符: %v", gotQuery)
	}
	if len(versions) != 1 {
		t.Fatalf("版本数 = %d", len(versions))
	}
	v := versions[0]
	if v.ID != "OihdIimA" || v.VersionNumber != "mc1.20.1-0.5.13-fabric" || v.VersionType != "release" {
		t.Errorf("版本字段不符: %+v", v)
	}
	if len(v.Files) != 1 || v.Files[0].SHA1 != "bcd" || !v.Files[0].Primary {
		t.Errorf("文件字段不符: %+v", v.Files)
	}
}

// TestModrinthInstall 断言按版本文件下载到目标目录并校验 sha1。
func TestModrinthInstall(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/OihdIimA", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "OihdIimA",
			"files": []map[string]any{
				{"url": "https://cdn.example.test/extra.jar", "filename": "extra.jar", "size": 1, "primary": false},
				{"url": "https://cdn.example.test/sodium.jar", "filename": "sodium.jar", "size": 2, "primary": true, "hashes": map[string]string{"sha1": "abc"}},
			},
		})
	})
	_, client := newModrinthServer(t, mux)
	fetcher := &fakeFetcher{files: map[string][]byte{"https://cdn.example.test/sodium.jar": []byte("sodium")}}
	client.Fetcher = fetcher

	dir := filepath.Join(t.TempDir(), "mods")
	if err := client.Install(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "AANobbMI", VersionID: "OihdIimA",
	}, dir); err != nil {
		t.Fatalf("Install 失败: %v", err)
	}

	dest := filepath.Join(dir, "sodium.jar")
	if data, err := os.ReadFile(dest); err != nil || string(data) != "sodium" {
		t.Fatalf("文件未落盘: %v %q", err, data)
	}
	if fetcher.sha1s["https://cdn.example.test/sodium.jar"] != "abc" {
		t.Errorf("下载器收到的 sha1 = %q", fetcher.sha1s["https://cdn.example.test/sodium.jar"])
	}
	if len(fetcher.calls) != 1 {
		t.Errorf("只应下载主文件，实际下载 %d 个", len(fetcher.calls))
	}
}

// TestCurseForgeBuiltinKey 断言 CurseForge 接口始终使用内置的公共密钥。
func TestCurseForgeBuiltinKey(t *testing.T) {
	if curseForgeAPIKey == "" {
		t.Fatal("内置 CurseForge 密钥不应为空")
	}
	client := &Client{}
	headers := client.curseForgeHeaders()
	if headers["x-api-key"] != curseForgeAPIKey {
		t.Fatalf("应使用内置密钥，实际: %q", headers["x-api-key"])
	}
}

// TestCurseForgeSearch 断言 CurseForge 搜索的查询参数与结果映射。
func TestCurseForgeSearch(t *testing.T) {
	var gotQuery url.Values
	var gotKey string
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/search", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		gotKey = r.Header.Get("x-api-key")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{
				"id":            238222,
				"name":          "Just Enough Items",
				"slug":          "jei",
				"summary":       "查看物品与配方",
				"downloadCount": 123456,
				"dateModified":  "2024-01-02T03:04:05.00Z",
				"authors":       []map[string]any{{"name": "mezz"}},
				"logo":          map[string]any{"thumbnailUrl": "https://cdn.example.test/jei.png"},
				"categories":    []map[string]any{{"name": "API and Library"}},
			}},
			"pagination": map[string]any{"index": 0, "pageSize": 50, "resultCount": 1, "totalCount": 42},
		})
	})
	_, client := newModrinthServer(t, mux)

	result, err := client.Search(context.Background(), SearchRequest{
		Source:      SourceCurseForge,
		Kind:        KindMod,
		Query:       "jei",
		GameVersion: "1.20.1",
		Loader:      "fabric",
		Limit:       80,
		Sort:        SortDownloads,
	})
	if err != nil {
		t.Fatalf("Search 失败: %v", err)
	}
	if gotKey != curseForgeAPIKey {
		t.Errorf("x-api-key = %q，期望内置密钥", gotKey)
	}
	if gotQuery.Get("gameId") != "432" || gotQuery.Get("classId") != "6" {
		t.Errorf("游戏或分类参数不符: %v", gotQuery)
	}
	if gotQuery.Get("modLoaderType") != "4" {
		t.Errorf("加载器参数不符: %v", gotQuery)
	}
	if gotQuery.Get("sortField") != "6" || gotQuery.Get("sortOrder") != "desc" {
		t.Errorf("排序参数不符: %v", gotQuery)
	}
	if gotQuery.Get("pageSize") != "50" {
		t.Errorf("pageSize 应截到 50，实际 %q", gotQuery.Get("pageSize"))
	}
	if gotQuery.Get("searchFilter") != "jei" || gotQuery.Get("gameVersion") != "1.20.1" {
		t.Errorf("搜索参数不符: %v", gotQuery)
	}

	if len(result.Items) != 1 {
		t.Fatalf("结果条数 = %d", len(result.Items))
	}
	item := result.Items[0]
	if item.ID != "238222" || item.Source != SourceCurseForge || item.Title != "Just Enough Items" {
		t.Errorf("结果项不符: %+v", item)
	}
	if item.Author != "mezz" || item.IconURL != "https://cdn.example.test/jei.png" {
		t.Errorf("作者或图标不符: %+v", item)
	}
	if result.Total != 42 || !result.HasMore {
		t.Errorf("分页结果不符: %+v", result)
	}
}

// TestCurseForgeVersions 断言 CurseForge 文件列表的映射（加载器从 gameVersions 里分离）。
func TestCurseForgeVersions(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/238222/files", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("modLoaderType"); got != "4" {
			t.Errorf("modLoaderType = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{
				"id":           4567,
				"displayName":  "JEI 15.2.0",
				"fileName":     "jei-1.20.1-15.2.0.jar",
				"fileDate":     "2024-01-02T03:04:05.00Z",
				"fileLength":   1234,
				"downloadUrl":  "https://cdn.example.test/jei.jar",
				"releaseType":  2,
				"gameVersions": []string{"1.20.1", "Fabric"},
				"hashes":       []map[string]any{{"value": "SHA1VALUE", "algo": 1}, {"value": "md5", "algo": 2}},
			}},
			"pagination": map[string]any{"index": 0, "pageSize": 50, "resultCount": 1, "totalCount": 1},
		})
	})
	_, client := newModrinthServer(t, mux)

	versions, err := client.Versions(context.Background(), VersionsRequest{
		Source: SourceCurseForge, Kind: KindMod, ProjectID: "238222", GameVersion: "1.20.1", Loader: "fabric",
	})
	if err != nil {
		t.Fatalf("Versions 失败: %v", err)
	}
	if len(versions) != 1 {
		t.Fatalf("版本数 = %d", len(versions))
	}
	v := versions[0]
	if v.ID != "4567" || v.Name != "JEI 15.2.0" || v.VersionType != "beta" {
		t.Errorf("版本字段不符: %+v", v)
	}
	if len(v.GameVersions) != 1 || v.GameVersions[0] != "1.20.1" {
		t.Errorf("游戏版本字段不符: %+v", v.GameVersions)
	}
	if len(v.Loaders) != 1 || v.Loaders[0] != "fabric" {
		t.Errorf("加载器字段不符: %+v", v.Loaders)
	}
	if len(v.Files) != 1 || v.Files[0].SHA1 != "sha1value" || v.Files[0].Size != 1234 {
		t.Errorf("文件字段不符: %+v", v.Files)
	}
}

// TestCurseForgeInstall 断言 CurseForge 文件安装，以及没有下载地址时的错误。
func TestCurseForgeInstall(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/238222/files/4567", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id": 4567, "fileName": "jei.jar", "fileLength": 4,
			"downloadUrl": "https://cdn.example.test/jei.jar",
			"hashes":      []map[string]any{{"value": "SHA1", "algo": 1}},
		}})
	})
	mux.HandleFunc("/mods/238222/files/9999", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id": 9999, "fileName": "blocked.jar", "downloadUrl": "",
		}})
	})
	_, client := newModrinthServer(t, mux)
	fetcher := &fakeFetcher{files: map[string][]byte{"https://cdn.example.test/jei.jar": []byte("jei!")}}
	client.Fetcher = fetcher

	dir := filepath.Join(t.TempDir(), "mods")
	if err := client.Install(context.Background(), InstallRequest{
		Source: SourceCurseForge, Kind: KindMod, ProjectID: "238222", VersionID: "4567",
	}, dir); err != nil {
		t.Fatalf("Install 失败: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "jei.jar")); err != nil || string(data) != "jei!" {
		t.Fatalf("文件未落盘: %v %q", err, data)
	}

	err := client.Install(context.Background(), InstallRequest{
		Source: SourceCurseForge, Kind: KindMod, ProjectID: "238222", VersionID: "9999",
	}, dir)
	if err == nil || !strings.Contains(err.Error(), "未提供下载地址") {
		t.Fatalf("没有下载地址时应报错，实际: %v", err)
	}
}

// buildWorldZip 构造一个世界压缩包。
func buildWorldZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	for name, content := range entries {
		writer, err := zw.Create(name)
		if err != nil {
			t.Fatalf("创建 zip 条目失败: %v", err)
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			t.Fatalf("写 zip 条目失败: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	return buf.Bytes()
}

// TestWorldInstall 断言世界压缩包解压到 saves/<存档名>。
func TestWorldInstall(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/1/files/2", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id": 2, "fileName": "我的世界.zip", "fileLength": 10,
			"downloadUrl": "https://cdn.example.test/world.zip",
			"hashes":      []map[string]any{{"value": "sha1world", "algo": 1}},
		}})
	})
	_, client := newModrinthServer(t, mux)
	client.Fetcher = &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/world.zip": buildWorldZip(t, map[string]string{
			"level.dat":        "level",
			"region/r.0.0.mca": "region",
		}),
	}}

	saves := filepath.Join(t.TempDir(), "saves")
	if err := client.Install(context.Background(), InstallRequest{
		Source: SourceCurseForge, Kind: KindWorld, ProjectID: "1", VersionID: "2",
	}, saves); err != nil {
		t.Fatalf("Install 失败: %v", err)
	}

	if data, err := os.ReadFile(filepath.Join(saves, "我的世界", "level.dat")); err != nil || string(data) != "level" {
		t.Fatalf("世界文件未解压: %v %q", err, data)
	}
	if _, err := os.Stat(filepath.Join(saves, "我的世界", "region", "r.0.0.mca")); err != nil {
		t.Errorf("子目录文件未解压: %v", err)
	}
}

// TestWorldInstallRejectsZipSlip 断言带目录穿越条目的压缩包被拒绝且不留下存档目录。
func TestWorldInstallRejectsZipSlip(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/1/files/2", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id": 2, "fileName": "evil.zip", "downloadUrl": "https://cdn.example.test/evil.zip",
		}})
	})
	_, client := newModrinthServer(t, mux)
	client.Fetcher = &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/evil.zip": buildWorldZip(t, map[string]string{
			"../../escape.txt": "evil",
			"level.dat":        "level",
		}),
	}}

	saves := filepath.Join(t.TempDir(), "saves")
	err := client.Install(context.Background(), InstallRequest{
		Source: SourceCurseForge, Kind: KindWorld, ProjectID: "1", VersionID: "2",
	}, saves)
	if err == nil || !strings.Contains(err.Error(), "不安全的路径") {
		t.Fatalf("目录穿越应被拒绝，实际: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(saves, "evil")); statErr == nil {
		t.Error("失败后不应留下存档目录")
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(saves), "escape.txt")); statErr == nil {
		t.Error("压缩包条目不应写到 saves 目录之外")
	}
}

// TestUnknownSourceAndKind 断言来源与类型校验给出中文错误。
func TestUnknownSourceAndKind(t *testing.T) {
	client := NewClient(nil)
	if _, err := client.Search(context.Background(), SearchRequest{Source: "unknown", Kind: KindMod}); err == nil ||
		!strings.Contains(err.Error(), "不支持的内容来源") {
		t.Errorf("未知来源应报错，实际: %v", err)
	}
	if _, err := client.Search(context.Background(), SearchRequest{Source: SourceModrinth, Kind: "unknown"}); err == nil ||
		!strings.Contains(err.Error(), "不支持的内容类型") {
		t.Errorf("未知类型应报错，实际: %v", err)
	}
	if err := client.Install(context.Background(), InstallRequest{Source: SourceModrinth, Kind: KindMod}, "/tmp"); err == nil ||
		!strings.Contains(err.Error(), "未指定要安装的版本") {
		t.Errorf("缺版本应报错，实际: %v", err)
	}
}

// TestModrinthSearchCategoryFacet 断言分类筛选进入 facets。
func TestModrinthSearchCategoryFacet(t *testing.T) {
	var gotFacets [][]string
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		if err := json.Unmarshal([]byte(r.URL.Query().Get("facets")), &gotFacets); err != nil {
			t.Errorf("facets 不是合法 JSON: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"hits": []any{}, "total_hits": 0})
	})
	_, client := newModrinthServer(t, mux)

	if _, err := client.Search(context.Background(), SearchRequest{
		Source:      SourceModrinth,
		Kind:        KindMod,
		GameVersion: "1.20.1",
		Loader:      "fabric",
		Category:    "optimization",
	}); err != nil {
		t.Fatalf("搜索失败: %v", err)
	}
	want := map[string]bool{"project_type:mod": false, "versions:1.20.1": false, "categories:fabric": false, "categories:optimization": false}
	for _, facet := range gotFacets {
		for _, value := range facet {
			if _, ok := want[value]; ok {
				want[value] = true
			}
		}
	}
	for key, seen := range want {
		if !seen {
			t.Errorf("facets 里缺少 %q，实际 %v", key, gotFacets)
		}
	}
}

// TestCurseForgeSearchCategoryID 断言分类 id 作为 categoryId 传给 CurseForge。
func TestCurseForgeSearchCategoryID(t *testing.T) {
	var gotQuery url.Values
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/search", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}, "pagination": map[string]any{"totalCount": 0}})
	})
	_, client := newModrinthServer(t, mux)

	if _, err := client.Search(context.Background(), SearchRequest{
		Source:   SourceCurseForge,
		Kind:     KindMod,
		Category: "412",
	}); err != nil {
		t.Fatalf("搜索失败: %v", err)
	}
	if got := gotQuery.Get("categoryId"); got != "412" {
		t.Errorf("categoryId = %q，期望 412", got)
	}

	// 非数字的取值（例如 Modrinth 的标签名）不会传给 CurseForge。
	if _, err := client.Search(context.Background(), SearchRequest{
		Source:   SourceCurseForge,
		Kind:     KindMod,
		Category: "optimization",
	}); err != nil {
		t.Fatalf("搜索失败: %v", err)
	}
	if got := gotQuery.Get("categoryId"); got != "" {
		t.Errorf("非数字分类不该传 categoryId，实际 %q", got)
	}
}

// TestModrinthCategories 断言分类标签按 project_type 过滤并排序。
func TestModrinthCategories(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/tag/category", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"name": "optimization", "project_type": "mod"},
			{"name": "adventure", "project_type": "mod"},
			{"name": "simplistic", "project_type": "resourcepack"},
		})
	})
	_, client := newModrinthServer(t, mux)

	categories, err := client.Categories(context.Background(), CategoriesRequest{Source: SourceModrinth, Kind: KindMod})
	if err != nil {
		t.Fatalf("查询分类失败: %v", err)
	}
	if len(categories) != 2 {
		t.Fatalf("分类数 = %d，期望 2（只保留 mod 类型）: %+v", len(categories), categories)
	}
	if categories[0].Name != "adventure" || categories[1].Name != "optimization" {
		t.Errorf("分类应当按名字排序，实际 %+v", categories)
	}
	if categories[0].ID != "adventure" || categories[0].Kind != KindMod {
		t.Errorf("分类字段不对: %+v", categories[0])
	}

	// Modrinth 没有世界分类。
	if got, err := client.Categories(context.Background(), CategoriesRequest{Source: SourceModrinth, Kind: KindWorld}); err != nil || len(got) != 0 {
		t.Errorf("世界不该有 Modrinth 分类，实际 %+v / %v", got, err)
	}
}

// TestCurseForgeCategoriesHierarchy 断言 CurseForge 分类组成父子两级。
func TestCurseForgeCategoriesHierarchy(t *testing.T) {
	var gotQuery url.Values
	mux := http.NewServeMux()
	mux.HandleFunc("/categories", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		if r.Header.Get("x-api-key") == "" {
			t.Error("CurseForge 接口应当带 x-api-key")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"id": 100, "name": "Technology", "parentCategoryId": 6, "classId": 6},
			{"id": 101, "name": "Map and Information", "parentCategoryId": 6, "classId": 6},
			{"id": 200, "name": "Thaumcraft", "parentCategoryId": 100, "classId": 6},
			{"id": 201, "name": "Orphan", "parentCategoryId": 999, "classId": 6},
		}})
	})
	_, client := newModrinthServer(t, mux)

	categories, err := client.Categories(context.Background(), CategoriesRequest{Source: SourceCurseForge, Kind: KindMod})
	if err != nil {
		t.Fatalf("查询分类失败: %v", err)
	}
	if gotQuery.Get("classId") != "6" || gotQuery.Get("gameId") != "432" {
		t.Errorf("查询参数 = %v，期望 classId=6 与 gameId=432", gotQuery)
	}
	if len(categories) != 2 {
		t.Fatalf("顶层分类数 = %d，期望 2（孤儿条目被忽略）: %+v", len(categories), categories)
	}
	if categories[0].Name != "Map and Information" || categories[1].Name != "Technology" {
		t.Errorf("顶层分类应当按名字排序，实际 %+v", categories)
	}
	tech := categories[1]
	if tech.ID != "100" || len(tech.Children) != 1 || tech.Children[0].Name != "Thaumcraft" {
		t.Errorf("Technology 下应当挂着 Thaumcraft，实际 %+v", tech)
	}
	if tech.Children[0].ID != "200" {
		t.Errorf("子分类 id = %q，期望 200（十进制串）", tech.Children[0].ID)
	}
}

// TestModrinthProjectDetail 断言 Modrinth 项目详情带正文与版本列表。
func TestModrinthProjectDetail(t *testing.T) {
	var gotPath string
	mux := http.NewServeMux()
	mux.HandleFunc("/project/sodium", func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":            "AANobbMI",
			"slug":          "sodium",
			"title":         "Sodium",
			"description":   "Faster rendering",
			"body":          "# Sodium\n",
			"project_type":  "mod",
			"icon_url":      "https://example.com/icon.png",
			"downloads":     1000,
			"date_modified": "2024-01-01T00:00:00Z",
			"categories":    []string{"optimization"},
			"game_versions": []string{"1.20.1"},
			"loaders":       []string{"fabric"},
		})
	})
	_, client := newModrinthServer(t, mux)

	detail, err := client.Project(context.Background(), SourceModrinth, KindMod, "sodium")
	if err != nil {
		t.Fatalf("查询项目详情失败: %v", err)
	}
	if gotPath != "/project/sodium" {
		t.Errorf("请求路径 = %q", gotPath)
	}
	if detail.Title != "Sodium" || detail.Body == "" {
		t.Errorf("项目详情 = %+v", detail)
	}
	if len(detail.GameVersions) != 1 || detail.GameVersions[0] != "1.20.1" {
		t.Errorf("GameVersions = %v", detail.GameVersions)
	}
	if len(detail.Loaders) != 1 || detail.Loaders[0] != "fabric" {
		t.Errorf("Loaders = %v", detail.Loaders)
	}
	if detail.Source != SourceModrinth || detail.Kind != KindMod {
		t.Errorf("来源/类型 = %q/%q", detail.Source, detail.Kind)
	}
}

// TestCurseForgeProjectDetail 断言 CurseForge 项目详情从 latestFiles 合并出版本与加载器。
func TestCurseForgeProjectDetail(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/1234", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id":            1234,
			"name":          "JEI",
			"slug":          "jei",
			"summary":       "Recipe viewer",
			"downloadCount": 100,
			"dateModified":  "2024-01-01T00:00:00Z",
			"authors":       []map[string]any{{"name": "Mezz"}},
			"latestFiles": []map[string]any{
				{"id": 1, "gameVersions": []string{"1.20.1", "Forge"}},
				{"id": 2, "gameVersions": []string{"1.20.1", "Fabric"}},
			},
		}})
	})
	_, client := newModrinthServer(t, mux)

	detail, err := client.Project(context.Background(), SourceCurseForge, KindMod, "1234")
	if err != nil {
		t.Fatalf("查询项目详情失败: %v", err)
	}
	if detail.Title != "JEI" || detail.Author != "Mezz" {
		t.Errorf("项目详情 = %+v", detail)
	}
	if len(detail.GameVersions) != 1 || detail.GameVersions[0] != "1.20.1" {
		t.Errorf("GameVersions = %v，期望去重后的 1.20.1", detail.GameVersions)
	}
	if len(detail.Loaders) != 2 {
		t.Errorf("Loaders = %v，期望 forge 与 fabric", detail.Loaders)
	}
}

// TestProjectNotFound 断言缺项目 id 与空响应都报错。
func TestProjectNotFound(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/project/ghost", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "not_found"})
	})
	_, client := newModrinthServer(t, mux)

	if _, err := client.Project(context.Background(), SourceModrinth, KindMod, ""); err == nil ||
		!strings.Contains(err.Error(), "未指定项目 id") {
		t.Errorf("缺项目 id 应当报错，实际: %v", err)
	}
	if _, err := client.Project(context.Background(), SourceModrinth, KindMod, "ghost"); err == nil {
		t.Error("404 应当报错")
	}
	if _, err := client.Categories(context.Background(), CategoriesRequest{Source: "unknown"}); err == nil {
		t.Error("未知来源应当报错")
	}
}

// TestModrinthSortMapping 断言 Modrinth 的排序映射含新增的 follows 与 newest。
func TestModrinthSortMapping(t *testing.T) {
	cases := []struct{ sort, want string }{
		{SortRelevance, "relevance"},
		{SortDownloads, "downloads"},
		{SortUpdated, "updated"},
		{SortFollows, "follows"},
		{SortNewest, "newest"},
		{"", "relevance"},
		{"unknown", "relevance"},
	}
	for _, tc := range cases {
		if got := modrinthIndex(tc.sort); got != tc.want {
			t.Errorf("modrinthIndex(%q) = %q，期望 %q", tc.sort, got, tc.want)
		}
	}
}

// TestCurseForgeSortMapping 断言 CurseForge 的排序映射含新增的 follows 与 newest。
func TestCurseForgeSortMapping(t *testing.T) {
	cases := []struct {
		sort      string
		wantField int
	}{
		{SortRelevance, curseForgeSortPopularity},
		{SortDownloads, curseForgeSortTotalDownloads},
		{SortUpdated, curseForgeSortLastUpdated},
		{SortFollows, curseForgeSortPopularity},
		{SortNewest, curseForgeSortDateCreated},
		{"", curseForgeSortPopularity},
	}
	for _, tc := range cases {
		field, order := curseForgeSortField(tc.sort)
		if field != tc.wantField || order != "desc" {
			t.Errorf("curseForgeSortField(%q) = (%d, %q)，期望 (%d, desc)",
				tc.sort, field, order, tc.wantField)
		}
	}
}
