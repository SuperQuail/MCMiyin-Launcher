package java

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/version"
)

// AdoptiumBase 是 Adoptium（Eclipse Temurin）接口的根地址。
//
// 接口形如：
//
//	/v3/assets/latest/<major>/hotspot?architecture=<arch>&image_type=<jre|jdk>&os=<os>&vendor=eclipse
//
// 返回该主版本下最新的一份运行时包（含下载地址、大小与 sha256）。
const AdoptiumBase = "https://api.adoptium.net"

// 管理目录布局与限制。
const (
	// managedDirName 是管理目录名：<dataDir>/java。
	managedDirName = "java"
	// customListName 是自定义 Java 路径列表的文件名（位于管理目录内）。
	customListName = "custom.json"
	// tempPrefix 是下载安装时的临时目录前缀（位于管理目录内，结束即删除）。
	tempPrefix = ".tmp-"
	// MinManagedMajor / MaxManagedMajor 是支持自动下载的主版本范围。
	MinManagedMajor = 8
	MaxManagedMajor = 30
	// maxAssetBytes 是接口响应体的读取上限。
	maxAssetBytes = 4 << 20
	// defaultQueryTimeout 是查询接口的默认超时。
	defaultQueryTimeout = 30 * time.Second
	// progressInterval 是进度回调的最小间隔：下载字节回调非常密集，按此节流。
	progressInterval = 120 * time.Millisecond
)

// 进度阶段取值（与 App 层 java:progress 事件的 phase 一一对应）。
const (
	PhaseQuery    = "query"
	PhaseDownload = "download"
	PhaseExtract  = "extract"
	PhaseVerify   = "verify"
)

// 运行时镜像类型。
const (
	ImageTypeJRE = "jre"
	ImageTypeJDK = "jdk"
)

// vendorTemurin 是 Adoptium 打包的 OpenJDK 发行名。
const vendorTemurin = "Temurin"

// ValidMajor 判断主版本号是否在支持自动下载的范围内（8–30）。
func ValidMajor(major int) bool {
	return major >= MinManagedMajor && major <= MaxManagedMajor
}

// ManagedRoot 返回管理目录：<dataDir>/java。
func ManagedRoot(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, managedDirName)
}

// Fetcher 是下载运行时压缩包用的下载器接口，由 internal/download 的下载管理器实现。
type Fetcher interface {
	Fetch(ctx context.Context, url, dest, sha1Hex string, onProgress func(done, total int64)) error
}

// Progress 是安装运行时的一步进度。
type Progress struct {
	// Phase 阶段：query / download / extract / verify。
	Phase string
	// Done / Total 是阶段内的进度：下载与解压是字节数，查询与校验是 0/1；
	// Total 为 0 表示总量未知。
	Done  int64
	Total int64
	// Message 是面向用户的中文说明。
	Message string
}

// Asset 是从 Adoptium 选出的一个可下载运行时包。
type Asset struct {
	// Major 是主版本号。
	Major int
	// ImageType 是镜像类型：jre / jdk。
	ImageType string
	// Version 是版本号字符串（如 "17.0.11+9"）。
	Version string
	// Vendor 是发行商（固定为 Temurin）。
	Vendor string
	// URL 是压缩包的下载地址。
	URL string
	// Name 是压缩包文件名（同时决定解压方式：.zip 或 .tar.gz）。
	Name string
	// Size 是压缩包字节数（未知时为 0）。
	Size int64
	// SHA256 是压缩包的 sha256（小写十六进制，未知时为空）。
	SHA256 string
}

// Runtime 是安装在管理目录里的一个 Java 运行时。
type Runtime struct {
	// Major 是主版本号（管理目录名即该值）。
	Major int
	// Version 是版本号字符串。
	Version string
	// Arch 是架构（x86_64 / x86 / arm64）。
	Arch string
	// Vendor 是发行商。
	Vendor string
	// Home 是 JAVA_HOME（java 可执行文件上两级的目录）。
	Home string
	// Path 是 java 可执行文件的绝对路径。
	Path string
}

// Installer 把 Java 运行时下载并解压到管理目录。
//
// Root 是管理目录（<dataDir>/java）；HTTP / BaseURL / OS / Arch / Fetcher / Verify
// 都是可注入的，便于单测替换外部依赖。
type Installer struct {
	// Root 是管理目录。
	Root string
	// HTTP 用于查询接口；nil 时用带超时的默认客户端。
	HTTP *http.Client
	// BaseURL 是 Adoptium 接口根地址，空表示 AdoptiumBase。
	BaseURL string
	// OS 覆盖平台判定：windows / linux / mac，空表示按当前系统。
	OS string
	// Arch 覆盖架构判定：x86_64 / x86 / arm64，空表示按当前系统。
	Arch string
	// Fetcher 是下载器；nil 时用内置的 HTTP 下载（同样回调进度）。
	Fetcher Fetcher
	// Verify 校验解压出的 java 可执行文件并返回版本信息；nil 时实际执行 java -version。
	Verify func(path string) (Java, error)
}

// NewInstaller 创建管理指定数据目录的安装器。
func NewInstaller(dataDir string) *Installer {
	return &Installer{Root: ManagedRoot(dataDir)}
}

// Asset 查询指定主版本、指定镜像类型在当前平台上可用的运行时包。
func (i *Installer) Asset(ctx context.Context, major int, imageType string) (Asset, error) {
	if !ValidMajor(major) {
		return Asset{}, fmt.Errorf("不支持的 Java 主版本：%d（支持 %d–%d）", major, MinManagedMajor, MaxManagedMajor)
	}
	image, err := normalizeImageType(imageType)
	if err != nil {
		return Asset{}, err
	}
	endpoint, err := i.assetURL(major, image)
	if err != nil {
		return Asset{}, err
	}

	queryCtx, cancel := context.WithTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(queryCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Asset{}, fmt.Errorf("构造 Java 版本查询请求失败：%w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgentName())

	resp, err := i.httpClient().Do(req)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return Asset{}, cerr
		}
		return Asset{}, fmt.Errorf("查询 Java %d 的可用版本失败：%w", major, err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxAssetBytes))
	if rerr != nil {
		return Asset{}, fmt.Errorf("读取 Java 版本信息失败：%w", rerr)
	}
	if resp.StatusCode != http.StatusOK {
		return Asset{}, fmt.Errorf("查询 Java %d 的可用版本失败：HTTP %s", major, resp.Status)
	}

	var assets []adoptiumAsset
	if err := json.Unmarshal(data, &assets); err != nil {
		return Asset{}, fmt.Errorf("解析 Java 版本信息失败：%w", err)
	}
	for _, item := range assets {
		if strings.TrimSpace(item.Binary.Package.Link) == "" {
			continue
		}
		return Asset{
			Major:     major,
			ImageType: image,
			Version:   item.versionText(),
			Vendor:    vendorTemurin,
			URL:       strings.TrimSpace(item.Binary.Package.Link),
			Name:      strings.TrimSpace(item.Binary.Package.Name),
			Size:      item.Binary.Package.Size,
			SHA256:    strings.ToLower(strings.TrimSpace(item.Binary.Package.Checksum)),
		}, nil
	}
	return Asset{}, fmt.Errorf("没有找到适用于当前平台的 Java %d（%s）安装包", major, image)
}

// adoptiumAsset 是 Adoptium 接口返回的一项（只取用到的字段）。
type adoptiumAsset struct {
	Binary struct {
		OS           string `json:"os"`
		Architecture string `json:"architecture"`
		ImageType    string `json:"image_type"`
		Package      struct {
			Checksum string `json:"checksum"`
			Link     string `json:"link"`
			Name     string `json:"name"`
			Size     int64  `json:"size"`
		} `json:"package"`
		Version struct {
			Major          int    `json:"major"`
			Minor          int    `json:"minor"`
			Security       int    `json:"security"`
			Build          int    `json:"build"`
			OpenJDKVersion string `json:"openjdk_version"`
		} `json:"version"`
	} `json:"binary"`
	ReleaseName string `json:"release_name"`
	Version     struct {
		OpenJDKVersion string `json:"openjdk_version"`
		Semver         string `json:"semver"`
	} `json:"version"`
}

// versionText 取这条记录的版本号文本，依次尝试几个可用字段。
func (a adoptiumAsset) versionText() string {
	for _, candidate := range []string{
		a.Binary.Version.OpenJDKVersion,
		a.Version.OpenJDKVersion,
		a.ReleaseName,
		a.Version.Semver,
	} {
		if v := strings.TrimSpace(candidate); v != "" {
			return v
		}
	}
	if a.Binary.Version.Major > 0 {
		return strconv.Itoa(a.Binary.Version.Major)
	}
	return ""
}

// Install 下载并安装指定主版本的运行时到 <Root>/<major>，返回安装结果。
//
// onProgress 收到查询、下载、解压、校验四个阶段的进度；ctx 取消时立即返回
// ctx.Err()，临时文件与未完成的目录会被清理，已有的运行时保持不变。
func (i *Installer) Install(ctx context.Context, major int, imageType string, onProgress func(Progress)) (Runtime, error) {
	if !ValidMajor(major) {
		return Runtime{}, fmt.Errorf("不支持的 Java 主版本：%d（支持 %d–%d）", major, MinManagedMajor, MaxManagedMajor)
	}
	image, err := normalizeImageType(imageType)
	if err != nil {
		return Runtime{}, err
	}
	root, err := i.rootDir()
	if err != nil {
		return Runtime{}, err
	}
	report := newProgressReporter(onProgress)

	report(PhaseQuery, 0, 0, fmt.Sprintf("查询 Java %d 的可用版本", major))
	asset, err := i.Asset(ctx, major, image)
	if err != nil {
		return Runtime{}, err
	}
	if err := ctx.Err(); err != nil {
		return Runtime{}, err
	}
	report(PhaseQuery, 1, 1, "已找到 "+assetLabel(asset))

	if err := os.MkdirAll(root, 0o755); err != nil {
		return Runtime{}, fmt.Errorf("创建 Java 管理目录失败：%w", err)
	}
	tmpDir, err := os.MkdirTemp(root, tempPrefix+strconv.Itoa(major)+"-")
	if err != nil {
		return Runtime{}, fmt.Errorf("创建临时目录失败：%w", err)
	}
	// 无论成功失败都清理临时目录：取消时不留下半个安装。
	defer func() { _ = os.RemoveAll(tmpDir) }()

	archive := filepath.Join(tmpDir, archiveName(asset))
	report(PhaseDownload, 0, asset.Size, "下载 "+assetLabel(asset))
	if err := i.download(ctx, asset, archive, func(done, total int64) {
		report(PhaseDownload, done, total, "下载 "+assetLabel(asset))
	}); err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return Runtime{}, cerr
		}
		return Runtime{}, err
	}
	if err := ctx.Err(); err != nil {
		return Runtime{}, err
	}
	if asset.SHA256 != "" {
		if err := verifySHA256(archive, asset.SHA256); err != nil {
			return Runtime{}, err
		}
	}

	unpackDir := filepath.Join(tmpDir, "unpack")
	report(PhaseExtract, 0, 0, "解压 "+asset.Name)
	if err := extractArchive(archive, unpackDir, func(done, total int64) {
		report(PhaseExtract, done, total, "解压 "+asset.Name)
	}); err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return Runtime{}, cerr
		}
		return Runtime{}, fmt.Errorf("解压 %s 失败：%w", asset.Name, err)
	}
	if err := ctx.Err(); err != nil {
		return Runtime{}, err
	}

	report(PhaseVerify, 0, 1, fmt.Sprintf("校验 Java %d", major))
	javaPath, ok := findJavaExecutable(unpackDir)
	if !ok {
		return Runtime{}, fmt.Errorf("解压 %s 后没有找到 java 可执行文件", asset.Name)
	}
	ensureExecutable(javaPath)
	probed, err := i.verifyJava(javaPath)
	if err != nil {
		return Runtime{}, err
	}
	if probed.Major != major {
		return Runtime{}, fmt.Errorf("下载到的 Java 主版本是 %d，与请求的 Java %d 不一致", probed.Major, major)
	}

	target := filepath.Join(root, strconv.Itoa(major))
	rel, rerr := filepath.Rel(unpackDir, javaPath)
	if rerr != nil {
		return Runtime{}, fmt.Errorf("解析 java 可执行文件路径失败：%w", rerr)
	}
	if err := replaceDir(unpackDir, target); err != nil {
		return Runtime{}, err
	}

	finalPath := filepath.Join(target, rel)
	report(PhaseVerify, 1, 1, fmt.Sprintf("Java %d 已就绪", major))
	return Runtime{
		Major:   major,
		Version: probed.Version,
		Arch:    NormalizeArch(probed.Arch),
		Vendor:  vendorTemurin,
		Home:    javaHomeOf(finalPath),
		Path:    finalPath,
	}, nil
}

// Scan 扫描管理目录下的已下载运行时（按 <Root>/<major>/ 目录名识别）。
//
// 目录不存在或内容无法识别时跳过，不报错；返回值按主版本号升序。
func (i *Installer) Scan() []Runtime {
	root, err := i.rootDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	out := make([]Runtime, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		major, convErr := strconv.Atoi(entry.Name())
		if convErr != nil || !ValidMajor(major) {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		candidates := scanJavaDir(dir, 3)
		if len(candidates) == 0 {
			continue
		}
		path := candidates[0]
		probed, ok := probe(path, false)
		if !ok {
			continue
		}
		out = append(out, Runtime{
			Major:   major,
			Version: probed.Version,
			Arch:    NormalizeArch(probed.Arch),
			Vendor:  vendorTemurin,
			Home:    javaHomeOf(path),
			Path:    path,
		})
	}
	sortRuntimes(out)
	return out
}

// Remove 删除管理目录下指定主版本的运行时（整目录删除）。
func (i *Installer) Remove(major int) error {
	root, err := i.rootDir()
	if err != nil {
		return err
	}
	if !ValidMajor(major) {
		return fmt.Errorf("不支持的 Java 主版本：%d", major)
	}
	target := filepath.Join(root, strconv.Itoa(major))
	if _, err := os.Stat(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("没有找到由启动器下载的 Java %d", major)
		}
		return fmt.Errorf("读取 Java %d 的目录失败：%w", major, err)
	}
	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("删除 Java %d 失败（可能正在被使用）：%w", major, err)
	}
	return nil
}

// Runtime 返回管理目录里某个 java 可执行文件对应的运行时信息。
//
// 路径不在管理目录内、或文件不可识别时返回错误。
func (i *Installer) Runtime(path string) (Runtime, bool) {
	root, err := i.rootDir()
	if err != nil {
		return Runtime{}, false
	}
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || !isUnder(root, clean) {
		return Runtime{}, false
	}
	rel, rerr := filepath.Rel(root, clean)
	if rerr != nil {
		return Runtime{}, false
	}
	first := strings.Split(filepath.ToSlash(rel), "/")[0]
	major, convErr := strconv.Atoi(first)
	if convErr != nil || !ValidMajor(major) {
		return Runtime{}, false
	}
	probed, ok := probe(clean, false)
	if !ok {
		return Runtime{}, false
	}
	return Runtime{
		Major:   major,
		Version: probed.Version,
		Arch:    NormalizeArch(probed.Arch),
		Vendor:  vendorTemurin,
		Home:    javaHomeOf(clean),
		Path:    clean,
	}, true
}

// customList 是 <Root>/custom.json 的内容。
type customList struct {
	Paths []string `json:"paths"`
}

// CustomPaths 读取用户手动添加的 Java 路径列表（规范化后的绝对路径）。
func (i *Installer) CustomPaths() []string {
	root, err := i.rootDir()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(root, customListName))
	if err != nil {
		return nil
	}
	var list customList
	if err := json.Unmarshal(data, &list); err != nil {
		return nil
	}
	out := make([]string, 0, len(list.Paths))
	for _, p := range list.Paths {
		if norm := normalizePath(p); norm != "" {
			out = append(out, norm)
		}
	}
	return out
}

// AddCustomPath 把一个 Java 可执行文件路径记入手动添加列表（规范化去重）。
func (i *Installer) AddCustomPath(path string) error {
	norm := normalizePath(path)
	if norm == "" {
		return errors.New("未指定 Java 路径")
	}
	paths := i.CustomPaths()
	for _, existing := range paths {
		if samePath(existing, norm) {
			return nil
		}
	}
	paths = append(paths, norm)
	return i.saveCustomPaths(paths)
}

// RemoveCustomPath 从手动添加列表移除一个路径（不动磁盘上的文件）。
func (i *Installer) RemoveCustomPath(path string) error {
	norm := normalizePath(path)
	if norm == "" {
		return errors.New("未指定 Java 路径")
	}
	paths := i.CustomPaths()
	kept := make([]string, 0, len(paths))
	removed := false
	for _, existing := range paths {
		if samePath(existing, norm) {
			removed = true
			continue
		}
		kept = append(kept, existing)
	}
	if !removed {
		return nil
	}
	return i.saveCustomPaths(kept)
}

// saveCustomPaths 把自定义路径列表原子写回 <Root>/custom.json。
func (i *Installer) saveCustomPaths(paths []string) error {
	root, err := i.rootDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("创建 Java 管理目录失败：%w", err)
	}
	data, err := json.MarshalIndent(customList{Paths: paths}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(root, customListName), data)
}

// assetURL 拼出 Adoptium 的查询地址。
func (i *Installer) assetURL(major int, imageType string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(i.BaseURL), "/")
	if base == "" {
		base = AdoptiumBase
	}
	osName := i.osName()
	arch := i.archName()
	if osName == "" || arch == "" {
		return "", fmt.Errorf("当前平台（%s/%s）不支持自动下载 Java", runtime.GOOS, runtime.GOARCH)
	}
	query := url.Values{}
	query.Set("architecture", arch)
	query.Set("image_type", imageType)
	query.Set("os", osName)
	query.Set("vendor", "eclipse")
	return base + "/v3/assets/latest/" + strconv.Itoa(major) + "/hotspot?" + query.Encode(), nil
}

// osName 返回 Adoptium 使用的系统名。
func (i *Installer) osName() string {
	value := strings.ToLower(strings.TrimSpace(i.OS))
	if value == "" {
		value = runtime.GOOS
	}
	switch value {
	case "windows":
		return "windows"
	case "linux":
		return "linux"
	case "darwin", "mac", "macos", "osx":
		return "mac"
	default:
		return ""
	}
}

// archName 返回 Adoptium 使用的架构名。
func (i *Installer) archName() string {
	value := NormalizeArch(i.Arch)
	if value == "" {
		value = NormalizeArch(runtime.GOARCH)
	}
	switch value {
	case "x86_64":
		return "x64"
	case "x86":
		return "x86"
	case "arm64":
		return "aarch64"
	default:
		return ""
	}
}

// download 把运行时压缩包下载到 dest，并回调进度。
func (i *Installer) download(ctx context.Context, asset Asset, dest string, onProgress func(done, total int64)) error {
	if i.Fetcher != nil {
		if err := i.Fetcher.Fetch(ctx, asset.URL, dest, "", onProgress); err != nil {
			return fmt.Errorf("下载 %s 失败：%w", assetLabel(asset), err)
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return fmt.Errorf("构造下载请求失败：%w", err)
	}
	req.Header.Set("User-Agent", userAgentName())
	resp, err := i.httpClient().Do(req)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		return fmt.Errorf("下载 %s 失败：%w", assetLabel(asset), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 %s 失败：HTTP %s", assetLabel(asset), resp.Status)
	}

	total := asset.Size
	if total <= 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("创建下载文件失败：%w", err)
	}
	defer func() { _ = out.Close() }()

	buf := make([]byte, 64<<10)
	var done int64
	for {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return fmt.Errorf("写入下载文件失败：%w", werr)
			}
			done += int64(n)
			if onProgress != nil {
				onProgress(done, total)
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return fmt.Errorf("下载 %s 失败：%w", assetLabel(asset), rerr)
		}
	}
	if total > 0 && done != total {
		return fmt.Errorf("下载 %s 失败：期望 %d 字节，实际 %d 字节", assetLabel(asset), total, done)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("关闭下载文件失败：%w", err)
	}
	return nil
}

// verifyJava 校验解压出的 java 可执行文件，返回版本信息。
func (i *Installer) verifyJava(path string) (Java, error) {
	verify := i.Verify
	if verify == nil {
		verify = Verify
	}
	probed, err := verify(path)
	if err != nil {
		return Java{}, fmt.Errorf("校验 Java 运行时失败：%w", err)
	}
	if probed.Major <= 0 {
		return Java{}, errors.New("校验 Java 运行时失败：无法解析主版本号")
	}
	return probed, nil
}

// httpClient 返回查询接口使用的 HTTP 客户端。
func (i *Installer) httpClient() *http.Client {
	if i.HTTP != nil {
		return i.HTTP
	}
	return &http.Client{Timeout: defaultQueryTimeout}
}

// rootDir 返回管理目录（去掉空白；为空时报错）。
func (i *Installer) rootDir() (string, error) {
	root := strings.TrimSpace(i.Root)
	if root == "" {
		return "", errors.New("未指定 Java 管理目录")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("解析 Java 管理目录失败：%w", err)
	}
	return abs, nil
}

// normalizeImageType 规整镜像类型，空值按 jre 处理。
func normalizeImageType(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", ImageTypeJRE:
		return ImageTypeJRE, nil
	case ImageTypeJDK:
		return ImageTypeJDK, nil
	default:
		return "", fmt.Errorf("不支持的 Java 镜像类型：%s（可填 jre 或 jdk）", strings.TrimSpace(value))
	}
}

// assetLabel 生成用于进度文案的包名，如「Java 17 运行时（jre）」。
func assetLabel(asset Asset) string {
	kind := "运行时"
	if asset.ImageType == ImageTypeJDK {
		kind = "开发包"
	}
	return fmt.Sprintf("Java %d %s（%s）", asset.Major, kind, asset.ImageType)
}

// archiveName 取压缩包文件名：优先用接口给的名字，其次取下载地址里的文件名，
// 都取不到时按平台推断（Windows 用 .zip，其它平台用 .tar.gz）。
func archiveName(asset Asset) string {
	name := strings.TrimSpace(asset.Name)
	if name == "" {
		if parsed, perr := url.Parse(asset.URL); perr == nil {
			name = path.Base(parsed.Path)
		}
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." || name == "/" || strings.ContainsAny(name, `/\`) || !isArchiveName(name) {
		ext := ".tar.gz"
		if runtime.GOOS == "windows" {
			ext = ".zip"
		}
		name = fmt.Sprintf("java-%d-%s%s", asset.Major, asset.ImageType, ext)
	}
	return name
}

// isArchiveName 判断文件名是不是支持解压的压缩包格式。
func isArchiveName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz")
}

// replaceDir 用 src 目录替换 dst：dst 已存在时先改名备份，替换成功后再删除备份；
// 替换失败时把备份还原回去。
func replaceDir(src, dst string) error {
	backup := ""
	if _, err := os.Stat(dst); err == nil {
		backup = dst + ".old-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		if rerr := os.Rename(dst, backup); rerr != nil {
			return fmt.Errorf("替换已有的 Java %s 失败（可能正在被使用）：%w", filepath.Base(dst), rerr)
		}
	}
	if err := os.Rename(src, dst); err != nil {
		if backup != "" {
			_ = os.Rename(backup, dst)
		}
		return fmt.Errorf("安装 Java 到 %s 失败：%w", dst, err)
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}

// progressReporter 把进度回调按时间节流，并保证同阶段的首尾两条一定发出。
type progressReporter struct {
	fn   func(Progress)
	last time.Time
	held string
}

// newProgressReporter 创建进度节流器；fn 为 nil 时所有调用都是空操作。
func newProgressReporter(fn func(Progress)) func(phase string, done, total int64, message string) {
	if fn == nil {
		return func(string, int64, int64, string) {}
	}
	reporter := &progressReporter{fn: fn}
	return func(phase string, done, total int64, message string) {
		reporter.emit(phase, done, total, message)
	}
}

// emit 发出一次进度：阶段变化或间隔超过 progressInterval 才真正回调。
func (r *progressReporter) emit(phase string, done, total int64, message string) {
	now := time.Now()
	if phase == r.held && now.Sub(r.last) < progressInterval {
		return
	}
	r.held = phase
	r.last = now
	r.fn(Progress{Phase: phase, Done: done, Total: total, Message: message})
}

// sortRuntimes 按主版本号升序排列运行时（同版本号时按路径排序）。
func sortRuntimes(items []Runtime) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0; j-- {
			prev, cur := items[j-1], items[j]
			if prev.Major < cur.Major || (prev.Major == cur.Major && prev.Path <= cur.Path) {
				break
			}
			items[j-1], items[j] = cur, prev
		}
	}
}

// userAgentName 返回查询与下载所用的 User-Agent。
func userAgentName() string {
	return "MCMiyin-Launcher/" + version.Version
}
