package content

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
)

// TestSearchUsesConditionalCache 验证内容搜索走磁盘缓存：同一查询的第二次请求带
// If-None-Match，304 时复用缓存内容；查询串不同的请求各自缓存。
func TestSearchUsesConditionalCache(t *testing.T) {
	var total atomic.Int32
	var notModified atomic.Int32
	var sawConditional atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		total.Add(1)
		query := r.URL.Query().Get("query")
		if value := r.Header.Get("If-None-Match"); value != "" {
			sawConditional.Store(true)
			notModified.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"search-`+query+`"`)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"hits": []map[string]any{{
				"project_id": "P-" + query,
				"slug":       query,
				"title":      query,
			}},
			"offset":     0,
			"limit":      20,
			"total_hits": 1,
		})
	}))
	defer srv.Close()

	client := NewClient(srv.Client())
	client.ModrinthBase = srv.URL
	client.Cache = download.NewCacheRepository(t.TempDir())

	req := SearchRequest{Source: SourceModrinth, Kind: KindMod, Query: "sodium"}
	first, err := client.Search(context.Background(), req)
	if err != nil {
		t.Fatalf("首次搜索失败: %v", err)
	}
	if len(first.Items) != 1 || first.Items[0].Title != "sodium" {
		t.Fatalf("首次搜索结果不对: %+v", first.Items)
	}

	second, err := client.Search(context.Background(), req)
	if err != nil {
		t.Fatalf("第二次搜索失败: %v", err)
	}
	if len(second.Items) != 1 || second.Items[0].Title != "sodium" {
		t.Fatalf("304 后应拿到缓存结果: %+v", second.Items)
	}
	if !sawConditional.Load() {
		t.Error("第二次请求应带 If-None-Match")
	}
	if notModified.Load() != 1 {
		t.Errorf("期望 1 次 304，实际 %d 次", notModified.Load())
	}

	// 查询串不同：缓存键不同，必须重新请求并得到新结果。
	other := req
	other.Query = "lithium"
	third, err := client.Search(context.Background(), other)
	if err != nil {
		t.Fatalf("不同查询的搜索失败: %v", err)
	}
	if len(third.Items) != 1 || third.Items[0].Title != "lithium" {
		t.Fatalf("不同查询串应各自缓存: %+v", third.Items)
	}
	if total.Load() != 3 {
		t.Errorf("期望共 3 个请求（两次 sodium、一次 lithium），实际 %d 个", total.Load())
	}
}

// TestVersionsUsesCacheAndPropagatesErrors 验证版本列表同样走缓存，且非 2xx 响应
// 仍按错误返回（不会被缓存当成正常结果）。
func TestVersionsUsesCacheAndPropagatesErrors(t *testing.T) {
	var total atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		total.Add(1)
		if r.URL.Path == "/project/missing/version" {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "项目不存在"})
			return
		}
		w.Header().Set("ETag", `"versions-v1"`)
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id":             "v1",
			"name":           "Sodium 0.5",
			"version_number": "0.5.0",
			"game_versions":  []string{"1.20.1"},
			"loaders":        []string{"fabric"},
		}})
	}))
	defer srv.Close()

	client := NewClient(srv.Client())
	client.ModrinthBase = srv.URL
	client.Cache = download.NewCacheRepository(t.TempDir())

	req := VersionsRequest{Source: SourceModrinth, Kind: KindMod, ProjectID: "project"}
	for i := 0; i < 2; i++ {
		versions, err := client.Versions(context.Background(), req)
		if err != nil {
			t.Fatalf("第 %d 次查询版本失败: %v", i+1, err)
		}
		if len(versions) != 1 || versions[0].ID != "v1" {
			t.Fatalf("第 %d 次版本列表不对: %+v", i+1, versions)
		}
	}

	missing := req
	missing.ProjectID = "missing"
	if _, err := client.Versions(context.Background(), missing); err == nil {
		t.Error("404 应当返回错误")
	}
	if total.Load() != 3 {
		t.Errorf("期望共 3 个请求，实际 %d 个", total.Load())
	}
}
