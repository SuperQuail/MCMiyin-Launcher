package install

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// ManifestURL 是 Mojang 官方版本清单地址（version_manifest_v2.json）。
const ManifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"

// manifestCacheName 是版本清单在 <GameDir>/versions/ 下的缓存文件名。
const manifestCacheName = ".manifest.json"

// LatestVersions 是清单里的最新版本号。
type LatestVersions struct {
	Release  string `json:"release"`
	Snapshot string `json:"snapshot"`
}

// VersionSummary 是清单里的一条版本摘要。
type VersionSummary struct {
	ID   string `json:"id"`
	Type string `json:"type"` // release / snapshot / old_beta / old_alpha
	// Kind 是版本分类：release / snapshot / april_fools / old。它由 type 与 id
	// 一起算出来（愚人节快照混在 snapshot 里，见 classifyVersion）。
	Kind        string `json:"kind"`
	ReleaseTime string `json:"release_time"`
	URL         string `json:"url"` // 版本 JSON 地址（来自清单）
}

// Manifest 是解析后的版本清单，供前端做版本列表。
type Manifest struct {
	Latest   LatestVersions   `json:"latest"`
	Versions []VersionSummary `json:"versions"`
}

// Find 按版本 id 查清单项，找不到时第二个返回值为 false。
func (m Manifest) Find(versionID string) (VersionSummary, bool) {
	for _, v := range m.Versions {
		if v.ID == versionID {
			return v, true
		}
	}
	return VersionSummary{}, false
}

// manifestEntry 是清单条目在内部的完整形态（比导出的 VersionSummary 多一个
// sha1，用于校验下载到的版本 JSON）。
type manifestEntry struct {
	ID              string `json:"id"`
	Type            string `json:"type"`
	URL             string `json:"url"`
	Time            string `json:"time"`
	ReleaseTime     string `json:"releaseTime"`
	SHA1            string `json:"sha1"`
	ComplianceLevel int    `json:"complianceLevel"`
}

// manifestFile 是 version_manifest_v2.json 的内部表示。
type manifestFile struct {
	Latest   LatestVersions  `json:"latest"`
	Versions []manifestEntry `json:"versions"`
}

// find 按 id 查清单条目。
func (m manifestFile) find(versionID string) (manifestEntry, bool) {
	for _, v := range m.Versions {
		if v.ID == versionID {
			return v, true
		}
	}
	return manifestEntry{}, false
}

// summary 转成对外的 Manifest（丢掉内部才需要的 sha1）。
func (m manifestFile) summary() Manifest {
	out := Manifest{
		Latest:   m.Latest,
		Versions: make([]VersionSummary, 0, len(m.Versions)),
	}
	for _, v := range m.Versions {
		out.Versions = append(out.Versions, VersionSummary{
			ID:          v.ID,
			Type:        v.Type,
			Kind:        classifyVersion(v.Type, v.ID),
			ReleaseTime: v.ReleaseTime,
			URL:         v.URL,
		})
	}
	return out
}

// ListVersions 拉取版本清单，解析后返回；同时把原始 JSON 缓存到
// <GameDir>/versions/.manifest.json（目录不存在会自动创建）。
//
// UseMirrors 为 true 时同样优先走 BMCLAPI 镜像，失败回退官方地址。
func (i *Installer) ListVersions(ctx context.Context) (Manifest, error) {
	if err := i.check(); err != nil {
		return Manifest{}, err
	}
	m, err := i.fetchManifest(ctx)
	if err != nil {
		return Manifest{}, err
	}
	return m.summary(), nil
}

// fetchManifest 下载并解析版本清单，同时刷新磁盘缓存。
//
// 下载先落到临时文件，解析成功后才改名成缓存文件，避免一次失败的拉取
// 把上一次可用的缓存冲掉。镜像返回的内容解析失败（例如镜像节点缓存不一致）
// 同样视为失败并回退官方地址。
func (i *Installer) fetchManifest(ctx context.Context) (manifestFile, error) {
	cachePath := filepath.Join(i.GameDir, "versions", manifestCacheName)
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		return manifestFile{}, fmt.Errorf("install: 创建版本目录 %q 失败: %w", filepath.Dir(cachePath), err)
	}
	tmp := cachePath + ".tmp"

	try := func(url string) (manifestFile, error) {
		if err := i.Fetcher.Fetch(ctx, url, tmp, "", noProgress); err != nil {
			return manifestFile{}, err
		}
		data, err := os.ReadFile(tmp)
		if err != nil {
			return manifestFile{}, fmt.Errorf("install: 读取版本清单临时文件失败: %w", err)
		}
		return parseManifest(data)
	}

	urls := []string{ManifestURL}
	if i.Options.UseMirrors {
		if mirror := MirrorURL(ManifestURL); mirror != ManifestURL {
			urls = []string{mirror, ManifestURL}
		}
	}

	var lastErr error
	for _, url := range urls {
		m, err := try(url)
		if err == nil {
			if rerr := os.Rename(tmp, cachePath); rerr != nil {
				return manifestFile{}, fmt.Errorf("install: 写入版本清单缓存 %q 失败: %w", cachePath, rerr)
			}
			return m, nil
		}
		_ = os.Remove(tmp)
		lastErr = err
		if cerr := ctx.Err(); cerr != nil {
			return manifestFile{}, cerr
		}
	}
	return manifestFile{}, fmt.Errorf("install: 拉取版本清单失败: %w", lastErr)
}

// parseManifest 解析版本清单 JSON。
func parseManifest(data []byte) (manifestFile, error) {
	var m manifestFile
	if err := json.Unmarshal(data, &m); err != nil {
		return manifestFile{}, fmt.Errorf("install: 解析版本清单失败: %w", err)
	}
	if len(m.Versions) == 0 {
		return manifestFile{}, fmt.Errorf("install: 版本清单里没有任何版本")
	}
	return m, nil
}
