package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
)

// 网络层：代理自动选择 + 镜像竞速下载。

const (
	// connectTimeout 是连接超时。**不设总超时** —— 国内下几十 MB 的包，总超时会把正常下载掐断。
	connectTimeout = 10 * time.Second
	// apiTimeout 是查询 API 的总超时（就一个 JSON）。
	apiTimeout = 20 * time.Second
	// maxRedirects 是跟随重定向的上限（GitHub 资产会跳到 objects.githubusercontent.com）。
	maxRedirects = 10
	// chunkSize 是单次读取的块大小。
	chunkSize = 64 * 1024
)

// ProxyMode 是代理模式。
type ProxyMode string

const (
	// ProxyModeAuto 自动：环境变量 -> Windows 系统代理 -> 直连。
	ProxyModeAuto ProxyMode = "auto"
	// ProxyModeOff 强制直连，不读任何系统设置。
	ProxyModeOff ProxyMode = "off"
	// ProxyModeManual 手动指定（用 NetworkSettings.ProxyURL）。
	ProxyModeManual ProxyMode = "manual"
)

// NetworkSettings 是网络相关设置。
type NetworkSettings struct {
	ProxyMode string `json:"proxy_mode"` // 默认 "auto"
	// ProxyURL 只在 manual 模式下用，如 `http://127.0.0.1:7897`。
	ProxyURL string `json:"proxy_url,omitempty"`
	// UseMirrors 是否允许走 GitHub 镜像加速，默认 true。
	UseMirrors bool `json:"use_mirrors"`
	// ReceivePrereleaseUpdates 接收预发行更新，**默认关闭**。
	ReceivePrereleaseUpdates bool `json:"receive_prerelease_updates"`
}

// DefaultNetworkSettings 返回默认网络设置：auto / "" / true / false。
func DefaultNetworkSettings() NetworkSettings {
	return NetworkSettings{
		ProxyMode:                string(ProxyModeAuto),
		ProxyURL:                 "",
		UseMirrors:               true,
		ReceivePrereleaseUpdates: false,
	}
}

// Normalized 把零值补成默认值。
//
// 整份设置一个字都没写过（全零）时按 DefaultNetworkSettings 整份补齐；
// 已经填过内容的保留原样，只把 ProxyMode 归一（空串或认不出来的值按 auto 处理）
// 并去掉 ProxyURL 两头的空白。
//
// 布尔字段不能"看见 false 就补默认" —— 用户显式关掉镜像也是 false。
// 想少走弯路就这么写：**先取 DefaultNetworkSettings() 再改要改的字段**，
// 从 JSON 读设置也推荐反序列化到它上面，这样缺字段的旧配置会保留默认值，
// 显式写 false 的也不会被改回来。（反过来说，`NetworkSettings{UseMirrors: false}`
// 与 `NetworkSettings{}` 在 Go 里是同一个值，会被当成"没配过"整份补默认。）
func (s NetworkSettings) Normalized() NetworkSettings {
	if s == (NetworkSettings{}) {
		return DefaultNetworkSettings()
	}
	s.ProxyMode = string(normalizeProxyMode(s.ProxyMode))
	s.ProxyURL = strings.TrimSpace(s.ProxyURL)
	return s
}

// normalizeProxyMode 把设置里的模式字符串归一；认不出来的按 auto 处理。
func normalizeProxyMode(mode string) ProxyMode {
	switch ProxyMode(strings.ToLower(strings.TrimSpace(mode))) {
	case ProxyModeOff:
		return ProxyModeOff
	case ProxyModeManual:
		return ProxyModeManual
	default:
		return ProxyModeAuto
	}
}

// detectedProxy 是自动探测到的代理地址。
type detectedProxy struct {
	URL string
	// Source 是从哪来的，界面要如实告诉用户。
	Source string
}

// detectProxy 按设置挑一个代理；返回 nil 表示直连。
//
// 自动模式的顺序：**环境变量 -> Windows 系统代理 -> 直连**。
// 环境变量优先是因为它更明确（用户或 CI 特意设的）。
func detectProxy(settings NetworkSettings) *detectedProxy {
	switch normalizeProxyMode(settings.ProxyMode) {
	case ProxyModeOff:
		return nil
	case ProxyModeManual:
		proxyURL := strings.TrimSpace(settings.ProxyURL)
		if proxyURL == "" {
			return nil
		}
		return &detectedProxy{URL: normalizeProxy(proxyURL), Source: "手动设置"}
	default:
		if found := fromEnvironment(); found != nil {
			return found
		}
		return systemProxy()
	}
}

// retryDirect 判断"只有自动选择的代理失败时才改用直连"。手动设置始终使用指定线路。
func retryDirect(settings NetworkSettings, proxy *detectedProxy) bool {
	return normalizeProxyMode(settings.ProxyMode) == ProxyModeAuto && proxy != nil
}

// proxyEnvKeys 是认的环境变量，大小写都认：Windows 上两种写法都常见。
var proxyEnvKeys = []string{
	"HTTPS_PROXY", "https_proxy",
	"ALL_PROXY", "all_proxy",
	"HTTP_PROXY", "http_proxy",
}

// fromEnvironment 读环境变量里的代理。
func fromEnvironment() *detectedProxy {
	for _, key := range proxyEnvKeys {
		value := strings.TrimSpace(os.Getenv(key))
		if value != "" {
			return &detectedProxy{URL: normalizeProxy(value), Source: "环境变量"}
		}
	}
	return nil
}

// normalizeProxy 把 `host:port` 补成 `http://host:port`。
func normalizeProxy(raw string) string {
	if strings.Contains(raw, "://") {
		return strings.TrimRight(raw, "/")
	}
	return "http://" + strings.TrimRight(raw, "/")
}

// pickProxyServer 从 `http=host:port;https=host:port` 这种分协议写法里取 https 那一段。
func pickProxyServer(server string) string {
	parts := strings.Split(server, ";")
	for _, want := range []string{"https=", "http="} {
		for _, part := range parts {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(part), want); ok {
				return strings.TrimSpace(rest)
			}
		}
	}
	return server
}

// buildClient 按代理设置建一个 HTTP 客户端。
//
// **必须显式指定代理**：off / 直连 / 代理失败后改直连这几条路径都要真的直连，
// 不能被 HTTPS_PROXY 悄悄拉回代理上 —— 所以 Transport.Proxy 永远是函数，
// 直连时返回 nil, nil。
func buildClient(proxy *detectedProxy) (*http.Client, error) {
	transport := &http.Transport{
		Proxy: func(*http.Request) (*url.URL, error) { return nil, nil },
		DialContext: (&net.Dialer{
			Timeout:   connectTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout: connectTimeout,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        8,
		IdleConnTimeout:     90 * time.Second,
	}
	if proxy != nil {
		parsed, err := url.Parse(proxy.URL)
		if err != nil {
			return nil, fmt.Errorf("代理地址无法解析：%v", err)
		}
		transport.Proxy = http.ProxyURL(parsed)
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("重定向次数超过 %d 次", maxRedirects)
			}
			return nil
		},
	}, nil
}

// newRequest 造一个带 User-Agent 的 GET 请求（GitHub API 要求带）。
func newRequest(ctx context.Context, rawURL, accept string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", UserAgent())
	if accept != "" {
		request.Header.Set("Accept", accept)
	}
	return request, nil
}

// DownloadOutcome 是竞速下载的结果。
type DownloadOutcome struct {
	// URL 是最终用的那个地址（镜像还是直连）。
	URL   string
	Bytes int64
}

// raceDownload **并发竞速**下载：所有候选同时开跑，第一个成功的胜出，其余立刻放弃。
//
// 失败信息会一并返回，方便界面告诉用户"直连超时、镜像 403"之类。
func raceDownload(client *http.Client, urls []string, destination string, reporter Reporter, expected string) (DownloadOutcome, error) {
	// 空地址不算候选（资产没填下载地址时展开出来就是一个空串）
	candidates := make([]string, 0, len(urls))
	for _, rawURL := range urls {
		if rawURL != "" {
			candidates = append(candidates, rawURL)
		}
	}
	if len(candidates) == 0 {
		return DownloadOutcome{}, errors.New("没有可用的下载地址")
	}
	if dir := filepath.Dir(destination); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return DownloadOutcome{}, err
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 第一个拿到完整内容的候选把它置为 true，其余在读取循环里看到就放弃
	var finished atomic.Bool
	// 进度只报**跑得最快的那条**：几个镜像同时报会让界面来回跳
	progress := newRaceProgress(reporter, len(candidates))

	type racerResult struct {
		outcome DownloadOutcome
		err     error
	}
	// 带缓冲：所有候选都能把结果交掉，不会漏 goroutine
	results := make(chan racerResult, len(candidates))

	for index, rawURL := range candidates {
		go func(index int, rawURL string) {
			outcome, err := downloadOne(ctx, client, rawURL, destination, index, &finished, progress, expected)
			if err == nil {
				// 已经拿到完整内容：让其它候选立刻收手，别浪费带宽
				cancel()
			}
			results <- racerResult{outcome: outcome, err: err}
		}(index, rawURL)
	}

	failures := make([]string, 0, len(candidates))
	for range candidates {
		result := <-results
		if result.err == nil {
			return result.outcome, nil
		}
		failures = append(failures, result.err.Error())
	}
	return DownloadOutcome{}, fmt.Errorf("所有下载地址均失败：%s", strings.Join(failures, "；"))
}

// raceProgress 是竞速时的进度汇总：**只报跑得最快那条**的字节数。
//
// 每个候选各自记录写到哪儿，界面拿到的是「最靠前的那个」——
// 单调递增，不会在几个镜像之间来回跳。徽标的数值也因此始终是"当前最快"，
// 而不是"最后一次收到谁的消息"。
type raceProgress struct {
	mu       sync.Mutex
	reporter Reporter
	// bytes 记录每个候选当前写到多少字节；下标 = 候选序号。
	bytes []int64
	// totals 记录每个候选的总字节数（0 = 还不知道）。
	totals []int64
	// reported 是已经报出去的最大字节数。
	reported int64
}

// newRaceProgress 建一个竞速进度汇总。
func newRaceProgress(reporter Reporter, racers int) *raceProgress {
	return &raceProgress{
		reporter: reporter,
		bytes:    make([]int64, racers),
		totals:   make([]int64, racers),
	}
}

// advance 表示某个候选又写了 written 字节；只有最靠前的那条推进时才报给界面。
//
// 回调在锁里调：界面拿到的字节数因此严格单调递增（回调是叶子函数，不会再回调进来）。
func (p *raceProgress) advance(index int, written, total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if index >= 0 && index < len(p.bytes) {
		p.bytes[index] = written
		if total > 0 {
			p.totals[index] = total
		}
	}

	peak := int64(0)
	leader := 0
	for position, value := range p.bytes {
		if value > peak {
			peak = value
			leader = position
		}
	}
	if peak <= p.reported {
		return
	}
	p.reported = peak
	p.reporter.tell(peak, p.totals[leader])
}

// downloadOne 下载单个候选到它自己的临时文件，成功就改名成目标文件。
func downloadOne(
	ctx context.Context,
	client *http.Client,
	rawURL, destination string,
	index int,
	finished *atomic.Bool,
	progress *raceProgress,
	expected string,
) (DownloadOutcome, error) {
	part := partPath(destination, index)

	outcome, err := func() (DownloadOutcome, error) {
		request, err := newRequest(ctx, rawURL, "application/octet-stream")
		if err != nil {
			return DownloadOutcome{}, fmt.Errorf("%s -> 请求失败: %v", rawURL, err)
		}
		response, err := client.Do(request)
		if err != nil {
			return DownloadOutcome{}, fmt.Errorf("%s -> 请求失败: %v", rawURL, err)
		}
		defer response.Body.Close()

		if response.StatusCode < 200 || response.StatusCode > 299 {
			return DownloadOutcome{}, fmt.Errorf("%s -> HTTP %s", rawURL, statusText(response.StatusCode))
		}

		file, err := os.Create(part)
		if err != nil {
			return DownloadOutcome{}, fmt.Errorf("%s -> 创建文件失败: %v", rawURL, err)
		}

		buffer := make([]byte, chunkSize)
		var written int64
		for {
			// 别人已经下完了，别浪费带宽
			if finished.Load() {
				file.Close()
				return DownloadOutcome{}, fmt.Errorf("%s -> 已被其他地址先完成", rawURL)
			}

			read, readErr := response.Body.Read(buffer)
			if read > 0 {
				if _, writeErr := file.Write(buffer[:read]); writeErr != nil {
					file.Close()
					return DownloadOutcome{}, fmt.Errorf("%s -> 写入失败: %v", rawURL, writeErr)
				}
				written += int64(read)
				progress.advance(index, written, response.ContentLength)
			}
			if readErr != nil {
				if errors.Is(readErr, io.EOF) {
					break
				}
				file.Close()
				return DownloadOutcome{}, fmt.Errorf("%s -> 读取失败: %v", rawURL, readErr)
			}
		}

		if err := file.Close(); err != nil {
			return DownloadOutcome{}, fmt.Errorf("%s -> 写入磁盘失败: %v", rawURL, err)
		}
		if written == 0 {
			return DownloadOutcome{}, fmt.Errorf("%s -> 下载到 0 字节", rawURL)
		}
		// 有些镜像用 HTTP 200 返回错误页。先验真，避免错误页抢先结束其它下载。
		if err := verifyCandidate(part, expected); err != nil {
			return DownloadOutcome{}, fmt.Errorf("%s -> %v", rawURL, err)
		}
		// 声明自己赢了；如果别人抢先，我们就退场
		if !finished.CompareAndSwap(false, true) {
			return DownloadOutcome{}, fmt.Errorf("%s -> 已被其他地址先完成", rawURL)
		}
		if err := os.Rename(part, destination); err != nil {
			return DownloadOutcome{}, fmt.Errorf("%s -> 改名失败: %v", rawURL, err)
		}
		return DownloadOutcome{URL: rawURL, Bytes: written}, nil
	}()

	if err != nil {
		_ = os.Remove(part)
	}
	return outcome, err
}

// verifyCandidate 在改名之前验一遍摘要（有摘要时必须对上）。
func verifyCandidate(path, expected string) error {
	if expected == "" {
		return nil
	}
	actual, err := sha256File(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, expected) {
		return errors.New("SHA-256 校验失败")
	}
	return nil
}

// sha256File 算文件的 SHA-256（小写十六进制）。
func sha256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// partPath 给每个候选分配自己的临时文件，避免互相踩。
func partPath(destination string, index int) string {
	return destination + ".part" + strconv.Itoa(index)
}

// statusText 把状态码说成 `403 Forbidden` 这样的短句。
func statusText(code int) string {
	if text := http.StatusText(code); text != "" {
		return strconv.Itoa(code) + " " + text
	}
	return strconv.Itoa(code)
}
