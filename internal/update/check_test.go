package update

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// release 造一个只填了版本与预发行标记的发行。
func release(version string, prerelease bool) ReleaseInfo {
	return ReleaseInfo{
		Version:    version,
		Tag:        "v" + version,
		Prerelease: prerelease,
	}
}

// asset 造一个指向示例域名的资产。
func asset(name string, size int64) ReleaseAsset {
	return ReleaseAsset{Name: name, Size: size, DownloadURL: "https://example.invalid/" + name}
}

// 对应 check.rs 的 reports_the_actual_source。
func TestShortSourceReportsTheActualSource(t *testing.T) {
	cases := map[string]string{
		"https://github.com/o/r":                             "GitHub 直连",
		"https://mirror.example/https://github.com/o/r":      "https://mirror.example（镜像）",
		"https://api.github.com/repos/o/r/releases/assets/1": "GitHub 附件 API",
	}
	for rawURL, want := range cases {
		if got := shortSource(rawURL); got != want {
			t.Errorf("shortSource(%q) = %q，期望 %q", rawURL, got, want)
		}
	}
}

// 对应 check.rs 的 updater_and_distribution_links_use_the_same_repository。
func TestReleasesAPIPointsAtThisRepository(t *testing.T) {
	want := "https://api.github.com/repos/SuperQuail/MCMiyin-Launcher/releases?per_page=30"
	if got := releasesAPI(Repo); got != want {
		t.Errorf("releasesAPI(Repo) = %q，期望 %q", got, want)
	}
	if Repo != "SuperQuail/MCMiyin-Launcher" {
		t.Errorf("Repo = %q", Repo)
	}
	// User-Agent 里也带仓库地址
	if ua := UserAgent(); !strings.Contains(ua, "MCMiyin-Launcher/") || !strings.Contains(ua, "https://github.com/SuperQuail/MCMiyin-Launcher") {
		t.Errorf("UserAgent = %q", ua)
	}
}

// 对应 check.rs 的 stable_update_notice_ignores_drafts_and_previews。
func TestStableUpdateIgnoresDraftsAndPreviews(t *testing.T) {
	body := `[
		{"tag_name":"v2.1.0","draft":true},
		{"tag_name":"v2.0.2a1","prerelease":true},
		{"tag_name":"v2.0.1","body":"战役库更新","assets":[
			{"name":"miyin-cli-2.0.1-win64.zip"},
			{"name":"MCMiyin-Launcher-2.0.1-win64.zip","size":1000}
		]},
		{"tag_name":"v2.0.0"}
	]`
	check := func(current string) UpdateCheck {
		return parseAndPick(current, body, "", DefaultNetworkSettings(), Reporter{})
	}

	from20 := check("2.0.0")
	if !from20.Available {
		t.Fatalf("2.0.0 应当能看到 2.0.1：%+v", from20)
	}
	if from20.Latest == nil {
		t.Fatal("应当挑到最新发行")
	}
	if from20.Latest.Version != "2.0.1" {
		t.Errorf("最新版本 = %q", from20.Latest.Version)
	}
	if from20.Latest.Notes != "战役库更新" {
		t.Errorf("更新说明 = %q", from20.Latest.Notes)
	}
	picked := from20.Latest.PlatformAsset()
	if picked == nil || picked.Name != "MCMiyin-Launcher-2.0.1-win64.zip" {
		t.Errorf("挑中的资产 = %+v", picked)
	}
	if from20.Error != "" {
		t.Errorf("Error = %q", from20.Error)
	}
	if check("2.0.1").Available {
		t.Error("已经是最新版本时不该提示更新")
	}
	// 草稿 2.1.0 不算数
	if check("2.1.0").Available {
		t.Error("草稿不该被当成新版本")
	}
}

// 对应 check.rs 的 picks_the_highest_version_not_the_first。
func TestPickLatestPicksHighestVersionNotFirst(t *testing.T) {
	// GitHub 按创建时间排序，补发的旧版本会排在前面
	list := []ReleaseInfo{release("0.1.0", false), release("0.3.0", false), release("0.2.0", false)}
	picked := PickLatest(list, true)
	if picked == nil || picked.Version != "0.3.0" {
		t.Fatalf("挑中的版本 = %+v", picked)
	}
}

// 对应 check.rs 的 prereleases_can_be_filtered_out。
func TestPickLatestCanFilterPrereleases(t *testing.T) {
	list := []ReleaseInfo{release("0.2.0-alpha.1", true), release("0.1.0", false)}
	if picked := PickLatest(list, false); picked == nil || picked.Version != "0.1.0" {
		t.Errorf("不收预发行时应当挑 0.1.0，得到 %+v", picked)
	}
	if picked := PickLatest(list, true); picked == nil || picked.Version != "0.2.0-alpha.1" {
		t.Errorf("收预发行时应当挑 0.2.0-alpha.1，得到 %+v", picked)
	}
}

// 草稿始终被滤掉（不管收不收预发行）。
func TestPickLatestAlwaysSkipsDrafts(t *testing.T) {
	draft := release("9.9.9", false)
	draft.Draft = true
	list := []ReleaseInfo{draft, release("0.1.0", false)}
	for _, include := range []bool{false, true} {
		picked := PickLatest(list, include)
		if picked == nil || picked.Version != "0.1.0" {
			t.Errorf("includePrerelease=%v 时挑中的版本 = %+v", include, picked)
		}
	}
}

// 对应 check.rs 的 skips_tags_that_cannot_be_parsed。
func TestPickLatestSkipsUnparsableTags(t *testing.T) {
	list := []ReleaseInfo{release("nightly", false), release("0.1.0", false)}
	if picked := PickLatest(list, true); picked == nil || picked.Version != "0.1.0" {
		t.Errorf("挑中的版本 = %+v", picked)
	}
}

// 对应 check.rs 的 none_when_nothing_usable。
func TestPickLatestReturnsNilWhenNothingUsable(t *testing.T) {
	if picked := PickLatest([]ReleaseInfo{release("nightly", false)}, true); picked != nil {
		t.Errorf("没有可用版本时应当是 nil，得到 %+v", picked)
	}
	if picked := PickLatest(nil, true); picked != nil {
		t.Errorf("空列表应当是 nil，得到 %+v", picked)
	}
}

// PickLatest 返回的是副本：调用方改它不该改到传进来的列表。
func TestPickLatestReturnsACopy(t *testing.T) {
	list := []ReleaseInfo{release("0.2.0", false)}
	picked := PickLatest(list, false)
	if picked == nil {
		t.Fatal("应当挑到 0.2.0")
	}
	picked.Version = "9.9.9"
	if list[0].Version != "0.2.0" {
		t.Errorf("传进来的列表被改动了：%+v", list[0])
	}
}

// 对应 check.rs 的 prefers_the_win64_asset。
func TestPlatformAssetPrefersWin64(t *testing.T) {
	info := release("0.2.0", false)
	info.Assets = []ReleaseAsset{asset("source.zip", 1), asset("MCMiyin-Launcher-0.2.0-win64.zip", 2)}
	picked := info.PlatformAsset()
	if picked == nil || picked.Name != "MCMiyin-Launcher-0.2.0-win64.zip" {
		t.Errorf("挑中的资产 = %+v", picked)
	}
}

// 只以 .zip 结尾（没写 -win64）时退回任意非 CLI 的 zip。
func TestPlatformAssetFallsBackToAnyZip(t *testing.T) {
	info := release("0.2.0", false)
	info.Assets = []ReleaseAsset{asset("notes.txt", 1), asset("MCMiyin-Launcher-0.2.0.zip", 2)}
	picked := info.PlatformAsset()
	if picked == nil || picked.Name != "MCMiyin-Launcher-0.2.0.zip" {
		t.Errorf("挑中的资产 = %+v", picked)
	}
	if (ReleaseInfo{Version: "0.2.0"}).PlatformAsset() != nil {
		t.Error("没有资产时应当返回 nil")
	}
}

// 对应 check.rs 的 the_cli_attachment_is_never_chosen。
func TestCLIAttachmentIsNeverChosen(t *testing.T) {
	// HSCL a9 的同类缺陷：CLI 附件也以 -win64.zip 结尾，排在前面时会被当作更新包下载，
	// 解包后用 CLI 顶替启动器会导致程序无法启动。
	info := release("0.1.0a10", true)
	info.Assets = []ReleaseAsset{
		asset("MCMiyin-Launcher-0.1.0a10-cli-win64.zip", 1),
		asset("MCMiyin-Launcher-0.1.0a10-win64.zip", 2),
	}
	picked := info.PlatformAsset()
	if picked == nil || picked.Name != "MCMiyin-Launcher-0.1.0a10-win64.zip" {
		t.Fatalf("CLI 排在前面时也不许选它，挑中的是 %+v", picked)
	}

	// 只有 CLI 时宁可不更新，也不以它顶替启动器
	onlyCLI := release("0.1.0a10", true)
	onlyCLI.Assets = []ReleaseAsset{asset("MCMiyin-Launcher-0.1.0a10-cli-win64.zip", 1)}
	if onlyCLI.PlatformAsset() != nil {
		t.Error("宁可不更新也不能装 CLI")
	}
}

// 对应 check.rs 的 digest_needs_the_sha256_prefix_and_64_hex。
func TestParseDigestNeedsSha256PrefixAnd64Hex(t *testing.T) {
	hex := strings.Repeat("a", 64)
	if got := parseDigest("sha256:" + hex); got != hex {
		t.Errorf("parseDigest = %q", got)
	}
	if got := parseDigest("sha256:" + strings.Repeat("A", 64)); got != hex {
		t.Errorf("大写摘要应当转成小写：%q", got)
	}
	if got := parseDigest("md5:abc"); got != "" {
		t.Errorf("parseDigest(md5:abc) = %q", got)
	}
	if got := parseDigest("sha256:short"); got != "" {
		t.Errorf("parseDigest(sha256:short) = %q", got)
	}
	if got := parseDigest("sha256:" + strings.Repeat("z", 64)); got != "" {
		t.Errorf("非十六进制不该收：%q", got)
	}
	if got := parseDigest(""); got != "" {
		t.Errorf("parseDigest(空) = %q", got)
	}
}

// 对应 check.rs 的 asset_api_is_for_the_same_repo_and_verified_content_only。
func TestGitHubURLsUseAPIOnlyForSameRepoAndVerifiedContent(t *testing.T) {
	file := asset("test.zip", 1)
	file.DownloadURL = "https://github.com/o/r/releases/download/v1/test.zip"
	file.APIURL = "https://api.github.com/repos/o/r/releases/assets/32"
	if got := len(githubURLs(file)); got != 1 {
		t.Errorf("没有摘要时只能用直链，得到 %d 个候选", got)
	}

	file.SHA256 = strings.Repeat("a", 64)
	if got := len(githubURLs(file)); got != 2 {
		t.Errorf("有摘要时应当加上 API 入口，得到 %d 个候选", got)
	}

	file.APIURL = "https://api.github.com/repos/o/other/releases/assets/32"
	if got := len(githubURLs(file)); got != 1 {
		t.Errorf("别的仓库的附件不该用，得到 %d 个候选", got)
	}

	file.APIURL = "https://example.invalid/repos/o/r/releases/assets/32"
	if got := len(githubURLs(file)); got != 1 {
		t.Errorf("不是 api.github.com 的地址不该用，得到 %d 个候选", got)
	}
}

// 对应 check.rs 的 mirrors_are_only_used_when_enabled。
func TestMirrorsAreOnlyUsedWhenEnabled(t *testing.T) {
	withDigest := ReleaseAsset{
		Name:        "a.zip",
		Size:        1,
		DownloadURL: "https://github.com/o/r/releases/download/v1/a.zip",
		SHA256:      strings.Repeat("a", 64),
	}

	on := NetworkSettings{UseMirrors: true}
	if got := len(AssetURLs(withDigest, on)); got <= 1 {
		t.Errorf("开了镜像应当展开成多个候选，得到 %d 个", got)
	}

	off := NetworkSettings{UseMirrors: false}
	urls := AssetURLs(withDigest, off)
	if len(urls) != 1 || urls[0] != withDigest.DownloadURL {
		t.Errorf("关了镜像就只用直链，得到 %v", urls)
	}

	noDigest := withDigest
	noDigest.SHA256 = ""
	if urls := AssetURLs(noDigest, on); len(urls) != 1 || urls[0] != noDigest.DownloadURL {
		t.Errorf("没有摘要时第三方镜像一律不用，得到 %v", urls)
	}

	notGitHub := withDigest
	notGitHub.DownloadURL = "https://example.invalid/a.zip"
	if urls := AssetURLs(notGitHub, on); len(urls) != 1 || urls[0] != notGitHub.DownloadURL {
		t.Errorf("非 GitHub 地址不该走镜像，得到 %v", urls)
	}
}

// withReleasesAPI 把 Check 指到测试服务器上（用完恢复）。
func withReleasesAPI(t *testing.T, base string) {
	t.Helper()
	previous := releasesAPIBase
	releasesAPIBase = base
	t.Cleanup(func() { releasesAPIBase = previous })
}

// releasesServer 起一个只会回发行列表的假 GitHub。
func releasesServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/"+Repo+"/releases" {
			t.Errorf("请求路径 = %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if got := r.URL.Query().Get("per_page"); got != "30" {
			t.Errorf("per_page = %q", got)
		}
		if agent := r.Header.Get("User-Agent"); !strings.Contains(agent, "MCMiyin-Launcher/") {
			t.Errorf("User-Agent = %q", agent)
		}
		if accept := r.Header.Get("Accept"); accept != "application/vnd.github+json" {
			t.Errorf("Accept = %q", accept)
		}
		if status != http.StatusOK {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(status)
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server
}

var releaseListBody = `[
	{"tag_name":"v0.3.0-alpha.1","prerelease":true,"published_at":"2026-03-01T10:00:00Z",
	 "html_url":"https://github.com/SuperQuail/MCMiyin-Launcher/releases/tag/v0.3.0-alpha.1"},
	{"tag_name":"v0.2.0","body":"修复若干问题","published_at":"2026-02-01T10:00:00Z",
	 "html_url":"https://github.com/SuperQuail/MCMiyin-Launcher/releases/tag/v0.2.0",
	 "assets":[{"name":"MCMiyin-Launcher-0.2.0-win64.zip","size":2048,
	   "browser_download_url":"https://github.com/SuperQuail/MCMiyin-Launcher/releases/download/v0.2.0/MCMiyin-Launcher-0.2.0-win64.zip",
	   "url":"https://api.github.com/repos/SuperQuail/MCMiyin-Launcher/releases/assets/7",
	   "digest":"sha256:` + strings.Repeat("b", 64) + `"}]}
]`

func TestCheckPicksTheLatestStableRelease(t *testing.T) {
	server := releasesServer(t, http.StatusOK, releaseListBody)
	withReleasesAPI(t, server.URL)

	var logs []string
	result := Check("0.1.0", NetworkSettings{ProxyMode: "off"}, Reporter{Log: func(line string) {
		logs = append(logs, line)
	}})

	if result.Error != "" {
		t.Fatalf("不该报错：%s", result.Error)
	}
	if !result.Available {
		t.Fatalf("0.2.0 应当算更新：%+v", result)
	}
	if result.Current != "0.1.0" {
		t.Errorf("Current = %q", result.Current)
	}
	if result.Latest == nil || result.Latest.Version != "0.2.0" {
		t.Fatalf("默认只收正式版，应当挑到 0.2.0，得到 %+v", result.Latest)
	}
	if result.Latest.Tag != "v0.2.0" {
		t.Errorf("Tag = %q", result.Latest.Tag)
	}
	if result.Latest.Notes != "修复若干问题" {
		t.Errorf("Notes = %q", result.Latest.Notes)
	}
	if result.Via != "" {
		t.Errorf("直连时 Via 应当是空串，得到 %q", result.Via)
	}

	picked := result.Latest.PlatformAsset()
	if picked == nil {
		t.Fatal("应当挑到一个 Windows 包")
	}
	if picked.Size != 2048 {
		t.Errorf("Size = %d", picked.Size)
	}
	if picked.SHA256 != strings.Repeat("b", 64) {
		t.Errorf("SHA256 = %q", picked.SHA256)
	}
	if picked.APIURL != "https://api.github.com/repos/SuperQuail/MCMiyin-Launcher/releases/assets/7" {
		t.Errorf("APIURL = %q", picked.APIURL)
	}

	joined := strings.Join(logs, "\n")
	for _, want := range []string{"开始检查更新（当前版本 0.1.0）", "网络：直连", "读到 2 个发行版本（不含预发行）", "发现新版本 0.2.0"} {
		if !strings.Contains(joined, want) {
			t.Errorf("日志缺少 %q：\n%s", want, joined)
		}
	}
}

func TestCheckCanBeToldToAcceptPrereleases(t *testing.T) {
	server := releasesServer(t, http.StatusOK, releaseListBody)
	withReleasesAPI(t, server.URL)

	settings := DefaultNetworkSettings()
	settings.ProxyMode = "off"
	settings.ReceivePrereleaseUpdates = true
	result := Check("0.2.0", settings, Reporter{})

	if !result.Available {
		t.Fatalf("开了预发行就应当看到 0.3.0-alpha.1：%+v", result)
	}
	if result.Latest == nil || result.Latest.Version != "0.3.0-alpha.1" || !result.Latest.Prerelease {
		t.Fatalf("Latest = %+v", result.Latest)
	}
}

func TestCheckSaysUpToDate(t *testing.T) {
	server := releasesServer(t, http.StatusOK, releaseListBody)
	withReleasesAPI(t, server.URL)

	var logs []string
	result := Check("0.2.0", NetworkSettings{ProxyMode: "off", UseMirrors: true}, Reporter{Log: func(line string) {
		logs = append(logs, line)
	}})
	if result.Available {
		t.Error("已经是最新版本时不该提示更新")
	}
	if result.Latest == nil || result.Latest.Version != "0.2.0" {
		t.Errorf("Latest = %+v", result.Latest)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "当前已是最新版本（仓库最新为 0.2.0）") {
		t.Errorf("日志 = %v", logs)
	}
}

func TestCheckReportsParseFailuresInsteadOfPanicking(t *testing.T) {
	server := releasesServer(t, http.StatusOK, "<html>这不是 JSON</html>")
	withReleasesAPI(t, server.URL)

	result := Check("0.1.0", NetworkSettings{ProxyMode: "off"}, Reporter{})
	if result.Error == "" {
		t.Fatal("解析失败要放进 Error")
	}
	if !strings.Contains(result.Error, "解析失败") {
		t.Errorf("Error = %q", result.Error)
	}
	if result.Available {
		t.Error("解析失败时 Available 必须是 false")
	}
	if result.Latest != nil {
		t.Errorf("Latest = %+v", result.Latest)
	}
}

func TestCheckReportsNetworkFailuresInsteadOfPanicking(t *testing.T) {
	// 端口 1 上不会有人监听：连接直接失败
	withReleasesAPI(t, "http://127.0.0.1:1")

	var logs []string
	result := Check("0.1.0", NetworkSettings{ProxyMode: "off"}, Reporter{Log: func(line string) {
		logs = append(logs, line)
	}})
	if result.Error == "" {
		t.Fatal("网络失败要放进 Error")
	}
	if result.Available || result.Latest != nil {
		t.Errorf("网络失败时不该有版本：%+v", result)
	}
	if result.Current != "0.1.0" {
		t.Errorf("Current = %q", result.Current)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "查询失败：") {
		t.Errorf("日志 = %v", logs)
	}
}

// 自动模式下代理不可用时改用直连重试，并把 Via 如实写为「直连（代理请求失败）」。
func TestCheckFallsBackToDirectWhenTheProxyFails(t *testing.T) {
	server := releasesServer(t, http.StatusOK, releaseListBody)
	withReleasesAPI(t, server.URL)

	// 先占一个端口再关掉，保证没人监听
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	deadProxy := "http://" + listener.Addr().String()
	listener.Close()

	clearProxyEnvironment(t)
	t.Setenv("HTTPS_PROXY", deadProxy)

	var logs []string
	result := Check("0.1.0", NetworkSettings{ProxyMode: "auto", UseMirrors: true}, Reporter{Log: func(line string) {
		logs = append(logs, line)
	}})

	if result.Error != "" {
		t.Fatalf("改直连之后应当能查到：%s", result.Error)
	}
	if !result.Available || result.Latest == nil {
		t.Fatalf("应当看到新版本：%+v", result)
	}
	if result.Via != "直连（代理请求失败）" {
		t.Errorf("Via = %q", result.Via)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "网络：环境变量") {
		t.Errorf("日志应当如实写走的是哪个代理：\n%s", joined)
	}
	if !strings.Contains(joined, "代理请求失败，改用直连重试…") {
		t.Errorf("日志应当写明改了直连：\n%s", joined)
	}
}

// 手动代理失败时不改为直连。
func TestCheckKeepsManualProxyFailure(t *testing.T) {
	server := releasesServer(t, http.StatusOK, releaseListBody)
	withReleasesAPI(t, server.URL)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	deadProxy := listener.Addr().String()
	listener.Close()

	settings := DefaultNetworkSettings()
	settings.ProxyMode = "manual"
	settings.ProxyURL = deadProxy
	result := Check("0.1.0", settings, Reporter{})
	if result.Error == "" {
		t.Fatal("手动代理失败就该把原因报出来")
	}
	if result.Via != "手动设置" {
		t.Errorf("Via = %q", result.Via)
	}
}

func TestCheckReportsRateLimitDetails(t *testing.T) {
	server := releasesServer(t, http.StatusForbidden, `{"message":"API rate limit exceeded for 1.2.3.4"}`)
	withReleasesAPI(t, server.URL)

	result := Check("0.1.0", NetworkSettings{ProxyMode: "off"}, Reporter{})
	for _, want := range []string{"HTTP 403", "API rate limit exceeded", "剩余额度 0"} {
		if !strings.Contains(result.Error, want) {
			t.Errorf("错误信息缺少 %q：%s", want, result.Error)
		}
	}
	if result.Available {
		t.Error("被限流时 Available 必须是 false")
	}
}

// 代理被限流时，改直连重试的说明应为「代理被限流」。
func TestCheckFallsBackToDirectWhenRateLimited(t *testing.T) {
	server := releasesServer(t, http.StatusTooManyRequests, `{"message":"API rate limit exceeded"}`)
	withReleasesAPI(t, server.URL)

	// 一个"只会回 429"的假代理：HTTP 代理收到的是绝对地址的 GET，直接按限流打发
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"API rate limit exceeded"}`)
	}))
	defer proxy.Close()

	clearProxyEnvironment(t)
	t.Setenv("HTTPS_PROXY", proxy.URL)

	var logs []string
	result := Check("0.1.0", NetworkSettings{ProxyMode: "auto"}, Reporter{Log: func(line string) {
		logs = append(logs, line)
	}})
	if result.Via != "直连（代理被限流）" {
		t.Errorf("Via = %q", result.Via)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "代理被限流，改用直连重试…") {
		t.Errorf("日志 = %v", logs)
	}
	if !strings.Contains(result.Error, "HTTP 429") {
		t.Errorf("Error = %q", result.Error)
	}
}

// 对应 Rust 里 `NetworkSettings::default()` 的语义：默认只收正式版。
func TestCheckDefaultSettingsIgnorePrereleases(t *testing.T) {
	server := releasesServer(t, http.StatusOK, releaseListBody)
	withReleasesAPI(t, server.URL)

	settings := DefaultNetworkSettings()
	settings.ProxyMode = "off" // 避免本机代理影响该测试
	result := Check("0.1.0", settings, Reporter{})
	if result.Latest == nil || result.Latest.Version != "0.2.0" {
		t.Fatalf("默认设置下应当挑 0.2.0，得到 %+v", result.Latest)
	}
}

// Download 的日志与选路：有摘要时多地址竞速，没摘要时只用直链。
func TestDownloadUsesMirrorsOnlyWhenEnabledAndVerifiable(t *testing.T) {
	payload := []byte("launcher-package-payload")
	digest := sha256Hex(payload)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	asset := ReleaseAsset{
		Name:        "MCMiyin-Launcher-0.2.0-win64.zip",
		Size:        int64(len(payload)),
		DownloadURL: server.URL + "/asset.zip",
		SHA256:      digest,
	}

	settings := DefaultNetworkSettings()
	settings.ProxyMode = "off"
	var logs []string
	destination := filepath.Join(t.TempDir(), "nested", "package.zip")
	outcome, err := Download(asset, settings, destination, Reporter{Log: func(line string) {
		logs = append(logs, line)
	}})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if outcome.URL != asset.DownloadURL {
		t.Errorf("下载地址 = %q", outcome.URL)
	}
	if outcome.Bytes != int64(len(payload)) {
		t.Errorf("字节数 = %d", outcome.Bytes)
	}
	written, err := os.ReadFile(destination)
	if err != nil {
		t.Fatalf("读下载结果: %v", err)
	}
	if string(written) != string(payload) {
		t.Errorf("下载内容 = %q", written)
	}

	joined := strings.Join(logs, "\n")
	for _, want := range []string{"开始下载 MCMiyin-Launcher-0.2.0-win64.zip", "下载并校验 SHA-256", "SHA-256 校验通过", "下载完成"} {
		if !strings.Contains(joined, want) {
			t.Errorf("日志缺少 %q：\n%s", want, joined)
		}
	}
}

func TestDownloadNeedsADownloadURL(t *testing.T) {
	asset := ReleaseAsset{Name: "a.zip", Size: 7}
	_, err := Download(asset, NetworkSettings{ProxyMode: "off"}, filepath.Join(t.TempDir(), "a.zip"), Reporter{})
	if err == nil {
		t.Fatal("没有下载地址时应当报错")
	}
	if !strings.Contains(err.Error(), "没有可用的下载地址") {
		t.Errorf("错误信息 = %v", err)
	}
}

func TestDownloadReportsMissingDigest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("payload"))
	}))
	defer server.Close()

	asset := ReleaseAsset{Name: "a.zip", Size: 7, DownloadURL: server.URL + "/a.zip"}
	settings := NetworkSettings{ProxyMode: "off", UseMirrors: true}

	var logs []string
	if _, err := Download(asset, settings, filepath.Join(t.TempDir(), "a.zip"), Reporter{Log: func(line string) {
		logs = append(logs, line)
	}}); err != nil {
		t.Fatalf("Download: %v", err)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "未提供摘要，仅使用 GitHub 原始下载地址") {
		t.Errorf("日志 = %s", joined)
	}
	if strings.Contains(joined, "SHA-256 校验通过") {
		t.Errorf("没有摘要时不该说校验通过：%s", joined)
	}
}

func TestDownloadAggregatesEveryFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer server.Close()

	asset := ReleaseAsset{Name: "a.zip", Size: 7, DownloadURL: server.URL + "/a.zip"}
	settings := NetworkSettings{ProxyMode: "off"}

	_, err := Download(asset, settings, filepath.Join(t.TempDir(), "a.zip"), Reporter{})
	if err == nil {
		t.Fatal("所有地址都失败时应当报错")
	}
	if !strings.Contains(err.Error(), "所有下载地址均失败：") {
		t.Errorf("错误信息 = %v", err)
	}
	if !strings.Contains(err.Error(), "HTTP 404 Not Found") {
		t.Errorf("错误信息要带上每个地址的失败原因：%v", err)
	}
}
