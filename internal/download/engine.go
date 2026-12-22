package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/version"
)

const (
	// userAgentPrefix 是请求头 User-Agent 的前缀，后面接启动器版本号。
	userAgentPrefix = "MCMiyin-Launcher/"

	// copyBufferSize 是单次读写缓冲区大小。
	copyBufferSize = 32 << 10

	// 续传 sidecar 的周期落盘间隔：崩溃后最多丢这么多进度。
	sidecarSaveInterval = 2 * time.Second

	// maxRedirects 是允许的最大重定向次数（与 net/http 默认值一致）。
	maxRedirects = 10

	dialTimeout           = 30 * time.Second
	keepAliveInterval     = 30 * time.Second
	tlsHandshakeTimeout   = 15 * time.Second
	responseHeaderTimeout = 30 * time.Second
	idleConnTimeout       = 90 * time.Second

	// 分片失败后的重试退避：200ms 起步，每次翻倍，最长 2s。
	retryBackoffBase = 200 * time.Millisecond
	retryBackoffMax  = 2 * time.Second
)

// engine 是一次下载的执行体：持有按当前设置构建的 http.Client，把一次下载拆成
// 「探测 → 分片并发下载或单线程下载 → sha1 校验 → 原子安装」四步。
type engine struct {
	settings Settings
	client   *http.Client
}

// newEngine 按设置与代理函数构建下载引擎。proxy 为 nil 表示跟随环境变量代理。
func newEngine(s Settings, proxy func(*http.Request) (*url.URL, error)) *engine {
	s = s.Normalized()
	if proxy == nil {
		proxy = http.ProxyFromEnvironment
	}
	tr := &http.Transport{
		Proxy: proxy,
		DialContext: (&net.Dialer{
			Timeout:   dialTimeout,
			KeepAlive: keepAliveInterval,
		}).DialContext,
		TLSHandshakeTimeout:   tlsHandshakeTimeout,
		ResponseHeaderTimeout: responseHeaderTimeout,
		ExpectContinueTimeout: time.Second,
		IdleConnTimeout:       idleConnTimeout,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   s.workers() + 2,
		// 不自动升级 HTTP/2：多路复用会把并发 Range 请求挤到同一条连接上，
		// 多线程下载就退化成单连接了。（DialContext 非空 + 这里为 false 已足够
		// 关掉自动升级。）
		ForceAttemptHTTP2: false,
	}
	return &engine{
		settings: s,
		client: &http.Client{
			Transport: tr,
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= maxRedirects {
					return fmt.Errorf("重定向次数超过 %d 次", maxRedirects)
				}
				return nil
			},
		},
	}
}

// closeIdle 释放引擎持有的空闲连接（切换设置/代理后调用）。
func (e *engine) closeIdle() {
	if e == nil || e.client == nil {
		return
	}
	e.client.CloseIdleConnections()
}

// attempts 返回单个请求（探测或分片）最多尝试几次。
func (e *engine) attempts() int {
	return max(e.settings.Retries, 0) + 1
}

// newRequest 构造带通用请求头（User-Agent 等）的 GET 请求。
//
// 显式声明 Accept-Encoding: identity，避免传输层自动 gzip 解压导致
// Content-Length 与实际字节不一致、Range 偏移错位。
func (e *engine) newRequest(ctx context.Context, rawURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("User-Agent", userAgent())
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Encoding", "identity")
	return req, nil
}

// userAgent 返回请求头 User-Agent 的取值。
func userAgent() string {
	return userAgentPrefix + version.Version
}

// probeInfo 是一次资源探测的结果。
type probeInfo struct {
	// total 是资源总长度，-1 表示未知。
	total int64
	// ranges 表示服务器支持 Range 分段且长度已知。
	ranges bool
	// etag / modified 是服务器给出的校验器，用于判断续传是否仍然有效。
	etag     string
	modified string
	// reuse 是「服务器忽略 Range」时那份 200 响应，可直接当作单线程下载的响应体。
	reuse *http.Response
}

// takeReuse 取走可复用的响应体（取走后 probeInfo 不再负责关闭它）。
func (p *probeInfo) takeReuse() *http.Response {
	resp := p.reuse
	p.reuse = nil
	return resp
}

// closeReuse 关闭没被取走的可复用响应体。
func (p *probeInfo) closeReuse() {
	if p.reuse != nil {
		_ = p.reuse.Body.Close()
		p.reuse = nil
	}
}

// fetch 把 rawURL 下载到 dest；sha1Hex 非空时校验摘要。
//
// onProgress 收到节流后的累计字节与总量（未知时 total <= 0），结束时必定再回调
// 一次 done == total。
func (e *engine) fetch(ctx context.Context, rawURL, dest, sha1Hex string, onProgress func(done, total int64)) error {
	if err := validateURL(rawURL); err != nil {
		return err
	}
	if strings.TrimSpace(dest) == "" {
		return errors.New("目标路径为空")
	}
	dest = filepath.Clean(dest)
	if dir := filepath.Dir(dest); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", dir, err)
		}
	}
	sha1Hex = strings.ToLower(strings.TrimSpace(sha1Hex))

	// 目标文件已存在且摘要一致：直接成功，一个请求都不发——安装时能省掉
	// 成千上万个已经下好的资源文件的重复下载。
	if sha1Hex != "" {
		if fi, err := os.Stat(dest); err == nil && fi.Mode().IsRegular() {
			if sum, _, herr := hashFileSHA1(dest); herr == nil && sum == sha1Hex {
				if onProgress != nil {
					onProgress(fi.Size(), fi.Size())
				}
				return nil
			}
		}
	}

	// 期望长度：分片路径一定等于探测到的总长度；单线程路径未知（-1）。
	//
	// 镜像节点之间缓存不一致（特别是 BMCLAPI 上更新频繁的版本清单）时，探测到
	// 的长度可能和后续分片请求看到的不一样：分片请求会收到 416 或总长度对不上。
	// 这时把暂存全部作废、重新探测再下一遍，而不是直接失败。
	const maxResourceRestarts = 2

	var (
		p        *progress
		expected int64
	)
	defer func() {
		if p != nil {
			p.stop()
		}
	}()

	for restart := 0; ; restart++ {
		if p != nil {
			p.stop()
			p = nil
		}
		pr, err := e.probe(ctx, rawURL)
		if err != nil {
			return err
		}
		p = newProgress(pr.total, onProgress)
		expected = -1
		if pr.ranges {
			expected = pr.total
			err = e.downloadChunked(ctx, rawURL, dest, pr, sha1Hex, p)
			if errors.Is(err, errRangeIgnored) {
				// 探测时支持 Range、真正取分片时却忽略：清掉暂存，退回单线程整包下载。
				_ = discardStaging(dest)
				expected = -1
				p.setDone(0)
				err = e.downloadSingle(ctx, rawURL, dest, pr, p)
			}
		} else {
			err = e.downloadSingle(ctx, rawURL, dest, pr, p)
		}
		pr.closeReuse()
		if err == nil {
			break
		}
		if errors.Is(err, errResourceChanged) && restart < maxResourceRestarts && ctx.Err() == nil {
			// 远程资源在下载过程中变了：暂存里的分片不可信，全部作废重新探测。
			_ = discardStaging(dest)
			continue
		}
		return err
	}

	partPath, sidePath := stagingPaths(dest)
	if err := finalize(dest, partPath, sidePath, sha1Hex, expected); err != nil {
		return err
	}

	size := expected
	if fi, serr := os.Stat(dest); serr == nil {
		size = fi.Size()
	}
	p.finish(size)
	return nil
}

// probe 探测资源的长度与 Range 支持情况。
//
// 用「Range: bytes=0-0」的 GET 代替 HEAD：HEAD 有些服务器不实现，而且 Range
// 请求的 206/200 响应本身就能同时说明长度和分段能力。
func (e *engine) probe(ctx context.Context, rawURL string) (*probeInfo, error) {
	attempts := e.attempts()
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, backoffFor(attempt)); err != nil {
				return nil, err
			}
		}
		req, err := e.newRequest(ctx, rawURL)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Range", "bytes=0-0")

		resp, err := e.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			continue
		}

		info := &probeInfo{
			total:    -1,
			etag:     resp.Header.Get("ETag"),
			modified: resp.Header.Get("Last-Modified"),
		}
		switch resp.StatusCode {
		case http.StatusPartialContent:
			start, _, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if !ok || start != 0 || total <= 0 {
				// 区间语义看不懂或长度未知：退回单线程整包下载。
				return info, nil
			}
			info.total = total
			info.ranges = true
			return info, nil

		case http.StatusOK:
			info.total = resp.ContentLength
			// 服务器忽略了 Range：这份 200 响应体就是完整内容，留给单线程路径复用。
			info.reuse = resp
			return info, nil

		case http.StatusRequestedRangeNotSatisfiable:
			_, _, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
			_ = resp.Body.Close()
			if ok && total == 0 {
				// 空文件：bytes=0-0 越界，总长度 0。
				info.total = 0
				info.ranges = true
				return info, nil
			}
			return nil, permanentError{fmt.Errorf("服务器返回 HTTP 416（无法获取文件长度）")}

		default:
			code := resp.StatusCode
			_ = resp.Body.Close()
			if isRetryableStatus(code) {
				lastErr = fmt.Errorf("HTTP %d", code)
				continue
			}
			return nil, permanentError{fmt.Errorf("HTTP %d", code)}
		}
	}
	if lastErr == nil {
		lastErr = errors.New("未知错误")
	}
	return nil, fmt.Errorf("探测资源失败（尝试 %d 次）: %w", attempts, lastErr)
}

// downloadChunked 按 ChunkSize 切片并发下载，再用 WriteAt 写到 .part 的对应偏移。
func (e *engine) downloadChunked(ctx context.Context, rawURL, dest string, pr *probeInfo, sha1Hex string, p *progress) error {
	partPath, sidePath := stagingPaths(dest)
	f, err := os.OpenFile(partPath, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("打开暂存文件 %s 失败: %w", partPath, err)
	}
	// Windows 上带句柄的文件不能 rename，所以必须在 finalize 之前显式关闭。
	closed := false
	defer func() {
		if !closed {
			_ = f.Close()
		}
	}()

	chunks, resumed, ok := resumeChunks(loadSidecar(sidePath), rawURL, pr.total, sha1Hex, pr.etag, pr.modified)
	if !ok {
		chunks, resumed = nil, 0
	}
	if resumed > 0 {
		// 续传要求 .part 已经和 total 一样长，否则已完成分片的偏移不可信。
		if fi, serr := f.Stat(); serr != nil || fi.Size() != pr.total {
			chunks, resumed = nil, 0
		}
	}
	if resumed == 0 {
		chunks = planChunks(pr.total, e.settings.ChunkSize)
		if terr := f.Truncate(pr.total); terr != nil {
			return fmt.Errorf("预分配暂存文件 %s 失败: %w", partPath, terr)
		}
	}

	p.setTotal(pr.total)
	if resumed > 0 {
		p.setDone(resumed)
	}

	run := &chunkRun{
		eng:       e,
		url:       rawURL,
		partPath:  partPath,
		sidePath:  sidePath,
		sha1:      sha1Hex,
		total:     pr.total,
		etag:      pr.etag,
		modified:  pr.modified,
		chunkSize: e.settings.ChunkSize,
		file:      f,
		chunks:    chunks,
		prog:      p,
	}
	if err := run.run(ctx); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("关闭暂存文件失败: %w", err)
	}
	closed = true
	return nil
}

// chunkRun 是一次分片下载的运行期状态。
type chunkRun struct {
	eng *engine
	url string

	partPath string
	sidePath string

	sha1      string
	total     int64
	etag      string
	modified  string
	chunkSize int64

	file   *os.File
	chunks []*chunk
	prog   *progress

	// saveMu 串行化 sidecar 写入（多个 worker 与周期落盘 goroutine 会并发触发）。
	saveMu sync.Mutex
}

// saveState 把当前分片进度写进 sidecar。syncFile 为 true 时先刷盘数据文件。
func (r *chunkRun) saveState(syncFile bool) error {
	r.saveMu.Lock()
	defer r.saveMu.Unlock()
	if syncFile {
		if err := r.file.Sync(); err != nil {
			return fmt.Errorf("刷盘暂存文件失败: %w", err)
		}
	}
	sc := &sidecar{
		URL:       r.url,
		Total:     r.total,
		SHA1:      r.sha1,
		ChunkSize: r.chunkSize,
		ETag:      r.etag,
		Modified:  r.modified,
		Chunks:    snapshotChunks(r.chunks),
	}
	return saveSidecar(r.sidePath, sc)
}

// run 起 workers 个并发 worker 跑完所有未完成的分片。
func (r *chunkRun) run(ctx context.Context) error {
	pending := make([]*chunk, 0, len(r.chunks))
	for _, c := range r.chunks {
		if c.remaining() > 0 {
			pending = append(pending, c)
		}
	}
	if len(pending) == 0 {
		// 空文件，或 sidecar 里所有分片都已完成：不需要发请求。
		return nil
	}

	workers := min(r.eng.settings.workers(), len(pending))
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	// fail 记录第一个错误并取消其余 worker（只取消，不覆盖已记录的错误）。
	fail := func(err error) {
		mu.Lock()
		switch {
		case firstErr == nil:
			firstErr = err
		case errors.Is(err, errResourceChanged) && !errors.Is(firstErr, errResourceChanged):
			// 远程资源变化优先于其它错误：上层会清空暂存重新探测下载。
			firstErr = err
		case errors.Is(err, errRangeIgnored) && !errors.Is(firstErr, errRangeIgnored) &&
			!errors.Is(firstErr, errResourceChanged):
			// 「服务器忽略 Range」比其他错误更有用：它能降级成整包下载救回来。
			firstErr = err
		}
		mu.Unlock()
		cancel()
	}

	// 周期落盘续传状态：崩溃或断电后最多丢 sidecarSaveInterval 的进度。
	stopSaver := make(chan struct{})
	saverDone := make(chan struct{})
	go func() {
		defer close(saverDone)
		ticker := time.NewTicker(sidecarSaveInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopSaver:
				return
			case <-ticker.C:
				_ = r.saveState(false)
			}
		}
	}()

	jobs := make(chan *chunk)
	feederDone := make(chan struct{})
	go func() {
		defer close(feederDone)
		defer close(jobs)
		for _, c := range pending {
			select {
			case jobs <- c:
			case <-runCtx.Done():
				return
			}
		}
	}()

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range jobs {
				if err := r.eng.fetchChunk(runCtx, r.url, c, r.file, r.prog, r.total); err != nil {
					fail(err)
					return
				}
				// 一个分片下完就落一次盘。
				_ = r.saveState(false)
			}
		}()
	}

	wg.Wait()
	<-feederDone
	close(stopSaver)
	<-saverDone

	if firstErr != nil {
		// 把当前进度写进 sidecar 供下次续传：Pause 会等这里跑完才返回，所以
		// 返回之后 .part.json 一定存在。
		_ = r.saveState(true)
		return firstErr
	}
	if err := ctx.Err(); err != nil {
		_ = r.saveState(true)
		return err
	}
	return nil
}

// fetchChunk 下载单个分片的剩余区间，写到文件对应偏移。
//
// 重试计数只统计「没有实质进展」的失败：服务器把区间截短（很多 CDN 单次最多给
// 几 MB）时会继续下一个往返而不消耗重试次数，只有反复拿到 5xx/断流才真正耗尽
// 重试预算。
func (e *engine) fetchChunk(ctx context.Context, rawURL string, c *chunk, f *os.File, p *progress, total int64) error {
	attempts := e.attempts()
	buf := make([]byte, copyBufferSize)
	var lastErr error

	attempt := 0
	for attempt < attempts {
		if attempt > 0 {
			if err := sleepCtx(ctx, backoffFor(attempt)); err != nil {
				return err
			}
		}
		// 每次都从「已经落盘的偏移」继续，所以分片内也能续传。
		before := c.done.Load()
		off := c.start + before
		if off >= c.end {
			return nil
		}

		retryable := func(err error) {
			// 本次已经写进去一些字节：不算失败，重新计数继续往下推。
			if c.done.Load() > before {
				attempt = 0
			} else {
				attempt++
			}
			lastErr = err
		}

		req, err := e.newRequest(ctx, rawURL)
		if err != nil {
			return err
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, c.end-1))

		resp, err := e.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			retryable(err)
			continue
		}

		switch resp.StatusCode {
		case http.StatusPartialContent:
			// 继续往下校验 Content-Range 并复制。
		case http.StatusOK:
			// 探测时支持 Range、真正取分片时又忽略：不能把整包数据写到中间偏移上。
			_ = resp.Body.Close()
			return errRangeIgnored
		default:
			code := resp.StatusCode
			_ = resp.Body.Close()
			if code == http.StatusRequestedRangeNotSatisfiable {
				// 请求区间越界：远程文件在下载过程中变小/变了（镜像节点缓存不一致）。
				return errResourceChanged
			}
			if isRetryableStatus(code) {
				retryable(fmt.Errorf("HTTP %d", code))
				continue
			}
			return permanentError{fmt.Errorf("HTTP %d", code)}
		}

		start, _, gotTotal, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if !ok || start != off {
			_ = resp.Body.Close()
			retryable(fmt.Errorf("Content-Range 与请求区间不一致（请求 %d-%d）", off, c.end-1))
			continue
		}
		if gotTotal >= 0 && gotTotal != total {
			// 远程资源总长度和探测时不一样了。
			_ = resp.Body.Close()
			return errResourceChanged
		}

		cerr := copyChunk(resp.Body, f, c, p, buf)
		_ = resp.Body.Close()
		if cerr == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if isPermanent(cerr) {
			return cerr
		}
		retryable(cerr)
	}

	if lastErr == nil {
		lastErr = errors.New("未知错误")
	}
	return fmt.Errorf("分片 %d-%d 重试 %d 次后仍失败: %w", c.start, c.end-1, attempts, lastErr)
}

// downloadSingle 在服务器不支持 Range（或长度未知）时回退单线程整包下载。
func (e *engine) downloadSingle(ctx context.Context, rawURL, dest string, pr *probeInfo, p *progress) error {
	partPath, _ := stagingPaths(dest)
	f, err := os.OpenFile(partPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("打开暂存文件 %s 失败: %w", partPath, err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = f.Close()
		}
	}()

	p.setTotal(pr.total)
	reuse := pr.takeReuse()

	attempts := e.attempts()
	buf := make([]byte, copyBufferSize)
	var lastErr error

	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, backoffFor(attempt)); err != nil {
				return err
			}
			// 没有 Range 支持就没法在分片内续传，只能从头再来。
			if terr := f.Truncate(0); terr != nil {
				return fmt.Errorf("清空暂存文件失败: %w", terr)
			}
			p.setDone(0)
		}

		resp := reuse
		reuse = nil
		if resp == nil {
			req, rerr := e.newRequest(ctx, rawURL)
			if rerr != nil {
				return rerr
			}
			resp, rerr = e.client.Do(req)
			if rerr != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				lastErr = rerr
				continue
			}
		}

		if resp.StatusCode != http.StatusOK {
			code := resp.StatusCode
			_ = resp.Body.Close()
			if isRetryableStatus(code) {
				lastErr = fmt.Errorf("HTTP %d", code)
				continue
			}
			return permanentError{fmt.Errorf("HTTP %d", code)}
		}

		written, cerr := copyToFile(resp.Body, f, 0, p, buf)
		_ = resp.Body.Close()
		if cerr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if isPermanent(cerr) {
				return cerr
			}
			lastErr = cerr
			continue
		}
		// 服务器给了 Content-Length 就得下满，少了说明连接被截断。
		if pr.total >= 0 && written != pr.total {
			lastErr = fmt.Errorf("连接提前结束：还差 %d 字节", pr.total-written)
			continue
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("关闭暂存文件失败: %w", err)
		}
		closed = true
		return nil
	}

	if lastErr == nil {
		lastErr = errors.New("未知错误")
	}
	return fmt.Errorf("下载失败（尝试 %d 次）: %w", attempts, lastErr)
}

// finalize 校验长度与 sha1，通过后把 .part 原子 rename 成 dest 并清理 sidecar。
//
// expectedSize < 0 表示长度未知（单线程整包下载）。校验不通过时会删掉暂存的
// .part，避免下次续传拼出错误文件；dest 全程不被触碰。
func finalize(dest, partPath, sidePath, sha1Hex string, expectedSize int64) error {
	if expectedSize >= 0 {
		fi, err := os.Stat(partPath)
		if err != nil {
			return fmt.Errorf("读取暂存文件失败: %w", err)
		}
		if fi.Size() != expectedSize {
			return fmt.Errorf("下载长度不符：期望 %d 字节，实际 %d 字节", expectedSize, fi.Size())
		}
	}
	if sha1Hex != "" {
		sum, _, err := hashFileSHA1(partPath)
		if err != nil {
			return fmt.Errorf("校验下载文件失败: %w", err)
		}
		if sum != sha1Hex {
			_ = os.Remove(partPath)
			_ = os.Remove(sidePath)
			return fmt.Errorf("sha1 校验失败：期望 %s，实际 %s", sha1Hex, sum)
		}
	}
	if err := os.Rename(partPath, dest); err != nil {
		return fmt.Errorf("安装到 %s 失败: %w", dest, err)
	}
	_ = os.Remove(sidePath)
	return nil
}

// copyChunk 把响应体写进分片剩余区间。返回的错误区分「可重试」与「永久」。
func copyChunk(body io.Reader, f *os.File, c *chunk, p *progress, buf []byte) error {
	off := c.start + c.done.Load()
	for off < c.end {
		want := int(min(int64(len(buf)), c.end-off))
		n, rerr := body.Read(buf[:want])
		if n > 0 {
			if _, werr := f.WriteAt(buf[:n], off); werr != nil {
				return permanentError{fmt.Errorf("写入下载文件失败: %w", werr)}
			}
			off += int64(n)
			c.done.Add(int64(n))
			p.add(int64(n))
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return rerr
		}
	}
	if off < c.end {
		return fmt.Errorf("连接提前结束：分片还差 %d 字节", c.end-off)
	}
	return nil
}

// copyToFile 从 off 开始顺序写入文件，返回本次写入的字节数。
func copyToFile(body io.Reader, f *os.File, off int64, p *progress, buf []byte) (int64, error) {
	var written int64
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			if _, werr := f.WriteAt(buf[:n], off); werr != nil {
				return written, permanentError{fmt.Errorf("写入下载文件失败: %w", werr)}
			}
			off += int64(n)
			written += int64(n)
			p.add(int64(n))
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return written, nil
			}
			return written, rerr
		}
	}
}

// errRangeIgnored 表示服务器在探测时支持 Range，真正取分片时却返回了 200
// （整包响应）。这时不能把整包数据写到中间偏移，要让上层退回单线程整包下载。
var errRangeIgnored = errors.New("服务器忽略了 Range 请求")

// errResourceChanged 表示下载过程中远程资源的大小发生了变化（典型场景：镜像
// 节点之间缓存不一致，探测和分片请求落到了不同版本的文件）。这时已下载的
// 分片不可信，上层会清空暂存并重新探测后再下一遍。
var errResourceChanged = errors.New("远程资源已变化")

// permanentError 标记重试没有意义的错误（写盘失败、4xx 等）。
type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// isPermanent 判断错误是否属于「重试也没用」。
func isPermanent(err error) bool {
	var pe permanentError
	return errors.As(err, &pe)
}

// isRetryableStatus 判断 HTTP 状态码是否值得重试（限流与 5xx）。
func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || (code >= 500 && code < 600)
}

// backoffFor 返回第 attempt 次重试前的退避时长（attempt 从 1 开始）。
func backoffFor(attempt int) time.Duration {
	if attempt < 1 {
		return 0
	}
	d := retryBackoffBase
	for i := 1; i < attempt; i++ {
		d *= 2
		if d >= retryBackoffMax {
			return retryBackoffMax
		}
	}
	return min(d, retryBackoffMax)
}

// sleepCtx 等待 d，期间 ctx 取消会立刻返回。
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// parseContentRange 解析 Content-Range 响应头。
//
// 支持 "bytes 0-99/1234"、"bytes 0-99/*" 与 "bytes */1234"；
// total 在未知时为 -1。
func parseContentRange(value string) (start, end, total int64, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(value), "bytes ")
	if !found {
		return 0, 0, 0, false
	}
	rangePart, totalPart, found := strings.Cut(rest, "/")
	if !found {
		return 0, 0, 0, false
	}

	total = -1
	if totalPart != "*" {
		n, err := strconv.ParseInt(totalPart, 10, 64)
		if err != nil || n < 0 {
			return 0, 0, 0, false
		}
		total = n
	}

	if rangePart == "*" {
		return 0, 0, total, true
	}
	a, b, found := strings.Cut(rangePart, "-")
	if !found {
		return 0, 0, 0, false
	}
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil || start < 0 {
		return 0, 0, 0, false
	}
	end, err = strconv.ParseInt(b, 10, 64)
	if err != nil || end < start {
		return 0, 0, 0, false
	}
	return start, end, total, true
}

// validateURL 校验下载链接：只接受 http/https。
func validateURL(rawURL string) error {
	if strings.TrimSpace(rawURL) == "" {
		return errors.New("下载链接为空")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("链接无效（%s）", redactURL(rawURL))
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return fmt.Errorf("只支持 http/https 链接（%s）", redactURL(rawURL))
	}
	if u.Host == "" {
		return fmt.Errorf("链接缺少主机名（%s）", redactURL(rawURL))
	}
	return nil
}

// redactURL 去掉链接里的凭据、查询串与片段，用于写进错误信息和日志
// （签名链接的访问密钥通常就在查询串里）。
func redactURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "(无效链接)"
	}
	u.User = nil
	if u.RawQuery != "" {
		u.RawQuery = "REDACTED"
	}
	u.Fragment = ""
	return u.String()
}
