package install

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fetchCall 记录假下载器收到的一次调用。
type fetchCall struct {
	URL      string // 请求的 URL（可能是镜像地址）
	Dest     string // 目标路径
	SHA1     string // 期望的 sha1（空表示不校验）
	Progress int    // 收到的字节进度回调次数
	Failed   bool   // 这次调用是否失败
}

// fakeFetcher 是按 URL 返回预设内容的假下载器，用来替掉真实网络。
//
// 它会按 Fetcher 的契约办事：写文件、校验 sha1（期望值非空时）、报字节进度，
// 这样测试能顺带验证调用方传下来的 url / dest / sha1 是否正确。它还记录并发
// 指标（同时在跑的 Fetch 数量），用来验证安装器确实是并发下载的。
type fakeFetcher struct {
	mu      sync.Mutex
	content map[string][]byte // URL → 文件内容
	fail    []string          // URL 前缀命中则模拟失败
	calls   []fetchCall

	// delay 是每次成功下载的耗时（0 表示不等待）：给并发留出重叠的时间窗口。
	delay time.Duration
	// started 是收到的 Fetch 调用总数（含失败与取消的）。
	started atomic.Int64
	// inFlight / maxInFlight 是同时在跑的 Fetch 数量与历史峰值。
	inFlight    atomic.Int64
	maxInFlight atomic.Int64
}

// newFakeFetcher 创建一个空的假下载器。
func newFakeFetcher() *fakeFetcher {
	return &fakeFetcher{content: map[string][]byte{}}
}

// set 登记一条「URL → 内容」。
func (f *fakeFetcher) set(url string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.content[url] = body
}

// failPrefix 让所有以 prefix 开头的 URL 下载失败。
func (f *fakeFetcher) failPrefix(prefix string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = append(f.fail, prefix)
}

// setDelay 设置每次成功下载的耗时（用来制造并发重叠）。
func (f *fakeFetcher) setDelay(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delay = d
}

// currentDelay 读取当前设置的耗时。
func (f *fakeFetcher) currentDelay() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.delay
}

// maxConcurrent 返回历史最高的并发 Fetch 数。
func (f *fakeFetcher) maxConcurrent() int {
	return int(f.maxInFlight.Load())
}

// startedCount 返回收到的 Fetch 调用总数。
func (f *fakeFetcher) startedCount() int {
	return int(f.started.Load())
}

// enter 记录一次 Fetch 开始，返回的函数用于记录结束。
func (f *fakeFetcher) enter() func() {
	f.started.Add(1)
	cur := f.inFlight.Add(1)
	for {
		max := f.maxInFlight.Load()
		if cur <= max || f.maxInFlight.CompareAndSwap(max, cur) {
			break
		}
	}
	return func() { f.inFlight.Add(-1) }
}

// mirrorAll 为每条内容额外登记一份 BMCLAPI 镜像副本，用于验证「镜像可用时
// 走镜像」。返回新增的条数，方便测试断言确实有可镜像的地址。
func (f *fakeFetcher) mirrorAll() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	urls := make([]string, 0, len(f.content))
	for url := range f.content {
		urls = append(urls, url)
	}
	added := 0
	for _, url := range urls {
		mirror := MirrorURL(url)
		if mirror == url {
			continue
		}
		f.content[mirror] = f.content[url]
		added++
	}
	return added
}

// Fetch 实现 Fetcher 接口。
func (f *fakeFetcher) Fetch(ctx context.Context, url, dest, sha1Hex string, onProgress func(done, total int64)) error {
	done := f.enter()
	defer done()

	if err := ctx.Err(); err != nil {
		f.record(fetchCall{URL: url, Dest: dest, SHA1: sha1Hex, Failed: true})
		return err
	}
	f.mu.Lock()
	body, ok := f.content[url]
	failedURL := false
	for _, prefix := range f.fail {
		if strings.HasPrefix(url, prefix) {
			failedURL = true
			break
		}
	}
	f.mu.Unlock()

	if failedURL {
		f.record(fetchCall{URL: url, Dest: dest, SHA1: sha1Hex, Failed: true})
		// 故意留下半成品，验证回退前会被清掉。
		_ = os.MkdirAll(filepath.Dir(dest), 0o755)
		_ = os.WriteFile(dest, []byte("partial"), 0o644)
		return fmt.Errorf("假下载器：%s 下载失败", url)
	}
	if !ok {
		f.record(fetchCall{URL: url, Dest: dest, SHA1: sha1Hex, Failed: true})
		return fmt.Errorf("假下载器：没有 %s 的预设内容", url)
	}
	if delay := f.currentDelay(); delay > 0 {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			f.record(fetchCall{URL: url, Dest: dest, SHA1: sha1Hex, Failed: true})
			return ctx.Err()
		case <-timer.C:
		}
	}
	if sha1Hex != "" {
		if got := sha1HexOf(body); got != sha1Hex {
			f.record(fetchCall{URL: url, Dest: dest, SHA1: sha1Hex, Failed: true})
			return fmt.Errorf("假下载器：%s 的 sha1 不匹配（期望 %s，实际 %s）", url, sha1Hex, got)
		}
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("假下载器：创建目录失败: %w", err)
	}
	if err := os.WriteFile(dest, body, 0o644); err != nil {
		return fmt.Errorf("假下载器：写入 %s 失败: %w", dest, err)
	}
	call := fetchCall{URL: url, Dest: dest, SHA1: sha1Hex}
	if onProgress != nil {
		n := int64(len(body))
		onProgress(n/2, n)
		onProgress(n, n)
		call.Progress = 2
	}
	f.record(call)
	return nil
}

// record 追加一条调用记录。
func (f *fakeFetcher) record(call fetchCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

// recorded 返回调用记录的快照。
func (f *fakeFetcher) recorded() []fetchCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fetchCall, len(f.calls))
	copy(out, f.calls)
	return out
}

// urls 返回被请求过的 URL 列表（按调用顺序）。
func (f *fakeFetcher) urls() []string {
	calls := f.recorded()
	out := make([]string, 0, len(calls))
	for _, c := range calls {
		out = append(out, c.URL)
	}
	return out
}

// callsFor 返回某个 URL 的全部调用记录。
func (f *fakeFetcher) callsFor(url string) []fetchCall {
	var out []fetchCall
	for _, c := range f.recorded() {
		if c.URL == url {
			out = append(out, c)
		}
	}
	return out
}

// requested 判断某个 URL 是否被请求过。
func (f *fakeFetcher) requested(url string) bool {
	return len(f.callsFor(url)) > 0
}

// progressRecorder 收集安装进度回调。
type progressRecorder struct {
	mu     sync.Mutex
	events []StageProgress
}

// add 实现 onProgress。
func (r *progressRecorder) add(p StageProgress) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, p)
}

// all 返回事件快照。
func (r *progressRecorder) all() []StageProgress {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]StageProgress, len(r.events))
	copy(out, r.events)
	return out
}

// stages 返回按出现顺序去重后的阶段名。
func (r *progressRecorder) stages() []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range r.all() {
		if seen[e.Stage] {
			continue
		}
		seen[e.Stage] = true
		out = append(out, e.Stage)
	}
	return out
}

// ofStage 返回某个阶段的全部事件。
func (r *progressRecorder) ofStage(stage string) []StageProgress {
	var out []StageProgress
	for _, e := range r.all() {
		if e.Stage == stage {
			out = append(out, e)
		}
	}
	return out
}

// last 返回最后一条事件。
func (r *progressRecorder) last(t *testing.T) StageProgress {
	t.Helper()
	all := r.all()
	if len(all) == 0 {
		t.Fatal("没有收到任何进度事件")
	}
	return all[len(all)-1]
}

// sha1HexOf 计算字节串的 sha1 十六进制串。
func sha1HexOf(body []byte) string {
	sum := sha1.Sum(body)
	return hex.EncodeToString(sum[:])
}
