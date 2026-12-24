package download

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// gzipEncode 把数据压缩成 gzip 字节串。
func gzipEncode(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatalf("gzip 压缩失败: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("gzip 压缩失败: %v", err)
	}
	return buf.Bytes()
}

// TestFetchGzipTransport 验证整文件下载声明 Accept-Encoding: gzip，服务器以 gzip
// 传输时透明解压，解压后的内容与 sha1 校验都正确。
func TestFetchGzipTransport(t *testing.T) {
	data := randomBytes(64 << 10)
	encoded := gzipEncode(t, data)

	var sawGzipHeader atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			sawGzipHeader.Store(true)
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", itoa(len(encoded)))
		_, _ = w.Write(encoded)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "gzipped.bin")
	eng := newEngine(Settings{Enabled: true, Threads: 4, ChunkSize: 16 << 10}, nil, nil)
	if err := eng.fetch(context.Background(), srv.URL+"/file.bin", dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("gzip 传输的下载应当成功: %v", err)
	}
	if !sawGzipHeader.Load() {
		t.Fatal("整文件下载应当声明 Accept-Encoding: gzip")
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取下载结果失败: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatalf("解压后的内容不符：长度 %d，期望 %d", len(got), len(data))
	}
	if sum, _, err := hashFileSHA1(dest); err != nil || sum != sha1Hex(data) {
		t.Fatalf("解压后 sha1 不符: %s (%v)", sum, err)
	}
}

// TestFetchGzipIgnoredByServer 验证服务器忽略 Accept-Encoding: gzip 时按原始字节读取。
func TestFetchGzipIgnoredByServer(t *testing.T) {
	data := randomBytes(32 << 10)
	var plainRequests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plainRequests.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", itoa(len(data)))
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "plain.bin")
	eng := newEngine(Settings{Enabled: false, Threads: 4, ChunkSize: 16 << 10}, nil, nil)
	if err := eng.fetch(context.Background(), srv.URL+"/file.bin", dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("服务器忽略 gzip 时也应当正常下载: %v", err)
	}
	if plainRequests.Load() != 1 {
		t.Errorf("期望只发 1 个请求（复用探测响应），实际 %d 个", plainRequests.Load())
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取下载结果失败: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("下载内容与原文件不一致")
	}
}

// TestFetchChunkRequestsUseIdentity 验证分片（Range）请求不声明 gzip：
// 只有不带 Range 的整包请求才允许协商 gzip，否则字节偏移会错位。
func TestFetchChunkRequestsUseIdentity(t *testing.T) {
	data := randomBytes(1 << 20)
	srv := newTestServer(t, data, true)

	m := NewManager(t.TempDir(), Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 1})
	dest := filepath.Join(t.TempDir(), "chunked.bin")
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("Fetch 失败: %v", err)
	}

	records, _, _ := srv.snapshot()
	chunks := 0
	for _, rec := range records {
		if rec.rangeHeader == "" {
			continue
		}
		chunks++
		if rec.acceptEncoding != "identity" {
			t.Errorf("Range 请求 %q 的 Accept-Encoding 应为 identity，实际 %q", rec.rangeHeader, rec.acceptEncoding)
		}
	}
	if chunks < 2 {
		t.Fatalf("期望至少 2 个 Range 请求，实际 %d 个", chunks)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("下载内容与原文件不一致")
	}
}

// TestFetchGzipHeaderBroken 验证服务器声明 gzip 但内容不是 gzip 时给出错误而不是写坏文件。
func TestFetchGzipHeaderBroken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", "5")
		_, _ = w.Write([]byte("plain"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "broken.bin")
	eng := newEngine(Settings{Enabled: false, Retries: 0}, nil, nil)
	err := eng.fetch(context.Background(), srv.URL+"/file.bin", dest, "", nil)
	if err == nil {
		t.Fatal("gzip 头损坏时应当返回错误")
	}
	if _, serr := os.Stat(dest); !os.IsNotExist(serr) {
		t.Errorf("失败时不应留下目标文件: %v", serr)
	}
}

// TestCacheConditionalRequest 验证缓存仓库的条件请求：首次 200 带 ETag 写入缓存，
// 第二次带 If-None-Match 且服务器返回 304 时复用缓存内容。
func TestCacheConditionalRequest(t *testing.T) {
	body := []byte(`{"versions":[1,2,3]}`)
	var requests atomic.Int32
	var conditionalHeader atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if value := r.Header.Get("If-None-Match"); value != "" {
			conditionalHeader.Store(value)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	repo := NewCacheRepository(t.TempDir())
	client := &http.Client{}

	first, err := repo.Do(client, mustRequest(t, srv.URL+"/meta.json"))
	if err != nil {
		t.Fatalf("首次请求失败: %v", err)
	}
	if first.StatusCode != http.StatusOK {
		t.Fatalf("首次请求状态码应为 200，实际 %d", first.StatusCode)
	}
	if got := readAll(t, first); !bytes.Equal(got, body) {
		t.Fatalf("首次响应内容不符: %q", got)
	}

	if _, ok := repo.Lookup(srv.URL + "/meta.json"); !ok {
		t.Fatal("首次响应应当写入缓存索引")
	}
	entry, _ := repo.Lookup(srv.URL + "/meta.json")
	if entry.ETag != `"v1"` {
		t.Errorf("缓存索引里的 ETag 应为 %q，实际 %q", `"v1"`, entry.ETag)
	}

	second, err := repo.Do(client, mustRequest(t, srv.URL+"/meta.json"))
	if err != nil {
		t.Fatalf("第二次请求失败: %v", err)
	}
	if second.StatusCode != http.StatusOK {
		t.Fatalf("304 应当被还原成 200 返回缓存内容，实际 %d", second.StatusCode)
	}
	if got := readAll(t, second); !bytes.Equal(got, body) {
		t.Fatalf("304 后应拿到缓存内容，实际 %q", got)
	}
	if requests.Load() != 2 {
		t.Errorf("期望共发 2 个请求，实际 %d 个", requests.Load())
	}
	if value, _ := conditionalHeader.Load().(string); value != `"v1"` {
		t.Errorf("第二次请求应带 If-None-Match: %q，实际 %q", `"v1"`, value)
	}
}

// TestCacheFreshEntrySkipsRequest 验证带 max-age 的响应在新鲜期内不再请求服务器。
func TestCacheFreshEntrySkipsRequest(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Cache-Control", "max-age=600")
		w.Header().Set("ETag", `"fresh"`)
		_, _ = w.Write([]byte("fresh-body"))
	}))
	defer srv.Close()

	repo := NewCacheRepository(t.TempDir())
	client := &http.Client{}
	for i := 0; i < 2; i++ {
		resp, err := repo.Do(client, mustRequest(t, srv.URL+"/hot.json"))
		if err != nil {
			t.Fatalf("第 %d 次请求失败: %v", i+1, err)
		}
		if got := readAll(t, resp); string(got) != "fresh-body" {
			t.Fatalf("第 %d 次拿到的内容不符: %q", i+1, got)
		}
	}
	if requests.Load() != 1 {
		t.Errorf("新鲜期内的第二次请求不应访问服务器，实际发了 %d 个请求", requests.Load())
	}
}

// TestCacheKeyIncludesQuery 验证查询串参与缓存键：参数不同的搜索请求各存一份。
func TestCacheKeyIncludesQuery(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("ETag", `"`+r.URL.RawQuery+`"`)
		_, _ = w.Write([]byte("query=" + r.URL.RawQuery))
	}))
	defer srv.Close()

	repo := NewCacheRepository(t.TempDir())
	client := &http.Client{}

	first, err := repo.Do(client, mustRequest(t, srv.URL+"/search?query=sodium"))
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	if got := readAll(t, first); string(got) != "query=query=sodium" {
		t.Fatalf("内容不符: %q", got)
	}
	second, err := repo.Do(client, mustRequest(t, srv.URL+"/search?query=lithium"))
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	if got := readAll(t, second); string(got) != "query=query=lithium" {
		t.Fatalf("不同查询串应当各自缓存，实际 %q", got)
	}
	if requests.Load() != 2 {
		t.Errorf("两个不同查询串应各发一个请求，实际 %d 个", requests.Load())
	}
}

// TestCacheMissingObjectSkipsConditional 验证缓存对象文件不存在时不再发条件请求：
// 索引记录指向的对象已经没了，304 拿不到内容，直接重新下载完整响应。
func TestCacheMissingObjectSkipsConditional(t *testing.T) {
	body := []byte("payload-v2")
	var requests atomic.Int32
	var sawConditional atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("If-None-Match") != "" {
			sawConditional.Store(true)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v2"`)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	repo := NewCacheRepository(t.TempDir())
	client := &http.Client{}

	resp, err := repo.Do(client, mustRequest(t, srv.URL+"/meta.json"))
	if err != nil {
		t.Fatalf("首次请求失败: %v", err)
	}
	_ = readAll(t, resp)

	// 删掉缓存对象文件，模拟对象被清理或损坏。
	entry, ok := repo.Lookup(srv.URL + "/meta.json")
	if !ok {
		t.Fatal("首次响应应当写入缓存")
	}
	if err := os.Remove(repo.objectPath(entry.Hash)); err != nil {
		t.Fatalf("删除缓存对象失败: %v", err)
	}

	again, err := repo.Do(client, mustRequest(t, srv.URL+"/meta.json"))
	if err != nil {
		t.Fatalf("缓存对象缺失时应重新请求: %v", err)
	}
	if got := readAll(t, again); !bytes.Equal(got, body) {
		t.Fatalf("重新请求后内容不符: %q", got)
	}
	if sawConditional.Load() {
		t.Error("缓存对象已经不存在，不应再发条件请求")
	}
	if requests.Load() != 2 {
		t.Errorf("期望 2 个请求（首次 200、对象缺失后重新 200），实际 %d 个", requests.Load())
	}
}

// TestCacheDropsReplacedObject 验证缓存内容更新后，不再被任何记录引用的旧对象被删除。
func TestCacheDropsReplacedObject(t *testing.T) {
	var version atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch version.Load() {
		case 0:
			w.Header().Set("ETag", `"v1"`)
			_, _ = w.Write([]byte("first-body"))
		default:
			w.Header().Set("ETag", `"v2"`)
			_, _ = w.Write([]byte("second-body"))
		}
	}))
	defer srv.Close()

	repo := NewCacheRepository(t.TempDir())
	client := &http.Client{}

	first, err := repo.Do(client, mustRequest(t, srv.URL+"/meta.json"))
	if err != nil {
		t.Fatalf("首次请求失败: %v", err)
	}
	_ = readAll(t, first)
	oldEntry, ok := repo.Lookup(srv.URL + "/meta.json")
	if !ok {
		t.Fatal("首次响应应当写入缓存")
	}

	// 服务端换了内容：条件请求拿到 200，缓存对象随之更新。
	version.Store(1)
	second, err := repo.Do(client, mustRequest(t, srv.URL+"/meta.json"))
	if err != nil {
		t.Fatalf("第二次请求失败: %v", err)
	}
	if got := readAll(t, second); string(got) != "second-body" {
		t.Fatalf("内容不符: %q", got)
	}
	newEntry, ok := repo.Lookup(srv.URL + "/meta.json")
	if !ok || newEntry.Hash == oldEntry.Hash {
		t.Fatalf("缓存记录应当指向新对象: %+v", newEntry)
	}
	if _, err := os.Stat(repo.objectPath(oldEntry.Hash)); !os.IsNotExist(err) {
		t.Errorf("被替换的旧对象应当被删除: %v", err)
	}
	if _, err := os.Stat(repo.objectPath(newEntry.Hash)); err != nil {
		t.Errorf("新对象应当存在: %v", err)
	}
}

// TestFetchReusesBMCLAPIHashObject 验证 BMCLAPI 的 x-bmclapi-hash：缓存仓库里已有
// 同一 sha1 的对象时直接复用，服务器正文不再被读取。
func TestFetchReusesBMCLAPIHashObject(t *testing.T) {
	want := []byte("cached-object-content")
	hash := sha1Hex(want)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 响应头声明对象摘要，正文故意写成别的内容：只要客户端复用了缓存对象，
		// 落盘内容就应当等于缓存对象而不是这里的正文。
		w.Header().Set("x-bmclapi-hash", hash)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", "7")
		_, _ = w.Write([]byte("garbage"))
	}))
	defer srv.Close()

	repo := NewCacheRepository(t.TempDir())
	if _, _, err := repo.PutObject(want); err != nil {
		t.Fatalf("写入缓存对象失败: %v", err)
	}

	dest := filepath.Join(t.TempDir(), "reused.bin")
	eng := newEngine(Settings{Enabled: true, Threads: 4, ChunkSize: 16 << 10}, nil, repo)
	if err := eng.fetch(context.Background(), srv.URL+"/object.jar", dest, hash, nil); err != nil {
		t.Fatalf("命中缓存对象时应当成功: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取目标文件失败: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("目标文件应当来自缓存对象，实际 %q", got)
	}
	if sum, _, herr := hashFileSHA1(dest); herr != nil || sum != hash {
		t.Fatalf("落盘文件 sha1 不符: %s (%v)", sum, herr)
	}
}

// TestFetchStoresBMCLAPIHashObject 验证下载完成后按 x-bmclapi-hash 存入缓存对象，
// 后续请求同一对象（哪怕换了地址）直接复用。
func TestFetchStoresBMCLAPIHashObject(t *testing.T) {
	data := randomBytes(8 << 10)
	hash := sha1Hex(data)

	var bodyWrites atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-bmclapi-hash", hash)
		w.Header().Set("Content-Type", "application/octet-stream")
		if r.URL.Path == "/second.jar" {
			// 第二个地址不再发正文：客户端应当直接复用缓存对象。
			w.Header().Set("Content-Length", "0")
			return
		}
		bodyWrites.Add(1)
		w.Header().Set("Content-Length", itoa(len(data)))
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	repo := NewCacheRepository(t.TempDir())
	eng := newEngine(Settings{Enabled: false, Retries: 1}, nil, repo)

	dest := filepath.Join(t.TempDir(), "first.jar")
	if err := eng.fetch(context.Background(), srv.URL+"/first.jar", dest, hash, nil); err != nil {
		t.Fatalf("首次下载失败: %v", err)
	}
	if _, ok := repo.Object(hash); !ok {
		t.Fatal("下载完成后应按 x-bmclapi-hash 写入缓存对象")
	}

	second := filepath.Join(t.TempDir(), "second.jar")
	if err := eng.fetch(context.Background(), srv.URL+"/second.jar", second, hash, nil); err != nil {
		t.Fatalf("第二次下载失败: %v", err)
	}
	got, err := os.ReadFile(second)
	if err != nil {
		t.Fatalf("读取第二次下载结果失败: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("第二次下载应当复用缓存对象的内容")
	}
	if bodyWrites.Load() != 1 {
		t.Errorf("第二个地址的正文不应被下载，实际写了 %d 次正文", bodyWrites.Load())
	}
}

// mustRequest 构造一个 GET 请求，失败时让测试失败。
func mustRequest(t *testing.T, rawURL string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	return req
}

// readAll 读完并关闭响应体，返回内容。
func readAll(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		t.Fatalf("读取响应体失败: %v", err)
	}
	return buf.Bytes()
}

// itoa 把整数转成十进制字符串（测试辅助）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}
