package instance

import (
	"fmt"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// InstalledLoader 是实例版本链上识别出的一个加载器。
type InstalledLoader struct {
	// Kind 加载器类型：fabric / quilt / legacyfabric / forge / neoforge /
	// optifine / cleanroom。
	Kind string `json:"kind"`
	// Version 加载器版本号（解析不出时为空）。
	Version string `json:"version"`
	// ID 识别出该加载器的版本 id。
	ID string `json:"id"`
}

// InstanceDetail 是实例设置页需要的实例详情。
type InstanceDetail struct {
	Instance game.Instance `json:"instance"`
	// JavaMajor 版本描述文件要求的 Java 主版本（0 表示未写明）。
	JavaMajor int `json:"java_major"`
	// JavaRequirementMajor 按游戏版本号推断的 Java 主版本。
	JavaRequirementMajor int              `json:"java_requirement_major"`
	Settings             InstanceSettings `json:"settings"`
	// Loaders 版本链上识别出的加载器（子版本在前）。
	Loaders []InstalledLoader `json:"loaders"`
	// ContentCounts 各类内容的数量：mods / resourcepacks / shaderpacks /
	// worlds / screenshots。
	ContentCounts map[string]int `json:"content_counts"`
	// SizeBytes 实例目录大小（字节，尽力统计）。
	SizeBytes int64 `json:"size_bytes"`
}

// Detail 返回实例详情：扫描结果、加载器、独立设置、内容数量与目录大小。
func (m *Manager) Detail(id string) (InstanceDetail, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return InstanceDetail{}, fmt.Errorf("未指定实例")
	}
	if !game.ValidInstanceID(id) {
		return InstanceDetail{}, fmt.Errorf("实例 id %q 非法", id)
	}
	instances, err := game.Scan(m.versionsDir())
	if err != nil {
		return InstanceDetail{}, err
	}
	var found *game.Instance
	for i := range instances {
		if instances[i].ID == id {
			found = &instances[i]
			break
		}
	}
	if found == nil {
		return InstanceDetail{}, fmt.Errorf("未找到实例 %s", id)
	}

	settings, err := m.store.Get(id)
	if err != nil {
		settings = DefaultSettings()
	}
	chain := m.versionChain(id)

	content, err := m.Content(id)
	if err != nil {
		return InstanceDetail{}, err
	}
	counts := map[string]int{
		KindMods:         len(content.Mods),
		KindResourcePack: len(content.ResourcePacks),
		KindShaderPack:   len(content.ShaderPacks),
		KindWorlds:       len(content.Worlds),
		KindScreenshots:  len(content.Screenshots),
	}

	return InstanceDetail{
		Instance:             *found,
		JavaMajor:            found.JavaMajor,
		JavaRequirementMajor: java.RequiredMajorForGameVersion(found.Version),
		Settings:             settings,
		Loaders:              detectLoaders(chain, found.Version),
		ContentCounts:        counts,
		SizeBytes:            dirSize(found.Path),
	}, nil
}

// chainEntry 是继承链上的一环。
type chainEntry struct {
	id      string
	version versionJSON
}

// versionChain 沿 inheritsFrom 读取实例的版本描述链（子在前、根在后）。
// 读取失败或环形继承时返回已经读到的部分，不报错。
func (m *Manager) versionChain(id string) []chainEntry {
	chain := make([]chainEntry, 0, 4)
	seen := make(map[string]bool, 4)
	current := id
	for depth := 0; depth < maxChainDepth; depth++ {
		if current == "" || seen[current] {
			break
		}
		seen[current] = true
		path, ok := versionJSONPath(m.InstanceDir(current), current)
		if !ok {
			break
		}
		v, err := readVersionJSON(path)
		if err != nil {
			break
		}
		chain = append(chain, chainEntry{id: current, version: v})
		current = strings.TrimSpace(v.InheritsFrom)
	}
	return chain
}

// detectLoaders 从版本链上识别加载器：每一环独立判定，识别出的加载器按
// 「子版本在前」的顺序返回。同一条版本描述里可以同时有主加载器与 OptiFine
// （Forge + OptiFine 的补丁写在 Forge 的版本 JSON 里），因此一环可以返回多条。
// mcVersion 是实例探测出的游戏版本号，用于去掉库坐标里的游戏版本前缀。
func detectLoaders(chain []chainEntry, mcVersion string) []InstalledLoader {
	out := make([]InstalledLoader, 0, 2)
	seen := map[string]bool{}
	mcVersion = strings.TrimSpace(mcVersion)
	if mcVersion == "" && len(chain) > 0 {
		mcVersion = chain[len(chain)-1].id
	}
	for _, entry := range chain {
		for _, loader := range detectLoadersOfEntry(entry.id, entry.version.Libraries, mcVersion) {
			key := loader.Kind + "/" + loader.ID
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, loader)
		}
	}
	return out
}

// detectLoadersOfEntry 判定单条版本描述里装有哪些加载器并解析版本号。
//
// 主加载器按 neoforge → forge → legacyfabric → fabric → quilt → cleanroom 的顺序
// 判定（与 internal/game 的实例扫描一致），OptiFine 单独判定并排在主加载器之后。
// 版本号优先从库的 Maven 坐标里取（net.fabricmc:fabric-loader:<版本>），其次从
// 版本 id 里取。Forge 的库版本带游戏版本前缀（1.20.1-47.2.0），OptiFine 的带游戏
// 版本前缀（1.12.2_HD_U_G5），这里去掉前缀只留加载器版本。
func detectLoadersOfEntry(id string, libs []versionLibrary, mcVersion string) []InstalledLoader {
	lowerID := strings.ToLower(strings.TrimSpace(id))

	libNames := make([]string, 0, len(libs))
	libURLs := make([]string, 0, len(libs))
	for _, lib := range libs {
		libNames = append(libNames, strings.ToLower(strings.TrimSpace(lib.Name)))
		libURLs = append(libURLs, strings.ToLower(strings.TrimSpace(lib.URL)))
	}
	joinedNames := strings.Join(libNames, "\n")
	joinedURLs := strings.Join(libURLs, "\n")

	hasLibPrefix := func(prefix string) bool {
		for _, name := range libNames {
			if strings.HasPrefix(name, prefix) {
				return true
			}
		}
		return false
	}
	// libVersion 取坐标里 group:artifact 匹配的那条库的版本段（第 3 段）。
	libVersion := func(prefix string) string {
		for _, lib := range libs {
			name := strings.TrimSpace(lib.Name)
			lower := strings.ToLower(name)
			if !strings.HasPrefix(lower, prefix) {
				continue
			}
			parts := strings.Split(name, ":")
			if len(parts) >= 3 {
				return stripMCVersion(strings.TrimSpace(parts[2]), mcVersion)
			}
		}
		return ""
	}

	out := make([]InstalledLoader, 0, 2)
	switch {
	case hasLibPrefix("net.neoforged") || strings.Contains(lowerID, "neoforge"):
		version := libVersion("net.neoforged:neoforge:")
		if version == "" {
			version = libVersion("net.neoforged:forge:")
		}
		if version == "" {
			version = idSuffix(id, "neoforge-")
		}
		out = append(out, InstalledLoader{Kind: "neoforge", Version: version, ID: id})

	case hasLibPrefix("net.minecraftforge") || (strings.Contains(lowerID, "forge") && !strings.Contains(lowerID, "neo")):
		version := libVersion("net.minecraftforge:forge:")
		if version == "" {
			version = libVersion("net.minecraftforge:fmlloader:")
		}
		if version == "" {
			version = idSuffix(id, "forge-")
		}
		out = append(out, InstalledLoader{Kind: "forge", Version: version, ID: id})

	case strings.Contains(lowerID, "legacyfabric") ||
		strings.Contains(joinedNames, "legacyfabric") ||
		strings.Contains(joinedURLs, "legacyfabric"):
		version := libVersion("net.fabricmc:fabric-loader:")
		if version == "" {
			version = idSuffix(id, "fabric-loader-")
		}
		out = append(out, InstalledLoader{Kind: "legacyfabric", Version: version, ID: id})

	case hasLibPrefix("net.fabricmc:fabric-loader"):
		version := libVersion("net.fabricmc:fabric-loader:")
		if version == "" {
			version = idSuffix(id, "fabric-loader-")
		}
		out = append(out, InstalledLoader{Kind: "fabric", Version: version, ID: id})

	case hasLibPrefix("org.quiltmc"):
		version := libVersion("org.quiltmc:quilt-loader:")
		if version == "" {
			version = idSuffix(id, "quilt-loader-")
		}
		out = append(out, InstalledLoader{Kind: "quilt", Version: version, ID: id})

	case strings.Contains(lowerID, "cleanroom") || strings.Contains(joinedNames, "cleanroom"):
		out = append(out, InstalledLoader{Kind: "cleanroom", Version: "", ID: id})
	}

	// OptiFine 的补丁库是 optifine:OptiFine（launchwrapper 库不算），
	// 只装 OptiFine 的实例没有主加载器，这里补上它。
	if strings.Contains(lowerID, "optifine") || strings.Contains(joinedNames, "optifine") {
		version := libVersion("optifine:optifine:")
		if version == "" {
			version = idSuffix(id, "optifine_")
		}
		if version == "" {
			version = idSuffix(id, "optifine-")
		}
		out = append(out, InstalledLoader{Kind: "optifine", Version: version, ID: id})
	}
	return out
}

// stripMCVersion 去掉加载器版本号前面的游戏版本前缀与后缀
// （1.20.1-47.2.0 → 47.2.0、1.12.2_HD_U_G5 → HD_U_G5、
// 1.7.10-10.13.4.1614-1.7.10 → 10.13.4.1614）。
func stripMCVersion(version, mcVersion string) string {
	v := strings.TrimSpace(version)
	if mcVersion == "" {
		return v
	}
	for _, sep := range []string{"-", "_"} {
		prefix := mcVersion + sep
		if strings.HasPrefix(v, prefix) && len(v) > len(prefix) {
			v = strings.TrimPrefix(v, prefix)
			break
		}
	}
	for _, sep := range []string{"-", "_"} {
		suffix := sep + mcVersion
		if strings.HasSuffix(v, suffix) && len(v) > len(suffix) {
			v = strings.TrimSuffix(v, suffix)
			break
		}
	}
	return v
}

// idSuffix 取版本 id 里某个标记之后的部分（标记本身不区分大小写），
// 找不到标记时返回空串。
func idSuffix(id, marker string) string {
	lower := strings.ToLower(id)
	idx := strings.Index(lower, strings.ToLower(marker))
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(id[idx+len(marker):])
	// Fabric 的版本 id 形如 fabric-loader-0.15.11-1.20.1：取到下一个 '-' 之前。
	if strings.HasPrefix(strings.ToLower(marker), "fabric-loader-") ||
		strings.HasPrefix(strings.ToLower(marker), "quilt-loader-") {
		if cut := strings.Index(rest, "-"); cut > 0 {
			return rest[:cut]
		}
	}
	return rest
}
