package install

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// nativesTask 描述一个要下载并解压的 natives 分类器包。
type nativesTask struct {
	lib        library
	classifier string
	// size 是下载信息里声明的包大小（0 表示版本 JSON 没给），用来累计 BytesTotal。
	size     int64
	url      string
	sha1     string
	dest     string
	excludes []string
}

// installNatives 下载当前平台的 natives 包，并解压到
// <GameDir>/versions/<id>/natives/。
//
// natives 目录无论有没有内容都会创建，启动器拼 -Djava.library.path 时
// 需要它存在。
//
// 下载与解压分开：下载并发（瓶颈在网络，且每个包都是独立的文件），解压按原顺序
// 逐个做——不同架构的 natives 包里可能有同名 dll，并发解压会互相覆盖（对齐
// HMCL：natives 包各自是独立的下载任务，解压发生在启动时由单个线程做）。
func (i *Installer) installNatives(ctx context.Context, p *progressEmitter, id string, v versionJSON) error {
	nativesDir := filepath.Join(i.GameDir, "versions", id, "natives")
	if err := os.MkdirAll(nativesDir, 0o755); err != nil {
		return fmt.Errorf("install: 创建 natives 目录 %q 失败: %w", nativesDir, err)
	}
	tasks, err := i.nativesPlan(v)
	if err != nil {
		return err
	}
	total := int64(len(tasks))
	if total == 0 {
		p.emit(StageNatives, "无需解压本地库", 0, 0)
		return nil
	}

	// 阶段一：并发补齐缺失的 natives 包。现代版本 JSON 里的原生库本身就是普通依赖库：
	// libraries 阶段已把它下载到 libraries/<path>，此处文件存在（且 sha1 匹配）
	// 时跳过下载，不重复下载。
	//
	// 只有真正要下载的包才计入聚合下载总量（BytesTotal）：已就位的包不会再产生
	// 下载字节，计入会使 BytesDone 无法追上 BytesTotal。就位判定先串行完成，
	// 后续并发 worker 直接使用结果，不会重复计算 sha1。
	needDownload := make([]bool, len(tasks))
	for idx, task := range tasks {
		if nativesPackageReady(task.dest, task.sha1) {
			continue
		}
		needDownload[idx] = true
		p.addTotal(task.dest, task.size)
	}
	if err := downloadAll(ctx, tasks, func(ctx context.Context, idx int, task nativesTask) error {
		if needDownload[idx] {
			if err := i.fetchWithFallback(ctx, task.url, task.dest, task.sha1, p.progress(nil)); err != nil {
				return fmt.Errorf("install: 下载本地库 %s 失败: %w", task.lib.Name, err)
			}
		}
		p.advance(StageNatives, "解压本地库", total)
		return nil
	}); err != nil {
		return err
	}

	// 阶段二：按原顺序解压。extractNatives 不会覆盖同样大小的已有文件，因此先解出
	// 的那份会留在原地。
	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := extractNatives(task.dest, nativesDir, task.excludes); err != nil {
			return fmt.Errorf("install: 解压本地库 %s 失败: %w", task.lib.Name, err)
		}
	}
	p.emit(StageNatives, fmt.Sprintf("解压本地库 %d/%d", total, total), total, total)
	return nil
}

// nativesPlan 计算当前平台需要下载并解压的 natives 包。
//
// 三种写法（对齐 HMCL Library.isNative() / classifier()）：
//  1. 老式 natives 映射：natives[当前平台] 给出分类器名，包在 downloads.classifiers 里；
//  2. 老式 classifiers 键：downloads.classifiers 直接以当前平台的 natives 描述符
//     （natives-windows / native-windows / natives-windows-64 …）为键；
//  3. 现代写法（1.19+）：原生库就是普通 library 条目，没有 natives 字段，
//     靠 artifact 的 Maven 分类器或文件名里的 natives-<平台> 认出来。
func (i *Installer) nativesPlan(v versionJSON) ([]nativesTask, error) {
	root := filepath.Join(i.GameDir, "libraries")
	platform, bits := hostOS(), hostArchBits()
	descriptors := nativeDescriptors(platform, hostArch(), bits)
	nativePrefix := nativeArtifactPrefix(platform)

	tasks := make([]nativesTask, 0, 4)
	for _, lib := range v.Libraries {
		if !rulesAllow(lib.Rules) {
			continue
		}
		dl, cls, ok := nativeDownloadFor(lib, platform, bits, descriptors, nativePrefix)
		if !ok {
			continue
		}
		rel := dl.Path
		if rel == "" {
			rel = mavenPathWithClassifier(lib.Name, cls)
		}
		if rel == "" {
			continue
		}
		url := libraryURL(lib, dl.URL, rel)
		dest, err := resolveUnder(root, rel)
		if err != nil {
			return nil, fmt.Errorf("install: 本地库 %q 的分类器路径 %q 非法: %w", lib.Name, rel, err)
		}
		var excludes []string
		if lib.Extract != nil {
			excludes = lib.Extract.Exclude
		}
		tasks = append(tasks, nativesTask{
			lib:        lib,
			classifier: cls,
			size:       dl.Size,
			url:        url,
			sha1:       dl.SHA1,
			dest:       dest,
			excludes:   excludes,
		})
	}
	return tasks, nil
}

// nativeDownloadFor 判断一条库在当前平台上是不是原生库，并给出要解压的包的下载信息。
//
// 返回的 classifier 只在推导 Maven 路径时用得上（下载信息里没有 path 时）。
func nativeDownloadFor(lib library, platform, bits string, descriptors []string, nativePrefix string) (downloadInfo, string, bool) {
	// 1. 老式 natives 映射。
	if len(lib.Natives) > 0 {
		cls, ok := nativesClassifier(lib.Natives, platform, bits)
		if !ok {
			return downloadInfo{}, "", false
		}
		dl, ok := lib.Downloads.Classifiers[cls]
		if !ok {
			// 版本 JSON 声明了这个平台的 natives，但没有对应的分类器包：跳过。
			return downloadInfo{}, "", false
		}
		return dl, cls, true
	}
	// 2. classifiers 里直接以当前平台的 natives 描述符为键。
	if cls, dl, ok := nativeClassifierEntry(lib.Downloads.Classifiers, descriptors); ok {
		return dl, cls, true
	}
	// 3. 现代写法：普通库条目，靠分类器 / 文件名认出原生库。
	art := lib.Downloads.Artifact
	if art == nil {
		return downloadInfo{}, "", false
	}
	if cls := mavenClassifier(lib.Name); matchesNativeDescriptor(cls, nativePrefix) {
		if !acceptedNativeClassifier(cls, descriptors) {
			// 其它架构的 natives 包（如 x86_64 主机上的 natives-windows-arm64）：跳过。
			return downloadInfo{}, "", false
		}
		return *art, cls, true
	}
	rel := art.Path
	if rel == "" {
		rel = mavenPath(lib.Name)
	}
	if cls, ok := nativeDescriptorInName(artifactBaseName(rel), nativePrefix); ok {
		if !acceptedNativeClassifier(cls, descriptors) {
			return downloadInfo{}, "", false
		}
		return *art, cls, true
	}
	return downloadInfo{}, "", false
}

// nativeDescriptors 返回当前平台可能的 natives 描述符（对齐 HMCL 的
// POSSIBLE_NATIVE_DESCRIPTORS）：变体 {"" / "native" / "natives"} × 键
// {"" / 架构及其别名 / 位数}，例如 x86_64 的 Windows 上会得到 windows、native-windows、
// natives-windows、natives-windows-x86_64、natives-windows-amd64、natives-windows-64 等。
//
// 只列出主机架构的键：x86_64 主机不会产生 natives-windows-x86 与 natives-windows-arm64，
// 因此其它架构的 natives 包既不会被下载也不会被解压。
func nativeDescriptors(platform, arch, bits string) []string {
	keys := []string{""}
	keys = append(keys, archAliases(arch)...)
	if bits != "" {
		keys = append(keys, bits)
	}
	variants := []string{"", "native", "natives"}

	// 现代清单里 macOS 的原生库分类器写作 natives-macos，而 rules 里的系统名是 osx。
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

// acceptedNativeClassifier 判断现代原生库的分类器是否属于当前平台与架构。
//
// 分类器写在库名或 artifact 文件名里（natives-windows / natives-windows-x86_64 /
// natives-windows-arm64 …），必须与主机平台和架构一致：x86_64 主机忽略 arm64 与 x86
// 的 natives 包，避免把其它架构的 dll 解压进 natives 目录。
func acceptedNativeClassifier(classifier string, descriptors []string) bool {
	for _, d := range descriptors {
		if d == classifier {
			return true
		}
	}
	return false
}

// nativeClassifierEntry 在 downloads.classifiers 里找当前平台的原生库描述符键。
//
// 只接受以 "native" 开头的键（对齐 HMCL Library.isNative()）：描述符集合里的
// "" / "windows" / "windows-64" 不算原生库键。按描述符顺序取第一个命中的。
func nativeClassifierEntry(classifiers map[string]downloadInfo, descriptors []string) (string, downloadInfo, bool) {
	if len(classifiers) == 0 {
		return "", downloadInfo{}, false
	}
	for _, d := range descriptors {
		if !strings.HasPrefix(d, "native") {
			continue
		}
		if dl, ok := classifiers[d]; ok {
			return d, dl, true
		}
	}
	return "", downloadInfo{}, false
}

// nativeArtifactPrefix 返回现代版本 JSON 里原生库分类器的平台前缀。
//
// 现代写法用 macos 而不是 rules 里的 osx（LWJGL 的 natives-macos），
// 所以这里单独映射一次。
func nativeArtifactPrefix(platform string) string {
	if platform == osOSX {
		return "natives-macos"
	}
	return "natives-" + platform
}

// matchesNativeDescriptor 判断 classifier 是不是当前平台的原生库描述符：
// natives-windows、natives-windows-arm64、natives-windows-x86 都算。
func matchesNativeDescriptor(classifier, prefix string) bool {
	if classifier == "" {
		return false
	}
	return classifier == prefix || strings.HasPrefix(classifier, prefix+"-")
}

// nativeDescriptorInName 在文件名（已去扩展名）里找当前平台的原生库描述符，
// 例如 lwjgl-3.3.3-natives-windows-x86 → "natives-windows-x86"。
//
// 前缀前面必须是 '-'（文件名里分类器总是跟在版本号后面），后面只能是结尾或
// 另一个 '-' 开头的架构后缀，避免把 xnatives-windows、natives-windowsx 这类
// 名字误判成原生库。
func nativeDescriptorInName(name, prefix string) (string, bool) {
	idx := strings.Index(name, prefix)
	if idx < 0 {
		return "", false
	}
	if idx > 0 && name[idx-1] != '-' {
		return "", false
	}
	rest := name[idx+len(prefix):]
	if rest == "" {
		return prefix, true
	}
	if !strings.HasPrefix(rest, "-") {
		return "", false
	}
	return prefix + rest, true
}

// artifactBaseName 取 artifact 路径里的文件名并去掉扩展名。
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

// nativesPackageReady 判断原生库包是否已经就位，避免 libraries 阶段刚下载的
// 文件在 natives 阶段重复下载。
//
// 文件不存在（或不是普通文件）→ false；sha1 为空时文件存在即视为就位；
// 有 sha1 时要求校验通过，不匹配则重新下载。
func nativesPackageReady(path, sha1Hex string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if sha1Hex == "" {
		return true
	}
	sum, err := fileSHA1(path)
	if err != nil {
		return false
	}
	return strings.EqualFold(sum, sha1Hex)
}

// fileSHA1 计算文件的 sha1 十六进制串。
func fileSHA1(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// extractNatives 把 natives 压缩包解压到 destDir。
//
// 跳过目录条目、extract.exclude 列出的前缀（如 "META-INF/"）以及 META-INF/，
// 并拒绝绝对路径与「..」条目（zip-slip）。
//
// 目标位置已是同样大小的普通文件时跳过重写（对齐 HMCL 的
// setReplaceExistentFile(false)）：现代版本 JSON 会把同一平台的
// natives-windows / natives-windows-arm64 / natives-windows-x86 都列进来，
// 先解出来的那份留在原地，不会被后面的架构变体覆盖。
func extractNatives(zipPath, destDir string, excludes []string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开压缩包 %q 失败: %w", filepath.Base(zipPath), err)
	}
	defer zr.Close()

	root := filepath.Clean(destDir)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("创建解压目录 %q 失败: %w", root, err)
	}
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if name == "" || strings.HasSuffix(name, "/") || f.FileInfo().IsDir() {
			continue
		}
		if strings.HasPrefix(name, "META-INF/") || matchesAnyPrefix(name, excludes) {
			continue
		}
		if !safeZipEntry(name) {
			return fmt.Errorf("压缩包条目 %q 非法（绝对路径或包含 ..）", f.Name)
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		if !strings.HasPrefix(target, root+string(os.PathSeparator)) {
			return fmt.Errorf("压缩包条目 %q 非法（解压后会超出目标目录）", f.Name)
		}
		if info, err := os.Stat(target); err == nil && info.Mode().IsRegular() &&
			info.Size() == int64(f.UncompressedSize64) {
			continue
		}
		if err := extractZipFile(f, target); err != nil {
			return fmt.Errorf("解压 %q 失败: %w", f.Name, err)
		}
	}
	return nil
}

// extractZipFile 把单个压缩包条目写到 target。
func extractZipFile(f *zip.File, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// safeZipEntry 判断压缩包内的相对路径是否安全：拒绝绝对路径、盘符与「..」段。
// name 已统一成 '/' 分隔。
func safeZipEntry(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") {
		return false
	}
	if hasDrivePrefix(name) {
		return false
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// matchesAnyPrefix 判断 name 是否命中任一排除前缀（'/' 统一分隔）。
func matchesAnyPrefix(name string, prefixes []string) bool {
	for _, p := range prefixes {
		p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
		if p == "" {
			continue
		}
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
