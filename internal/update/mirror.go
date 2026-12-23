package update

import "strings"

// GitHub 镜像列表与 URL 改写。
//
// 国内直连 github.com 下载 release 资产时常只有几十 KB/s 甚至超时，
// 因此下载时把原始 URL 展开成「直连 + 若干镜像」的候选列表并发竞速，
// 以最先成功者为准（见 raceDownload）。
//
// 镜像前缀是 reverse-proxy 形态：完整原始 URL 直接拼在前缀后面。
// 并非所有镜像都支持全部域名，竞速阶段失败的候选自然淘汰。

// DefaultMirrorPrefixes 是内置候选前缀（不含末尾 `/`）。空串表示 GitHub 直连。
//
// 顺序有讲究：直连排第一（海外用户直接命中），国内镜像按实测速度由快到慢排列。
// 与 HSCL 的 DEFAULT_MIRROR_PREFIXES 完全一致。
var DefaultMirrorPrefixes = []string{
	"",                        // 直连
	"https://gh.ddlc.top",     // ddlc
	"https://gh-proxy.com",    // gh-proxy
	"https://ghfast.top",      // ghfast
	"https://cors.isteed.cc",  // isteed
	"https://ghproxy.cc",      // ghproxy
	"https://github.akams.cn", // akams
}

// BuildMirrorURLs 把原始 GitHub URL 展开成竞速用的候选列表。
//
// prefixes 传 nil 用 DefaultMirrorPrefixes。
func BuildMirrorURLs(original string, prefixes []string) []string {
	if prefixes == nil {
		prefixes = DefaultMirrorPrefixes
	}
	urls := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		if prefix == "" {
			urls = append(urls, original)
			continue
		}
		urls = append(urls, strings.TrimRight(prefix, "/")+"/"+original)
	}
	return urls
}

// IsGitHubURL 判断该 URL 是否属于 GitHub（只有 GitHub 地址才值得走镜像）。
func IsGitHubURL(rawURL string) bool {
	lower := strings.ToLower(rawURL)
	return strings.HasPrefix(lower, "https://github.com/") ||
		strings.HasPrefix(lower, "https://objects.githubusercontent.com/") ||
		strings.HasPrefix(lower, "https://raw.githubusercontent.com/")
}
