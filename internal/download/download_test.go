package download

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// progressRecorder 记录 onProgress 回调（回调来自内部 goroutine，需要加锁）。
type progressRecorder struct {
	mu    sync.Mutex
	calls int
	done  int64
	total int64
}

func (p *progressRecorder) fn(done, total int64) {
	p.mu.Lock()
	p.calls++
	p.done, p.total = done, total
	p.mu.Unlock()
}

func (p *progressRecorder) snapshot() (calls int, done, total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls, p.done, p.total
}

// waitFor 轮询等待条件成立，超时则让测试失败。
func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 %s 超时（%v）", what, timeout)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// mustReadFile 读取文件，失败时使测试失败。
func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return data
}

// sumDone 汇总 sidecar 里所有分片已写入的字节数。
func sumDone(sc *sidecar) int64 {
	if sc == nil {
		return 0
	}
	var total int64
	for _, c := range sc.Chunks {
		total += c.Done
	}
	return total
}

// assertNotExist 断言路径不存在。
func assertNotExist(t *testing.T, path, what string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s 不应存在（%s）", path, what)
	}
}

// TestFetchParallelMultiRange 验证多线程：确实发出了多个并发的 Range 请求，
// 内容与 sha1 正确，进度最终 done == total。
func TestFetchParallelMultiRange(t *testing.T) {
	data := randomBytes(2 << 20)
	srv := newTestServer(t, data, true)
	srv.rate = 1 << 20

	m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 3})
	dest := filepath.Join(t.TempDir(), "client.jar")

	var rec progressRecorder
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), rec.fn); err != nil {
		t.Fatalf("Fetch 失败: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("下载内容与原文件不一致")
	}
	if sum, _, err := hashFileSHA1(dest); err != nil || sum != sha1Hex(data) {
		t.Fatalf("sha1 不符: %s (%v)", sum, err)
	}

	records, served, maxInFlight := srv.snapshot()
	chunks := srv.chunkRequests()
	if len(chunks) < 2 {
		t.Fatalf("期望至少 2 个 Range 分片请求，实际 %d 个（全部请求 %d 个）", len(chunks), len(records))
	}
	if maxInFlight < 2 {
		t.Fatalf("期望并发下载（maxInFlight >= 2），实际 %d", maxInFlight)
	}
	if served < int64(len(data)) {
		t.Fatalf("服务端只发出了 %d 字节，少于文件大小 %d", served, len(data))
	}

	calls, done, total := rec.snapshot()
	if calls == 0 {
		t.Fatal("没有收到任何进度回调")
	}
	if done != int64(len(data)) || total != int64(len(data)) {
		t.Fatalf("最终进度应是 done==total==%d，实际 done=%d total=%d", len(data), done, total)
	}
	// 完成后不应残留暂存文件。
	assertNotExist(t, dest+".part", "完成后应清理")
	assertNotExist(t, dest+".part.json", "完成后应清理")

	// 每个请求都应带上启动器的 User-Agent。
	uas := srv.userAgentList()
	if len(uas) == 0 {
		t.Fatal("没有记录到 User-Agent")
	}
	for _, ua := range uas {
		if ua != userAgent() {
			t.Fatalf("User-Agent 应为 %q，实际 %q", userAgent(), ua)
		}
	}
	if !strings.HasPrefix(userAgent(), "MCMiyin-Launcher/") {
		t.Fatalf("User-Agent 前缀不对: %q", userAgent())
	}
}

// TestFetchSingleThreadWhenDisabled 验证 Enabled=false 时一律单流：即使文件够大也
// 不切片，只发一个不带 Range 的 GET（对齐 HMCL 的单连接流式下载）。
func TestFetchSingleThreadWhenDisabled(t *testing.T) {
	// 1MiB 已经超过 2×ChunkSize（512KiB）：开着多线程时它会走分片，关掉就只剩单流。
	data := randomBytes(1 << 20)
	srv := newTestServer(t, data, true)
	srv.rate = 1 << 19

	m := NewManager("", Settings{Enabled: false, Threads: 8, ChunkSize: 256 << 10, Retries: 2})
	dest := filepath.Join(t.TempDir(), "single.bin")

	var rec progressRecorder
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), rec.fn); err != nil {
		t.Fatalf("Fetch 失败: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("下载内容与原文件不一致")
	}

	records, _, maxInFlight := srv.snapshot()
	if maxInFlight != 1 {
		t.Fatalf("关闭多线程时同一时刻只应有一个请求，实际 maxInFlight=%d", maxInFlight)
	}
	if len(records) != 1 {
		t.Fatalf("关闭多线程时应当只发 1 个请求，实际 %d 个: %+v", len(records), records)
	}
	if records[0].rangeHeader != "" {
		t.Fatalf("单流下载不该带 Range 请求头，实际 %q", records[0].rangeHeader)
	}
	if chunks := srv.chunkRequests(); len(chunks) != 0 {
		t.Fatalf("关闭多线程时不该出现分片请求，实际 %d 个", len(chunks))
	}
	_, done, total := rec.snapshot()
	if done != int64(len(data)) || total != int64(len(data)) {
		t.Fatalf("最终进度应是 done==total==%d，实际 done=%d total=%d", len(data), done, total)
	}
}

// TestFetchSmallFileSingleRequest 验证小文件（< 2×ChunkSize）只发 1 个请求：首请求
// 不带 Range，直接把这整包流式写进暂存文件（对齐 HMCL FileDownloadTask）。
func TestFetchSmallFileSingleRequest(t *testing.T) {
	data := randomBytes(64 << 10)
	// 服务器支持 Range，但文件太小，不值得分片。
	srv := newTestServer(t, data, true)

	m := NewManager("", Settings{Enabled: true, Threads: 8, ChunkSize: 256 << 10, Retries: 2})
	dest := filepath.Join(t.TempDir(), "small.bin")

	var rec progressRecorder
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), rec.fn); err != nil {
		t.Fatalf("Fetch 失败: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("下载内容与原文件不一致")
	}

	records, _, _ := srv.snapshot()
	if len(records) != 1 {
		t.Fatalf("小文件应当只发 1 个请求（不探测、不分片），实际 %d 个: %+v", len(records), records)
	}
	if records[0].rangeHeader != "" {
		t.Fatalf("小文件不该带 Range 请求头，实际 %q", records[0].rangeHeader)
	}
	_, done, total := rec.snapshot()
	if done != int64(len(data)) || total != int64(len(data)) {
		t.Fatalf("最终进度应是 done==total==%d，实际 done=%d total=%d", len(data), done, total)
	}
	assertNotExist(t, dest+".part", "完成后应清理暂存")
	assertNotExist(t, dest+".part.json", "完成后应清理 sidecar")
}

// TestFetchChunkThreshold 钉住分片阈值：只有「启用多线程 + 大小 >= 2×ChunkSize」才
// 切片，刚好小于阈值时仍是单请求单流。
func TestFetchChunkThreshold(t *testing.T) {
	const chunkSize = 256 << 10
	threshold := 2 * chunkSize

	t.Run("刚好达到阈值要分片", func(t *testing.T) {
		data := randomBytes(threshold)
		srv := newTestServer(t, data, true)
		m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: chunkSize, Retries: 1})
		dest := filepath.Join(t.TempDir(), "threshold.bin")
		if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), nil); err != nil {
			t.Fatalf("Fetch 失败: %v", err)
		}
		if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
			t.Fatal("下载内容与原文件不一致")
		}
		chunks := srv.chunkRequests()
		if len(chunks) < 2 {
			t.Fatalf("达到阈值应当切成多个分片请求，实际 %d 个", len(chunks))
		}
	})

	t.Run("小于阈值只发一个请求", func(t *testing.T) {
		data := randomBytes(threshold - 1)
		srv := newTestServer(t, data, true)
		m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: chunkSize, Retries: 1})
		dest := filepath.Join(t.TempDir(), "under.bin")
		if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), nil); err != nil {
			t.Fatalf("Fetch 失败: %v", err)
		}
		if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
			t.Fatal("下载内容与原文件不一致")
		}
		records, _, _ := srv.snapshot()
		if len(records) != 1 {
			t.Fatalf("小于阈值时应当只发 1 个请求，实际 %d 个: %+v", len(records), records)
		}
	})
}

// TestFetchFallsBackToSingleStreamWithoutRange 验证服务器不支持 Range 时回退
// 单线程整包下载。
func TestFetchFallsBackToSingleStreamWithoutRange(t *testing.T) {
	data := randomBytes(512 << 10)
	srv := newTestServer(t, data, false)

	m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 2})
	dest := filepath.Join(t.TempDir(), "norange.bin")

	var rec progressRecorder
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), rec.fn); err != nil {
		t.Fatalf("Fetch 失败: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("下载内容与原文件不一致")
	}

	records, _, _ := srv.snapshot()
	if len(records) == 0 {
		t.Fatal("应当至少有一次请求")
	}
	if len(records) > 3 {
		t.Fatalf("不支持 Range 时不应反复请求，实际 %d 个请求", len(records))
	}
	for _, r := range records {
		if r.partial {
			t.Fatalf("服务器不支持 Range，不应出现 206 响应: %+v", r)
		}
	}

	_, done, total := rec.snapshot()
	if done != int64(len(data)) || total != int64(len(data)) {
		t.Fatalf("最终进度应是 done==total==%d，实际 done=%d total=%d", len(data), done, total)
	}
}

// TestFetchSkipsExistingWithMatchingSHA1 验证已有正确目标文件时直接成功、不发请求。
func TestFetchSkipsExistingWithMatchingSHA1(t *testing.T) {
	data := randomBytes(64 << 10)
	srv := newTestServer(t, data, true)

	dest := filepath.Join(t.TempDir(), "existing.bin")
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		t.Fatalf("准备目标文件失败: %v", err)
	}

	m := NewManager("", DefaultSettings())
	var rec progressRecorder
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), rec.fn); err != nil {
		t.Fatalf("Fetch 失败: %v", err)
	}

	records, _, _ := srv.snapshot()
	if len(records) != 0 {
		t.Fatalf("目标文件已存在且摘要正确时不应发请求，实际 %d 个", len(records))
	}
	calls, done, total := rec.snapshot()
	if calls != 1 || done != int64(len(data)) || total != int64(len(data)) {
		t.Fatalf("应回调一次 done==total==%d，实际 calls=%d done=%d total=%d",
			len(data), calls, done, total)
	}
}

// TestFetchChecksumMismatch 验证 sha1 不匹配时失败，且不留下目标文件与暂存。
func TestFetchChecksumMismatch(t *testing.T) {
	data := randomBytes(256 << 10)
	srv := newTestServer(t, data, true)
	dest := filepath.Join(t.TempDir(), "bad.bin")

	m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 1})
	err := m.Fetch(context.Background(), srv.URL(), dest, strings.Repeat("0", 40), nil)
	if err == nil {
		t.Fatal("sha1 不匹配应当返回错误")
	}
	if !strings.Contains(err.Error(), "sha1") {
		t.Fatalf("错误信息应说明是 sha1 校验失败: %v", err)
	}
	assertNotExist(t, dest, "校验失败不应留下目标文件")
	assertNotExist(t, dest+".part", "校验失败不应留下暂存文件")
	assertNotExist(t, dest+".part.json", "校验失败不应留下续传 sidecar")
}

// TestFetchInvalidURL 验证非法链接报错。
func TestFetchInvalidURL(t *testing.T) {
	m := NewManager("", DefaultSettings())
	for _, raw := range []string{"", "   ", "ftp://example.com/a.bin", "file:///c:/windows/system32", "://bad", "http://"} {
		dest := filepath.Join(t.TempDir(), "x.bin")
		if err := m.Fetch(context.Background(), raw, dest, "", nil); err == nil {
			t.Fatalf("%q 应当报错", raw)
		}
	}
}

// TestFetchNotFound 验证 HTTP 404 之类的永久错误不会无限重试，并且带上中文上下文。
func TestFetchNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "missing.bin")
	m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 2})
	err := m.Fetch(context.Background(), srv.URL+"/missing.bin?token=secret", dest, "", nil)
	if err == nil {
		t.Fatal("404 应当返回错误")
	}
	if !strings.Contains(err.Error(), "404") {
		t.Fatalf("错误信息应包含 404: %v", err)
	}
	// 附上 HTTP 状态文本，便于直接识别（对齐 HMCL 的 ResponseCodeException 语义）。
	if !strings.Contains(err.Error(), "HTTP 404 Not Found") {
		t.Fatalf("错误信息应带状态文本 HTTP 404 Not Found: %v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("错误信息不应泄露查询串: %v", err)
	}
	assertNotExist(t, dest, "失败不应留下目标文件")
}

// TestFetchResumeAfterInterrupt 验证中断后再次 Fetch 会自动从 .part/.part.json 续传，
// 第二次只请求缺失区间。
func TestFetchResumeAfterInterrupt(t *testing.T) {
	data := randomBytes(4 << 20)
	srv := newTestServer(t, data, true)
	srv.rate = 1 << 20

	m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 2})
	dest := filepath.Join(t.TempDir(), "resume.bin")

	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- m.Fetch(ctx, srv.URL(), dest, sha1Hex(data), nil) }()

	waitFor(t, 15*time.Second, "下载推进到一部分", func() bool {
		return sumDone(loadSidecar(dest+".part.json")) > 0
	})
	cancel()

	err := <-errc
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("中断应返回 context.Canceled，实际 %v", err)
	}

	sc := loadSidecar(dest + ".part.json")
	if sc == nil {
		t.Fatal("中断后应保留 .part.json 续传 sidecar")
	}
	doneBefore := sumDone(sc)
	if doneBefore == 0 {
		t.Fatal("中断时应已有数据落盘")
	}
	fi, err := os.Stat(dest + ".part")
	if err != nil {
		t.Fatalf("中断后应保留 .part: %v", err)
	}
	if fi.Size() != int64(len(data)) {
		t.Fatalf(".part 长度应为 %d，实际 %d", len(data), fi.Size())
	}
	assertNotExist(t, dest, "未完成时不应出现目标文件")

	srv.resetStats()
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("续传失败: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("续传后的内容不一致")
	}

	records, served, _ := srv.snapshot()
	remaining := int64(len(data)) - doneBefore
	// 续传会先发一个不带 Range 的首请求（确认长度与 Range 支持后随即关掉），
	// 允许它带来的少量在途缓冲，但绝不能把整个文件重下一遍。
	if served > remaining+(64<<10) {
		t.Fatalf("续传请求了 %d 字节，但只剩 %d 字节未下，说明没有真正续传", served, remaining)
	}
	if served < remaining {
		t.Fatalf("续传只请求了 %d 字节，少于缺失的 %d 字节", served, remaining)
	}
	resumed := false
	for _, r := range records {
		if r.partial && r.rangeBytes() > 1 && r.start > 0 {
			resumed = true
		}
	}
	if !resumed {
		t.Fatalf("续传应发出起点大于 0 的 Range 请求，实际记录: %+v", records)
	}

	assertNotExist(t, dest+".part", "完成后应清理")
	assertNotExist(t, dest+".part.json", "完成后应清理")
}

// TestFetchSingleStreamInvalidatesStaleSidecar 验证「分片下到一半 → 切成单流 → 再切回
// 分片」不会复用过期 sidecar：单流会把 .part 清空重写，旧的分片进度必须一并作废，
// 否则后续分片续传会按过期进度跳过尚未写入的区间（用户中途切换「多线程」开关时
// 会出现这种组合）。
func TestFetchSingleStreamInvalidatesStaleSidecar(t *testing.T) {
	// 分片数（8 个）多于线程数（4 个）：第一批分片完成后还剩一半没下，这段时间里
	// sidecar 一定存在且下载尚未结束，测试才能稳定地「观察到 sidecar 再取消」。
	data := randomBytes(2 << 20)
	srv := newTestServer(t, data, true)
	// 限速：分片阶段要慢到能在「下完之前」观察到 sidecar（下完 sidecar 就被清掉了）。
	srv.rate = 512 << 10
	dest := filepath.Join(t.TempDir(), "mixed.bin")

	chunked := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 2})
	single := NewManager("", Settings{Enabled: false, Threads: 4, ChunkSize: 256 << 10, Retries: 2})

	// 1) 分片下到一部分就中断：留下 .part + .part.json。
	ctx1, cancel1 := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- chunked.Fetch(ctx1, srv.URL(), dest, sha1Hex(data), nil) }()
	waitFor(t, 15*time.Second, "分片下载推进到一部分", func() bool {
		return sumDone(loadSidecar(dest+".part.json")) > 0
	})
	cancel1()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("中断应返回 context.Canceled，实际 %v", err)
	}
	if loadSidecar(dest+".part.json") == nil {
		t.Fatal("中断后应保留 .part.json 续传 sidecar")
	}

	// 2) 切成单流再下一点就中断：.part 被清空重写，旧的分片进度已经作废。
	ctx2, cancel2 := context.WithCancel(context.Background())
	var rec progressRecorder
	go func() { errc <- single.Fetch(ctx2, srv.URL(), dest, sha1Hex(data), rec.fn) }()
	waitFor(t, 15*time.Second, "单流下载写出一些字节", func() bool {
		_, done, _ := rec.snapshot()
		return done > 0
	})
	cancel2()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("中断应返回 context.Canceled，实际 %v", err)
	}
	if loadSidecar(dest+".part.json") != nil {
		t.Fatal("单流重写了 .part，过期的分片 sidecar 必须删掉")
	}

	// 3) 再切回分片把整包下完：内容必须与源文件一致。
	if err := chunked.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("分片下载失败: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("内容不一致：单流之后的分片续传用了过期的 sidecar")
	}
}

// TestFetchRetriesTransientFailure 验证 5xx 会重试并最终成功。
func TestFetchRetriesTransientFailure(t *testing.T) {
	data := randomBytes(128 << 10)
	ts := newTestServer(t, data, true)

	var mu sync.Mutex
	failures := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 前两次请求（首请求不带 Range）直接返回 503，触发重试逻辑：5xx 可重试，
		// 对齐 HMCL FetchTask 把非 2xx 当 ResponseCodeException 重试的语义。
		mu.Lock()
		if r.Header.Get("Range") == "" && failures < 2 {
			failures++
			mu.Unlock()
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		mu.Unlock()
		ts.serveHTTP(w, r)
	}))
	defer srv.Close()

	m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 3})
	dest := filepath.Join(t.TempDir(), "retry.bin")
	if err := m.Fetch(context.Background(), srv.URL+"/x.bin", dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("重试后应当成功: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("重试后的内容不一致")
	}
	mu.Lock()
	got := failures
	mu.Unlock()
	if got < 2 {
		t.Fatalf("应当发生过 2 次 503 重试，实际 %d 次", got)
	}
}

// TestParseContentRange 验证 Content-Range 解析。
func TestParseContentRange(t *testing.T) {
	cases := []struct {
		in         string
		start, end int64
		total      int64
		ok         bool
	}{
		{"bytes 0-99/1234", 0, 99, 1234, true},
		{"bytes 5-9/*", 5, 9, -1, true},
		{"bytes */0", 0, 0, 0, true},
		{"bytes */1234", 0, 0, 1234, true},
		{"bytes 9-5/10", 0, 0, 0, false},
		{"items 0-1/2", 0, 0, 0, false},
		{"", 0, 0, 0, false},
	}
	for _, c := range cases {
		start, end, total, ok := parseContentRange(c.in)
		if ok != c.ok || (ok && (start != c.start || end != c.end || total != c.total)) {
			t.Fatalf("parseContentRange(%q) = (%d,%d,%d,%v)，期望 (%d,%d,%d,%v)",
				c.in, start, end, total, ok, c.start, c.end, c.total, c.ok)
		}
	}
}

// TestPlanChunks 验证分片计划覆盖整个文件且不重叠。
func TestPlanChunks(t *testing.T) {
	chunks := planChunks(1000, 256)
	if len(chunks) != 4 {
		t.Fatalf("期望 4 个分片，实际 %d", len(chunks))
	}
	var cursor int64
	for _, c := range chunks {
		if c.start != cursor {
			t.Fatalf("分片起点不连续: %d != %d", c.start, cursor)
		}
		if c.end <= c.start {
			t.Fatalf("分片区间非法: %+v", c)
		}
		cursor = c.end
	}
	if cursor != 1000 {
		t.Fatalf("分片没有覆盖整个文件: %d", cursor)
	}
	if got := planChunks(0, 256); len(got) != 0 {
		t.Fatalf("空文件不应产生分片，实际 %d", len(got))
	}
}

// TestFetchEmptyResource 验证零字节资源（首请求直接回 200 + Content-Length: 0）也能
// 正确落成空文件并通过摘要校验。
func TestFetchEmptyResource(t *testing.T) {
	srv := newTestServer(t, []byte{}, true)

	m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 1})
	dest := filepath.Join(t.TempDir(), "empty.bin")
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(nil), nil); err != nil {
		t.Fatalf("空资源下载失败: %v", err)
	}
	fi, err := os.Stat(dest)
	if err != nil {
		t.Fatalf("空资源应生成目标文件: %v", err)
	}
	if fi.Size() != 0 {
		t.Fatalf("空资源的目标文件应为 0 字节，实际 %d", fi.Size())
	}
	assertNotExist(t, dest+".part", "完成后应清理暂存")
	assertNotExist(t, dest+".part.json", "完成后应清理 sidecar")
}

// serveHTTP 让测试服务器能被包在别的 handler 外面（用于注入故障）。
func (s *testServer) serveHTTP(w http.ResponseWriter, r *http.Request) { s.handle(w, r) }

// TestFetchServerCapsRange 验证服务器将区间截短时（许多 CDN 单次只返回几 MB）
// 仍能靠后续往返把分片补齐。
func TestFetchServerCapsRange(t *testing.T) {
	data := randomBytes(1 << 20)
	srv := newTestServer(t, data, true)
	srv.capRange = 64 << 10

	m := NewManager("", Settings{Enabled: true, Threads: 2, ChunkSize: 256 << 10, Retries: 1})
	dest := filepath.Join(t.TempDir(), "capped.bin")
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("区间被截短时仍应下载成功: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("下载内容与原文件不一致")
	}
	if records, _, _ := srv.snapshot(); len(records) < 4 {
		t.Fatalf("区间被截短时应发生多次往返请求，实际只有 %d 个", len(records))
	}
}

// TestFetchFallsBackWhenRangeIgnored 验证首请求声明支持 Range、真正取分片时却返回
// 200 整包的服务器会退回单线程整包下载。
func TestFetchFallsBackWhenRangeIgnored(t *testing.T) {
	data := randomBytes(512 << 10)
	srv := newTestServer(t, data, true)
	srv.ignoreRangeAfterProbe = true

	m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 1})
	dest := filepath.Join(t.TempDir(), "ignored.bin")
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("服务器忽略 Range 时应退回单线程成功: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("下载内容与原文件不一致")
	}
	assertNotExist(t, dest+".part", "完成后应清理暂存")
	assertNotExist(t, dest+".part.json", "完成后应清理 sidecar")
}

// TestFetchFollowsRedirects 验证跟随重定向（含跨主机跳转）。
func TestFetchFollowsRedirects(t *testing.T) {
	data := randomBytes(256 << 10)
	target := newTestServer(t, data, true)

	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL(), http.StatusFound)
	}))
	defer front.Close()

	m := NewManager("", Settings{Enabled: true, Threads: 2, ChunkSize: 256 << 10, Retries: 1})
	dest := filepath.Join(t.TempDir(), "redirect.bin")
	if err := m.Fetch(context.Background(), front.URL+"/start", dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("跟随重定向失败: %v", err)
	}
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("下载内容与原文件不一致")
	}
}

// TestFetchReadIdleTimeout 验证响应体的读取空闲超时：服务器发了响应头就卡住不动时，
// 下载不会一直挂着，而是按超时报错（对齐 HMCL FetchTask 的 connection.setReadTimeout）。
func TestFetchReadIdleTimeout(t *testing.T) {
	stall := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1024")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// 之后再也不发数据，直到客户端断开。
		<-r.Context().Done()
	}))
	defer stall.Close()

	eng := newEngine(Settings{Enabled: true, Threads: 2, ChunkSize: 256 << 10, Retries: 0}, nil, nil)
	eng.readTimeout = 100 * time.Millisecond

	dest := filepath.Join(t.TempDir(), "stalled.bin")
	began := time.Now()
	err := eng.fetch(context.Background(), stall.URL+"/stalled.bin", dest, "", nil)
	if err == nil {
		t.Fatal("读取空闲超时应当报错")
	}
	if !strings.Contains(err.Error(), "读取超时") {
		t.Fatalf("错误信息应当说明读取超时，实际: %v", err)
	}
	if elapsed := time.Since(began); elapsed > 5*time.Second {
		t.Fatalf("读取空闲超时生效太慢: %v", elapsed)
	}
	assertNotExist(t, dest, "失败不应留下目标文件")
}

// TestFetchStopsAfterTooManyRedirects 验证重定向次数超过上限时快速失败。
func TestFetchStopsAfterTooManyRedirects(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/loop", http.StatusFound)
	}))
	defer srv.Close()

	m := NewManager("", Settings{Enabled: true, Threads: 2, ChunkSize: 256 << 10, Retries: 0})
	dest := filepath.Join(t.TempDir(), "loop.bin")
	err := m.Fetch(context.Background(), srv.URL+"/loop", dest, "", nil)
	if err == nil {
		t.Fatal("无限重定向应当报错")
	}
	if !strings.Contains(err.Error(), "重定向") {
		t.Fatalf("错误信息应提到重定向次数: %v", err)
	}
	assertNotExist(t, dest, "失败不应留下目标文件")
}
