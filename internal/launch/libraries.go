package launch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// 这一组负责「把版本 JSON 里的 libraries 变成 classpath 与 natives 解压清单」。
//
// 判定规则对齐 HMCL Library：
//   - rules 允许的库才参与；
//   - 旧式「纯 natives 库」（没有 artifact，只有 natives 映射 / native 分类器包，
//     例如 1.7.10 的 org.lwjgl.lwjgl:lwjgl-platform:2.9.1）不进 classpath，
//     只把它的平台分类器包解压到 natives 目录；
//   - 其余库按 <gameDir>/libraries/<maven path> 找 jar，文件存在才进 classpath；
//   - 1.19+ 的原生库就是普通库条目（名字里带 :natives-windows 分类器），
//     它们的 artifact 既进 classpath 也会被解压到 natives 目录。

// libraryEntry 是一条库在启动阶段的解析结果。
type libraryEntry struct {
	lib library
	// jarPath 是 <gameDir>/libraries/<maven path> 的本地路径；空表示这条库没有可用的
	// jar 路径（例如坐标写坏了）。
	jarPath string
	// pureNative 表示这条库是「纯 natives 库」：不进 classpath。
	pureNative bool
}

// resolveLibraries 按 rules 过滤，并算出每条库的本地 jar 路径。
func resolveLibraries(libs []library, librariesDir string, e environment) []libraryEntry {
	out := make([]libraryEntry, 0, len(libs))
	for _, lib := range libs {
		if !ruleAllows(lib.Rules, e) {
			continue
		}
		entry := libraryEntry{lib: lib, pureNative: isPureNativeLibrary(lib)}
		if !entry.pureNative {
			entry.jarPath = libraryJarPath(lib, librariesDir)
		}
		out = append(out, entry)
	}
	return out
}

// isPureNativeLibrary 判断一条库是不是「纯 natives 库」。
//
// 判据：没有 downloads.artifact，但带 natives 映射或 native 分类器包。
// 这类库根本没有普通依赖库的 jar（1.7.10 的 lwjgl-platform / jinput-platform /
// twitch-platform 都是这样），所以不能进 classpath，只能解压它的分类器包。
//
// 注意：如果一个库既有 artifact 又有 natives 映射（少数模组包会这么写），
// 这里仍然把它当普通库（artifact 进 classpath），同时照样解压它的分类器包——
// 比 HMCL 的 `natives != null 即视为 native` 更宽松，避免丢弃包含类的 jar。
func isPureNativeLibrary(lib library) bool {
	if lib.Downloads != nil && lib.Downloads.Artifact != nil {
		return false
	}
	if len(lib.Natives) > 0 {
		return true
	}
	if lib.Downloads != nil {
		for cls := range lib.Downloads.Classifiers {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(cls)), "native") {
				return true
			}
		}
	}
	return false
}

// libraryJarPath 算出一条库的本地 jar 路径。
//
// 优先取 downloads.artifact.path（官方清单都会给出），缺失时按 Maven 坐标推导
// （老式只写 name 的库）。
func libraryJarPath(lib library, librariesDir string) string {
	rel := ""
	if lib.Downloads != nil && lib.Downloads.Artifact != nil {
		rel = strings.TrimSpace(lib.Downloads.Artifact.Path)
	}
	if rel == "" {
		rel = mavenPath(lib.Name)
	}
	if rel == "" {
		return ""
	}
	path, err := resolveUnder(librariesDir, rel)
	if err != nil {
		return ""
	}
	return path
}

// modLauncherMain 是 Forge / NeoForge 1.17+ 的主类（ModLauncher）。
const modLauncherMain = "cpw.mods.modlauncher.Launcher"

// optiFineClasspath 在 Forge / LiteLoader + OptiFine 组合下调整 classpath 用的库列表
// （对齐 HMCL DefaultLauncher.getClasspath 的 processOptiFine 分支）：
//
//   - 丢掉 optifine:launchwrapper-of：那是 OptiFine 私有的 launchwrapper，
//     Forge / LiteLoader 自带 launchwrapper，留着会重复加载；
//   - optifine:OptiFine 若本地存在同版本的 installer 分类器 jar，改用那个 jar
//     （installer jar 里才是打过补丁的类），并把它排到 classpath 末尾。
//     主类是 ModLauncher 时不追加：ModLauncher 通过 HMCLTransformerDiscoveryService
//     发现 OptiFine，classpath 里多一个 installer jar 反而会干扰加载。
//
// 返回过滤后的库列表与要追加到 classpath 末尾的 jar（绝对路径）。
func optiFineClasspath(entries []libraryEntry, librariesDir, mainClass string) ([]libraryEntry, []string) {
	kept := make([]libraryEntry, 0, len(entries))
	var trailing []string
	for _, entry := range entries {
		group, artifact := mavenGroupArtifact(entry.lib.Name)
		if group == "optifine" {
			switch artifact {
			case "launchwrapper-of":
				continue
			case "optifine":
				if installer := optiFineInstallerJar(entry.lib, librariesDir); installer != "" {
					if mainClass != modLauncherMain {
						trailing = append(trailing, installer)
					}
					continue
				}
			}
		}
		kept = append(kept, entry)
	}
	return kept, trailing
}

// optiFineInstallerJar 返回 optifine:OptiFine 库对应的 installer 分类器 jar 的本地路径；
// 文件不存在时返回空串。
func optiFineInstallerJar(lib library, librariesDir string) string {
	rel := mavenPathWithClassifier(lib.Name, "installer")
	if rel == "" {
		return ""
	}
	path, err := resolveUnder(librariesDir, rel)
	if err != nil || !isRegularFile(path) {
		return ""
	}
	return path
}

// classpathEntries 从解析好的库列表里挑出 classpath 条目（绝对路径，保序去重）。
//
// 返回的 missing 是「应该在 classpath 里、但本地文件不存在」的库（用于启动前校验）；
// 纯 natives 库与坐标写坏的库不会进 missing。
func classpathEntries(entries []libraryEntry) (classpath []string, missing []string) {
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.pureNative || entry.jarPath == "" {
			continue
		}
		key := pathKey(entry.jarPath)
		if seen[key] {
			continue
		}
		seen[key] = true
		if !isRegularFile(entry.jarPath) {
			missing = append(missing, entry.jarPath)
			continue
		}
		classpath = append(classpath, entry.jarPath)
	}
	return classpath, missing
}

// nativeTask 描述一个要解压到 natives 目录的 jar。
type nativeTask struct {
	lib library
	// jarPath 是分类器包在 libraries/ 下的本地路径。
	jarPath string
	// classifier 是匹配到的分类器名（natives-windows / natives-windows-x86_64 …）。
	classifier string
	// excludes 来自 library.extract.exclude。
	excludes []string
}

// nativeTasks 计算当前平台需要解压到 natives 目录的包。
//
// 三种写法（对齐 HMCL Library.classifier() / isNative()）：
//  1. 旧式 natives 映射：natives[平台] 给出分类器名（如 natives-windows-${arch}），
//     包在 downloads.classifiers 里；${arch} 按主机位数展开成 64 / 32；
//  2. 旧式 classifiers 键：downloads.classifiers 直接以平台描述符
//     （natives-windows / native-windows / natives-windows-64 …）为键；
//  3. 现代写法（1.19+）：普通库条目，分类器写在名字里（org.lwjgl:lwjgl:3.3.3:natives-windows）
//     或 artifact 文件名里（lwjgl-3.3.3-natives-windows.jar）。
//
// 按主机架构过滤：x86_64 主机只接受 natives-<os> / natives-<os>-x86_64 /
// natives-<os>-amd64（以及 64 位写法），natives-windows-x86 与 natives-windows-arm64
// 一律忽略，否则会把其它架构的 dll 解压进 natives 目录。
func nativeTasks(entries []libraryEntry, librariesDir string, e environment) []nativeTask {
	descriptors := nativeDescriptors(e.OS, e.Arch, e.Bits)
	accepted := make(map[string]bool, len(descriptors))
	for _, d := range descriptors {
		accepted[d] = true
	}

	tasks := make([]nativeTask, 0, 4)
	for _, entry := range entries {
		lib := entry.lib

		// 1. 旧式 natives 映射。
		if len(lib.Natives) > 0 {
			cls, ok := nativesClassifier(lib.Natives, descriptors, e.Bits)
			if !ok {
				continue
			}
			if jar := classifierJarPath(lib, cls, librariesDir); jar != "" {
				tasks = append(tasks, newNativeTask(lib, jar, cls))
			}
			continue
		}

		// 2. 旧式 classifiers 里直接以平台描述符为键。
		if cls, ok := classifierKeyFor(lib, descriptors); ok {
			if jar := classifierJarPath(lib, cls, librariesDir); jar != "" {
				tasks = append(tasks, newNativeTask(lib, jar, cls))
			}
			continue
		}

		// 3. 现代写法：分类器写在库名或 artifact 文件名里。
		cls := modernNativeClassifier(lib)
		if cls == "" || !accepted[cls] {
			continue
		}
		if jar := modernNativeJarPath(lib, librariesDir); jar != "" {
			tasks = append(tasks, newNativeTask(lib, jar, cls))
		}
	}
	return tasks
}

// newNativeTask 组装一个 natives 任务（带上 extract.exclude）。
func newNativeTask(lib library, jarPath, classifier string) nativeTask {
	var excludes []string
	if lib.Extract != nil {
		excludes = lib.Extract.Exclude
	}
	return nativeTask{lib: lib, jarPath: jarPath, classifier: classifier, excludes: excludes}
}

// nativeDescriptors 返回当前平台可接受的 natives 描述符（按优先级）。
//
// 对齐 HMCL Library.POSSIBLE_NATIVE_DESCRIPTORS：变体 {"" / "native" / "natives"} ×
// 键 {"" / 架构 / 架构别名 / 位数}。以 Windows x86_64 为例会得到：
//
//	windows, native-windows, natives-windows,
//	windows-x86_64, native-windows-x86_64, natives-windows-x86_64,
//	windows-amd64, ..., windows-64, ... natives-windows-64
//
// 关键在于只列出主机架构的键：x86_64 主机不会产生 natives-windows-x86 与
// natives-windows-arm64，因此其它架构的 natives 包不会被解压进来。
// macOS 的现代原生库分类器写作 natives-macos（rules 里的系统名是 osx），因此
// osx 平台额外列出 macos 变体。
func nativeDescriptors(platform, arch, bits string) []string {
	keys := []string{""}
	keys = append(keys, archAliases(arch)...)
	if bits != "" {
		keys = append(keys, bits)
	}
	variants := []string{"", "native", "natives"}

	platforms := []string{platform}
	if platform == osOSX {
		platforms = append(platforms, "macos")
	}

	out := make([]string, 0, len(platforms)*len(keys)*len(variants))
	for _, plat := range platforms {
		for _, key := range keys {
			for _, variant := range variants {
				var b strings.Builder
				if variant != "" {
					b.WriteString(variant)
					b.WriteByte('-')
				}
				b.WriteString(plat)
				if key != "" {
					b.WriteByte('-')
					b.WriteString(key)
				}
				out = append(out, b.String())
			}
		}
	}
	return out
}

// archAliases 返回某个架构在 natives 分类器里出现过的写法（第一个是规范名）。
func archAliases(arch string) []string {
	switch arch {
	case "x86_64":
		return []string{"x86_64", "amd64", "x64"}
	case "x86":
		return []string{"x86", "i386"}
	case "arm64":
		return []string{"arm64", "aarch64"}
	case "":
		return nil
	default:
		return []string{arch}
	}
}

// nativesClassifier 按描述符顺序查旧式 natives 映射，返回分类器名。
//
// 官方写法是 {"windows": "natives-windows-${arch}"}；HMCL 也支持模组包里
// 直接按描述符写的 {"natives-windows": "natives-windows-${arch}"}，因此这里统一
// 用描述符表查询。${arch} 按主机位数展开成 64 / 32（对齐 HMCL）。
func nativesClassifier(natives map[string]string, descriptors []string, bits string) (string, bool) {
	for _, d := range descriptors {
		cls, ok := natives[d]
		if !ok {
			continue
		}
		cls = strings.TrimSpace(strings.ReplaceAll(cls, "${arch}", bits))
		if cls != "" {
			return cls, true
		}
	}
	return "", false
}

// classifierKeyFor 在 downloads.classifiers 里找以平台描述符为键的条目。
//
// 只认以 "native" 开头的描述符（对齐 HMCL Library.isNative()："" / "windows" /
// "windows-64" 这些不含 native 前缀的键不算原生库）。
func classifierKeyFor(lib library, descriptors []string) (string, bool) {
	if lib.Downloads == nil || len(lib.Downloads.Classifiers) == 0 {
		return "", false
	}
	for _, d := range descriptors {
		if !strings.HasPrefix(d, "native") {
			continue
		}
		if _, ok := lib.Downloads.Classifiers[d]; ok {
			return d, true
		}
	}
	return "", false
}

// classifierJarPath 算出一个分类器包在 libraries/ 下的本地路径。
func classifierJarPath(lib library, classifier, librariesDir string) string {
	rel := ""
	if lib.Downloads != nil {
		if dl, ok := lib.Downloads.Classifiers[classifier]; ok {
			rel = strings.TrimSpace(dl.Path)
		}
	}
	if rel == "" {
		rel = mavenPathWithClassifier(lib.Name, classifier)
	}
	if rel == "" {
		return ""
	}
	path, err := resolveUnder(librariesDir, rel)
	if err != nil {
		return ""
	}
	return path
}

// modernNativeClassifier 取现代写法里原生库的分类器（natives-windows / natives-windows-arm64…）。
//
// 先看 Maven 坐标的第 4 段，再看 artifact 文件名（lwjgl-3.3.3-natives-windows.jar）。
func modernNativeClassifier(lib library) string {
	if cls := mavenClassifier(lib.Name); cls != "" {
		return cls
	}
	if lib.Downloads != nil && lib.Downloads.Artifact != nil {
		if name, ok := nativeDescriptorInName(artifactBaseName(lib.Downloads.Artifact.Path)); ok {
			return name
		}
	}
	return ""
}

// modernNativeJarPath 取现代原生库的 artifact 本地路径。
func modernNativeJarPath(lib library, librariesDir string) string {
	rel := ""
	if lib.Downloads != nil && lib.Downloads.Artifact != nil {
		rel = strings.TrimSpace(lib.Downloads.Artifact.Path)
	}
	if rel == "" {
		rel = mavenPath(lib.Name)
	}
	if rel == "" {
		return ""
	}
	path, err := resolveUnder(librariesDir, rel)
	if err != nil {
		return ""
	}
	return path
}

// nativeDescriptorInName 从 artifact 文件名（已去扩展名）里认出 natives 描述符，
// 例如 lwjgl-3.3.3-natives-windows-x86_64 → "natives-windows-x86_64"。
func nativeDescriptorInName(base string) (string, bool) {
	idx := strings.Index(base, "natives-")
	if idx < 0 {
		return "", false
	}
	if idx > 0 && base[idx-1] != '-' {
		return "", false
	}
	return base[idx:], true
}

// artifactBaseName 取 artifact 路径的文件名并去掉扩展名。
func artifactBaseName(rel string) string {
	slash := strings.ReplaceAll(rel, "\\", "/")
	if idx := strings.LastIndex(slash, "/"); idx >= 0 {
		slash = slash[idx+1:]
	}
	if dot := strings.LastIndex(slash, "."); dot > 0 {
		slash = slash[:dot]
	}
	return slash
}

// ---------- Maven 坐标与路径 ----------

// mavenPath 把 Maven 坐标转成仓库相对路径。
//
// 坐标格式：group:artifact:version[:classifier][@ext]，例如
// com.example:lib:1.0 → com/example/lib/1.0/lib-1.0.jar，
// org.lwjgl:lwjgl:3.3.3:natives-windows → org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar。
// 坐标不合法时返回空串。
func mavenPath(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	ext := ".jar"
	if at := strings.LastIndex(name, "@"); at >= 0 {
		if got := strings.Trim(strings.TrimSpace(name[at+1:]), "."); got != "" {
			ext = "." + got
		}
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return ""
	}
	group, artifact, version := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
	if group == "" || artifact == "" || version == "" {
		return ""
	}
	file := artifact + "-" + version
	if len(parts) >= 4 && strings.TrimSpace(parts[3]) != "" {
		file += "-" + strings.TrimSpace(parts[3])
	}
	return strings.ReplaceAll(group, ".", "/") + "/" + artifact + "/" + version + "/" + file + ext
}

// mavenClassifier 取 Maven 坐标里的分类器（第 4 段），没有时返回空串。
func mavenClassifier(name string) string {
	name = strings.TrimSpace(name)
	if at := strings.LastIndex(name, "@"); at >= 0 {
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 4 {
		return ""
	}
	return strings.TrimSpace(parts[3])
}

// mavenPathWithClassifier 在 Maven 坐标上追加一个分类器再推导仓库路径
// （分类器包缺少 downloads.classifiers 条目时使用）。
func mavenPathWithClassifier(name, classifier string) string {
	name = strings.TrimSpace(name)
	if name == "" || classifier == "" {
		return ""
	}
	ext := ""
	if at := strings.LastIndex(name, "@"); at >= 0 {
		ext = name[at:]
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return ""
	}
	return mavenPath(parts[0] + ":" + parts[1] + ":" + parts[2] + ":" + classifier + ext)
}

// ---------- 路径安全 ----------

// resolveUnder 把 Maven 相对路径拼到 root 之下，并拒绝绝对路径与「..」穿越
// （版本 JSON 来自网络，不能无条件信任）。
func resolveUnder(root, rel string) (string, error) {
	slash := strings.ReplaceAll(rel, "\\", "/")
	if strings.HasPrefix(slash, "/") {
		return "", errors.New("不允许绝对路径")
	}
	clean := filepath.Clean(filepath.FromSlash(slash))
	if clean == "." || clean == "" || clean == string(os.PathSeparator) {
		return "", errors.New("路径为空")
	}
	if filepath.IsAbs(clean) || hasDrivePrefix(clean) {
		return "", errors.New("不允许绝对路径")
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", errors.New("不允许 .. 穿越")
	}
	rootClean := filepath.Clean(root)
	target := filepath.Join(rootClean, clean)
	if !strings.HasPrefix(target, rootClean+string(os.PathSeparator)) {
		return "", errors.New("路径超出了目标目录")
	}
	return target, nil
}

// hasDrivePrefix 判断路径是否带 Windows 盘符（如 C:foo）。
func hasDrivePrefix(path string) bool {
	if len(path) < 2 || path[1] != ':' {
		return false
	}
	c := path[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// pathKey 返回路径的比较键（Windows 上大小写不敏感）。
func pathKey(path string) string {
	if hostOS() == osWindows {
		return strings.ToLower(path)
	}
	return path
}
