// Package modpack 解析并导入 / 导出整合包。
//
// 支持的整合包格式：
//
//	mrpack       Modrinth 整合包（zip 内 modrinth.index.json）
//	curseforge   CurseForge 整合包（zip 内 manifest.json）
//	multimc      MultiMC / Prism 实例导出（zip 内 instance.cfg 与 minecraft/）
//
// 导入时先安装整合包要求的原版与加载器（复用 internal/install 的流水线），再把
// 覆盖文件与整合包列出的文件放进实例目录；导出时生成 Modrinth 格式的 .mrpack。
// 本包只依赖标准库与项目内的包。
package modpack

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/version"
)

// userAgent 是请求头 User-Agent 的取值。
var userAgent = "MCMiyin-Launcher/" + version.Version

// readAllLimit 读取 r 的全部内容（最多 limit 字节）。
func readAllLimit(r io.Reader, limit int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, limit))
}

// 整合包格式取值（Preview.Format）。
const (
	FormatMRPack     = "mrpack"
	FormatCurseForge = "curseforge"
	FormatMultiMC    = "multimc"
)

// 整合包内用于识别格式的文件名。
const (
	mrpackIndexName   = "modrinth.index.json"
	curseManifestName = "manifest.json"
	multimcConfigName = "instance.cfg"
	multimcPackName   = "mmc-pack.json"
	// multimcMinecraftDir 是 MultiMC 导出里存放游戏文件的目录名。
	multimcMinecraftDir = "minecraft"
)

// 解析整合包时的限制。
const (
	// maxManifestBytes 是整合包内清单文件的读取上限。
	maxManifestBytes = 8 << 20
	// defaultInstanceName 是整合包没有可用名字时的实例名。
	defaultInstanceName = "Modpack"
)

// Preview 是整合包的预览信息（不改动磁盘）。
type Preview struct {
	// Name 整合包名称。
	Name string `json:"name"`
	// Version 整合包版本（MultiMC 没有版本信息时为空）。
	Version string `json:"version"`
	// Format 格式："mrpack" | "curseforge" | "multimc"。
	Format string `json:"format"`
	// MinecraftVersion 要求的 Minecraft 版本。
	MinecraftVersion string `json:"minecraft_version"`
	// Loader 要求的加载器：vanilla / fabric / quilt / forge / neoforge。
	Loader string `json:"loader"`
	// LoaderVersion 加载器版本；vanilla 时为空。
	LoaderVersion string `json:"loader_version"`
	// FileCount 整合包列出的待下载文件数。
	FileCount int `json:"file_count"`
	// Description 整合包简介（没有时为空）。
	Description string `json:"description"`
}

// pack 是解析后的整合包（内部使用）。
type pack struct {
	preview Preview
	mr      *mrpackIndex
	curse   *curseManifest
	multimc *multimcConfig
}

// PreviewFile 读取整合包并返回预览信息。
//
// 无法识别的格式返回「无法识别的整合包格式」；清单文件损坏时返回具体原因。
func PreviewFile(zipPath string) (Preview, error) {
	parsed, err := parseFile(zipPath)
	if err != nil {
		return Preview{}, err
	}
	return parsed.preview, nil
}

// parseFile 打开整合包并解析清单。
func parseFile(zipPath string) (*pack, error) {
	info, err := os.Stat(zipPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("整合包文件 %q 不存在", zipPath)
		}
		return nil, fmt.Errorf("读取整合包失败：%w", err)
	}
	if info.IsDir() {
		return nil, errors.New("整合包路径不是文件")
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, errors.New("无法识别的整合包格式：文件不是有效的 zip 压缩包")
	}
	defer zr.Close()

	switch {
	case zipHasFile(zr, mrpackIndexName):
		data, err := readZipFile(zr, mrpackIndexName)
		if err != nil {
			return nil, err
		}
		index, err := parseMrpackIndex(data)
		if err != nil {
			return nil, err
		}
		return &pack{preview: index.preview(), mr: index}, nil

	case zipHasFile(zr, curseManifestName):
		data, err := readZipFile(zr, curseManifestName)
		if err != nil {
			return nil, err
		}
		manifest, err := parseCurseManifest(data)
		if err != nil {
			return nil, err
		}
		return &pack{preview: manifest.preview(), curse: manifest}, nil

	case zipHasFile(zr, multimcConfigName) || zipHasFile(zr, multimcMinecraftDir+"/"+multimcConfigName):
		config, err := parseMultiMC(zr)
		if err != nil {
			return nil, err
		}
		return &pack{preview: config.preview(), multimc: config}, nil
	}

	return nil, errors.New("无法识别的整合包格式")
}

// zipHasFile 判断 zip 里是否存在指定路径的条目（忽略大小写与开头斜杠）。
func zipHasFile(zr *zip.ReadCloser, name string) bool {
	_, ok := zipFind(zr, name)
	return ok
}

// zipFind 在 zip 里按路径找条目；找不到时返回 nil 与 false。
func zipFind(zr *zip.ReadCloser, name string) (*zip.File, bool) {
	want := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(name, "\\", "/"), "/"))
	for _, file := range zr.File {
		got := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(file.Name, "\\", "/"), "/"))
		if got == want {
			return file, true
		}
	}
	return nil, false
}

// readZipFile 读取 zip 里指定路径的文件内容。
func readZipFile(zr *zip.ReadCloser, name string) ([]byte, error) {
	file, ok := zipFind(zr, name)
	if !ok {
		return nil, fmt.Errorf("整合包里缺少 %s", name)
	}
	rc, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("读取整合包里的 %s 失败：%w", name, err)
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, maxManifestBytes))
	if err != nil {
		return nil, fmt.Errorf("读取整合包里的 %s 失败：%w", name, err)
	}
	return data, nil
}

// sanitizeInstanceName 把整合包名清洗成合法的实例 id：非法字符替换成连字符，
// 去掉首尾空白与连字符；结果为空时返回 defaultInstanceName。
func sanitizeInstanceName(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return defaultInstanceName
	}
	var builder strings.Builder
	for _, r := range trimmed {
		switch {
		case r < 0x20 || r == 0x7f:
			continue
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' ||
			r == '"' || r == '<' || r == '>' || r == '|':
			builder.WriteRune('-')
		default:
			builder.WriteRune(r)
		}
	}
	out := strings.Trim(builder.String(), "-. ")
	out = strings.ReplaceAll(out, "..", "-")
	if out == "" {
		return defaultInstanceName
	}
	return out
}

// normalizeLoader 把加载器标识规整成本项目使用的取值；无法识别时返回空串。
func normalizeLoader(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "vanilla", "none", "minecraft":
		return ""
	case "fabric", "fabric-loader":
		return "fabric"
	case "quilt", "quilt-loader":
		return "quilt"
	case "forge":
		return "forge"
	case "neoforge", "neo-forge", "neo_forge":
		return "neoforge"
	case "legacyfabric", "legacy-fabric":
		return "legacyfabric"
	default:
		return ""
	}
}

// normalizeRelPath 把相对路径规整成以 / 分隔的形式（用于记录受管文件）。
func normalizeRelPath(rel string) string {
	cleaned := path.Clean(strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/"))
	return strings.TrimPrefix(cleaned, "./")
}

// zipPrefixEntries 列出压缩包里某个目录前缀下的全部文件（相对该前缀的路径）。
//
// 打开或读取失败时返回空列表：受管文件列表只用于更新时清理过期文件，读不到时
// 只是少清理几个文件，不影响安装结果。
func zipPrefixEntries(zipPath, prefix string) []string {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil
	}
	defer zr.Close()

	lowerPrefix := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(prefix, "\\", "/"), "/"))
	out := make([]string, 0, 16)
	for _, entry := range zr.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		name := strings.TrimPrefix(strings.ReplaceAll(entry.Name, "\\", "/"), "/")
		if !strings.HasPrefix(strings.ToLower(name), lowerPrefix) {
			continue
		}
		rel := normalizeRelPath(name[len(lowerPrefix):])
		if rel == "" || rel == "." || strings.HasPrefix(rel, "../") {
			continue
		}
		out = append(out, rel)
	}
	return out
}

// joinUnder 把相对路径拼到目录下，拒绝绝对路径与目录穿越；非法时返回空串。
func joinUnder(dir, rel string) string {
	cleanRel := path.Clean(strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/"))
	if cleanRel == "." || cleanRel == "" || cleanRel == ".." ||
		strings.HasPrefix(cleanRel, "../") || strings.HasPrefix(cleanRel, "/") ||
		strings.Contains(cleanRel, ":") {
		return ""
	}
	cleanDir := filepath.Clean(dir)
	target := filepath.Join(cleanDir, filepath.FromSlash(cleanRel))
	if !strings.HasPrefix(target, cleanDir+string(os.PathSeparator)) {
		return ""
	}
	return target
}
