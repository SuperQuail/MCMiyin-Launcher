package content

import (
	"context"
	"fmt"
	"strconv"
)

// CurseForge 指纹接口的固定参数。
const (
	// curseForgeFingerprintBatchSize 是单次指纹查询的指纹数量上限（与 HMCL 一样取 50）。
	curseForgeFingerprintBatchSize = 50
	// curseForgeIgnoredFingerprint 是 HMCL 明确忽略的一个已知错误指纹。
	curseForgeIgnoredFingerprint uint32 = 811513880
)

// curseForgeFingerprintResponse 是 POST /v1/fingerprints/432 的响应。
type curseForgeFingerprintResponse struct {
	Data struct {
		// ExactMatches 精确匹配到的文件（每条带完整的文件信息）。
		ExactMatches []struct {
			File curseForgeFile `json:"file"`
		} `json:"exactMatches"`
		// ExactFingerprints 命中的指纹列表（接口有时只回指纹不给文件）。
		ExactFingerprints []uint32 `json:"exactFingerprints"`
	} `json:"data"`
}

// fingerprintMatch 是一条指纹匹配结果：命中的远程版本与其所属项目。
type fingerprintMatch struct {
	// Version 命中的远程版本（由 CurseForge 的文件项转换而来）。
	Version Version
	// ProjectID 该文件所属的 CurseForge 项目 id（modId 的十进制串）。
	ProjectID string
}

// matchFingerprints 用一批指纹查 CurseForge，返回「请求指纹 → 命中结果」的映射。
//
// 对齐 HMCL CurseForgeRemoteAddonRepository.matchFingerprints：一次 POST
// /v1/fingerprints/432，请求体是 {"fingerprints":[...]}，单批最多 50 个指纹（超过
// 自动分批）。请求走候选地址（开启镜像时先镜像后官方），并带公共 API 密钥。
//
// 接口响应里 exactFingerprints 是「命中的指纹（升序）」，exactMatches 是「命中的
// 文件」，两者一一对应且顺序一致；因此按位置把请求指纹与命中的文件配对（没有
// exactFingerprints 时退化为按 exactMatches 的顺序与请求顺序配对）。
func (c *Client) matchFingerprints(ctx context.Context, fingerprints []uint32) (map[uint32]fingerprintMatch, error) {
	out := make(map[uint32]fingerprintMatch, len(fingerprints))
	if len(fingerprints) == 0 {
		return out, nil
	}

	endpoint := queryURL(baseURL(c.CurseForgeBase, curseForgeBase),
		"fingerprints/"+strconv.Itoa(curseForgeGameID), nil)
	headers := c.curseForgeHeaders()

	for start := 0; start < len(fingerprints); start += curseForgeFingerprintBatchSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := start + curseForgeFingerprintBatchSize
		if end > len(fingerprints) {
			end = len(fingerprints)
		}
		batch := fingerprints[start:end]

		var resp curseForgeFingerprintResponse
		body := map[string]any{"fingerprints": batch}
		if err := c.doJSONBodyCandidates(ctx, endpoint, headers, body, &resp); err != nil {
			return nil, fmt.Errorf("查询 CurseForge 文件指纹失败：%w", err)
		}

		hit := resp.Data.ExactFingerprints
		for i, item := range resp.Data.ExactMatches {
			if item.File.ID == 0 {
				continue
			}
			version, projectID := convertCurseForgeFingerprintFile(item.File)
			if version.ID == "" {
				continue
			}
			// 命中的指纹：优先用响应里的 exactFingerprints，没有时用文件的
			// fileFingerprint 字段，再没有就只能靠位置对应（不可靠，跳过）。
			fingerprint := uint32(0)
			switch {
			case i < len(hit):
				fingerprint = hit[i]
			case item.File.Fingerprint > 0:
				fingerprint = uint32(item.File.Fingerprint)
			}
			if fingerprint == 0 {
				continue
			}
			out[fingerprint] = fingerprintMatch{Version: version, ProjectID: projectID}
		}
	}
	return out, nil
}

// VersionByFingerprint 用本地文件的 CurseForge 指纹反查它在 CurseForge 上的版本。
//
// 对齐 HMCL CurseForgeRemoteAddonRepository.getRemoteVersionByLocalFile：算指纹 →
// POST /v1/fingerprints/432 → 取命中的第一条文件。查不到时返回 found=false 且不
// 报错——本地文件不一定来自 CurseForge。文件读不了或过大时返回错误。
func (c *Client) VersionByFingerprint(ctx context.Context, path string) (Version, bool, error) {
	fingerprint, err := CurseForgeFileFingerprint(path)
	if err != nil {
		return Version{}, false, err
	}
	if fingerprint == curseForgeIgnoredFingerprint {
		// HMCL 明确忽略这个已知错误指纹（社区反馈它对不上任何文件）。
		return Version{}, false, nil
	}
	matches, err := c.matchFingerprints(ctx, []uint32{fingerprint})
	if err != nil {
		return Version{}, false, err
	}
	if match, ok := matches[fingerprint]; ok && match.Version.ID != "" {
		return match.Version, true, nil
	}
	return Version{}, false, nil
}

// convertCurseForgeFingerprintFile 把指纹接口返回的 CurseForge 文件转成本包的 Version。
//
// 与 convertCurseForgeFile 的区别是额外把 modId 取出来当项目 id（指纹接口的文件项
// 自带 modId，调用方不必再查一次项目详情）。
func convertCurseForgeFingerprintFile(file curseForgeFile) (Version, string) {
	version := convertCurseForgeFile(file)
	projectID := ""
	if file.ModID > 0 {
		projectID = strconv.FormatInt(file.ModID, 10)
	}
	version.ProjectID = projectID
	return version, projectID
}
