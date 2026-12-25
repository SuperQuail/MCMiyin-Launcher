package content

import (
	"context"
	"strings"
)

// 内容来源的国内镜像（对齐 HMCL HMCLDownloadProvider 的 SimpleRule 表）：
// mcmod-info-mirror（https://github.com/mcmod-info-mirror/mcim-rust-api）给
// Modrinth 与 CurseForge 的接口与 CDN 提供国内加速。
const (
	// modrinthMirrorBase 是 Modrinth 接口的镜像根地址。
	//
	// 官方 https://api.modrinth.com 在镜像下是 <mirror>/modrinth，而官方根地址带
	// 版本前缀（/v2），因此镜像根地址也带上该前缀。
	modrinthMirrorBase = "https://mod.mcimirror.top/modrinth/v2"
	// curseForgeMirrorBase 是 CurseForge 接口的镜像根地址（官方根地址带 /v1）。
	curseForgeMirrorBase = "https://mod.mcimirror.top/curseforge/v1"
	// modContentMirrorHost 是内容 CDN（Modrinth CDN 与 Forge CDN）的镜像主机。
	modContentMirrorHost = "https://mod.mcimirror.top"
)

// mirrorRules 把官方地址改写成镜像地址的前缀表（顺序与 HMCL 一致）。
//
// 表里带结尾斜杠或明确路径，避免 api.modrinth.com 这类前缀匹配到同名的其它域名。
var mirrorRules = []struct {
	official string
	mirror   string
}{
	// 官方根地址与镜像根地址都带版本前缀（/v2 与 /v1），因此这里按「官方根地址」到
	// 「镜像根地址」整体替换，路径尾部（"/search" 等）保持一致。
	{"https://api.modrinth.com/v2", modrinthMirrorBase},
	{"https://api.curseforge.com/v1", curseForgeMirrorBase},
	{"https://cdn.modrinth.com", modContentMirrorHost},
	{"https://edge.forgecdn.net", modContentMirrorHost},
}

// MirrorURL 把官方内容地址改写成国内镜像地址；没有匹配时原样返回。
//
// 按 HMCL 的 SimpleRule 表只替换前缀（scheme + host，含版本路径），其余路径保持不变。
func MirrorURL(original string) string {
	trimmed := strings.TrimSpace(original)
	if trimmed == "" {
		return original
	}
	// 已经指向某台镜像主机时不再改写（避免把镜像地址再套一层）。
	for _, rule := range mirrorRules {
		if strings.HasPrefix(trimmed, rule.mirror) {
			return original
		}
	}
	for _, rule := range mirrorRules {
		if strings.HasPrefix(trimmed, rule.official) {
			return rule.mirror + trimmed[len(rule.official):]
		}
	}
	return original
}

// candidateURLs 返回一次请求的候选地址：开启镜像时先镜像后官方，否则只有官方。
//
// 官方地址就是 rawURL；不是可镜像的地址（例如本地 httptest 服务）时只返回原地址。
func (c *Client) candidateURLs(rawURL string) []string {
	if !c.useMirrors {
		return []string{rawURL}
	}
	mirrored := MirrorURL(rawURL)
	if mirrored == rawURL {
		return []string{rawURL}
	}
	return []string{mirrored, rawURL}
}

// doJSONWithFallback 用候选地址依次请求，全部失败时返回拥有的第一个错误。
//
// 对齐 HMCL 的「候选源逐个尝试」：网络错误、非 2xx 都会换下一个候选；最后一个候选
// 失败时返回它的错误（方便定位）；只有全部失败才算失败。
func (c *Client) doJSONCandidates(ctx context.Context, rawURL string, headers map[string]string, out any) error {
	candidates := c.candidateURLs(rawURL)
	var firstErr error
	for i, endpoint := range candidates {
		err := c.doJSON(ctx, endpoint, headers, out)
		if err == nil {
			return nil
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if firstErr == nil {
			firstErr = err
		}
		// 最后一个候选也失败：把它的错误返回（带的是官方地址，便于定位）。
		if i == len(candidates)-1 {
			return err
		}
	}
	return firstErr
}

// doJSONBodyCandidates 用候选地址依次发 POST 请求，全部失败时返回最后一个错误。
//
// 与 doJSONCandidates 一样「先镜像后官方」：镜像不可用时回退官方接口。
func (c *Client) doJSONBodyCandidates(ctx context.Context, rawURL string, headers map[string]string, body any, out any) error {
	candidates := c.candidateURLs(rawURL)
	var firstErr error
	for i, endpoint := range candidates {
		err := c.doJSONBody(ctx, endpoint, headers, body, out)
		if err == nil {
			return nil
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if firstErr == nil {
			firstErr = err
		}
		if i == len(candidates)-1 {
			return err
		}
	}
	return firstErr
}
