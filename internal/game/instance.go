// Package game 负责扫描 Minecraft 游戏目录，把 versions/ 下的版本文件夹
// 归纳成实例（Instance）列表，供实例管理页使用。
//
// 这里的「实例」= versions/ 下的一个子目录。目录里通常有 <目录名>.json
// （版本 JSON）和 <目录名>.jar（客户端 jar），加载器（Forge / Fabric / …）
// 通过版本 JSON 的 libraries 与 inheritsFrom 继承链识别。
//
// 本包只读磁盘、不修改任何文件，并且全程只用标准库。
package game

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 加载器标识，取值为 Instance.Loader 的合法字符串。
const (
	loaderVanilla      = "vanilla"
	loaderForge        = "forge"
	loaderNeoForge     = "neoforge"
	loaderFabric       = "fabric"
	loaderQuilt        = "quilt"
	loaderOptiFine     = "optifine"
	loaderCleanroom    = "cleanroom"
	loaderLegacyFabric = "legacyfabric"
)

// iconFileName 是实例图标文件名（放在实例目录里）。
const iconFileName = "icon.png"

// ModpackMarkerFile 是整合包导入标记文件名（放在实例目录里）。
// 整合包导入或更新时写入，实例扫描据此判断实例来自整合包。
const ModpackMarkerFile = ".miyin-modpack.json"

// jarExt 是客户端 jar / 模组的扩展名。
const jarExt = ".jar"

// maxChainDepth 限制 inheritsFrom 链的深度，防止环形继承导致扫描挂起。
const maxChainDepth = 16

// Instance 描述一个可启动的游戏实例。
type Instance struct {
	// ID 实例目录名，也是实例在启动器里的唯一标识（通常等于版本 id）。
	ID string `json:"id"`
	// Name 版本 JSON 里的 id；JSON 里没写则退回目录名。
	Name string `json:"name"`
	// Path 实例目录的绝对路径。
	Path string `json:"path"`
	// Version 实际游戏版本号：优先从客户端 jar 识别（对齐 HMCL 的版本探测），
	// 失败时沿 inheritsFrom 找到最底层根版本的 id。
	Version string `json:"version"`
	// Loader 加载器："vanilla" | "forge" | "neoforge" | "fabric" | "quilt" |
	// "optifine" | "cleanroom" | "legacyfabric"。
	Loader string `json:"loader"`
	// LoaderVersion 主加载器的版本号（如 Forge 的 "47.2.0"、Fabric 的 "0.15.11"）；
	// 从版本链的库坐标解析，解析不出时退回版本 id，原版为空。
	LoaderVersion string `json:"loader_version,omitempty"`
	// OptiFine 与主加载器同时安装的 OptiFine 版本（如 "HD_U_G5"）；只装 OptiFine 的
	// 实例 Loader 就是 optifine（版本号看 LoaderVersion），这里为空。
	OptiFine string `json:"optifine,omitempty"`
	// Modpack 是否由整合包导入：实例目录里存在 .miyin-modpack.json 标记文件。
	Modpack bool `json:"modpack,omitempty"`
	// Icon 实例目录里存在 icon.png 时为 "icon.png"，否则为空。
	Icon string `json:"icon"`
	// LastPlayed 最后游玩时间（RFC3339，UTC）：优先取实例目录里启动时写入的
	// .lastplayed 标记，缺失时退回目录的修改时间，都取不到时为空字符串。
	LastPlayed string `json:"last_played"`
	// JavaMajor 版本 JSON 里 javaVersion.majorVersion；0 表示未知。
	JavaMajor int `json:"java_major"`
	// HasJar 实例目录里是否存在 <目录名>.jar。
	HasJar bool `json:"has_jar"`
	// ModCount mods/ 下的 .jar 数量（不递归，不含已禁用的 .jar.disabled）。
	ModCount int `json:"mod_count"`
}

// versionFile 是版本 JSON 里本包关心的字段子集。
type versionFile struct {
	ID           string `json:"id"`
	InheritsFrom string `json:"inheritsFrom"`
	// Jar 启动时实际使用的客户端 jar 的版本 id（加载器补丁用它指向父版本）；
	// 留空时按实例自身或继承链根版本的 jar。
	Jar         string `json:"jar"`
	JavaVersion *struct {
		MajorVersion int `json:"majorVersion"`
	} `json:"javaVersion"`
	Libraries []library `json:"libraries"`
	// gameVersion 是 HMCL 3.17 风格清单里 patches 的 game 组件版本号（基础游戏版本）；
	// 没有 patches 时为空，此时基础游戏版本取继承链最底层节点的 id。
	gameVersion string
}

// library 是版本 JSON 里 libraries 数组的一项（只取判定加载器要用的字段）。
type library struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ValidInstanceID 判断实例 id 是否合法：它会被直接当作目录名与文件名，
// 因此不允许路径分隔符、盘符、「..」与控制字符。
func ValidInstanceID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	if strings.ContainsAny(id, `/\:`) || hasDrivePrefix(id) {
		return false
	}
	if strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// hasDrivePrefix 判断路径是否带 Windows 盘符（如 C:foo）。
func hasDrivePrefix(path string) bool {
	if len(path) < 2 || path[1] != ':' {
		return false
	}
	c := path[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// Scan 扫描 versionsDir 下的每个子目录，返回实例列表。
//
// 版本 JSON 的查找规则：优先 <目录名>/<目录名>.json，否则用目录里唯一的 *.json；
// 找不到 JSON、JSON 解析失败、或目录里有多个互不相关的 JSON 时跳过该目录，
// 单个坏目录不会让整个 Scan 失败。
//
// 返回的实例按 LastPlayed 倒序排在前，其余按 ID 字母序（见 sortInstances）。
// versionsDir 不存在时返回包装了 fs.ErrNotExist 的错误，调用方可用
// errors.Is(err, fs.ErrNotExist) 判断后当作「还没有实例」处理。
func Scan(versionsDir string) ([]Instance, error) {
	entries, err := os.ReadDir(versionsDir)
	if err != nil {
		return nil, fmt.Errorf("game: 读取版本目录 %q 失败: %w", versionsDir, err)
	}

	// Instance.Path 承诺是绝对路径，这里统一成绝对路径。
	root, err := filepath.Abs(versionsDir)
	if err != nil {
		root = versionsDir
	}

	instances := make([]Instance, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		inst, ok := scanInstance(root, entry.Name())
		if !ok {
			continue
		}
		instances = append(instances, inst)
	}

	sortInstances(instances)
	return instances, nil
}

// scanInstance 扫描单个实例目录，ok=false 表示这个目录不是可用实例。
func scanInstance(versionsDir, dirName string) (Instance, bool) {
	dirPath := filepath.Join(versionsDir, dirName)

	jsonPath, ok := findVersionJSON(dirPath, dirName)
	if !ok {
		return Instance{}, false
	}

	self, err := readVersionFile(jsonPath)
	if err != nil {
		return Instance{}, false
	}

	// 沿 inheritsFrom 把整条继承链读出来：Version、Loader、JavaMajor 都要看它。
	chain := collectChain(versionsDir, self)
	gameVersion := detectGameVersion(versionsDir, dirName, chain)

	loader := detectLoader(chainIDs(chain), chainLibraries(chain))
	optiFine := detectOptiFineVersion(chain, gameVersion)
	if loader == loaderOptiFine {
		// 只装 OptiFine 时 Loader 本身就是 optifine（版本号在 LoaderVersion），
		// OptiFine 字段只描述「与主加载器同时安装」的 OptiFine，避免重复展示。
		optiFine = ""
	}
	inst := Instance{
		ID:            dirName,
		Name:          firstNonEmpty(strings.TrimSpace(self.ID), dirName),
		Path:          dirPath,
		Version:       gameVersion,
		Loader:        loader,
		LoaderVersion: detectLoaderVersion(loader, chain, gameVersion),
		OptiFine:      optiFine,
		Modpack:       isRegularFile(filepath.Join(dirPath, ModpackMarkerFile)),
		ModCount:      countJars(filepath.Join(dirPath, "mods")),
		HasJar:        isRegularFile(filepath.Join(dirPath, dirName+jarExt)),
	}

	if isRegularFile(filepath.Join(dirPath, iconFileName)) {
		inst.Icon = iconFileName
	}

	inst.JavaMajor = javaMajorOfChain(chain)
	inst.LastPlayed = lastPlayedOf(dirPath)

	return inst, true
}

// lastPlayedFileName 是实例目录里记录最后游玩时间的标记文件（内容为 Unix 毫秒）。
const lastPlayedFileName = ".lastplayed"

// lastPlayedOf 返回实例的最后游玩时间（RFC3339，UTC）。
//
// 优先读实例目录里的 .lastplayed 标记（启动游戏时写入的 Unix 毫秒时间戳），
// 缺失或内容不可解析时退回目录的修改时间；都取不到时为空字符串。
func lastPlayedOf(dirPath string) string {
	if data, err := os.ReadFile(filepath.Join(dirPath, lastPlayedFileName)); err == nil {
		if ms, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64); err == nil && ms > 0 {
			return time.UnixMilli(ms).UTC().Format(time.RFC3339)
		}
	}
	if info, err := os.Stat(dirPath); err == nil {
		return info.ModTime().UTC().Format(time.RFC3339)
	}
	return ""
}

// findVersionJSON 在实例目录里定位版本 JSON。
//
// 优先 <dir>/<name>.json；否则要求目录里恰好有一个 *.json（多于一个时无法判断
// 哪个是版本 JSON，宁可跳过，不做猜测）。
func findVersionJSON(dir, name string) (string, bool) {
	preferred := filepath.Join(dir, name+".json")
	if isRegularFile(preferred) {
		return preferred, true
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}

	found := ""
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		// 以点开头的文件（.lastplayed、.miyin-modpack.json 等标记）不是版本 JSON。
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		if found != "" {
			// 有多个候选 JSON，无法确定版本 JSON 是哪一个。
			return "", false
		}
		found = filepath.Join(dir, entry.Name())
	}
	if found == "" {
		return "", false
	}
	return found, true
}

// readVersionFile 读取并解析版本 JSON。
//
// HMCL 3.17 风格的清单带 patches 数组（基础游戏与加载器分写在 patches 里），
// 这里先按 HMCL 语义重建为等价的标准版本描述再解析。
func readVersionFile(path string) (versionFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return versionFile{}, err
	}
	resolved, gameVersion, err := ResolveVersionPatches(data)
	if err != nil {
		return versionFile{}, err
	}
	var vf versionFile
	if err := json.Unmarshal(resolved, &vf); err != nil {
		return versionFile{}, err
	}
	vf.gameVersion = gameVersion
	return vf, nil
}

// collectChain 返回从实例自身到最底层的版本 JSON 链。
//
// 父版本按 <versionsDir>/<inheritsFrom>/ 查找。若父版本不在本地磁盘上，
// 用 inheritsFrom 的字面值补一个只有 ID 的节点作为链尾——这样「版本号」与
// 加载器判定仍可工作（例如仅保留 Forge 补丁 JSON 而原版已删除的情况）。
// 环形继承由 seen 集合截断，深度另有 maxChainDepth 兜底。
func collectChain(versionsDir string, self versionFile) []versionFile {
	chain := []versionFile{self}

	seen := make(map[string]bool, 4)
	if id := strings.TrimSpace(self.ID); id != "" {
		seen[id] = true
	}

	cur := self
	for depth := 0; depth < maxChainDepth; depth++ {
		parentID := strings.TrimSpace(cur.InheritsFrom)
		if parentID == "" || seen[parentID] {
			break
		}
		seen[parentID] = true

		parent, ok := loadVersionByID(versionsDir, parentID)
		if !ok {
			chain = append(chain, versionFile{ID: parentID})
			break
		}
		chain = append(chain, parent)
		cur = parent
	}

	return chain
}

// loadVersionByID 按版本 id 在 versions/ 下找同名目录并读出其版本 JSON。
func loadVersionByID(versionsDir, id string) (versionFile, bool) {
	dir := filepath.Join(versionsDir, id)
	jsonPath, ok := findVersionJSON(dir, id)
	if !ok {
		return versionFile{}, false
	}
	vf, err := readVersionFile(jsonPath)
	if err != nil {
		return versionFile{}, false
	}
	return vf, true
}

// rootVersionID 取继承链最底层节点的实际游戏版本号。
//
// HMCL 3.17 风格的根清单没有 inheritsFrom，基础游戏版本写在 patches 的 game 组件里，
// 此时取该组件的版本号；其余情况取最底层节点的 id。
func rootVersionID(chain []versionFile) string {
	if len(chain) == 0 {
		return ""
	}
	root := chain[len(chain)-1]
	if v := strings.TrimSpace(root.gameVersion); v != "" {
		return v
	}
	return strings.TrimSpace(root.ID)
}

// chainIDs 收集继承链上出现过的所有版本 id（自身在前）。
func chainIDs(chain []versionFile) []string {
	ids := make([]string, 0, len(chain)*2)
	for _, vf := range chain {
		if id := strings.TrimSpace(vf.ID); id != "" {
			ids = append(ids, id)
		}
		if parent := strings.TrimSpace(vf.InheritsFrom); parent != "" {
			ids = append(ids, parent)
		}
	}
	return ids
}

// chainLibraries 收集继承链上所有库（子版本在前，父版本在后）。
func chainLibraries(chain []versionFile) []library {
	libs := make([]library, 0, 8)
	for _, vf := range chain {
		libs = append(libs, vf.Libraries...)
	}
	return libs
}

// javaMajorOfChain 沿继承链找第一个非零的 javaVersion.majorVersion。
// 子版本未写 javaVersion 时（常见于加载器补丁 JSON），取父版本的值。
func javaMajorOfChain(chain []versionFile) int {
	for _, vf := range chain {
		if vf.JavaVersion != nil && vf.JavaVersion.MajorVersion > 0 {
			return vf.JavaVersion.MajorVersion
		}
	}
	return 0
}

// detectLoader 根据版本 id 列表与库列表判定加载器。
//
// 判定顺序（先命中先返回）：
//  1. 库名以 net.neoforged 开头，或 id 里含 neoforge → "neoforge"
//  2. 库名以 net.minecraftforge 开头，或 id 里含 forge 且不含 neo → "forge"
//  3. id / 库名 / 库的 maven 地址里含 legacyfabric → "legacyfabric"
//     （必须在 fabric 之前判：LegacyFabric 用的也是 net.fabricmc:fabric-loader）
//  4. 库名以 net.fabricmc:fabric-loader 开头 → "fabric"
//  5. 库名以 org.quiltmc 开头 → "quilt"
//  6. id / 库名里含 optifine → "optifine"
//  7. id / 库名里含 cleanroom → "cleanroom"
//  8. 都不匹配 → "vanilla"
func detectLoader(ids []string, libs []library) string {
	joined := strings.ToLower(strings.Join(ids, "\n"))

	libNames := make([]string, 0, len(libs))
	libURLs := make([]string, 0, len(libs))
	for _, lib := range libs {
		libNames = append(libNames, strings.ToLower(strings.TrimSpace(lib.Name)))
		libURLs = append(libURLs, strings.ToLower(strings.TrimSpace(lib.URL)))
	}
	joinedLibs := strings.Join(libNames, "\n")
	joinedURLs := strings.Join(libURLs, "\n")

	hasLibPrefix := func(prefix string) bool {
		for _, name := range libNames {
			if strings.HasPrefix(name, prefix) {
				return true
			}
		}
		return false
	}

	switch {
	case hasLibPrefix("net.neoforged") || strings.Contains(joined, "neoforge"):
		return loaderNeoForge
	case hasLibPrefix("net.minecraftforge") ||
		(strings.Contains(joined, "forge") && !strings.Contains(joined, "neo")):
		return loaderForge
	case strings.Contains(joined, "legacyfabric") ||
		strings.Contains(joinedLibs, "legacyfabric") ||
		strings.Contains(joinedURLs, "legacyfabric"):
		return loaderLegacyFabric
	case hasLibPrefix("net.fabricmc:fabric-loader"):
		return loaderFabric
	case hasLibPrefix("org.quiltmc"):
		return loaderQuilt
	case strings.Contains(joined, "optifine") || strings.Contains(joinedLibs, "optifine"):
		return loaderOptiFine
	case strings.Contains(joined, "cleanroom") || strings.Contains(joinedLibs, "cleanroom"):
		return loaderCleanroom
	default:
		return loaderVanilla
	}
}

// detectLoaderVersion 解析主加载器的版本号。
//
// 优先从版本链的库坐标里取（如 net.minecraftforge:forge:1.20.1-47.2.0 → 47.2.0、
// net.fabricmc:fabric-loader:0.15.11 → 0.15.11），解析不出时退回版本 id 里
// 常见的命名（如 1.20.4-neoforge-20.4.237）。mcVersion 是实例探测出的游戏
// 版本号，用来去掉库坐标里的游戏版本前缀。原版或无法确定时返回空串。
func detectLoaderVersion(loader string, chain []versionFile, mcVersion string) string {
	if loader == "" || loader == loaderVanilla {
		return ""
	}
	mcVersion = strings.TrimSpace(mcVersion)
	libs := chainLibraries(chain)
	ids := chainIDs(chain)

	switch loader {
	case loaderNeoForge:
		if v := libraryVersion(libs, "net.neoforged:neoforge:"); v != "" {
			return stripGameVersionPrefix(v, mcVersion)
		}
		if v := libraryVersion(libs, "net.neoforged:forge:"); v != "" {
			return stripGameVersionPrefix(v, mcVersion)
		}
		return idVersion(ids, "neoforge-", false)
	case loaderForge:
		if v := libraryVersion(libs, "net.minecraftforge:forge:"); v != "" {
			return stripGameVersionPrefix(v, mcVersion)
		}
		if v := libraryVersion(libs, "net.minecraftforge:fmlloader:"); v != "" {
			return stripGameVersionPrefix(v, mcVersion)
		}
		return idVersion(ids, "forge-", false)
	case loaderFabric, loaderLegacyFabric:
		if v := libraryVersion(libs, "net.fabricmc:fabric-loader:"); v != "" {
			return v
		}
		return idVersion(ids, "fabric-loader-", true)
	case loaderQuilt:
		if v := libraryVersion(libs, "org.quiltmc:quilt-loader:"); v != "" {
			return v
		}
		return idVersion(ids, "quilt-loader-", true)
	case loaderOptiFine:
		if v := optiFineLibraryVersion(libs, mcVersion); v != "" {
			return v
		}
		return optiFineIDVersion(ids)
	case loaderCleanroom:
		if v := libraryVersion(libs, "com.cleanroommc:cleanroom-loader:"); v != "" {
			return v
		}
		if v := libraryVersion(libs, "com.cleanroommc:cleanroom:"); v != "" {
			return v
		}
		return idVersion(ids, "cleanroom-", false)
	}
	return ""
}

// detectOptiFineVersion 解析实例安装的 OptiFine 版本（如 HD_U_G5）。
//
// OptiFine 可以和原版或主加载器（Forge / NeoForge）同时安装，因此这里独立于主
// 加载器判定：优先取库坐标 optifine:OptiFine:<游戏版本>_<版本>，其次取版本 id。
func detectOptiFineVersion(chain []versionFile, mcVersion string) string {
	mcVersion = strings.TrimSpace(mcVersion)
	libs := chainLibraries(chain)
	if v := optiFineLibraryVersion(libs, mcVersion); v != "" {
		return v
	}
	return optiFineIDVersion(chainIDs(chain))
}

// optiFineLibraryVersion 从库坐标里取 OptiFine 版本（去掉前面的游戏版本前缀）。
func optiFineLibraryVersion(libs []library, mcVersion string) string {
	v := libraryVersion(libs, "optifine:optifine:")
	if v == "" {
		return ""
	}
	return stripGameVersionPrefix(v, mcVersion)
}

// optiFineIDVersion 从版本 id 里取 OptiFine 版本（1.12.2-OptiFine_HD_U_G5 →
// HD_U_G5）。两个标记都找不到时返回空串。
func optiFineIDVersion(ids []string) string {
	for _, marker := range []string{"optifine_", "optifine-"} {
		if v := idVersion(ids, marker, false); v != "" {
			return v
		}
	}
	return ""
}

// libraryVersion 取库坐标里 group:artifact 与 prefix 匹配的那条库的版本段
// （冒号分隔的第 3 段）；没有匹配的库时返回空串。
func libraryVersion(libs []library, prefix string) string {
	for _, lib := range libs {
		name := strings.TrimSpace(lib.Name)
		if !strings.HasPrefix(strings.ToLower(name), prefix) {
			continue
		}
		parts := strings.Split(name, ":")
		if len(parts) < 3 {
			continue
		}
		if v := strings.TrimSpace(parts[2]); v != "" {
			return v
		}
	}
	return ""
}

// stripGameVersionPrefix 去掉加载器版本号前面的游戏版本前缀与后缀
// （1.20.1-47.2.0 → 47.2.0、1.7.10-10.13.4.1614-1.7.10 → 10.13.4.1614、
// 1.12.2_HD_U_G5 → HD_U_G5）。
func stripGameVersionPrefix(version, mcVersion string) string {
	v := strings.TrimSpace(version)
	if v == "" || mcVersion == "" {
		return v
	}
	for _, sep := range []string{"-", "_"} {
		if prefix := mcVersion + sep; strings.HasPrefix(v, prefix) && len(v) > len(prefix) {
			v = strings.TrimPrefix(v, prefix)
			break
		}
	}
	for _, sep := range []string{"-", "_"} {
		if suffix := sep + mcVersion; strings.HasSuffix(v, suffix) && len(v) > len(suffix) {
			v = strings.TrimSuffix(v, suffix)
			break
		}
	}
	return strings.TrimSpace(v)
}

// idVersion 取版本 id 里某个标记之后的部分；cutAtDash 为 true 时取到下一个
// '-' 之前（Fabric 的 fabric-loader-<版本>-<游戏版本> 形态）。标记不区分大小写，
// "forge-" 不会命中 "neoforge-" 里的同名片段。
func idVersion(ids []string, marker string, cutAtDash bool) string {
	lowerMarker := strings.ToLower(marker)
	for _, id := range ids {
		text := strings.TrimSpace(id)
		lower := strings.ToLower(text)
		search := 0
		for {
			idx := strings.Index(lower[search:], lowerMarker)
			if idx < 0 {
				break
			}
			idx += search
			if lowerMarker == "forge-" && idx >= len("neo") && lower[idx-len("neo"):idx] == "neo" {
				search = idx + 1
				continue
			}
			rest := strings.TrimSpace(text[idx+len(marker):])
			if cutAtDash {
				if cut := strings.Index(rest, "-"); cut >= 0 {
					rest = rest[:cut]
				}
			}
			rest = strings.TrimSpace(rest)
			if rest != "" {
				return rest
			}
			break
		}
	}
	return ""
}

// sortInstances 对实例列表排序：有 LastPlayed 的按时间倒序在前，
// 其余按 ID 字母序（不区分大小写的近似字母序，完全相同再按字节序定序）。
func sortInstances(instances []Instance) {
	sort.SliceStable(instances, func(i, j int) bool {
		ti, oki := parseLastPlayed(instances[i].LastPlayed)
		tj, okj := parseLastPlayed(instances[j].LastPlayed)

		switch {
		case oki && okj:
			if !ti.Equal(tj) {
				return ti.After(tj)
			}
		case oki:
			return true
		case okj:
			return false
		}
		return lessID(instances[i].ID, instances[j].ID)
	})
}

// parseLastPlayed 解析 LastPlayed 字段；空值或格式错误都视为「没有时间」。
func parseLastPlayed(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// lessID 比较实例 id：先忽略大小写比较，再退回精确字节序，保证排序稳定可复现。
func lessID(a, b string) bool {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la != lb {
		return la < lb
	}
	return a < b
}

// countJars 统计 dir 下 .jar 文件的数量（不递归；跳过子目录与已禁用的 *.jar.disabled）。
// 目录不存在或不可读时返回 0。
func countJars(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), jarExt) {
			count++
		}
	}
	return count
}

// ListDir 列出 dir 下的文件名，可按扩展名过滤（不递归，跳过子目录）。
//
// exts 可写成 ".jar" 或 "jar"，大小写不敏感；不传 exts 表示不过滤。
// 返回的文件名按升序排列（os.ReadDir 天然有序），没有匹配项时返回空切片。
// 目录不存在时返回包装了 fs.ErrNotExist 的错误。
func ListDir(dir string, exts ...string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("game: 读取目录 %q 失败: %w", dir, err)
	}

	want := make(map[string]bool, len(exts))
	for _, ext := range exts {
		ext = strings.ToLower(strings.TrimSpace(ext))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		want[ext] = true
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if len(want) > 0 && !want[strings.ToLower(filepath.Ext(entry.Name()))] {
			continue
		}
		names = append(names, entry.Name())
	}
	return names, nil
}

// isRegularFile 判断 path 是否是存在的普通文件。
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// firstNonEmpty 返回第一个非空字符串。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
