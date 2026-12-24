package modloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
)

// TestFetchTextUsesConditionalCache 验证加载器元数据走磁盘缓存：首次 200 带 ETag
// 写入缓存，关掉内存缓存后再次请求会带 If-None-Match，收到 304 时复用缓存内容。
func TestFetchTextUsesConditionalCache(t *testing.T) {
	body := fabricLoaderListFixture
	var total atomic.Int32
	var notModified atomic.Int32
	var sawConditional atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		total.Add(1)
		if value := r.Header.Get("If-None-Match"); value != "" {
			sawConditional.Store(true)
			notModified.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"fabric-v1"`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	repo := download.NewCacheRepository(t.TempDir())
	c := NewClient(srv.Client())
	c.Cache = repo
	// 关掉内存缓存，强制每次都落到磁盘缓存仓库上。
	c.CacheTTL = 0
	c.Endpoints.FabricMeta = srv.URL

	first, err := c.fetchText(context.Background(), srv.URL+"/v2/versions/loader/1.20.1")
	if err != nil {
		t.Fatalf("首次拉取失败: %v", err)
	}
	if first != body {
		t.Fatalf("首次内容不符：%d 字节", len(first))
	}
	if entry, ok := repo.Lookup(srv.URL + "/v2/versions/loader/1.20.1"); !ok || entry.ETag != `"fabric-v1"` {
		t.Fatalf("首次响应应当写入缓存索引: %+v (ok=%v)", entry, ok)
	}

	second, err := c.fetchText(context.Background(), srv.URL+"/v2/versions/loader/1.20.1")
	if err != nil {
		t.Fatalf("第二次拉取失败: %v", err)
	}
	if second != body {
		t.Fatalf("304 后应拿到缓存内容：%d 字节", len(second))
	}
	if !sawConditional.Load() {
		t.Error("第二次请求应带 If-None-Match")
	}
	if notModified.Load() != 1 {
		t.Errorf("期望 1 次 304，实际 %d 次", notModified.Load())
	}
	if total.Load() != 2 {
		t.Errorf("期望共 2 个请求，实际 %d 个", total.Load())
	}
}

// TestFetchTextWithoutCache 验证没有缓存仓库时仍是普通的无条件请求。
func TestFetchTextWithoutCache(t *testing.T) {
	download.SetDefaultCache(nil)
	t.Cleanup(func() { download.SetDefaultCache(nil) })

	var sawConditional atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "" || r.Header.Get("If-Modified-Since") != "" {
			sawConditional.Store(true)
		}
		w.Header().Set("ETag", `"always"`)
		_, _ = w.Write([]byte(fabricLoaderListFixture))
	}))
	defer srv.Close()

	c := NewClient(srv.Client())
	c.CacheTTL = 0
	if _, err := c.fetchText(context.Background(), srv.URL+"/list"); err != nil {
		t.Fatalf("拉取失败: %v", err)
	}
	if _, err := c.fetchText(context.Background(), srv.URL+"/list"); err != nil {
		t.Fatalf("拉取失败: %v", err)
	}
	if sawConditional.Load() {
		t.Error("没有缓存仓库时不应发条件请求")
	}
}
