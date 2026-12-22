package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/version"
)

// 查询 GitHub Releases，挑出该装哪个版本。

// Repo 是本项目的仓库坐标。
const Repo = "SuperQuail/MCMiyin-Launcher"

const (
	// launcherExeName 是更新包里启动器的文件名。
	launcherExeName = "MCMiyin-Launcher.exe"
	// platformAssetSuffix 是 Windows 发行包的命名后缀（`MCMiyin-Launcher-<version>-win64.zip`）。
	platformAssetSuffix = "-win64.zip"
)

// releasesAPIBase 是 GitHub API 的根地址；测试里会覆盖成 httptest 的地址。
var releasesAPIBase = "https://api.github.com"

// releasesAPI 返回列全部发行的地址（要按版本号自己挑最大，不能信 `latest`）。
func releasesAPI(repo string) string {
	return fmt.Sprintf("%s/repos/%s/releases?per_page=30", releasesAPIBase, repo)
}

// ReleaseAsset 是一个可下载的资产。
type ReleaseAsset struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	DownloadURL string `json:"download_url"`
	// SHA256 是 GitHub 给的 `sha256:` 摘要（去掉前缀、小写）；没有就是空串。
	SHA256 string `json:"sha256,omitempty"`
	// APIURL 仅供后端在 GitHub 网页下载域名不可达时取同一附件。
	APIURL string `json:"-"`
}

// ReleaseInfo 是一次发行。
type ReleaseInfo struct {
	Version     string         `json:"version"` // 去掉 v 前缀
	Tag         string         `json:"tag"`
	PublishedAt string         `json:"published_at"`
	HTMLURL     string         `json:"html_url"`
	Notes       string         `json:"notes"`
	Prerelease  bool           `json:"prerelease"`
	Assets      []ReleaseAsset `json:"assets"`
	// Draft 只在读 GitHub 载荷时用得着：草稿在 Check 里就被滤掉，永远不会出现在结果里。
	Draft bool `json:"-"`
}

// PlatformAsset 挑出适合当前平台的包：优先 `*-win64.zip`。
//
// **只认启动器那个包**。CLI 是给开发者的单独附件，也以 .zip 结尾；
// 以前只按 "-win64.zip" 挑，CLI 排在列表前面时就会被当成更新包下下来 ——
// 解包后拿 CLI 顶替启动器，用户直接打不开（HSCL a9 真事故）。
func (r ReleaseInfo) PlatformAsset() *ReleaseAsset {
	for i := range r.Assets {
		asset := &r.Assets[i]
		if strings.HasSuffix(asset.Name, platformAssetSuffix) && !strings.Contains(asset.Name, "cli") {
			return asset
		}
	}
	for i := range r.Assets {
		asset := &r.Assets[i]
		if strings.HasSuffix(asset.Name, ".zip") && !strings.Contains(asset.Name, "cli") {
			return asset
		}
	}
	return nil
}

// UpdateCheck 是检查结果。
type UpdateCheck struct {
	// Current 是当前版本。
	Current string `json:"current"`
	// Latest 是找到的最新版本；一个都没找到就是 nil。
	Latest *ReleaseInfo `json:"latest"`
	// Available 表示有没有更新。
	Available bool `json:"available"`
	// Via 是走的是什么网络路径（直连 / 某个代理），界面要如实显示。
	Via string `json:"via,omitempty"`
	// Error 是查不到时的原因，供界面提示。
	Error string `json:"error,omitempty"`
}

// ghRelease 是 GitHub 的 release 载荷（只取我们要的字段）。
type ghRelease struct {
	TagName     string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt string    `json:"published_at"`
	Body        string    `json:"body"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []ghAsset `json:"assets"`
}

// ghAsset 是 release 载荷里的一条资产。
type ghAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	URL                string `json:"url"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

// parseDigest 只保留 `sha256:<64 hex>`。
func parseDigest(digest string) string {
	hex, ok := strings.CutPrefix(strings.TrimSpace(digest), "sha256:")
	if !ok || len(hex) != 64 {
		return ""
	}
	for i := 0; i < len(hex); i++ {
		if !isHexDigit(hex[i]) {
			return ""
		}
	}
	return strings.ToLower(hex)
}

// isHexDigit 判断是不是十六进制数字。
func isHexDigit(byte byte) bool {
	return (byte >= '0' && byte <= '9') || (byte >= 'a' && byte <= 'f') || (byte >= 'A' && byte <= 'F')
}

// toRelease 把 GitHub 的载荷转成我们的模型。
func toRelease(dto ghRelease) ReleaseInfo {
	assets := make([]ReleaseAsset, 0, len(dto.Assets))
	for _, asset := range dto.Assets {
		if asset.Name == "" {
			continue
		}
		assets = append(assets, ReleaseAsset{
			Name:        asset.Name,
			Size:        asset.Size,
			DownloadURL: asset.BrowserDownloadURL,
			SHA256:      parseDigest(asset.Digest),
			APIURL:      asset.URL,
		})
	}
	return ReleaseInfo{
		Version:     strings.TrimPrefix(dto.TagName, "v"),
		Tag:         dto.TagName,
		PublishedAt: dto.PublishedAt,
		HTMLURL:     dto.HTMLURL,
		Notes:       dto.Body,
		Prerelease:  dto.Prerelease,
		Draft:       dto.Draft,
		Assets:      assets,
	}
}

// PickLatest 从列表里挑出**版本号最大**的那个。
//
// 不能直接用 /releases/latest，也不能取列表第一个 —— GitHub 是按**创建时间**
// 排序的，补发的旧版本会排在前面（参考实现踩过这个坑）。
// 草稿、认不出版本号的 tag 一律跳过；includePrerelease 为 false 时预发行也跳过。
func PickLatest(releases []ReleaseInfo, includePrerelease bool) *ReleaseInfo {
	var best *ReleaseInfo
	for index := range releases {
		candidate := &releases[index]
		if candidate.Draft {
			continue
		}
		if candidate.Prerelease && !includePrerelease {
			continue
		}
		if _, ok := ParseVersion(candidate.Version); !ok {
			continue
		}
		if best == nil {
			best = candidate
			continue
		}
		if order, ok := CompareVersions(candidate.Version, best.Version); ok && order > 0 {
			best = candidate
		}
	}
	if best == nil {
		return nil
	}
	// 交出去的是副本：调用方改它不该影响传进来的列表
	picked := *best
	return &picked
}

// failedCheck 是一次检查失败时的返回（网络问题不算错误，包起来给界面显示就行）。
func failedCheck(current, via, reason string) UpdateCheck {
	return UpdateCheck{Current: current, Via: via, Error: reason}
}

// queryReleases 查询某个仓库的发行列表。日志只显示代理来源，避免记录登录信息。
func queryReleases(repo string, settings NetworkSettings, reporter Reporter) (string, string, *httpFailure) {
	api := releasesAPI(repo)
	proxy := detectProxy(settings)
	via := ""
	if proxy != nil {
		via = proxy.Source
	}
	network := via
	if network == "" {
		network = "直连"
	}
	reporter.say("网络：" + network)
	reporter.say("查询 " + repo + " 的 GitHub Releases…")

	read := func(chosen *detectedProxy) (string, *httpFailure) {
		client, err := buildClient(chosen)
		if err != nil {
			return "", &httpFailure{message: err.Error()}
		}
		return getText(client, api)
	}

	body, failure := read(proxy)
	if failure != nil && retryDirect(settings, proxy) {
		reason := "代理请求失败"
		if failure.rateLimited {
			reason = "代理被限流"
		}
		reporter.say(reason + "，改用直连重试…")
		via = "直连（" + reason + "）"
		body, failure = read(nil)
	}
	return body, via, failure
}

// Check 检查更新。**网络失败不算错误**：原因放进 UpdateCheck.Error，可用性为 false。
func Check(current string, settings NetworkSettings, reporter Reporter) UpdateCheck {
	settings = settings.Normalized()
	reporter.say("开始检查更新（当前版本 " + current + "）")

	body, via, failure := queryReleases(Repo, settings, reporter)
	if failure != nil {
		reporter.say("查询失败：" + failure.message)
		return failedCheck(current, via, failure.message)
	}
	return parseAndPick(current, body, via, settings, reporter)
}

// parseAndPick 解析响应并挑出版本。
func parseAndPick(current, body, via string, settings NetworkSettings, reporter Reporter) UpdateCheck {
	var parsed []ghRelease
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		reporter.say(fmt.Sprintf("返回内容解析失败：%v", err))
		return failedCheck(current, via, fmt.Sprintf("GitHub 返回的内容解析失败：%v", err))
	}

	total := len(parsed)
	candidates := make([]ReleaseInfo, 0, total)
	for _, release := range parsed {
		if release.Draft {
			continue
		}
		candidates = append(candidates, toRelease(release))
	}
	latest := PickLatest(candidates, settings.ReceivePrereleaseUpdates)

	scope := "不含预发行"
	if settings.ReceivePrereleaseUpdates {
		scope = "含预发行"
	}
	reporter.say(fmt.Sprintf("读到 %d 个发行版本（%s）", total, scope))

	available := latest != nil && IsNewer(latest.Version, current)

	switch {
	case latest != nil && available:
		pre := ""
		if latest.Prerelease {
			pre = "预发行，"
		}
		reporter.say(fmt.Sprintf("发现新版本 %s（%s%s）", latest.Version, pre, leadingDate(latest.PublishedAt)))
		if asset := latest.PlatformAsset(); asset != nil {
			reporter.say(fmt.Sprintf("可下载：%s（%s）", asset.Name, humanSize(asset.Size)))
		} else {
			reporter.say("该发行版没有适用于 Windows 的包")
		}
	case latest != nil:
		reporter.say(fmt.Sprintf("当前已是最新版本（仓库最新为 %s）", latest.Version))
	default:
		reporter.say("未找到任何可用的发行版本")
	}

	return UpdateCheck{
		Current:   current,
		Latest:    latest,
		Available: available,
		Via:       via,
	}
}

// leadingDate 取 ISO 时间戳的日期部分（`2026-01-02T…` -> `2026-01-02`）。
func leadingDate(stamp string) string {
	if len(stamp) < 10 {
		return ""
	}
	return stamp[:10]
}

// UserAgent 返回请求用的 User-Agent（GitHub API 要求带）。
func UserAgent() string {
	return "MCMiyin-Launcher/" + version.Current() + " (+https://github.com/" + Repo + ")"
}

// githubURLs 返回 GitHub 的两条官方路径（浏览器直链 + 附件 API）。
//
// 两者用同一份摘要，所以只有下载地址确实属于该仓库、且摘要存在时才接受 API 入口。
func githubURLs(asset ReleaseAsset) []string {
	urls := []string{asset.DownloadURL}
	if asset.SHA256 == "" {
		return urls
	}
	tail, ok := strings.CutPrefix(asset.APIURL, "https://api.github.com/repos/")
	if !ok {
		return urls
	}
	repo, id, ok := strings.Cut(tail, "/releases/assets/")
	if !ok {
		return urls
	}
	number, err := strconv.ParseUint(id, 10, 64)
	if err != nil || number == 0 {
		return urls
	}
	if !strings.HasPrefix(asset.DownloadURL, "https://github.com/"+repo+"/releases/download/") {
		return urls
	}
	return append(urls, asset.APIURL)
}

// AssetURLs 把资产展开成竞速用的候选地址。
//
// 第三方镜像必须有来自 GitHub 的摘要可供校验才用 —— 没摘要就没法判断镜像给的是不是
// 被换过的包，宁可不加速。
func AssetURLs(asset ReleaseAsset, settings NetworkSettings) []string {
	urls := githubURLs(asset)
	if settings.UseMirrors && asset.SHA256 != "" && IsGitHubURL(asset.DownloadURL) {
		mirrors := BuildMirrorURLs(asset.DownloadURL, nil)
		urls = append(urls, mirrors[1:]...)
	}
	return urls
}

// Download 下载更新包到指定路径，返回实际使用的地址与字节数。
func Download(asset ReleaseAsset, settings NetworkSettings, dest string, reporter Reporter) (DownloadOutcome, error) {
	settings = settings.Normalized()
	reporter.say(fmt.Sprintf("开始下载 %s（%s）", asset.Name, humanSize(asset.Size)))

	proxy := detectProxy(settings)
	client, err := buildClient(proxy)
	if err != nil {
		return DownloadOutcome{}, err
	}

	urls := AssetURLs(asset, settings)
	expected := asset.SHA256
	if expected != "" {
		reporter.say(fmt.Sprintf("下载并校验 SHA-256，使用最先通过校验的文件（%d 个地址）", len(urls)))
	} else {
		reporter.say("未提供摘要，仅使用 GitHub 原始下载地址")
	}

	outcome, err := raceDownload(client, urls, dest, reporter, expected)
	if err != nil && retryDirect(settings, proxy) {
		reporter.say("代理下载失败，尝试直连 GitHub…")
		direct, clientErr := buildClient(nil)
		if clientErr != nil {
			return DownloadOutcome{}, clientErr
		}
		outcome, err = raceDownload(direct, githubURLs(asset), dest, reporter, expected)
	}
	if err != nil {
		return DownloadOutcome{}, err
	}

	reporter.say(fmt.Sprintf("下载完成：%s，来自 %s", humanSize(outcome.Bytes), shortSource(outcome.URL)))
	if expected != "" {
		reporter.say("SHA-256 校验通过")
	}
	return outcome, nil
}

// shortSource 把下载地址说短一点（镜像前缀很长，刷屏）。
func shortSource(rawURL string) string {
	if strings.HasPrefix(rawURL, "https://api.github.com/") {
		return "GitHub 附件 API"
	}
	prefix, _, found := strings.Cut(rawURL, "/https://")
	if found && prefix != "" {
		return strings.TrimRight(prefix, "/") + "（镜像）"
	}
	return "GitHub 直连"
}

// httpFailure 是 HTTP 失败的原因。
type httpFailure struct {
	message string
	// rateLimited 表示 403 / 429：多半是**额度或限流**，换条线路（比如直连）往往就好了。
	rateLimited bool
}

// Error 让 httpFailure 满足 error。
func (f *httpFailure) Error() string {
	return f.message
}

// getText 是查询 API 用的简单 GET（不竞速：镜像基本不代理 api.github.com）。
func getText(client *http.Client, rawURL string) (string, *httpFailure) {
	ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
	defer cancel()

	request, err := newRequest(ctx, rawURL, "application/vnd.github+json")
	if err != nil {
		return "", &httpFailure{message: "请求失败：" + err.Error()}
	}
	response, err := client.Do(request)
	if err != nil {
		return "", &httpFailure{message: "请求失败：" + err.Error()}
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		// 把 GitHub 给的原话带出来 —— 它会明说是不是限流、限的是哪个 IP，
		// 笼统来一句"失败了"根本没法排查。
		remaining := response.Header.Get("X-RateLimit-Remaining")
		if remaining == "" {
			remaining = "-"
		}
		body, _ := io.ReadAll(response.Body)
		reason := githubErrorMessage(body)
		rateLimited := response.StatusCode == http.StatusForbidden ||
			response.StatusCode == http.StatusTooManyRequests
		message := fmt.Sprintf("HTTP %s %s", statusText(response.StatusCode), reason)
		if rateLimited {
			message = fmt.Sprintf("HTTP %s %s（剩余额度 %s）", statusText(response.StatusCode), reason, remaining)
		}
		return "", &httpFailure{message: message, rateLimited: rateLimited}
	}

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", &httpFailure{message: "读取响应失败：" + err.Error()}
	}
	return string(body), nil
}

// githubErrorMessage 优先取 GitHub 的 `message` 字段，否则截一段原话。
func githubErrorMessage(body []byte) string {
	var payload struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil && payload.Message != "" {
		return payload.Message
	}
	runes := []rune(string(body))
	if len(runes) > 200 {
		runes = runes[:200]
	}
	return string(runes)
}

// 编译期确认 httpFailure 满足 error（也给调用方一个明确的错误类型）。
var _ error = (*httpFailure)(nil)
