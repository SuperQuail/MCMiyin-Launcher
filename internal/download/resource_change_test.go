package download

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// serveBytesRange 按 Range 头返回 data 的对应区间（不支持多区间）。
func serveBytesRange(w http.ResponseWriter, r *http.Request, data []byte) {
	total := len(data)
	rng := r.Header.Get("Range")
	if rng == "" {
		w.Header().Set("Content-Length", strconv.Itoa(total))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	spec := strings.TrimPrefix(rng, "bytes=")
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		http.Error(w, "bad range", http.StatusBadRequest)
		return
	}
	start, _ := strconv.Atoi(parts[0])
	end := total - 1
	if parts[1] != "" {
		if e, err := strconv.Atoi(parts[1]); err == nil && e < end {
			end = e
		}
	}
	if start >= total {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
	w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(data[start : end+1])
}

// TestFetchRestartsWhenRemoteResourceChanges 模拟镜像节点缓存不一致：
// 探测时拿到的是版本 A（较大），之后的分片请求落到版本 B（较小）。
// 下载器应识别出远程资源已变化，清空暂存重新探测并完整下好版本 B。
func TestFetchRestartsWhenRemoteResourceChanges(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	long := make([]byte, 64<<10)
	rng.Read(long)
	short := make([]byte, 32<<10)
	rng.Read(short)
	sum := sha1.Sum(short)
	wantSHA := hex.EncodeToString(sum[:])

	var (
		mu     sync.Mutex
		count  int
		events []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		count++
		n := count
		mu.Unlock()

		// 第一次请求（探测）看到长版本，之后的请求全部看到短版本。
		data := short
		if n == 1 {
			data = long
		}
		mu.Lock()
		events = append(events, fmt.Sprintf("#%d %s", n, r.Header.Get("Range")))
		mu.Unlock()
		serveBytesRange(w, r, data)
	}))
	defer srv.Close()

	dir := t.TempDir()
	m := NewManager(dir, Settings{Enabled: true, Threads: 4, ChunkSize: 8 << 10, Retries: 1})
	dest := filepath.Join(dir, "out.bin")

	var lastDone, lastTotal int64
	err := m.Fetch(context.Background(), srv.URL+"/f.bin", dest, wantSHA, func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		mu.Lock()
		t.Fatalf("Fetch 出错: %v（请求序列: %v）", err, events)
		mu.Unlock()
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取目标文件失败: %v", err)
	}
	if !bytes.Equal(got, short) {
		t.Fatalf("目标文件内容不是版本 B：len=%d", len(got))
	}
	if lastDone != int64(len(short)) || lastTotal != int64(len(short)) {
		t.Fatalf("最终进度不对: done=%d total=%d", lastDone, lastTotal)
	}
	mu.Lock()
	defer mu.Unlock()
	if count < 3 {
		t.Fatalf("应当至少经历 探测→分片失败→重新探测→完成，实际请求 %d 次: %v", count, events)
	}
	if _, err := os.Stat(dest + ".part"); err == nil {
		t.Fatal("暂存文件应已清理")
	}
}
