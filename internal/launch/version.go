// Package launch 负责「启动一个 Minecraft 实例」的全部离线逻辑：
//
//	版本 JSON 继承链解析与合并（inheritsFrom）→ 规则求值（rules）→ classpath 与
//	natives 解析 → JVM / 游戏参数装配（占位符替换）→ 启动进程、合并 stdout/stderr
//	成逐行日志 → 退出后判定是否真的启动过、找 crash-report 并分析崩溃原因。
//
// 行为对齐 HMCL：DefaultLauncher（参数装配）、GameInstanceManifest.merge（继承合并）、
// CompatibilityRule（规则求值）、Library（库与 natives 分类）、LauncherHelper（测试模式）。
// 只依赖标准库，不联网；所有磁盘操作都基于调用方传入的 GameDir，方便用 t.TempDir 做离线单测。
package launch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
)

// 版本 JSON 里的操作系统名（rules.os.name）。
const (
	osWindows = "windows"
	osLinux   = "linux"
	osOSX     = "osx"
)

// 规则动作。
const (
	actionAllow    = "allow"
	actionDisallow = "disallow"
)

// maxChainDepth 是 inheritsFrom 继承链的深度上限（与 game 包、HMCL 保持一致），
// 防止环形继承导致启动挂起。
const maxChainDepth = 16

// downloadInfo 是版本 JSON 里的一处下载描述。
type downloadInfo struct {
	Path string `json:"path"`
	URL  string `json:"url"`
	SHA1 string `json:"sha1"`
	Size int64  `json:"size"`
}

// assetIndexInfo 是版本 JSON 的 assetIndex 段。
type assetIndexInfo struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	SHA1      string `json:"sha1"`
	Size      int64  `json:"size"`
	TotalSize int64  `json:"totalSize"`
}

// libraryDownloads 是依赖库的下载信息。
type libraryDownloads struct {
	Artifact    *downloadInfo           `json:"artifact"`
	Classifiers map[string]downloadInfo `json:"classifiers"`
}

// logConfigFile 是版本 JSON 里 logging.<键>.file 的下载信息。
type logConfigFile struct {
	// ID 是日志配置文件名（官方清单为 client-1.12.xml），本地路径为 assets/log_configs/<ID>。
	ID   string `json:"id"`
	URL  string `json:"url"`
	SHA1 string `json:"sha1"`
	Size int64  `json:"size"`
}

// loggingInfo 是版本 JSON 里 logging 段的一项。官方清单只提供 client 一项。
type loggingInfo struct {
	// Argument 是启动时要追加的 JVM 参数，形如 -Dlog4j.configurationFile=${path}。
	Argument string        `json:"argument"`
	Type     string        `json:"type"`
	File     logConfigFile `json:"file"`
}

// extractRules 是 natives 包的解压排除规则。
type extractRules struct {
	Exclude []string `json:"exclude"`
}

// library 是版本 JSON 里 libraries 数组的一项。
type library struct {
	Name      string            `json:"name"`
	URL       string            `json:"url"`
	Downloads *libraryDownloads `json:"downloads"`
	Natives   map[string]string `json:"natives"`
	Rules     []rule            `json:"rules"`
	Extract   *extractRules     `json:"extract"`
}

// ruleOS 是规则里的操作系统条件。
type ruleOS struct {
	Name    string `json:"name"`    // windows / linux / osx
	Arch    string `json:"arch"`    // x86 / x86_64 / arm64（也可写成正则）
	Version string `json:"version"` // 系统版本正则
}

// rule 是一条兼容性规则。
type rule struct {
	Action   string          `json:"action"`
	OS       *ruleOS         `json:"os"`
	Features map[string]bool `json:"features"`
}

// argument 是 arguments.game / arguments.jvm 里的一项：要么是一个纯字符串，
// 要么是带 rules 的对象 { "rules": [...], "value": "..." 或 ["..."] }。
//
// 官方清单中也出现过将 value 写作 values 的兼容写法（HMCL 的 RuledArgument 同样识别），
// 此处一并支持。
type argument struct {
	Rules  []rule
	Values []string
}

// UnmarshalJSON 兼容「字符串」与「带 rules 的对象」两种写法。
func (a *argument) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		a.Values = []string{s}
		return nil
	}

	var obj struct {
		Rules  []rule          `json:"rules"`
		Value  json.RawMessage `json:"value"`
		Values json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return err
	}
	a.Rules = obj.Rules

	raw := obj.Value
	if len(raw) == 0 {
		raw = obj.Values
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	if raw[0] == '[' {
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			return err
		}
		a.Values = list
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	a.Values = []string{s}
	return nil
}

// javaVersion 是版本 JSON 的 javaVersion 段。
type javaVersion struct {
	Component    string `json:"component"`
	MajorVersion int    `json:"majorVersion"`
}

// arguments 是版本 JSON 的 arguments 段（1.13+ 才有）。
type arguments struct {
	Game []argument `json:"game"`
	JVM  []argument `json:"jvm"`
}

// versionJSON 是版本描述文件里启动需要的字段子集。
type versionJSON struct {
	ID                 string                 `json:"id"`
	InheritsFrom       string                 `json:"inheritsFrom"`
	Type               string                 `json:"type"`
	MainClass          string                 `json:"mainClass"`
	MinecraftArguments string                 `json:"minecraftArguments"`
	Arguments          *arguments             `json:"arguments"`
	Libraries          []library              `json:"libraries"`
	Logging            map[string]loggingInfo `json:"logging"`
	AssetIndex         *assetIndexInfo        `json:"assetIndex"`
	Assets             string                 `json:"assets"`
	JavaVersion        *javaVersion           `json:"javaVersion"`
	Downloads          *struct {
		Client *downloadInfo `json:"client"`
	} `json:"downloads"`
	ReleaseTime string `json:"releaseTime"`
	Time        string `json:"time"`
	// Jar 指定客户端 jar 用哪个版本的（加载器补丁版本常常没有自己的 jar）。
	Jar string `json:"jar"`
	// gameVersion 是 HMCL 3.17 风格清单里 patches 的 game 组件版本号（基础游戏版本）；
	// 没有 patches 时为空，此时基础游戏版本取继承链最底层节点的 id。
	gameVersion string
}

// environment 是规则求值用的主机环境。
type environment struct {
	OS        string          // windows / linux / osx
	Arch      string          // x86_64 / x86 / arm64
	Bits      string          // "64" / "32"，展开 natives 里的 ${arch}
	OSVersion string          // 系统版本；未知时为空（此时忽略 os.version 规则）
	Features  map[string]bool // 特性开关；没列出的特性视为 false
}

// hostEnvironment 返回当前运行平台的环境。
func hostEnvironment(features map[string]bool) environment {
	return environment{
		OS:        hostOS(),
		Arch:      hostArch(),
		Bits:      hostArchBits(),
		OSVersion: systemVersionOf(),
		Features:  features,
	}
}

// hostOS 把 runtime.GOOS 映射成版本 JSON 里的操作系统名。
func hostOS() string {
	switch runtime.GOOS {
	case "windows":
		return osWindows
	case "darwin":
		return osOSX
	default:
		return osLinux
	}
}

// hostArch 把 runtime.GOARCH 映射成版本 JSON 里的架构名。
func hostArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64"
	case "386":
		return "x86"
	case "arm64":
		return "arm64"
	default:
		return runtime.GOARCH
	}
}

// hostArchBits 返回当前进程的位数（32 / 64），用于展开 natives 里的 ${arch}。
func hostArchBits() string {
	return strconv.Itoa(strconv.IntSize)
}

// normalizeOS 把外部传入的操作系统名归一到 windows / linux / osx。
func normalizeOS(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "windows", "win":
		return osWindows
	case "osx", "macos", "darwin", "mac":
		return osOSX
	case "linux":
		return osLinux
	default:
		return strings.ToLower(strings.TrimSpace(name))
	}
}

// normalizeArchName 把架构名归一到 x86_64 / x86 / arm64。
func normalizeArchName(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "amd64", "x86_64", "x86-64", "x8664", "x64", "ia32e", "em64t", "intel64":
		return "x86_64"
	case "x86", "x86-32", "x86_32", "i386", "i486", "i586", "i686", "ia32", "x32":
		return "x86"
	case "arm64", "aarch64":
		return "arm64"
	default:
		return strings.ToLower(strings.TrimSpace(name))
	}
}

// ruleAllows 按 HMCL CompatibilityRule.appliesToCurrentEnvironment 的语义求值：
//
//   - 没有 rules：允许；
//   - 有 rules：从「不允许」起算，逐条应用命中的规则，把结果更新为该规则的 action
//     （后命中的覆盖先命中的），最终结果为 allow 才允许。
//
// 这与官方启动器一致：只写 disallow 规则而没有匹配的 allow 规则时，结果为不允许。
// 缺少 action 字段的规则按 allow 处理。
func ruleAllows(rules []rule, e environment) bool {
	if len(rules) == 0 {
		return true
	}
	allowed := false
	for _, r := range rules {
		if !ruleMatches(r, e) {
			continue
		}
		allowed = !strings.EqualFold(strings.TrimSpace(r.Action), actionDisallow)
	}
	return allowed
}

// ruleMatches 判断单条规则的条件是否命中当前环境。
func ruleMatches(r rule, e environment) bool {
	if r.OS != nil && !osRestrictionAllows(r.OS, e) {
		return false
	}
	for name, want := range r.Features {
		// 没有提供的特性按 false 处理（对齐 HMCL：supportedFeatures.get(name) 为 null
		// 时不等于 true）。
		if e.Features[name] != want {
			return false
		}
	}
	return true
}

// osRestrictionAllows 判断规则的 os 条件是否满足。
//
// 支持三种写法：
//   - os.name：windows / linux / osx；也兼容模组包里把 os 与 arch 写在一起的
//     "windows-x86_64" 这种合并写法（对齐 HMCL OSRestriction.allow 的处理）；
//   - os.arch：x86 / x86_64 / arm64 / amd64 等，先归一化再比；带正则元字符时按正则全匹配；
//   - os.version：系统版本正则；系统版本未知时忽略该条件（避免误判）。
func osRestrictionAllows(osRule *ruleOS, e environment) bool {
	if name := strings.TrimSpace(osRule.Name); name != "" {
		// "windows-x86_64" / "linux-arm64" 这类合并写法。
		if parts := strings.SplitN(name, "-", 2); len(parts) == 2 {
			osName, archName := normalizeOS(parts[0]), normalizeArchName(parts[1])
			if osName != "" && archName != "" && knownOS(osName) && knownArch(archName) {
				return osName == e.OS && archName == e.Arch
			}
		}
		if normalizeOS(name) != e.OS {
			return false
		}
	}
	if arch := strings.TrimSpace(osRule.Arch); arch != "" {
		if !archAllows(arch, e.Arch) {
			return false
		}
	}
	if version := strings.TrimSpace(osRule.Version); version != "" && e.OSVersion != "" {
		re, err := regexp.Compile(version)
		if err == nil && !re.MatchString(e.OSVersion) {
			return false
		}
	}
	return true
}

// knownOS 判断 name 是否为已知的操作系统名。
func knownOS(name string) bool {
	switch name {
	case osWindows, osLinux, osOSX:
		return true
	}
	return false
}

// knownArch 判断 name 是否为已知的架构名。
func knownArch(name string) bool {
	switch name {
	case "x86_64", "x86", "arm64", "arm32":
		return true
	}
	return false
}

// archAllows 判断规则的 os.arch 是否匹配当前架构。
//
// 官方清单里的写法（x86 / x86_64 / arm64）与各家别名（amd64 / aarch64 …）先归一化再比；
// 带正则元字符的写法（如 "x86.*"）按正则全匹配，对齐 HMCL 用 Pattern.matches 的语义。
func archAllows(pattern, hostArch string) bool {
	if strings.ContainsAny(pattern, `.*+?()[]{}|^$\`) {
		re, err := regexp.Compile("^(?:" + pattern + ")$")
		if err != nil {
			return false
		}
		return re.MatchString(hostArch)
	}
	return normalizeArchName(pattern) == normalizeArchName(hostArch)
}

// loadVersionChain 从 <gameDir>/versions/<id>/<id>.json 出发，沿 inheritsFrom 收集
// 整条继承链，返回「子在前、根在后」的版本列表。
//
// 深度上限 maxChainDepth；环形继承、缺失父版本、JSON 解析失败都返回带中文说明的错误。
func loadVersionChain(gameDir, id string) ([]versionJSON, error) {
	versionsDir := filepath.Join(gameDir, "versions")
	chain := make([]versionJSON, 0, 4)
	seen := make(map[string]bool, 4)

	cur := id
	for depth := 0; ; depth++ {
		if depth >= maxChainDepth {
			return nil, fmt.Errorf("版本继承链超过 %d 层（%s），可能存在环形继承，请检查版本描述文件", maxChainDepth, id)
		}
		if seen[cur] {
			return nil, fmt.Errorf("版本 %s 的 inheritsFrom 存在环形继承（重新指向 %s），请检查版本描述文件", id, cur)
		}
		seen[cur] = true

		v, err := readVersionByID(versionsDir, cur)
		if err != nil {
			if depth == 0 {
				return nil, fmt.Errorf("实例 %s 的版本描述文件不可用：%v，请重新安装该版本", id, err)
			}
			return nil, fmt.Errorf("版本 %s 继承的父版本 %s 不可用：%v，请重新安装该版本", id, cur, err)
		}
		chain = append(chain, v)

		parent := strings.TrimSpace(v.InheritsFrom)
		if parent == "" {
			break
		}
		cur = parent
	}
	return chain, nil
}

// readVersionByID 读出 versions/<id>/ 下的版本 JSON。
//
// 定位规则与 game.Scan 一致：优先 <id>.json，否则用目录里唯一的 *.json。
// HMCL 3.17 风格的清单带 patches 数组（基础游戏与加载器分写在 patches 里），
// 这里先按 HMCL 语义重建为等价的标准版本描述再解析。
func readVersionByID(versionsDir, id string) (versionJSON, error) {
	dir := filepath.Join(versionsDir, id)
	path, ok := findVersionJSON(dir, id)
	if !ok {
		return versionJSON{}, fmt.Errorf("缺少 %s", filepath.Join(dir, id+".json"))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return versionJSON{}, fmt.Errorf("读取 %s 失败：%v", path, err)
	}
	resolved, gameVersion, err := game.ResolveVersionPatches(data)
	if err != nil {
		return versionJSON{}, fmt.Errorf("解析 %s 失败：%v", filepath.Base(path), err)
	}
	var v versionJSON
	if err := json.Unmarshal(resolved, &v); err != nil {
		return versionJSON{}, fmt.Errorf("解析 %s 失败：%v", filepath.Base(path), err)
	}
	v.gameVersion = gameVersion
	return v, nil
}

// findVersionJSON 在实例目录里定位版本 JSON（与 game 包同一套规则）。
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
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		if found != "" {
			// 有多个候选 JSON，无法确定版本 JSON 是哪一个。
			return "", false
		}
		found = filepath.Join(dir, entry.Name())
	}
	return found, found != ""
}

// chainRootVersion 返回继承链最底层节点的实际游戏版本号。
//
// HMCL 3.17 风格的根清单没有 inheritsFrom，基础游戏版本写在 patches 的 game 组件里
// （重建版本描述时记在 gameVersion 上）；其余情况取最底层节点的 id。
func chainRootVersion(chain []versionJSON) string {
	if len(chain) == 0 {
		return ""
	}
	root := chain[len(chain)-1]
	if v := strings.TrimSpace(root.gameVersion); v != "" {
		return v
	}
	return strings.TrimSpace(root.ID)
}

// mergeChain 把继承链（子在前、根在后）合并成一份完整的版本描述。
//
// 合并语义对齐 HMCL GameInstanceManifest.merge(parent)：
//   - 标量字段（mainClass / minecraftArguments / assets / assetIndex / javaVersion /
//     type / downloads / jar）子版本优先，子版本没写才用父版本；
//   - libraries 子在前、父在后，按 group:artifact:classifier 去重（子优先）；
//   - arguments.game / arguments.jvm 父在前、子在后（HMCL 用 Arguments.merge(parent, child)）。
func mergeChain(chain []versionJSON) versionJSON {
	if len(chain) == 0 {
		return versionJSON{}
	}
	merged := chain[len(chain)-1] // 从根版本开始
	for i := len(chain) - 2; i >= 0; i-- {
		merged = mergeChild(merged, chain[i])
	}
	return merged
}

// mergeChild 把子版本 child 覆盖到已经合并好的父版本 parent 上。
func mergeChild(parent, child versionJSON) versionJSON {
	out := parent
	if child.ID != "" {
		out.ID = child.ID
	}
	if child.MainClass != "" {
		out.MainClass = child.MainClass
	}
	if child.MinecraftArguments != "" {
		out.MinecraftArguments = child.MinecraftArguments
	}
	if child.Assets != "" {
		out.Assets = child.Assets
	}
	if child.AssetIndex != nil {
		out.AssetIndex = child.AssetIndex
	}
	if child.JavaVersion != nil && child.JavaVersion.MajorVersion > 0 {
		out.JavaVersion = child.JavaVersion
	}
	if child.Type != "" {
		out.Type = child.Type
	}
	if child.ReleaseTime != "" {
		out.ReleaseTime = child.ReleaseTime
	}
	if child.Time != "" {
		out.Time = child.Time
	}
	if child.Jar != "" {
		out.Jar = child.Jar
	}
	if child.Downloads != nil && child.Downloads.Client != nil {
		out.Downloads = child.Downloads
	}
	if child.Logging != nil {
		// 子版本显式写了 logging 段就以它为准：LiteLoader 等加载器补丁会用空的
		// logging 段关闭官方日志配置。
		out.Logging = child.Logging
	}
	out.Arguments = mergeArguments(parent.Arguments, child.Arguments)
	out.Libraries = mergeLibraries(child.Libraries, parent.Libraries)
	// 合并完成后清空 inheritsFrom：后续逻辑都按「已合并完成的版本」处理。
	out.InheritsFrom = ""
	return out
}

// mergeArguments 合并父子版本的 arguments：父在前、子在后（HMCL Arguments.merge）。
func mergeArguments(parent, child *arguments) *arguments {
	if parent == nil && child == nil {
		return nil
	}
	out := &arguments{}
	if parent != nil {
		out.Game = append(out.Game, parent.Game...)
		out.JVM = append(out.JVM, parent.JVM...)
	}
	if child != nil {
		out.Game = append(out.Game, child.Game...)
		out.JVM = append(out.JVM, child.JVM...)
	}
	return out
}

// mergeLibraries 合并父子版本的 libraries：子在前、父在后，按 group:artifact:classifier
// 去重（子优先）。同一个库出现两次时保留先出现的那个（子版本的下载信息优先）。
func mergeLibraries(child, parent []library) []library {
	if len(child) == 0 && len(parent) == 0 {
		return nil
	}
	out := make([]library, 0, len(child)+len(parent))
	seen := make(map[string]bool, len(child)+len(parent))
	add := func(libs []library) {
		for _, lib := range libs {
			key := libraryKey(lib)
			if key != "" {
				if seen[key] {
					continue
				}
				seen[key] = true
			}
			out = append(out, lib)
		}
	}
	add(child)
	add(parent)
	return out
}

// libraryKey 取一条库的去重键：group:artifact:classifier（版本号不参与，
// 因此同一个库的多个版本只保留先出现的那条，对齐 HMCL 的库去重语义）。
func libraryKey(lib library) string {
	name := strings.TrimSpace(lib.Name)
	if name == "" {
		return ""
	}
	if at := strings.LastIndex(name, "@"); at >= 0 {
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return strings.TrimSpace(lib.Name)
	}
	key := parts[0] + ":" + parts[1]
	if len(parts) >= 4 && strings.TrimSpace(parts[3]) != "" {
		key += ":" + strings.TrimSpace(parts[3])
	}
	return key
}

// isRegularFile 判断 path 是否是存在的普通文件。
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// clientLogging 取出合并后版本描述里的 logging.client（没有配置时第二个返回值为 false）。
//
// 官方清单从 1.7 起带这一项：file 是日志配置文件（安装到 assets/log_configs/<id>），
// argument 是启动时要追加的 JVM 参数（形如 -Dlog4j.configurationFile=${path}）。
func clientLogging(v versionJSON) (loggingInfo, bool) {
	if len(v.Logging) == 0 {
		return loggingInfo{}, false
	}
	info, ok := v.Logging["client"]
	if !ok {
		return loggingInfo{}, false
	}
	info.File.ID = strings.TrimSpace(info.File.ID)
	info.Argument = strings.TrimSpace(info.Argument)
	return info, true
}
