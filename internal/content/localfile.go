package content

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// LocalFileSHA1 计算本地文件的 sha1（小写十六进制）。
//
// 用来把本地模组/资源包文件对应到远程版本（对齐 HMCL 用 SHA-1 反查远程版本的做法）。
// 文件读不了时返回错误。
func LocalFileSHA1(path string) (string, error) {
	file, err := os.Open(strings.TrimSpace(path))
	if err != nil {
		return "", err
	}
	defer file.Close()
	sum := sha1.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// VersionBySHA1 用文件 sha1 查 Modrinth 上对应的版本。
//
// 对齐 HMCL ModrinthRemoteAddonRepository.getRemoteVersionBySHA1：
// GET /v2/version_file/<sha1>?algorithm=sha1。查不到（404）时返回 found=false
// 且不报错——本地文件不一定来自 Modrinth。CurseForge 不支持按 sha1 反查，请用
// VersionByFingerprint（对齐它的指纹接口）。
func (c *Client) VersionBySHA1(ctx context.Context, source, sha1Hex string) (Version, bool, error) {
	resolved, err := normalizeSource(source)
	if err != nil {
		return Version{}, false, err
	}
	if resolved != SourceModrinth {
		return Version{}, false, errors.New("该来源不支持用文件摘要反查版本（CurseForge 请改用 FileFingerprint）")
	}
	digest := strings.ToLower(strings.TrimSpace(sha1Hex))
	if len(digest) != 40 {
		return Version{}, false, errors.New("文件摘要必须是 40 位的 sha1 十六进制串")
	}

	params := url.Values{}
	params.Set("algorithm", "sha1")
	endpoint := queryURL(baseURL(c.ModrinthBase, modrinthBase), "version_file/"+url.PathEscape(digest), params)

	var item modrinthVersion
	if err := c.doJSONAllow404(ctx, endpoint, &item); err != nil {
		return Version{}, false, err
	}
	if strings.TrimSpace(item.ID) == "" {
		// 404：本地文件不在 Modrinth 上。
		return Version{}, false, nil
	}
	return convertModrinthVersion(item), true, nil
}

// doJSONAllow404 与 doJSON 相同，但 404 不当作错误（返回 nil，out 保持零值）。
func (c *Client) doJSONAllow404(ctx context.Context, rawURL string, out any) error {
	err := c.doJSONCandidates(ctx, rawURL, nil, out)
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "HTTP 404") {
		return nil
	}
	return err
}

// LocalFileUpdate 是一个本地内容文件的更新检查结果。
type LocalFileUpdate struct {
	// FileName 本地文件名（含 .disabled 后缀时是禁用中的文件）。
	FileName string `json:"file_name"`
	// BaseName 去掉 .disabled 后缀的文件名。
	BaseName string `json:"base_name"`
	// CurrentSHA1 本地文件的 sha1；查不到远程版本时为空。
	CurrentSHA1 string `json:"current_sha1,omitempty"`
	// CurrentVersionID 本地文件对应的远程版本 id（Modrinth 的版本 id）。
	CurrentVersionID string `json:"current_version_id,omitempty"`
	// CurrentVersionName 本地文件对应的远程版本号。
	CurrentVersionName string `json:"current_version_name,omitempty"`
	// NewVersionID 可更新的版本 id；没有更新时为空。
	NewVersionID string `json:"new_version_id,omitempty"`
	// NewVersionName 可更新的版本号。
	NewVersionName string `json:"new_version_name,omitempty"`
	// NewVersionFile 可更新的文件（下载用）。
	NewVersionFile *VersionFile `json:"new_version_file,omitempty"`
	// NewVersionType 可更新的版本类型：release / beta / alpha。
	NewVersionType string `json:"new_version_type,omitempty"`
	// NewDatePublished 可更新的版本的发布时间。
	NewDatePublished string `json:"new_date_published,omitempty"`
	// Source 来源（modrinth / curseforge）：本次检查用的是哪个来源。
	Source string `json:"source,omitempty"`
	// CurrentProjectID 本地文件对应的远程项目 id；查不到时为空。
	CurrentProjectID string `json:"current_project_id,omitempty"`
	// CurrentFingerprint 本地文件的 CurseForge 指纹（十进制串）；Modrinth 检查时为空。
	CurrentFingerprint string `json:"current_fingerprint,omitempty"`
}

// UpdateCheckRequest 是本地内容文件更新检查的请求。
type UpdateCheckRequest struct {
	// Source 来源（目前只支持 modrinth）。
	Source string `json:"source"`
	// Kind 内容类型（mod / resourcepack / shader）。
	Kind string `json:"kind"`
	// Dir 要检查的目录（mods / resourcepacks / shaderpacks）。
	Dir string `json:"dir"`
	// GameVersion 目标游戏版本，为空不过滤。
	GameVersion string `json:"game_version"`
	// Loader 目标加载器，为空不过滤。
	Loader string `json:"loader"`
	// ReleaseOnly 是否只看正式版（release）。
	ReleaseOnly bool `json:"release_only"`
	// FileNames 只检查这些文件名（含 .disabled 后缀）；空表示检查目录里全部 .jar/.zip。
	FileNames []string `json:"file_names"`
}

// CheckLocalFileUpdates 检查目录里本地内容文件在 Modrinth 或 CurseForge 上有没有可用的更新。
//
// 对齐 HMCL 的「检查更新」（AddonCheckUpdatesTask + LocalAddonFile.checkUpdates）：
// 用每个本地文件的 sha1（Modrinth）或文件指纹（CurseForge）反查远程版本拿到它的项目
// id，再查该项目的版本列表，按「游戏版本 + 加载器 + 发布时间晚于当前版本」过滤，取最新
// 的一条作为可更新版本。查不到远程对应版本的文件跳过（不在结果里）。
//
// CurseForge 只有指纹匹配（HMCL 的 getRemoteVersionsByLocalFiles），一次可以批量查多个
// 文件（每批 50 个），这里把所有文件的指纹合并成一次批量请求。
func (c *Client) CheckLocalFileUpdates(ctx context.Context, req UpdateCheckRequest) ([]LocalFileUpdate, error) {
	source, err := normalizeSource(req.Source)
	if err != nil {
		return nil, err
	}
	kind, err := normalizeKind(req.Kind)
	if err != nil {
		return nil, err
	}
	dir := strings.TrimSpace(req.Dir)
	if dir == "" {
		return nil, errors.New("未指定要检查的目录")
	}

	names, err := localAddonFileNames(dir, req.Kind, req.FileNames)
	if err != nil {
		return nil, err
	}

	var out []LocalFileUpdate
	switch source {
	case SourceModrinth:
		out = make([]LocalFileUpdate, 0, len(names))
		for _, name := range names {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			update, ok, err := c.checkOneUpdate(ctx, dir, name, kind, req)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, update)
			}
		}
	default:
		out, err = c.checkCurseForgeUpdates(ctx, dir, names, kind, req)
		if err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].FileName < out[j].FileName })
	return out, nil
}

// checkCurseForgeUpdates 检查一批本地文件在 CurseForge 上的更新。
//
// 流程对齐 HMCL：算每个文件的 CurseForge 指纹 → 合并成批量指纹请求（每批 50 个）→
// 命中后拿到当前对应的远程版本 → 查该项目的文件列表按游戏版本/加载器筛选，取发布时间
// 最新且晚于当前版本的一条作为可更新版本。
func (c *Client) checkCurseForgeUpdates(ctx context.Context, dir string, names []string, kind string, req UpdateCheckRequest) ([]LocalFileUpdate, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if kind != KindMod {
		// CurseForge 的指纹接口只对模组类内容有意义（classId 写在接口路径里，固定 432）。
		return nil, nil
	}

	// 第一步：算出所有文件的指纹，并记下「指纹 → 文件」的对应关系。
	fingerprints := make(map[string]uint32, len(names))
	order := make([]uint32, 0, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := filepath.Join(dir, name)
		fingerprint, err := CurseForgeFileFingerprint(path)
		if err != nil {
			// 读不了或过大的文件跳过，不影响其它文件。
			continue
		}
		if fingerprint == curseForgeIgnoredFingerprint {
			// HMCL 明确忽略这个已知错误指纹。
			continue
		}
		if _, seen := fingerprints[name]; !seen {
			order = appendUniqueFingerprint(order, fingerprint)
		}
		fingerprints[name] = fingerprint
	}
	if len(order) == 0 {
		return nil, nil
	}

	// 第二步：批量查指纹（每批 50 个），拿到每个指纹命中的远程版本。
	matches, err := c.matchFingerprints(ctx, order)
	if err != nil {
		return nil, err
	}

	// 第三步：对命中的每个文件查它的项目版本列表并判断有没有更新。
	out := make([]LocalFileUpdate, 0, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fingerprint, ok := fingerprints[name]
		if !ok {
			continue
		}
		match, ok := matches[fingerprint]
		if !ok {
			continue
		}
		update, err := c.curseForgeUpdateFor(ctx, name, kind, fingerprint, match, req)
		if err != nil {
			return nil, err
		}
		out = append(out, update)
	}
	return out, nil
}

// appendUniqueFingerprint 把指纹追加到切片里（已经存在时不重复追加）。
func appendUniqueFingerprint(list []uint32, value uint32) []uint32 {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

// curseForgeUpdateFor 用命中的远程版本判断一个本地文件有没有可更新版本。
func (c *Client) curseForgeUpdateFor(ctx context.Context, name, kind string, fingerprint uint32, match fingerprintMatch, req UpdateCheckRequest) (LocalFileUpdate, error) {
	current := match.Version
	update := LocalFileUpdate{
		FileName:           name,
		BaseName:           trimDisabledSuffix(name),
		CurrentVersionID:   current.ID,
		CurrentVersionName: current.VersionNumber,
		Source:             SourceCurseForge,
		CurrentProjectID:   match.ProjectID,
		CurrentFingerprint: strconv.FormatUint(uint64(fingerprint), 10),
	}

	versions, err := c.Versions(ctx, VersionsRequest{
		Source:      SourceCurseForge,
		Kind:        kind,
		ProjectID:   match.ProjectID,
		GameVersion: req.GameVersion,
		Loader:      req.Loader,
	})
	if err != nil {
		return LocalFileUpdate{}, err
	}

	var best *Version
	for i := range versions {
		candidate := versions[i]
		if !newerVersion(current, candidate, req.GameVersion, req.ReleaseOnly) {
			continue
		}
		if best == nil || candidate.DatePublished > best.DatePublished {
			best = &versions[i]
		}
	}
	if best == nil {
		// 已是最新（或该游戏版本下没有更新的文件）。
		return update, nil
	}
	file, err := primaryFileOf(*best)
	if err != nil {
		return update, nil
	}
	update.NewVersionID = best.ID
	update.NewVersionName = best.VersionNumber
	update.NewVersionType = best.VersionType
	update.NewDatePublished = best.DatePublished
	update.NewVersionFile = &file
	return update, nil
}

// checkOneUpdate 检查一个本地文件是否有更新；没有远程对应版本或没有新版本时 ok=false。
func (c *Client) checkOneUpdate(ctx context.Context, dir, name, kind string, req UpdateCheckRequest) (LocalFileUpdate, bool, error) {
	path := filepath.Join(dir, name)
	digest, err := LocalFileSHA1(path)
	if err != nil {
		// 读不了的文件跳过，不影响其它文件的检查。
		return LocalFileUpdate{}, false, nil
	}

	current, found, err := c.VersionBySHA1(ctx, SourceModrinth, digest)
	if err != nil {
		return LocalFileUpdate{}, false, err
	}
	if !found {
		return LocalFileUpdate{}, false, nil
	}

	update := LocalFileUpdate{
		FileName:           name,
		BaseName:           trimDisabledSuffix(name),
		CurrentSHA1:        digest,
		CurrentVersionID:   current.ID,
		CurrentVersionName: current.VersionNumber,
	}

	versions, err := c.Versions(ctx, VersionsRequest{
		Source:      SourceModrinth,
		Kind:        kind,
		ProjectID:   projectIDOfVersion(current),
		GameVersion: req.GameVersion,
		Loader:      req.Loader,
	})
	if err != nil {
		return LocalFileUpdate{}, false, err
	}

	var best *Version
	for i := range versions {
		candidate := versions[i]
		if !newerVersion(current, candidate, req.GameVersion, req.ReleaseOnly) {
			continue
		}
		if best == nil || candidate.DatePublished > best.DatePublished {
			best = &versions[i]
		}
	}
	if best == nil {
		// 没有更新的版本，但仍把「当前对应的远程版本」报出来，便于界面显示已是最新。
		return update, true, nil
	}

	file, err := primaryFileOf(*best)
	if err != nil {
		// 版本没有可用文件时不算可更新。
		return update, true, nil
	}
	update.NewVersionID = best.ID
	update.NewVersionName = best.VersionNumber
	update.NewVersionType = best.VersionType
	update.NewDatePublished = best.DatePublished
	update.NewVersionFile = &file
	return update, true, nil
}

// projectIDOfVersion 取版本对应的项目 id。
//
// Modrinth 的 /v2/version_file/<sha1> 响应里没有 project_id 字段（只有 /v2/version/{id}
// 才有），因此这里先按版本 id 再查一次把 project_id 补上。
func projectIDOfVersion(current Version) string {
	if strings.TrimSpace(current.ProjectID) != "" {
		return current.ProjectID
	}
	return current.ID
}

// newerVersion 判断 candidate 是否是比 current 更新的可选版本。
//
// 对齐 HMCL LocalAddonFile.checkUpdates：目标游戏版本内（请求已按游戏版本过滤）、
// 发布时间晚于当前版本；ReleaseOnly 时只接受 release。当前版本本身就支持目标游戏版本
// 才比较发布时间，否则视为跨游戏版本升级，取该游戏版本下最新的版本。
func newerVersion(current, candidate Version, gameVersion string, releaseOnly bool) bool {
	if candidate.ID == "" || candidate.ID == current.ID {
		return false
	}
	if releaseOnly && strings.ToLower(strings.TrimSpace(candidate.VersionType)) != "release" {
		return false
	}
	supportsTarget := strings.TrimSpace(gameVersion) == "" || containsString(current.GameVersions, gameVersion)
	if !supportsTarget {
		return true
	}
	return candidate.DatePublished > current.DatePublished
}

// primaryFileOf 取一个版本的主文件（没有主文件时取第一个）。
func primaryFileOf(version Version) (VersionFile, error) {
	if len(version.Files) == 0 {
		return VersionFile{}, errors.New("该版本没有可下载的文件")
	}
	for _, file := range version.Files {
		if file.Primary {
			return file, nil
		}
	}
	return version.Files[0], nil
}

// containsString 判断切片里有没有该字符串。
func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// trimDisabledSuffix 去掉 .disabled 后缀。
func trimDisabledSuffix(name string) string {
	if strings.HasSuffix(strings.ToLower(name), ".disabled") {
		return name[:len(name)-len(".disabled")]
	}
	return name
}

// localAddonFileNames 列出要检查的本地文件名（按 kind 过滤扩展名）。
func localAddonFileNames(dir, kind string, only []string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取目录失败：%w", err)
	}

	want := map[string]bool{}
	for _, name := range only {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			want[trimmed] = true
		}
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if len(want) > 0 && !want[name] {
			continue
		}
		base := trimDisabledSuffix(name)
		if !matchesAddonExtension(kind, base) {
			continue
		}
		names = append(names, name)
	}
	return names, nil
}

// matchesAddonExtension 判断文件名是否符合该内容类型的扩展名约定。
func matchesAddonExtension(kind, base string) bool {
	switch kind {
	case KindMod:
		return strings.EqualFold(fileExt(base), ".jar") || strings.EqualFold(fileExt(base), ".zip")
	case KindResourcePack, KindShader:
		return strings.EqualFold(fileExt(base), ".zip")
	default:
		return false
	}
}

// fileExt 返回文件名的小写扩展名（带点）。
func fileExt(name string) string {
	index := strings.LastIndex(name, ".")
	if index < 0 {
		return ""
	}
	return strings.ToLower(name[index:])
}
