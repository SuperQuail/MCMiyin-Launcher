package download

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// TestCacheCleanRemovesIndexAndObjects 检查 Clean 删掉索引与对象文件，之后重新请求会
// 重新下载（不再命中缓存）。
func TestCacheCleanRemovesIndexAndObjects(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte("cached-body"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	repo := NewCacheRepository(dir)
	client := &http.Client{}

	resp, err := repo.Do(client, mustRequest(t, srv.URL+"/meta.json"))
	if err != nil {
		t.Fatalf("首次请求失败: %v", err)
	}
	readAll(t, resp)
	if _, ok := repo.Lookup(srv.URL + "/meta.json"); !ok {
		t.Fatal("首次请求应当写入缓存索引")
	}

	if err := repo.Clean(); err != nil {
		t.Fatalf("Clean 失败: %v", err)
	}
	if _, ok := repo.Lookup(srv.URL + "/meta.json"); ok {
		t.Error("Clean 之后索引应当为空")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取缓存目录失败: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("Clean 之后缓存目录应当为空，实际还有 %d 个条目", len(entries))
	}
	// 目录本身保留。
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("Clean 不该删掉缓存目录本身: %v", err)
	}

	// Clean 之后再请求要重新下载（缓存没了，不能拿旧的校验器发条件请求）。
	before := requests.Load()
	resp, err = repo.Do(client, mustRequest(t, srv.URL+"/meta.json"))
	if err != nil {
		t.Fatalf("Clean 后请求失败: %v", err)
	}
	if got := readAll(t, resp); string(got) != "cached-body" {
		t.Errorf("Clean 后的响应内容 = %q", got)
	}
	if requests.Load() != before+1 {
		t.Errorf("Clean 之后应当重新访问服务器（请求数 %d → %d）", before, requests.Load())
	}
}

// TestCacheCleanNilAndMissingDir 检查 nil 仓库与不存在的目录都不报错。
func TestCacheCleanNilAndMissingDir(t *testing.T) {
	var nilRepo *CacheRepository
	if err := nilRepo.Clean(); err != nil {
		t.Errorf("nil 仓库的 Clean 不该报错: %v", err)
	}

	dir := filepath.Join(t.TempDir(), "missing")
	repo := NewCacheRepository(dir)
	if err := repo.Clean(); err != nil {
		t.Errorf("目录不存在时 Clean 不该报错: %v", err)
	}
}
