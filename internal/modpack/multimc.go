package modpack

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"strings"
)

// MultiMC 组件 id 与加载器的对应关系（对齐 HMCL MultiMCComponents）。
var multimcComponents = map[string]string{
	"net.fabricmc.fabric-loader": "fabric",
	"org.quiltmc.quilt-loader":   "quilt",
	"net.minecraftforge":         "forge",
	"net.neoforged":              "neoforge",
}

// multimcConfig 是 MultiMC / Prism 实例导出的配置。
type multimcConfig struct {
	// root 是 instance.cfg 所在的前缀（空串或 "minecraft/"）。
	root string
	// minecraftDir 是游戏文件在压缩包里的目录前缀（"minecraft/" 或 ".minecraft/"）。
	minecraftDir string
	// Name 实例名（instance.cfg 的 name）。
	Name string
	// GameVersion 游戏版本（mmc-pack.json 的 net.minecraft 组件）。
	GameVersion string
	// Loader / LoaderVersion 加载器与版本。
	Loader        string
	LoaderVersion string
	// Notes 备注（instance.cfg 的 notes）。
	Notes string
	// FileCount 游戏目录下的文件数。
	FileCount int
}

// parseMultiMC 解析 MultiMC 实例导出压缩包。
//
// instance.cfg 可以在压缩包根目录，也可以在某层目录里；游戏文件放在 minecraft/
// （或 .minecraft/）下。
func parseMultiMC(zr *zip.ReadCloser) (*multimcConfig, error) {
	root, ok := multimcRootPrefix(zr)
	if !ok {
		return nil, fmt.Errorf("整合包里缺少 %s", multimcConfigName)
	}

	data, err := readZipFile(zr, root+multimcConfigName)
	if err != nil {
		return nil, err
	}
	cfg := parseIni(string(data))

	config := &multimcConfig{
		root:         root,
		minecraftDir: multimcMinecraftPrefix(zr, root),
		Name:         strings.TrimSpace(cfg["name"]),
		GameVersion:  strings.TrimSpace(cfg["IntendedVersion"]),
		Notes:        strings.TrimSpace(cfg["notes"]),
		Loader:       "vanilla",
	}

	if packData, err := readZipFile(zr, root+multimcPackName); err == nil {
		parseMultiMCPack(packData, config)
	}
	config.FileCount = countFilesUnder(zr, config.minecraftDir)
	if config.GameVersion == "" {
		return nil, fmt.Errorf("整合包没有写明游戏版本（%s 里缺少 net.minecraft 组件）", multimcPackName)
	}
	return config, nil
}

// multimcRootPrefix 找 instance.cfg 所在的前缀：根目录优先，否则找一层子目录。
func multimcRootPrefix(zr *zip.ReadCloser) (string, bool) {
	if zipHasFile(zr, multimcConfigName) {
		return "", true
	}
	for _, file := range zr.File {
		name := strings.TrimPrefix(strings.ReplaceAll(file.Name, "\\", "/"), "/")
		idx := strings.Index(name, "/")
		if idx <= 0 {
			continue
		}
		if strings.EqualFold(name[idx+1:], multimcConfigName) {
			return name[:idx+1], true
		}
	}
	return "", false
}

// multimcMinecraftPrefix 找游戏文件所在的目录前缀（minecraft/ 或 .minecraft/）。
func multimcMinecraftPrefix(zr *zip.ReadCloser, root string) string {
	for _, candidate := range []string{root + multimcMinecraftDir + "/", root + ".minecraft/"} {
		prefix := strings.ToLower(candidate)
		for _, file := range zr.File {
			name := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(file.Name, "\\", "/"), "/"))
			if strings.HasPrefix(name, prefix) {
				return candidate
			}
		}
	}
	return root + multimcMinecraftDir + "/"
}

// parseMultiMCPack 解析 mmc-pack.json 里的组件，取游戏版本与加载器。
func parseMultiMCPack(data []byte, config *multimcConfig) {
	var pack struct {
		Components []struct {
			UID     string `json:"uid"`
			Version string `json:"version"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &pack); err != nil {
		return
	}
	for _, component := range pack.Components {
		uid := strings.ToLower(strings.TrimSpace(component.UID))
		version := strings.TrimSpace(component.Version)
		switch uid {
		case "net.minecraft":
			if version != "" {
				config.GameVersion = version
			}
		default:
			if kind, ok := multimcComponents[uid]; ok && version != "" {
				config.Loader = kind
				config.LoaderVersion = version
			}
		}
	}
}

// parseIni 解析 instance.cfg 的「键=值」内容（值两侧的引号会去掉）。
func parseIni(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"`)
		if key != "" {
			out[key] = value
		}
	}
	return out
}

// countFilesUnder 统计压缩包里某个目录前缀下的文件数。
func countFilesUnder(zr *zip.ReadCloser, prefix string) int {
	lower := strings.ToLower(prefix)
	count := 0
	for _, file := range zr.File {
		if file.FileInfo().IsDir() {
			continue
		}
		name := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(file.Name, "\\", "/"), "/"))
		if strings.HasPrefix(name, lower) {
			count++
		}
	}
	return count
}

// preview 把 MultiMC 配置转成预览信息。
func (m *multimcConfig) preview() Preview {
	return Preview{
		Name:             m.Name,
		Version:          "",
		Format:           FormatMultiMC,
		MinecraftVersion: m.GameVersion,
		Loader:           m.Loader,
		LoaderVersion:    m.LoaderVersion,
		FileCount:        m.FileCount,
		Description:      m.Notes,
	}
}
