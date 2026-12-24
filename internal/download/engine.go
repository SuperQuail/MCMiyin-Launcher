package download

import (
	"compress/gzip"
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
	"sync/atomic"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/version"
)

const (
	// userAgentPrefix 是请求头 User-Agent 的前缀，后面接启动器版本号。
	userAgentPrefix = "MCMiyin-Launcher/"

	// copyBufferSize 是单次读写缓冲区大小。
	copyBufferSize = 32 << 10

	// 续传 sidecar 的周期落盘间隔：崩溃后最多丢失该时长的进度。
	sidecarSaveInterval = 2 * time.Second

	// maxRedirects 是允许的最大重定向次数：对齐 HMCL FetchTask（重定向超过 20 次
	// 报 "Too much redirects"）。
	maxRedirects = 20

	// 连接与读取超时，对齐 HMCL NetworkUtils.TIMEOUT（10 秒）：FetchTask 用
	// connection.setConnectTimeout / setReadTimeout 给每个候选源都设这个值。
	// readIdleTimeout 是响应体的「读取空闲超时」（见 idleTimeoutBody）。
	dialTimeout           = 10 * time.Second
	tlsHandshakeTimeout   = 10 * time.Second
	responseHeaderTimeout = 10 * time.Second
	readIdleTimeout       = 10 * time.Second

	// keepAliveInterval / idleConnTimeout 是 TCP 保活与空闲连接回收，HMCL 没有
	// 对应常量，取 Go 生态的常规值。
	keepAliveInterval = 30 * time.Second
	idleConnTimeout   = 90 * time.Second

	// maxIdleConns / maxIdleConnsPerHost 是连接池保留的空闲连接数：安装器会并发下载
	// 几十个小文件（worker 数 = min(NumCPU*4, 64)），留够空闲连接才能省掉重复的
	// TCP/TLS 握手。
	maxIdleConns        = 128
	maxIdleConnsPerHost = 64

	// retryDelay 是重试前的固定等待：对齐 HMCL FetchTask 的 Thread.sleep(200)
	// （HMCL 用的是固定 200ms，不是指数退避）。
	retryDelay = 200 * time.Millisecond
)

// engine 是一次下载的执行体：持有按当前设置构建的 http.Client，把一次下载拆成
// 「首请求（不带 Range）→ 单连接流式下载或大文件分片并发 → sha1 校验 → 原子安装」
// 四步。
//
// 默认路径对齐 HMCL 的 FileDownloadTask / FetchTask：一次 GET 就把文件流式写进
// 暂存文件，只有「启用多线程 + 文件够大 + 服务器支持 Range」时才切成多连接分片。
type engine struct {
	settings Settings
	client   *http.Client
	// cache 是可选的缓存仓库：BMCLAPI 的 x-bmclapi-hash 复用与缓存对象写入用它，
	// 为 nil 时不做缓存复用。
	cache *CacheRepository
	// readTimeout 是响应体的读取空闲超时，默认 readIdleTimeout（测试里可以调小）。
	readTimeout time.Duration
}

// newEngine 按设置、代理函数与缓存仓库构建下载引擎。proxy 为 nil 表示跟随
// 环境变量代理；cache 为 nil 表示不使用缓存。
func newEngine(s Settings, proxy func(*http.Request) (*url.URL, error), cache *CacheRepository) *engine {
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
		MaxIdleConns:          maxIdleConns,
		MaxIdleConnsPerHost:   maxIdleConnsPerHost,
		// 不自动升级 HTTP/2：多路复用会把并发 Range 请求挤到同一条连接上，
		// 多线程下载会退化为单连接。（DialContext 非空且此处为 false 已足以
		// 关闭自动升级。）
		ForceAttemptHTTP2: false,
	}
	return &engine{
		settings:    s,
		cache:       cache,
		readTimeout: readIdleTimeout,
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

// attempts 返回单个请求（首请求或分片）最多尝试几次。
//
// 语义对齐 HMCL FetchTask 的「每个候选源重试 retry 次」（attemptsLimit = retry + 1）；
// HMCL 的 DEFAULT_RETRY 是 5，本实现把重试次数做成可配置项（Settings.Retries，
// 默认 5）。
func (e *engine) attempts() int {
	return max(e.settings.Retries, 0) + 1
}

// newRequest 构造带通用请求头（User-Agent 等）的 GET 请求。
//
// Accept-Encoding 默认显式声明为 identity：Range 分片请求必须拿到与字节偏移一致
// 的原始字节，传输层自动 gzip 解压会让 Content-Length 与实际字节数不符。
// 整文件单连接下载由 do 把该请求头改成 gzip 并自行解压（见 decodeContentEncoding）。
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

// do 发出一次 GET 请求（setHeader 可以补 Range 之类的请求头），并给响应体套上
// 「读取空闲超时」。
//
// wholeFile 为 true 表示这是一次整文件下载（不带 Range）：此时请求头声明
// Accept-Encoding: gzip，响应若确实以 gzip 传输，由调用方通过
// decodeContentEncoding 透明解压；服务器忽略该声明时照常读取原始字节。
// wholeFile 为 false（Range 分片）时保持 Accept-Encoding: identity。
//
// 对应 HMCL FetchTask：连接超时与读取超时都取 NetworkUtils.TIMEOUT（10 秒）。
// Go 的 http.Response.Body 没有 setReadTimeout，所以这里给每次请求派生一个可取消
// 的 context：读取空闲超过 readIdleTimeout 就取消它，阻塞中的 Read 会立刻返回错误；
// 正常读完的响应体在 Close 时才释放 context（连接仍回连接池复用）。
func (e *engine) do(ctx context.Context, rawURL string, wholeFile bool, setHeader func(*http.Request)) (*http.Response, error) {
	reqCtx, cancel := context.WithCancel(ctx)
	req, err := e.newRequest(reqCtx, rawURL)
	if err != nil {
		cancel()
		return nil, err
	}
	if wholeFile {
		req.Header.Set("Accept-Encoding", "gzip")
	}
	if setHeader != nil {
		setHeader(req)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = newIdleTimeoutBody(resp.Body, cancel, e.readTimeout)
	return resp, nil
}

// decodeContentEncoding 处理响应的 Content-Encoding。
//
// 响应声明 gzip 时把响应体换成透明解压流，并把长度置为未知——解压后的字节数与
// Content-Length 无关，不能用它做长度校验或分片规划。响应头里的
// Content-Encoding 会被删除，因此对同一个响应重复调用只生效一次。
// 返回 true 表示本次确实做了解压。
func decodeContentEncoding(resp *http.Response) (bool, error) {
	if resp == nil {
		return false, nil
	}
	value := strings.TrimSpace(resp.Header.Get("Content-Encoding"))
	if value == "" {
		return false, nil
	}
	if strings.EqualFold(value, "identity") {
		resp.Header.Del("Content-Encoding")
		return false, nil
	}
	if !strings.EqualFold(value, "gzip") && !strings.EqualFold(value, "x-gzip") {
		return false, fmt.Errorf("不支持的响应内容编码：%s", value)
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		_ = resp.Body.Close()
		return false, fmt.Errorf("响应体的 gzip 头无法解析: %w", err)
	}
	inner := resp.Body
	resp.Body = &gzipBody{Reader: zr, inner: inner}
	resp.Header.Del("Content-Encoding")
	resp.Header.Del("Content-Length")
	resp.ContentLength = -1
	return true, nil
}

// gzipBody 把 gzip 解压流与底层响应体绑在一起：Close 时两者都关闭，
// 底层响应体的 Close 才会释放本次请求的 context。
type gzipBody struct {
	*gzip.Reader
	inner io.Closer
}

// Close 关闭解压流与底层响应体。
func (b *gzipBody) Close() error {
	err := b.Reader.Close()
	if cerr := b.inner.Close(); err == nil {
		err = cerr
	}
	return err
}

// idleTimeoutBody 给响应体加「读取空闲超时」：超过 timeout 没读到数据就取消本次
// 请求的 context（对齐 HMCL FetchTask 的 connection.setReadTimeout(TIMEOUT)）。
type idleTimeoutBody struct {
	body    io.ReadCloser
	cancel  context.CancelFunc
	timeout time.Duration

	timer    *time.Timer
	timedOut atomic.Bool
	once     sync.Once
}

// newIdleTimeoutBody 包装响应体；cancel 是本次请求的取消函数，由 Close 释放。
func newIdleTimeoutBody(body io.ReadCloser, cancel context.CancelFunc, timeout time.Duration) *idleTimeoutBody {
	b := &idleTimeoutBody{body: body, cancel: cancel, timeout: timeout}
	b.timer = time.AfterFunc(timeout, func() {
		b.timedOut.Store(true)
		cancel()
	})
	return b
}

// Read 实现 io.Reader：每读到数据就重置空闲计时器。
func (b *idleTimeoutBody) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	if n > 0 {
		b.timer.Reset(b.timeout)
	}
	if err != nil && b.timedOut.Load() {
		return n, fmt.Errorf("读取超时（%s 内没有收到数据）", b.timeout)
	}
	return n, err
}

// Close 关闭响应体并释放本次请求的 context。
func (b *idleTimeoutBody) Close() error {
	err := b.body.Close()
	b.timer.Stop()
	b.once.Do(b.cancel)
	return err
}

// userAgent 返回请求头 User-Agent 的取值。
func userAgent() string {
	return userAgentPrefix + version.Version
}

// probeInfo 是首个请求（不带 Range）的结果：资源长度、能否分片、校验器，以及
// 可能被单线程路径直接复用的那份 200 响应。
type probeInfo struct {
	// total 是资源总长度，-1 表示未知。
	total int64
	// ranges 表示服务器声明支持 Range 分段且长度已知。
	ranges bool
	// etag / modified 是服务器给出的校验器，用于判断续传是否仍然有效。
	etag     string
	modified string
	// bmclapiHash 是 BMCLAPI 响应头 x-bmclapi-hash 的小写取值（非 sha1 时为空），
	// 命中缓存仓库里的同一对象时可直接复用，不再下载。
	bmclapiHash string
	// reuse 是尚未读取的 200 响应：小文件 / 不支持 Range 时它就是完整内容，单线程
	// 路径直接流式写盘，无需再次请求。
	reuse *http.Response
}

// takeReuse 取走可复用的响应体（取走后由调用方负责关闭）。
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

	// 目标文件已存在且摘要一致：直接成功，不发起任何请求——安装时可省掉
	// 成千上万个已下载资源文件的重复下载。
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

	// 期望长度：首请求拿到 Content-Length 时按它校验，未知时（-1）跳过长度校验。
	//
	// 镜像节点之间缓存不一致（尤其是 BMCLAPI 上更新频繁的版本清单）时，首请求看到的
	// 长度可能与后续分片请求不同：分片请求会收到 416 或总长度不匹配。
	// 此时作废全部暂存、重新请求下载，而非直接失败。
	const maxResourceRestarts = 2

	var (
		p        *progress
		expected int64
		// cachedHash 是首请求响应里 BMCLAPI 给出的对象 sha1（没有时为空）。
		cachedHash string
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
		pr, err := e.open(ctx, rawURL)
		if err != nil {
			return err
		}
		p = newProgress(pr.total, onProgress)
		expected = pr.total
		cachedHash = pr.bmclapiHash
		// BMCLAPI 的 x-bmclapi-hash：缓存仓库里已有同一 sha1 的对象时直接复制，
		// 不再下载（对齐 HMCL FetchTask 的 useRemoteCachedResult 路径）。
		if size, ok := e.reuseCachedObject(pr, dest, sha1Hex); ok {
			pr.closeReuse()
			expected = size
			p.setTotal(size)
			p.finish(size)
			return nil
		}
		if pr.ranges && e.canChunk(pr.total) {
			// 大文件（且开着多线程）：按 ChunkSize 切片并发下载。
			err = e.downloadChunked(ctx, rawURL, dest, pr, sha1Hex, p)
			if errors.Is(err, errRangeIgnored) {
				// 首请求声明支持 Range、实际取分片时却返回 200：清除暂存，退回单线程整包下载。
				_ = discardStaging(dest)
				expected = -1
				p.setDone(0)
				err = e.downloadSingle(ctx, rawURL, dest, pr, p)
			}
		} else {
			// 小文件 / 关闭多线程 / 不支持 Range / 长度未知：单连接整包流式下载。
			err = e.downloadSingle(ctx, rawURL, dest, pr, p)
		}
		pr.closeReuse()
		if err == nil {
			break
		}
		if errors.Is(err, errResourceChanged) && restart < maxResourceRestarts && ctx.Err() == nil {
			// 远程资源在下载过程中变了：暂存里的分片不可信，全部作废重新请求。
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
	// 下载成功的对象按 BMCLAPI 给出的 sha1 存入缓存：后续同一对象的下载（哪怕来自
	// 另一个镜像）可以直接复用。
	e.storeCachedObject(cachedHash, dest)
	p.finish(size)
	return nil
}

// reuseCachedObject 尝试用缓存仓库里已有的对象满足本次下载。
//
// BMCLAPI 会在响应头 x-bmclapi-hash 里给出文件的 sha1；缓存仓库按 sha1 存放对象，
// 命中时直接把对象复制到目标文件（原子替换），免去重复下载。
// 返回复制出的字节数与是否命中；未命中（没有缓存仓库、响应没给出合法 sha1、
// 对象不在缓存里、或对象与本次请求声明的摘要不一致）时返回 ok=false，调用方照常下载。
func (e *engine) reuseCachedObject(pr *probeInfo, dest, sha1Hex string) (int64, bool) {
	if e.cache == nil || pr == nil || !isSHA1Hex(pr.bmclapiHash) {
		return 0, false
	}
	if sha1Hex != "" && !strings.EqualFold(sha1Hex, pr.bmclapiHash) {
		// 响应头给出的对象与本次请求声明要下的文件不是同一份：不复用，走正常下载。
		return 0, false
	}
	src, ok := e.cache.Object(pr.bmclapiHash)
	if !ok {
		return 0, false
	}
	if err := copyFileAtomic(src, dest); err != nil {
		return 0, false
	}
	info, err := os.Stat(dest)
	if err != nil {
		return 0, false
	}
	return info.Size(), true
}

// storeCachedObject 把刚下载好的文件按 BMCLAPI 给出的 sha1 存入缓存对象仓库。
//
// 缓存不可用、响应没给出合法 sha1、或文件长度与摘要不符时静默跳过：缓存只影响
// 后续下载速度，不影响本次结果。
func (e *engine) storeCachedObject(hash, dest string) {
	if e.cache == nil || !isSHA1Hex(hash) {
		return
	}
	sum, _, err := hashFileSHA1(dest)
	if err != nil || !strings.EqualFold(sum, hash) {
		return
	}
	_, _ = e.cache.PutObjectFile(dest, sum)
}

// normalizeSHA1 把响应头里的摘要规整成小写十六进制，不是合法 sha1 时返回空串。
func normalizeSHA1(value string) string {
	h := strings.ToLower(strings.TrimSpace(value))
	if !isSHA1Hex(h) {
		return ""
	}
	return h
}

// open 发出本次下载的首个请求（不带 Range），给出资源长度、能否分片与校验器。
//
// 首请求故意不带 Range（对齐 HMCL FileDownloadTask / FetchTask 的单连接流式下载）：
// 绝大多数资源对象只有几 KB，一次 GET 就整包下完，比「先 Range: bytes=0-0 探测、
// 再按分片请求」少一轮往返。只有「长度已知 + 服务器声明 Accept-Ranges: bytes +
// 长度达到分片阈值」的大文件（客户端 jar 等）才会关掉这份响应、改走多线程分片。
func (e *engine) open(ctx context.Context, rawURL string) (*probeInfo, error) {
	attempts := e.attempts()
	var lastErr error
	wait := retryDelay
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, wait); err != nil {
				return nil, err
			}
		}
		wait = retryDelay

		resp, err := e.do(ctx, rawURL, true, nil)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			continue
		}

		info := &probeInfo{
			total:       -1,
			etag:        resp.Header.Get("ETag"),
			modified:    resp.Header.Get("Last-Modified"),
			bmclapiHash: normalizeSHA1(resp.Header.Get("x-bmclapi-hash")),
		}
		switch resp.StatusCode {
		case http.StatusOK:
			decoded, derr := decodeContentEncoding(resp)
			if derr != nil {
				_ = resp.Body.Close()
				lastErr = derr
				continue
			}
			if decoded {
				// 服务器以 gzip 传输：解压后的长度未知，也不能按压缩流的字节偏移
				// 切片，因此交给单连接整包下载边解压边写盘。
				info.reuse = resp
				return info, nil
			}
			info.total = resp.ContentLength
			if e.canChunk(resp.ContentLength) && acceptsRanges(resp.Header) {
				// 大文件才值得多连接：关掉这份整包响应，改走分片并发。
				info.ranges = true
				_ = resp.Body.Close()
				return info, nil
			}
			// 小文件 / 不支持 Range / 长度未知：这份 200 响应体就是完整内容，
			// 留给单线程路径直接流式写盘（无需再次请求）。
			info.reuse = resp
			return info, nil

		case http.StatusPartialContent:
			// 没带 Range 却回了 206（少见）：按 Content-Range 的语义处理，
			// 看不懂就当长度未知的单线程下载。
			start, _, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
			decoded, _ := decodeContentEncoding(resp)
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if decoded || !ok || start != 0 || total < 0 {
				return info, nil
			}
			info.total = total
			info.ranges = true
			return info, nil

		default:
			code := resp.StatusCode
			wait = retryDelayFor(resp)
			_ = resp.Body.Close()
			if isRetryableStatus(code) {
				lastErr = httpStatusError(code)
				continue
			}
			// 4xx 之类的永久错误不重试（对齐 HMCL FetchTask：404 直接抛出
			// FileNotFoundException，不对同一地址重试）。
			return nil, permanentError{httpStatusError(code)}
		}
	}
	if lastErr == nil {
		lastErr = errors.New("未知错误")
	}
	return nil, fmt.Errorf("请求资源失败（尝试 %d 次）: %w", attempts, lastErr)
}

// canChunk 判断这么大的文件值不值得多线程分片。
//
// 取向对齐 HMCL：单连接流式下载是默认路径，只有大文件才值得多连接。阈值取
// 2 * ChunkSize（默认 2MiB 分片 → 4MiB 以上）：比它小的文件切片后只有 1~2 片，
// 多出来的请求、暂存文件与 sidecar 落盘都不划算；Settings.Enabled 为 false 时
// 一律单流。
func (e *engine) canChunk(total int64) bool {
	if !e.settings.Enabled || total <= 0 {
		return false
	}
	return total >= 2*e.settings.ChunkSize
}

// acceptsRanges 判断服务器是否声明支持 Range（Accept-Ranges: bytes）。
func acceptsRanges(h http.Header) bool {
	return strings.EqualFold(strings.TrimSpace(h.Get("Accept-Ranges")), "bytes")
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

// run 启动 workers 个并发 worker 处理所有未完成的分片。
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
			// 「服务器忽略 Range」比其他错误更有价值：可降级为整包下载并恢复。
			firstErr = err
		}
		mu.Unlock()
		cancel()
	}

	// 周期落盘续传状态：崩溃或断电后最多丢失 sidecarSaveInterval 期间的进度。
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
		// 把当前进度写入 sidecar 供下次续传：Pause 会等此处执行完才返回，因此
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
// 重试计数只统计「没有实质进展」的失败：服务器将区间截短（许多 CDN 单次最多返回
// 几 MB）时会继续下一个往返而不消耗重试次数，只有反复遇到 5xx 或断流才真正耗尽
// 重试预算。
func (e *engine) fetchChunk(ctx context.Context, rawURL string, c *chunk, f *os.File, p *progress, total int64) error {
	attempts := e.attempts()
	buf := make([]byte, copyBufferSize)
	var lastErr error

	attempt := 0
	wait := retryDelay
	for attempt < attempts {
		if attempt > 0 {
			if err := sleepCtx(ctx, wait); err != nil {
				return err
			}
		}
		wait = retryDelay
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

		resp, err := e.do(ctx, rawURL, false, func(req *http.Request) {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, c.end-1))
		})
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
			// 首请求声明支持 Range、实际取分片时却忽略：不能把整包数据写到中间偏移上。
			_ = resp.Body.Close()
			return errRangeIgnored
		default:
			code := resp.StatusCode
			wait = retryDelayFor(resp)
			_ = resp.Body.Close()
			if code == http.StatusRequestedRangeNotSatisfiable {
				// 请求区间越界：远程文件在下载过程中变小/变了（镜像节点缓存不一致）。
				return errResourceChanged
			}
			if isRetryableStatus(code) {
				retryable(httpStatusError(code))
				continue
			}
			return permanentError{httpStatusError(code)}
		}

		start, _, gotTotal, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if !ok || start != off {
			_ = resp.Body.Close()
			retryable(fmt.Errorf("Content-Range 与请求区间不一致（请求 %d-%d）", off, c.end-1))
			continue
		}
		if gotTotal >= 0 && gotTotal != total {
			// 远程资源总长度与探测时不一致。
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

// downloadSingle 用单连接整包流式下载（对齐 HMCL FileDownloadTask 的默认路径）。
//
// 首请求（open）已把那份 200 响应留在 pr.reuse 里时直接复用，无需再次请求；
// 服务器不支持 Range、长度未知、关闭多线程、或者分片路径降级时都走这里。
func (e *engine) downloadSingle(ctx context.Context, rawURL, dest string, pr *probeInfo, p *progress) error {
	partPath, sidePath := stagingPaths(dest)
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
	// 单流下载会清空重写 .part，上一次分片下载留下的 sidecar 与这份内容已不对应：
	// 必须一并删除，否则下次分片续传会按过期的分片进度跳过尚未写入的区间。
	// （用户中途切换「多线程」开关时会出现这种组合。）
	_ = os.Remove(sidePath)

	p.setTotal(pr.total)
	reuse := pr.takeReuse()

	attempts := e.attempts()
	buf := make([]byte, copyBufferSize)
	var lastErr error
	wait := retryDelay

	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, wait); err != nil {
				return err
			}
			// 单流下载没法在文件内续传，只能从头再来。
			if terr := f.Truncate(0); terr != nil {
				return fmt.Errorf("清空暂存文件失败: %w", terr)
			}
			p.setDone(0)
		}
		wait = retryDelay

		resp := reuse
		reuse = nil
		if resp == nil {
			var rerr error
			resp, rerr = e.do(ctx, rawURL, true, nil)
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
			wait = retryDelayFor(resp)
			_ = resp.Body.Close()
			if isRetryableStatus(code) {
				lastErr = httpStatusError(code)
				continue
			}
			return permanentError{httpStatusError(code)}
		}
		// 整包请求声明了 Accept-Encoding: gzip：响应以 gzip 传输时在这里透明解压。
		// 探测阶段已解压过的响应体会被跳过（Content-Encoding 头已被删除）。
		if _, derr := decodeContentEncoding(resp); derr != nil {
			_ = resp.Body.Close()
			lastErr = derr
			continue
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
		// 服务器给出 Content-Length 就必须下载满，缺少说明连接被截断
		// （对齐 HMCL FetchTask 的 "Unexpected file size" 校验）。
		if pr.total >= 0 && written != pr.total {
			lastErr = fmt.Errorf("文件长度不符：期望 %d 字节，实际收到 %d 字节", pr.total, written)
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
// expectedSize < 0 表示长度未知（单线程整包下载）。校验不通过时会删除暂存的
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

// errRangeIgnored 表示服务器在首请求中声明支持 Range，实际取分片时却返回了 200
// （整包响应）。这时不能把整包数据写到中间偏移，要让上层退回单线程整包下载。
var errRangeIgnored = errors.New("服务器忽略了 Range 请求")

// errResourceChanged 表示下载过程中远程资源的大小发生了变化（典型场景：镜像
// 节点之间缓存不一致，首请求与分片请求落到了不同版本的文件）。此时已下载的
// 分片不可信，上层会清空暂存并重新发起下载。
var errResourceChanged = errors.New("远程资源已变化")

// permanentError 标记重试没有意义的错误（写盘失败、4xx 等）。
type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// isPermanent 判断错误是否属于「重试无意义」的情况。
func isPermanent(err error) bool {
	var pe permanentError
	return errors.As(err, &pe)
}

// isRetryableStatus 判断 HTTP 状态码是否值得重试（限流、请求超时与 5xx）。
//
// 对齐 HMCL FetchTask：4xx 直接当 FileNotFoundException（「不会再试这个地址」），
// 5xx 与其它非 2xx 当 ResponseCodeException（重试）。429（限流）与 408（请求超时）
// 虽然也是 4xx，但都属于瞬时失败，按可重试处理。
func isRetryableStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout, http.StatusTooManyRequests:
		return true
	}
	return code >= 500 && code < 600
}

// maxRetryAfter 是 Retry-After 的等待上限：服务器要求等待过久时按该上限等待，
// 避免任务长时间没有进展。
const maxRetryAfter = 30 * time.Second

// retryDelayFor 返回本次失败后应等待的时长。
//
// 429 / 503 常带 Retry-After（秒数或 HTTP 日期），有该头时按它等待，取值夹在
// [retryDelay, maxRetryAfter] 之间；没有该头或无法解析时用默认的固定等待。
func retryDelayFor(resp *http.Response) time.Duration {
	if resp == nil {
		return retryDelay
	}
	value := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if value == "" {
		return retryDelay
	}
	var wait time.Duration
	if seconds, err := strconv.Atoi(value); err == nil {
		wait = time.Duration(seconds) * time.Second
	} else if when, err := http.ParseTime(value); err == nil {
		wait = time.Until(when)
	} else {
		return retryDelay
	}
	if wait < retryDelay {
		return retryDelay
	}
	if wait > maxRetryAfter {
		return maxRetryAfter
	}
	return wait
}

// httpStatusError 构造带状态文本的 HTTP 错误（如「HTTP 404 Not Found」）：
// 仅写状态码时用户无法区分 404 与 403，附上标准状态文本更易读。
func httpStatusError(code int) error {
	if text := http.StatusText(code); text != "" {
		return fmt.Errorf("HTTP %d %s", code, text)
	}
	return fmt.Errorf("HTTP %d", code)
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
