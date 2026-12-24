package modloader

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// neoforgeLegacyGameVersion 是 NeoForge 仍然发布在 net.neoforged:forge 下的游戏版本。
//
// 1.20.1 的 NeoForge 版本号形如 1.20.1-47.1.106，仓库路径与安装器文件名都带
// 游戏版本前缀；1.20.2 起使用 net.neoforged:neoforge，版本号形如 20.2.88。
const neoforgeLegacyGameVersion = "1.20.1"

// parseFabricLoaderVersions 解析 Fabric / Quilt / LegacyFabric 的加载器版本列表。
//
// 接口返回一个数组，每项形如：
//
//	{"loader": {"separator": ".", "build": 1,
//	            "maven": "net.fabricmc:fabric-loader:0.20.1",
//	            "version": "0.20.1", "stable": true},
//	 "intermediary": {...}, "launcherMeta": {...}}
//
// 数组顺序即最新在前，这里按原顺序取 loader.version 并去重。
func parseFabricLoaderVersions(text string) ([]string, error) {
	var entries []struct {
		Loader struct {
			Version string `json:"version"`
		} `json:"loader"`
	}
	if err := json.Unmarshal([]byte(text), &entries); err != nil {
		return nil, fmt.Errorf("解析加载器版本列表失败：%w", err)
	}
	out := make([]string, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		version := strings.TrimSpace(entry.Loader.Version)
		if version == "" || seen[version] {
			continue
		}
		seen[version] = true
		out = append(out, version)
	}
	return out, nil
}

// parseMavenMetadata 解析 maven-metadata.xml 里的版本列表。
func parseMavenMetadata(text string) ([]string, error) {
	var meta struct {
		Versioning struct {
			Versions []string `xml:"versions>version"`
		} `xml:"versioning"`
	}
	if err := xml.Unmarshal([]byte(text), &meta); err != nil {
		return nil, fmt.Errorf("解析 maven 元数据失败：%w", err)
	}
	out := make([]string, 0, len(meta.Versioning.Versions))
	for _, v := range meta.Versioning.Versions {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out, nil
}

// parseForgeMetadata 从 Forge 的 maven 元数据里筛出对应游戏版本的 Forge 版本。
//
// Forge 的 maven 版本号是 <游戏版本>-<Forge 版本>（1.20.1-47.2.0），这里按前缀
// 筛出目标游戏版本的条目、去掉前缀后按版本号倒序返回（最新在前）。
func parseForgeMetadata(text, mcVersion string) ([]string, error) {
	all, err := parseMavenMetadata(text)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSpace(mcVersion) + "-"
	out := make([]string, 0, len(all))
	seen := make(map[string]bool, len(all))
	for _, full := range all {
		if !strings.HasPrefix(full, prefix) {
			continue
		}
		version := strings.TrimSpace(full[len(prefix):])
		if version == "" || seen[version] {
			continue
		}
		seen[version] = true
		out = append(out, version)
	}
	sortVersionsDesc(out)
	return out, nil
}

// parseForgePromotions 解析 Forge 的 promotions_slim.json，返回目标游戏版本的
// 推荐版本（latest 在前、recommended 在后，缺项跳过）。
func parseForgePromotions(text, mcVersion string) ([]string, error) {
	var doc struct {
		Promos map[string]string `json:"promos"`
	}
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("解析 Forge 推荐版本表失败：%w", err)
	}
	mc := strings.TrimSpace(mcVersion)
	out := make([]string, 0, 2)
	for _, key := range []string{mc + "-latest", mc + "-recommended"} {
		if version := strings.TrimSpace(doc.Promos[key]); version != "" {
			out = append(out, version)
		}
	}
	return out, nil
}

// parseNeoForgeMetadata 从 NeoForge 的 maven 元数据里筛出对应游戏版本的版本号。
//
// NeoForge 的版本号不带游戏版本前缀（21.1.72），由 neoforgeGameVersion 反推对应的
// 游戏版本后再筛选。
func parseNeoForgeMetadata(text, mcVersion string) ([]string, error) {
	all, err := parseMavenMetadata(text)
	if err != nil {
		return nil, err
	}
	mc := strings.TrimSpace(mcVersion)
	out := make([]string, 0, len(all))
	seen := make(map[string]bool, len(all))
	for _, version := range all {
		mapped, ok := neoforgeGameVersion(version)
		if !ok || mapped != mc || seen[version] {
			continue
		}
		seen[version] = true
		out = append(out, version)
	}
	sortVersionsDesc(out)
	return out, nil
}

// parseNeoForgeLegacyMetadata 从 1.20.1 的 NeoForge（net.neoforged:forge）元数据里
// 筛出对应游戏版本的版本号，返回去掉游戏版本前缀的加载器版本（47.1.106）。
func parseNeoForgeLegacyMetadata(text, mcVersion string) ([]string, error) {
	all, err := parseMavenMetadata(text)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSpace(mcVersion) + "-"
	out := make([]string, 0, len(all))
	seen := make(map[string]bool, len(all))
	for _, full := range all {
		if !strings.HasPrefix(full, prefix) {
			continue
		}
		version := strings.TrimSpace(full[len(prefix):])
		if version == "" || seen[version] {
			continue
		}
		seen[version] = true
		out = append(out, version)
	}
	sortVersionsDesc(out)
	return out, nil
}

// neoforgeGameVersion 从 NeoForge 版本号反推对应的 Minecraft 版本。
//
// 规则对齐 HMCL NeoForgeRemoteVersion：
//
//	20.4.237 → 1.20.4   第二段非 0：取前两段拼成 1.<前两段>
//	21.0.167 → 1.21     第二段为 0：只取第一段拼成 1.<第一段>
//	0.25w14.3 → 25w14   第一段为 0：快照，第二段就是游戏版本
//	26.1.2 → 26.1.2     26 起的年份版本：取三段，第三段为 0 时去掉
func neoforgeGameVersion(version string) (string, bool) {
	version = strings.TrimSpace(version)
	if version == "" {
		return "", false
	}
	si1 := strings.Index(version, ".")
	if si1 < 0 {
		return "", false
	}
	rest := version[si1+1:]
	si2rel := strings.Index(rest, ".")
	if si2rel < 0 {
		return "", false
	}
	si2 := si1 + 1 + si2rel

	major, err := strconv.Atoi(version[:si1])
	if err != nil {
		return "", false
	}
	if major == 0 {
		// 快照版本：第二段就是游戏版本（如 0.25w14craftmine.3）。
		return version[si1+1 : si2], true
	}
	if major >= 26 {
		rest3 := version[si2+1:]
		si3rel := strings.Index(rest3, ".")
		if si3rel < 0 {
			return "", false
		}
		si3 := si2 + 1 + si3rel
		patch, err := strconv.Atoi(version[si2+1 : si3])
		if err != nil {
			return "", false
		}
		ver := version[:si3]
		if patch == 0 {
			ver = version[:si2]
		}
		if sep := strings.Index(version, "+"); sep >= 0 {
			return ver + "-" + version[sep+1:], true
		}
		return ver, true
	}

	minor, err := strconv.Atoi(version[si1+1 : si2])
	if err != nil {
		return "", false
	}
	ver := version[:si2]
	if minor == 0 {
		ver = version[:si1]
	}
	return "1." + ver, true
}

// isNeoForgeLegacy 判断该游戏版本的 NeoForge 是否发布在 net.neoforged:forge 下。
func isNeoForgeLegacy(mcVersion string) bool {
	return strings.TrimSpace(mcVersion) == neoforgeLegacyGameVersion
}

// neoforgeFullVersion 返回 NeoForge 的完整版本号：1.20.1 的旧版需要带游戏版本前缀。
func neoforgeFullVersion(mcVersion, loaderVersion string) string {
	if isNeoForgeLegacy(mcVersion) {
		return strings.TrimSpace(mcVersion) + "-" + strings.TrimSpace(loaderVersion)
	}
	return strings.TrimSpace(loaderVersion)
}

// mergeVersions 把优先列表排在前面并去重，返回新切片。
func mergeVersions(priority, rest []string) []string {
	out := make([]string, 0, len(priority)+len(rest))
	seen := make(map[string]bool, len(priority)+len(rest))
	for _, list := range [][]string{priority, rest} {
		for _, v := range list {
			v = strings.TrimSpace(v)
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// sortVersionsDesc 按版本号倒序排序（最新在前）。
func sortVersionsDesc(versions []string) {
	sort.SliceStable(versions, func(i, j int) bool {
		return java.CompareVersions(versions[i], versions[j]) > 0
	})
}

// optiFineLookupVersion 把游戏版本映射成 BMCLAPI 的 OptiFine 查询版本。
//
// 对齐 HMCL OptiFineRemoteVersion.toLookupVersion：1.8 → 1.8.0、1.9 → 1.9.0，
// 其余版本原样使用。接口地址与返回的 mcversion 字段都按这个写法。
func optiFineLookupVersion(version string) string {
	switch v := strings.TrimSpace(version); v {
	case "1.8":
		return "1.8.0"
	case "1.9":
		return "1.9.0"
	default:
		return v
	}
}

// parseOptiFineVersions 解析 BMCLAPI 的 OptiFine 版本列表。
//
// 接口返回一个数组，每项形如：
//
//	{"mcversion": "1.12.2", "type": "HD_U", "patch": "G5",
//	 "filename": "OptiFine_1.12.2_HD_U_G5.jar", "forge": "Forge #2847"}
//
// 版本号由 type 与 patch 用下划线拼成（HD_U_G5、HD_U_I5_pre1）。只保留 mcversion
// 与请求的游戏版本（或它的查询版本）一致、patch 非空的条目，按版本号从新到旧排序
// 并去重。
func parseOptiFineVersions(text, mcVersion string) ([]OptiFineVersion, error) {
	var entries []struct {
		MCVersion string  `json:"mcversion"`
		Type      string  `json:"type"`
		Patch     *string `json:"patch"`
		Forge     string  `json:"forge"`
	}
	if err := json.Unmarshal([]byte(text), &entries); err != nil {
		return nil, fmt.Errorf("解析 OptiFine 版本列表失败：%w", err)
	}
	mc := strings.TrimSpace(mcVersion)
	lookup := optiFineLookupVersion(mc)
	out := make([]OptiFineVersion, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		entryMC := strings.TrimSpace(entry.MCVersion)
		if entryMC != mc && entryMC != lookup {
			continue
		}
		kind := strings.TrimSpace(entry.Type)
		patch := ""
		if entry.Patch != nil {
			patch = strings.TrimSpace(*entry.Patch)
		}
		if kind == "" || patch == "" {
			continue
		}
		self := kind + "_" + patch
		if seen[self] {
			continue
		}
		seen[self] = true
		out = append(out, OptiFineVersion{SelfVersion: self, Forge: strings.TrimSpace(entry.Forge)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return compareOptiFineVersions(out[i].SelfVersion, out[j].SelfVersion) > 0
	})
	return out, nil
}

// splitOptiFineVersion 把 OptiFine 版本号拆成 BMCLAPI 的 type 与 patch 两段。
//
// 版本号是 type + "_" + patch，patch 本身不含下划线（G5、pre1、alpha2），因此按
// 最后一个下划线切开即可：HD_U_G5 → (HD_U, G5)，HD_U_I5_pre1 → (HD_U_I5, pre1)。
func splitOptiFineVersion(selfVersion string) (kind, patch string, ok bool) {
	v := strings.TrimSpace(selfVersion)
	idx := strings.LastIndex(v, "_")
	if idx <= 0 || idx >= len(v)-1 {
		return "", "", false
	}
	return v[:idx], v[idx+1:], true
}

// compareOptiFineVersions 自然比较两个 OptiFine 版本号（G5 > E7、I6 > H9）。
//
// 版本号按「字母段 / 数字段」切分后逐段比较：数字段按数值比，字母段忽略大小写
// 按字典序比；前缀相同时段数多的更新（HD_U_G6_pre1 > HD_U_G5）。
func compareOptiFineVersions(a, b string) int {
	as := optiFineTokens(a)
	bs := optiFineTokens(b)
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		if i >= len(as) {
			return -1
		}
		if i >= len(bs) {
			return 1
		}
		x, y := as[i], bs[i]
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		switch {
		case xerr == nil && yerr == nil:
			if xn != yn {
				if xn < yn {
					return -1
				}
				return 1
			}
		case xerr == nil:
			return 1
		case yerr == nil:
			return -1
		default:
			if c := strings.Compare(strings.ToLower(x), strings.ToLower(y)); c != 0 {
				return c
			}
		}
	}
	return 0
}

// optiFineTokens 把版本号切成字母段与数字段（分隔符 _ - . + 忽略）。
func optiFineTokens(s string) []string {
	out := make([]string, 0, 8)
	start := 0
	digit := false
	flush := func(end int) {
		if end > start {
			out = append(out, s[start:end])
		}
		start = end
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			if !digit {
				flush(i)
				digit = true
			}
		case c == '_' || c == '-' || c == '.' || c == '+':
			flush(i)
			start = i + 1
			digit = false
		default:
			if digit {
				flush(i)
				digit = false
			}
		}
	}
	flush(len(s))
	return out
}

// ProfileLibrary 是加载器 profile 里的一条依赖库。
type ProfileLibrary struct {
	// Name Maven 坐标（group:artifact:version[:classifier][@ext]）。
	Name string `json:"name"`
	// URL 仓库基址（Fabric / Quilt 的 profile 会写 https://maven.fabricmc.net/）。
	URL string `json:"url"`
	// SHA1 文件摘要（profile 直接给出，可能为空）。
	SHA1 string `json:"sha1"`
	// Size 文件大小（profile 直接给出，0 表示未知）。
	Size int64 `json:"size"`
	// Natives 旧式 natives 映射（操作系统到分类器名，如 windows -> natives-windows）。
	Natives map[string]string `json:"natives"`
	// Path 下载信息里的仓库相对路径（没有 downloads 时为空）。
	Path string `json:"-"`
	// ArtifactURL 下载信息里的完整地址（没有 downloads 时为空）。
	ArtifactURL string `json:"-"`
	// ArtifactSHA1 下载信息里的摘要。
	ArtifactSHA1 string `json:"-"`
	// ArtifactSize 下载信息里的文件大小。
	ArtifactSize int64 `json:"-"`
}

// Profile 是加载器 profile JSON 解析后的结果。
type Profile struct {
	// Raw 是原始 profile JSON（保留全部字段，写实例 JSON 时原样带过去）。
	Raw []byte
	// ID profile 自带的版本 id（Fabric 为 fabric-loader-<加载器版本>-<游戏版本>）。
	ID string
	// MainClass 加载器的主类。
	MainClass string
	// Libraries profile 声明的依赖库。
	Libraries []ProfileLibrary
}

// ParseProfile 解析加载器 profile JSON，并校验它是一份可用的版本描述。
func ParseProfile(data []byte) (Profile, error) {
	var doc struct {
		ID        string           `json:"id"`
		MainClass string           `json:"mainClass"`
		Libraries []ProfileLibrary `json:"libraries"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return Profile{}, fmt.Errorf("解析加载器 profile 失败：%w", err)
	}
	if strings.TrimSpace(doc.ID) == "" {
		return Profile{}, errors.New("加载器 profile 缺少 id")
	}
	if strings.TrimSpace(doc.MainClass) == "" {
		return Profile{}, errors.New("加载器 profile 缺少 mainClass")
	}

	// downloads.artifact 里的路径、地址与摘要（部分 profile 使用官方格式）。
	var withDownloads struct {
		Libraries []struct {
			Downloads *struct {
				Artifact *struct {
					Path string `json:"path"`
					URL  string `json:"url"`
					SHA1 string `json:"sha1"`
					Size int64  `json:"size"`
				} `json:"artifact"`
			} `json:"downloads"`
		} `json:"libraries"`
	}
	if err := json.Unmarshal(data, &withDownloads); err == nil && len(withDownloads.Libraries) == len(doc.Libraries) {
		for i, lib := range withDownloads.Libraries {
			if lib.Downloads == nil || lib.Downloads.Artifact == nil {
				continue
			}
			art := lib.Downloads.Artifact
			doc.Libraries[i].Path = strings.TrimSpace(art.Path)
			doc.Libraries[i].ArtifactURL = strings.TrimSpace(art.URL)
			doc.Libraries[i].ArtifactSHA1 = strings.TrimSpace(art.SHA1)
			doc.Libraries[i].ArtifactSize = art.Size
		}
	}

	raw := make([]byte, len(data))
	copy(raw, data)
	return Profile{
		Raw:       raw,
		ID:        strings.TrimSpace(doc.ID),
		MainClass: strings.TrimSpace(doc.MainClass),
		Libraries: doc.Libraries,
	}, nil
}

// InstanceJSON 生成实例的版本 JSON：把 id 改成实例 id、inheritsFrom 改成基础版本，
// 其余字段（mainClass / arguments / libraries 等）原样保留。
func (p Profile) InstanceJSON(instanceID, baseVersion string) ([]byte, error) {
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(p.Raw, &fields); err != nil {
		return nil, fmt.Errorf("解析加载器 profile 失败：%w", err)
	}
	if fields == nil {
		return nil, errors.New("加载器 profile 不是 JSON 对象")
	}
	idJSON, err := json.Marshal(instanceID)
	if err != nil {
		return nil, err
	}
	baseJSON, err := json.Marshal(baseVersion)
	if err != nil {
		return nil, err
	}
	fields["id"] = idJSON
	fields["inheritsFrom"] = baseJSON

	data, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("生成版本描述文件失败：%w", err)
	}
	return append(data, '\n'), nil
}

// optiFineMetaDoc 是 OptiFine 元数据服务的响应结构。
type optiFineMetaDoc struct {
	Download []string `json:"download"`
	File     []struct {
		Name      string `json:"name"`
		MCVersion string `json:"mcversion"`
		Filename  string `json:"filename"`
		Forge     string `json:"forge"`
	} `json:"file"`
}

// fetchOptiFineMeta 拉取 OptiFine 元数据服务。
func (c *Client) fetchOptiFineMeta(ctx context.Context) (optiFineMetaDoc, error) {
	var doc optiFineMetaDoc
	base := strings.TrimSpace(c.Endpoints.OptiFineMetadata)
	if base == "" {
		return doc, errors.New("未配置 OptiFine 元数据地址")
	}
	text, err := c.fetchText(ctx, base)
	if err != nil {
		return doc, err
	}
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return doc, fmt.Errorf("解析 OptiFine 元数据失败：%w", err)
	}
	return doc, nil
}

// optiFineMetadataEntries 返回某个游戏版本在 OptiFine 元数据服务里的条目。
func (c *Client) optiFineMetadataEntries(ctx context.Context, mcVersion string) ([]OptiFineVersion, error) {
	doc, err := c.fetchOptiFineMeta(ctx)
	if err != nil {
		return nil, err
	}
	mc := strings.TrimSpace(mcVersion)
	lookup := optiFineLookupVersion(mc)
	out := make([]OptiFineVersion, 0, 16)
	seen := make(map[string]bool)
	for _, item := range doc.File {
		itemMC := strings.TrimSpace(item.MCVersion)
		if itemMC != mc && itemMC != lookup {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, OptiFineVersion{
			SelfVersion: name,
			Forge:       strings.TrimSpace(item.Forge),
			Filename:    strings.TrimSpace(item.Filename),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return compareOptiFineVersions(out[i].SelfVersion, out[j].SelfVersion) > 0
	})
	return out, nil
}

// sortVersionList 返回按版本号从新到旧排序的新切片（用于 meta 接口顺序不可靠的
// 加载器版本列表）。
func sortVersionList(versions []string) []string {
	out := append([]string(nil), versions...)
	sort.SliceStable(out, func(i, j int) bool {
		return compareVersionStrings(out[i], out[j]) > 0
	})
	return out
}

// compareVersionStrings 比较两个版本号字符串：按数字段与文本段交替比较，
// 数字段按数值比较且大于文本段；带 pre/alpha/beta/rc 等预发布标记的版本低于
// 同主干的正式版。
func compareVersionStrings(a, b string) int {
	tokens := func(s string) []string {
		s = strings.ToLower(strings.TrimSpace(s))
		var out []string
		start := 0
		for i := 0; i < len(s); i++ {
			isDigit := s[i] >= '0' && s[i] <= '9'
			if i > start {
				prevDigit := s[i-1] >= '0' && s[i-1] <= '9'
				if isDigit != prevDigit {
					out = append(out, s[start:i])
					start = i
				}
			}
			if s[i] == '.' || s[i] == '-' || s[i] == '_' || s[i] == '+' {
				if i > start {
					out = append(out, s[start:i])
				}
				start = i + 1
			}
		}
		if start < len(s) {
			out = append(out, s[start:])
		}
		return out
	}
	preRank := func(tok string) int {
		switch {
		case tok == "":
			return 0
		case strings.HasPrefix(tok, "snapshot"):
			return 1
		case strings.HasPrefix(tok, "alpha"):
			return 2
		case strings.HasPrefix(tok, "beta"):
			return 3
		case strings.HasPrefix(tok, "pre"):
			return 4
		case strings.HasPrefix(tok, "rc"):
			return 5
		}
		return 0
	}
	ta, tb := tokens(a), tokens(b)
	for i := 0; i < len(ta) || i < len(tb); i++ {
		var x, y string
		if i < len(ta) {
			x = ta[i]
		}
		if i < len(tb) {
			y = tb[i]
		}
		if x == y {
			continue
		}
		if x == "" {
			return 1
		}
		if y == "" {
			return -1
		}
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		if xerr == nil && yerr == nil {
			if xn < yn {
				return -1
			}
			return 1
		}
		xr, yr := preRank(x), preRank(y)
		if xr != yr {
			if xr == 0 {
				return 1
			}
			if yr == 0 {
				return -1
			}
			if xr < yr {
				return -1
			}
			return 1
		}
		if xerr == nil {
			return 1
		}
		if yerr == nil {
			return -1
		}
		if x < y {
			return -1
		}
		return 1
	}
	return 0
}
