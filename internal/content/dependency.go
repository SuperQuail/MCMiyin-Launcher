package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// 依赖解析的限制常量（对齐 HMCL 的 resolveDependency / loadDependencies 行为，
// 并补上防环与上限，避免异常的依赖链把安装拖住）。
const (
	// maxResolvedDependencies 是一次安装里最多解析的依赖数量。
	maxResolvedDependencies = 16
	// maxDependencyDepth 是依赖递归展开的最大层数（A→B→C…）。
	maxDependencyDepth = 8
	// curseForgeRelationRequired 是 CurseForge 依赖里的「必需」关系取值。
	curseForgeRelationRequired = 3
	// modrinthDependencyRequired 是 Modrinth 依赖里的「必需」类型取值。
	modrinthDependencyRequired = "required"
)

// Dependency 是版本声明的一条依赖（对齐 HMCL 的 RemoteAddon.Dependency）。
type Dependency struct {
	// Type 依赖类型：required / optional / incompatible / embedded。
	Type string `json:"type"`
	// Source 依赖所属来源（modrinth / curseforge）。
	Source string `json:"source"`
	// ProjectID 依赖的项目 id（Modrinth 的 project_id；CurseForge 的 modId 十进制串）。
	ProjectID string `json:"project_id,omitempty"`
	// VersionID 依赖的版本 id（只有 Modrinth 有）。
	VersionID string `json:"version_id,omitempty"`
}

// Required 判断这条依赖是不是必需依赖。
func (d Dependency) Required() bool {
	return strings.EqualFold(strings.TrimSpace(d.Type), modrinthDependencyRequired)
}

// label 返回一条依赖的可读标识（项目 id 或版本 id）。
func (d Dependency) label() string {
	switch {
	case strings.TrimSpace(d.ProjectID) != "":
		return d.Source + ":" + d.ProjectID
	case strings.TrimSpace(d.VersionID) != "":
		return d.Source + ":" + d.VersionID
	default:
		return d.Source + ":?"
	}
}

// ResolvedDependency 是一条已解析出可安装版本的依赖。
type ResolvedDependency struct {
	// Dependency 原始依赖声明。
	Dependency Dependency `json:"dependency"`
	// Version 解析出的可安装版本。
	Version Version `json:"version"`
	// File 该版本的主文件（下载用）。
	File VersionFile `json:"file"`
	// Skipped 为 true 表示没找到合适版本（原因见 Reason）。这种条目不下载。
	Skipped bool `json:"skipped,omitempty"`
	// Reason 没解析出可安装版本时的原因。
	Reason string `json:"reason,omitempty"`
}

// InstallResult 是一次安装的结果（含自动安装的依赖）。
type InstallResult struct {
	// FileName 主内容文件落盘的文件名。
	FileName string `json:"file_name"`
	// Source 来源（modrinth / curseforge）。
	Source string `json:"source,omitempty"`
	// Kind 内容类型。
	Kind string `json:"kind,omitempty"`
	// Dependencies 自动解析出的依赖（按解析顺序，含没找到版本的条目）。
	Dependencies []ResolvedDependency `json:"dependencies,omitempty"`
	// Warnings 安装过程中的警告（例如某个必需依赖找不到合适版本）。
	Warnings []string `json:"warnings,omitempty"`
}

// provenanceFile 记录「哪个项目 id 对应目录里的哪个文件」，用来在后续安装时去重。
//
// HMCL 靠读模组 jar 里的 modinfo 判断已装什么；这里用一份轻量本地记录，既能认出
// 依赖里「这个项目已经装了」（避免重复下载），也能在文件没被记过时退化为按文件名判定。
const provenanceFile = ".miyin-content.json"

// contentProvenance 是 provenanceFile 的 JSON 结构。
type contentProvenance struct {
	// Entries 键是「来源:项目 id」，值是对应的安装记录。
	Entries map[string]provenanceEntry `json:"entries"`
}

// provenanceEntry 是一条安装记录。
type provenanceEntry struct {
	Source    string `json:"source"`
	ProjectID string `json:"project_id"`
	VersionID string `json:"version_id,omitempty"`
	FileName  string `json:"file_name"`
	SHA1      string `json:"sha1,omitempty"`
}

// provenanceKey 返回一条安装记录的去重键。
func provenanceKey(source, projectID string) string {
	return strings.TrimSpace(source) + ":" + strings.TrimSpace(projectID)
}

// loadProvenance 读取目录里的安装记录；文件不存在或损坏时返回空记录（不报错）。
func loadProvenance(dir string) *contentProvenance {
	records := &contentProvenance{Entries: map[string]provenanceEntry{}}
	data, err := os.ReadFile(filepath.Join(dir, provenanceFile))
	if err != nil {
		return records
	}
	if err := json.Unmarshal(data, records); err != nil || records.Entries == nil {
		return &contentProvenance{Entries: map[string]provenanceEntry{}}
	}
	return records
}

// saveProvenance 把安装记录写回目录（原子写入：先写临时文件再改名）。
func saveProvenance(dir string, records *contentProvenance) error {
	if records == nil {
		return nil
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	target := filepath.Join(dir, provenanceFile)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// installContext 是一次安装过程携带的环境信息（目标游戏版本 / 加载器 / 去重表）。
type installContext struct {
	source string
	kind   string
	dir    string
	// gameVersion 目标游戏版本（用来筛选依赖版本），为空不过滤。
	gameVersion string
	// loader 目标加载器，为空不过滤。
	loader string
	// installed 已装（或本次已处理）的「来源:项目 id」集合，用来去重。
	installed map[string]bool
	// records 目录里的安装记录（安装成功后会写回）。
	records *contentProvenance
	// resolved 已成功解析并安装的依赖数量（受 maxResolvedDependencies 限制）。
	resolved int
	// warnings 安装过程中收集的警告。
	warnings []string
	// results 解析出的依赖（按解析顺序）。
	results []ResolvedDependency
}

// newInstallContext 创建一次安装的上下文。
func newInstallContext(source, kind, dir, gameVersion, loader string) *installContext {
	records := loadProvenance(dir)
	ic := &installContext{
		source:      source,
		kind:        kind,
		dir:         dir,
		gameVersion: gameVersion,
		loader:      loader,
		records:     records,
		installed:   map[string]bool{},
	}
	// 目录里已经装过（记录里有、文件还在）的项目算作已装。
	for key, entry := range records.Entries {
		if strings.TrimSpace(entry.FileName) == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, entry.FileName)); err != nil {
			if _, derr := os.Stat(filepath.Join(dir, trimDisabledSuffix(entry.FileName))); derr != nil {
				// 文件已被删掉：不算已装，让它重新装。
				continue
			}
		}
		ic.installed[key] = true
	}
	return ic
}

// markProcessing 记下「这条依赖已经被处理过」（防止重复解析与环）。
func (ic *installContext) markProcessing(dep Dependency) {
	key := dep.ProjectID
	if strings.TrimSpace(key) == "" {
		key = dep.VersionID
	}
	if strings.TrimSpace(key) == "" {
		return
	}
	ic.installed[provenanceKey(dep.Source, key)] = true
}

// installedProject 判断某个项目是否已经装过（或本次已处理）。
func (ic *installContext) installedProject(source, projectID string) bool {
	if strings.TrimSpace(projectID) == "" {
		return false
	}
	return ic.installed[provenanceKey(source, projectID)]
}

// addWarning 记一条警告。
func (ic *installContext) addWarning(format string, args ...any) {
	ic.warnings = append(ic.warnings, fmt.Sprintf(format, args...))
}

// markInstalled 记下「某项目已经装了哪个文件」。
func (ic *installContext) markInstalled(source, projectID, versionID, fileName, sha1Hex string) {
	if strings.TrimSpace(projectID) == "" || ic.records == nil {
		return
	}
	key := provenanceKey(source, projectID)
	ic.installed[key] = true
	ic.records.Entries[key] = provenanceEntry{
		Source:    source,
		ProjectID: projectID,
		VersionID: versionID,
		FileName:  fileName,
		SHA1:      sha1Hex,
	}
}

// persist 把安装记录写回目录文件。
func (ic *installContext) persist() error {
	return saveProvenance(ic.dir, ic.records)
}

// describeTarget 描述当前安装的目标游戏版本与加载器（用于警告文案）。
func (ic *installContext) describeTarget() string {
	parts := make([]string, 0, 2)
	if strings.TrimSpace(ic.gameVersion) != "" {
		parts = append(parts, "游戏版本 "+ic.gameVersion)
	}
	if strings.TrimSpace(ic.loader) != "" {
		parts = append(parts, "加载器 "+ic.loader)
	}
	if len(parts) == 0 {
		return "当前实例"
	}
	return strings.Join(parts, " / ")
}

// resolveDependencies 解析并安装一批依赖（含递归展开的依赖）。
//
// 外层入口：先按 deps 顺序处理，遇到必需依赖就解析→下载→记入结果，再递归展开它自己
// 声明的依赖。非必需（optional / embedded / incompatible）的依赖忽略，与 HMCL 一致。
func (c *Client) resolveDependencies(ctx context.Context, ic *installContext, deps []Dependency, depth int) {
	if len(deps) == 0 || depth > maxDependencyDepth {
		return
	}
	for _, dep := range deps {
		if ctx.Err() != nil {
			return
		}
		if !dep.Required() {
			// 可选 / 不兼容 / 内嵌的依赖不自动安装。
			continue
		}
		if ic.installedProject(dep.Source, dep.ProjectID) {
			// 已经装过这个项目（或本次已处理过）：跳过，同时也断开了依赖环。
			continue
		}
		if ic.installedProject(dep.Source, dep.VersionID) {
			continue
		}
		if ic.resolved >= maxResolvedDependencies {
			ic.addWarning("必需依赖数量超过上限（%d 个），已停止解析", maxResolvedDependencies)
			return
		}

		// 先标记为「处理中」，再解析：这样依赖链里指回自己（环）时不会无限展开。
		ic.markProcessing(dep)

		resolved, sub, ok, err := c.resolveOneDependency(ctx, ic, dep)
		if err != nil {
			ic.addWarning("解析必需依赖 %s 失败：%v", dep.label(), err)
			ic.results = append(ic.results, ResolvedDependency{
				Dependency: dep, Skipped: true, Reason: err.Error(),
			})
			continue
		}
		if !ok {
			ic.addWarning("必需依赖 %s 找不到与 %s 兼容的版本，已跳过", dep.label(), ic.describeTarget())
			ic.results = append(ic.results, ResolvedDependency{
				Dependency: dep,
				Skipped:    true,
				Reason:     "找不到与目标游戏版本/加载器兼容的版本",
			})
			continue
		}

		fileName, err := c.installDependencyFile(ctx, ic.dir, resolved.File)
		if err != nil {
			ic.addWarning("安装必需依赖 %s 失败：%v", dep.label(), err)
			ic.results = append(ic.results, ResolvedDependency{
				Dependency: dep, Skipped: true, Reason: err.Error(),
			})
			continue
		}
		resolved.File.FileName = fileName
		ic.resolved++
		ic.results = append(ic.results, resolved)
		ic.markInstalled(dep.Source, dep.ProjectID, resolved.Version.ID, fileName, resolved.File.SHA1)
		// 依赖自己声明的项目 id 也记上（CurseForge 的 modId 与请求里的 project id 可能
		// 一个是版本列表里带回来的）。
		if pid := strings.TrimSpace(resolved.Version.ProjectID); pid != "" && pid != dep.ProjectID {
			ic.markInstalled(dep.Source, pid, resolved.Version.ID, fileName, resolved.File.SHA1)
		}

		// 递归展开依赖自己声明的必需依赖。
		c.resolveDependencies(ctx, ic, sub, depth+1)
	}
}

// resolveOneDependency 解析一条依赖到一个可安装版本，并给出它自己声明的依赖。
//
// 返回 ok=false 表示没找到合适版本（这不是错误：调用方记一条警告后继续）。
func (c *Client) resolveOneDependency(ctx context.Context, ic *installContext, dep Dependency) (ResolvedDependency, []Dependency, bool, error) {
	switch dep.Source {
	case SourceModrinth:
		return c.resolveModrinthDependency(ctx, ic, dep)
	case SourceCurseForge:
		return c.resolveCurseForgeDependency(ctx, ic, dep)
	default:
		return ResolvedDependency{}, nil, false, nil
	}
}

// resolveModrinthDependency 解析一条 Modrinth 依赖。
//
// 对齐 HMCL 的 Modrinth 依赖解析：version_id 非空时直接取那个版本（还要检查它与目标
// 游戏版本/加载器兼容，不兼容就退回按项目查）；否则按 project_id 查版本列表，取最新
// 的兼容版本。返回该版本自己声明的依赖（供递归）。
func (c *Client) resolveModrinthDependency(ctx context.Context, ic *installContext, dep Dependency) (ResolvedDependency, []Dependency, bool, error) {
	if versionID := strings.TrimSpace(dep.VersionID); versionID != "" {
		item, err := c.modrinthVersionDetail(ctx, versionID)
		if err == nil {
			version := convertModrinthVersion(item)
			if file, ferr := primaryFileOf(version); ferr == nil && strings.TrimSpace(file.URL) != "" &&
				compatibleVersion(version, ic.gameVersion, ic.loader) {
				return ResolvedDependency{Dependency: dep, Version: version, File: file},
					modrinthDependencies(item.Dependencies), true, nil
			}
		}
		// 指定版本不适用（不存在 / 不兼容）时退回按项目查可用版本。
	}

	projectID := strings.TrimSpace(dep.ProjectID)
	if projectID == "" {
		return ResolvedDependency{}, nil, false, nil
	}
	versions, err := c.Versions(ctx, VersionsRequest{
		Source:      SourceModrinth,
		Kind:        ic.kind,
		ProjectID:   projectID,
		GameVersion: ic.gameVersion,
		Loader:      ic.loader,
	})
	if err != nil {
		return ResolvedDependency{}, nil, false, err
	}
	picked, file, ok := pickNewestCompatible(versions, ic.gameVersion, ic.loader)
	if !ok {
		return ResolvedDependency{}, nil, false, nil
	}
	// 版本列表接口不带 dependencies，需要再取一次版本详情。
	sub, subErr := c.dependencyDeclarations(ctx, SourceModrinth, picked)
	if subErr != nil {
		// 取不到依赖声明不影响这一层（只是不能再往下展开）。
		ic.addWarning("查询依赖 %s 的依赖声明失败：%v", dep.label(), subErr)
	}
	return ResolvedDependency{Dependency: dep, Version: picked, File: file}, sub, true, nil
}

// resolveCurseForgeDependency 解析一条 CurseForge 依赖。
//
// 对齐 HMCL CurseAddon.loadDependencies（只取 relationType==3）与
// getRemoteVersionsById：按 modId 查文件列表，按目标游戏版本/加载器筛选，取最新
// （发布时间最晚）的一个。返回该文件自己声明的依赖（供递归）。
func (c *Client) resolveCurseForgeDependency(ctx context.Context, ic *installContext, dep Dependency) (ResolvedDependency, []Dependency, bool, error) {
	projectID := strings.TrimSpace(dep.ProjectID)
	if projectID == "" {
		return ResolvedDependency{}, nil, false, nil
	}
	versions, err := c.Versions(ctx, VersionsRequest{
		Source:      SourceCurseForge,
		Kind:        ic.kind,
		ProjectID:   projectID,
		GameVersion: ic.gameVersion,
		Loader:      ic.loader,
	})
	if err != nil {
		return ResolvedDependency{}, nil, false, err
	}
	picked, file, ok := pickNewestCompatible(versions, ic.gameVersion, ic.loader)
	if !ok {
		return ResolvedDependency{}, nil, false, nil
	}
	sub := curseForgeDependenciesOf(picked)
	return ResolvedDependency{Dependency: dep, Version: picked, File: file}, sub, true, nil
}

// pickNewestCompatible 从版本列表里挑一个与目标游戏版本/加载器兼容的最新版本。
//
// 「兼容」的判断：版本支持的 game_versions 含目标游戏版本（未指定游戏版本时不过滤），
// loaders 含目标加载器（未指定加载器时不过滤）。发布时间最晚的优先（接口一般已按
// 发布时间倒序，这里仍然比较一遍以免顺序变化）。
func pickNewestCompatible(versions []Version, gameVersion, loader string) (Version, VersionFile, bool) {
	var best *Version
	var bestFile VersionFile
	for i := range versions {
		candidate := versions[i]
		if !compatibleVersion(candidate, gameVersion, loader) {
			continue
		}
		file, err := primaryFileOf(candidate)
		if err != nil || strings.TrimSpace(file.URL) == "" {
			continue
		}
		if best == nil || candidate.DatePublished > best.DatePublished {
			best = &versions[i]
			bestFile = file
		}
	}
	if best == nil {
		return Version{}, VersionFile{}, false
	}
	return *best, bestFile, true
}

// compatibleVersion 判断一个版本是否与目标游戏版本 / 加载器兼容。
//
// 目标为空时该维度不过滤。游戏版本按「版本支持的列表里含目标」判断；加载器按
// 「versions.Loaders 里含目标（忽略大小写）」判断（CurseForge 的加载器已在转换时
// 从 gameVersions 里分离到 Loaders 字段）。版本没有声明该维度的信息时不过滤。
func compatibleVersion(version Version, gameVersion, loader string) bool {
	if target := strings.TrimSpace(gameVersion); target != "" {
		if len(version.GameVersions) > 0 && !containsString(version.GameVersions, target) {
			return false
		}
	}
	if target := strings.ToLower(strings.TrimSpace(loader)); target != "" {
		if len(version.Loaders) > 0 && !containsFold(version.Loaders, target) {
			return false
		}
	}
	return true
}

// containsFold 判断切片里有没有忽略大小写匹配的字符串。
func containsFold(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), target) {
			return true
		}
	}
	return false
}

// dependencyDeclarations 取一个版本自己声明的依赖（供递归展开）。
//
// Modrinth 要重新取一次版本详情（版本列表接口不返回 dependencies）；CurseForge 的
// 依赖在转换时就记在进程内的旁表里（见 curseForgeDependenciesOf）。
func (c *Client) dependencyDeclarations(ctx context.Context, source string, version Version) ([]Dependency, error) {
	switch source {
	case SourceModrinth:
		item, err := c.modrinthVersionDetail(ctx, version.ID)
		if err != nil {
			return nil, err
		}
		return modrinthDependencies(item.Dependencies), nil
	case SourceCurseForge:
		return curseForgeDependenciesOf(version), nil
	default:
		return nil, nil
	}
}

// modrinthDependencies 把 Modrinth 的依赖数组转成本包的 Dependency 列表。
func modrinthDependencies(items []modrinthDependency) []Dependency {
	out := make([]Dependency, 0, len(items))
	for _, item := range items {
		out = append(out, Dependency{
			Type:      strings.ToLower(strings.TrimSpace(item.DependencyType)),
			Source:    SourceModrinth,
			ProjectID: strings.TrimSpace(item.ProjectID),
			VersionID: strings.TrimSpace(item.VersionID),
		})
	}
	return out
}

// curseForgeDependencies 把 CurseForge 的依赖数组转成本包的 Dependency 列表。
//
// relationType 映射对齐 HMCL CurseAddon.RELATION_TYPE：3 是必需、2 与 4（工具）是可选、
// 5 是不兼容、1 与 6 是内嵌。这里只保留必需 / 可选 / 不兼容三种语义，其余按可选处理。
func curseForgeDependencies(items []curseForgeDependency) []Dependency {
	out := make([]Dependency, 0, len(items))
	seen := make(map[int64]bool, len(items))
	for _, item := range items {
		if item.ModID <= 0 {
			continue
		}
		dependencyType := curseForgeDependencyType(item.RelationType)
		if dependencyType == "" {
			continue
		}
		// 同一个 modId 只保留一条（同一个依赖可能在不同关系下重复出现）。
		if seen[item.ModID] && dependencyType != modrinthDependencyRequired {
			continue
		}
		seen[item.ModID] = true
		out = append(out, Dependency{
			Type:      dependencyType,
			Source:    SourceCurseForge,
			ProjectID: formatInt64(item.ModID),
		})
	}
	return out
}

// curseForgeDependencyType 把 CurseForge 的 relationType 映射成依赖类型字符串。
func curseForgeDependencyType(relationType int) string {
	switch relationType {
	case curseForgeRelationRequired:
		return modrinthDependencyRequired
	case 2, 4:
		return "optional"
	case 5:
		return "incompatible"
	case 1, 6:
		return "embedded"
	default:
		return ""
	}
}

// 进程内的 CurseForge 依赖旁表：Version 结构里不放依赖字段（避免影响 JSON 契约），
// 但依赖解析递归展开时，需要拿到那个文件的 dependencies 数组。这里以「项目 id:版本 id」
// 为键记下来（并发安装时要加锁，见下面的互斥量）。
var curseForgeDependencyTable = struct {
	mu      sync.RWMutex
	entries map[string][]Dependency
}{entries: map[string][]Dependency{}}

// rememberCurseForgeDependencies 记下一个 CurseForge 版本的依赖声明。
func rememberCurseForgeDependencies(version Version, deps []curseForgeDependency) {
	converted := curseForgeDependencies(deps)
	if len(converted) == 0 {
		return
	}
	key := curseForgeDependencyKey(version)
	if key == "" {
		return
	}
	curseForgeDependencyTable.mu.Lock()
	curseForgeDependencyTable.entries[key] = converted
	curseForgeDependencyTable.mu.Unlock()
}

// curseForgeDependenciesOf 取回一个 CurseForge 版本声明的依赖。
func curseForgeDependenciesOf(version Version) []Dependency {
	key := curseForgeDependencyKey(version)
	if key == "" {
		return nil
	}
	curseForgeDependencyTable.mu.RLock()
	defer curseForgeDependencyTable.mu.RUnlock()
	return curseForgeDependencyTable.entries[key]
}

// curseForgeDependencyKey 拼出一个 CurseForge 版本的旁表键。
func curseForgeDependencyKey(version Version) string {
	projectID := strings.TrimSpace(version.ProjectID)
	versionID := strings.TrimSpace(version.ID)
	if versionID == "" {
		return ""
	}
	return projectID + ":" + versionID
}

// installDependencyFile 下载并落地一个依赖文件。
//
// 目标文件已存在且内容一致时直接跳过（按 sha1 比对；没有 sha1 时按「文件已存在」）。
// 下载失败时把可能写了一半的目标文件删掉，避免残留半成品。
func (c *Client) installDependencyFile(ctx context.Context, dir string, file VersionFile) (string, error) {
	name := safeFileName(file.FileName, file.URL)
	if name == "" {
		return "", errors.New("该依赖的文件名不合法，无法安装")
	}
	dest := joinUnder(dir, name)
	if dest == "" {
		return "", errors.New("该依赖的文件名不合法，无法安装")
	}
	if fileAlreadyInstalled(dest, file.SHA1) {
		return name, nil
	}
	if err := c.fetchWithFallback(ctx, file, dest); err != nil {
		// 失败时清掉半成品（不同源的字节不一定一致，不能留着当已装）。
		_ = os.Remove(dest)
		_ = os.Remove(dest + ".part")
		return "", fmt.Errorf("下载依赖 %s 失败：%w", name, err)
	}
	if strings.TrimSpace(file.SHA1) != "" {
		digest, err := LocalFileSHA1(dest)
		if err != nil || !strings.EqualFold(digest, file.SHA1) {
			_ = os.Remove(dest)
			return "", fmt.Errorf("依赖 %s 的 sha1 校验失败", name)
		}
	}
	return name, nil
}

// fileAlreadyInstalled 判断目标文件是否已经存在且内容一致。
func fileAlreadyInstalled(dest, sha1Hex string) bool {
	info, err := os.Stat(dest)
	if err != nil || info.IsDir() {
		return false
	}
	if strings.TrimSpace(sha1Hex) == "" {
		// 没有校验值时只能按「文件已存在」认为装好了。
		return true
	}
	digest, err := LocalFileSHA1(dest)
	if err != nil {
		return false
	}
	return strings.EqualFold(digest, sha1Hex)
}

// DependencyCount 返回一次安装解析出的依赖数量（供调用方展示）。
func (r InstallResult) DependencyCount() int {
	return len(r.Dependencies)
}

// FailedDependencies 返回没能安装成功的依赖（没找到兼容版本或下载失败）。
func (r InstallResult) FailedDependencies() []ResolvedDependency {
	out := make([]ResolvedDependency, 0, len(r.Dependencies))
	for _, dep := range r.Dependencies {
		if dep.Skipped {
			out = append(out, dep)
		}
	}
	return out
}

// formatInt64 把整数格式化成十进制串（CurseForge 的 modId / fileId 都是整数）。
func formatInt64(value int64) string {
	return strconv.FormatInt(value, 10)
}
