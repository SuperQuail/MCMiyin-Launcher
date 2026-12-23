package modpack

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Modrinth 整合包清单的固定取值。
const (
	mrpackGame = "minecraft"
	// mrpackOverridesDir / mrpackClientOverridesDir 是清单外的覆盖文件目录：
	// 后者只用于客户端，同名文件优先于前者。
	mrpackOverridesDir       = "overrides"
	mrpackClientOverridesDir = "client-overrides"
)

// mrpackIndex 是 Modrinth 整合包清单（modrinth.index.json）。
type mrpackIndex struct {
	// FormatVersion 清单格式版本（当前为 1）。
	FormatVersion int `json:"formatVersion"`
	// Game 游戏标识，固定为 minecraft。
	Game string `json:"game"`
	// VersionID 整合包版本号。
	VersionID string `json:"versionId"`
	// Name 整合包名称。
	Name string `json:"name"`
	// Summary 整合包简介。
	Summary string `json:"summary"`
	// Files 整合包列出的待下载文件。
	Files []mrpackFile `json:"files"`
	// Dependencies 依赖版本：minecraft 与各加载器。
	Dependencies map[string]string `json:"dependencies"`
}

// mrpackFile 是清单里的一个待下载文件。
type mrpackFile struct {
	// Path 相对实例目录的存放路径。
	Path string `json:"path"`
	// Hashes 文件哈希（sha1 / sha512）。
	Hashes map[string]string `json:"hashes"`
	// Env 环境标记（client / server 的 required / optional）。
	Env map[string]string `json:"env"`
	// Downloads 候选下载地址，取第一个。
	Downloads []string `json:"downloads"`
	// FileSize 文件大小（字节）。
	FileSize int64 `json:"fileSize"`
}

// parseMrpackIndex 解析 modrinth.index.json。
func parseMrpackIndex(data []byte) (*mrpackIndex, error) {
	var index mrpackIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf("整合包清单格式错误：%w", err)
	}
	if index.Game != "" && !strings.EqualFold(index.Game, mrpackGame) {
		return nil, fmt.Errorf("整合包清单的 game 字段不是 %s", mrpackGame)
	}
	if strings.TrimSpace(index.Dependencies["minecraft"]) == "" {
		return nil, errors.New("整合包清单缺少游戏版本（dependencies.minecraft）")
	}
	for i, file := range index.Files {
		if strings.TrimSpace(file.Path) == "" {
			return nil, fmt.Errorf("整合包清单第 %d 个文件缺少路径", i+1)
		}
		if len(file.Downloads) == 0 {
			return nil, fmt.Errorf("整合包清单第 %d 个文件（%s）没有下载地址", i+1, file.Path)
		}
	}
	return &index, nil
}

// preview 把清单转成预览信息。
func (m *mrpackIndex) preview() Preview {
	loader, loaderVersion := mrpackLoader(m.Dependencies)
	return Preview{
		Name:             strings.TrimSpace(m.Name),
		Version:          strings.TrimSpace(m.VersionID),
		Format:           FormatMRPack,
		MinecraftVersion: strings.TrimSpace(m.Dependencies["minecraft"]),
		Loader:           loader,
		LoaderVersion:    loaderVersion,
		FileCount:        len(m.Files),
		Description:      strings.TrimSpace(m.Summary),
	}
}

// mrpackLoader 从依赖表里取加载器与版本。
//
// 依赖键与 Modrinth 规范一致：fabric-loader / quilt-loader / forge / neoforge（也接受
// 兼容写法 neo-forge）。
func mrpackLoader(deps map[string]string) (loader, version string) {
	for _, key := range []string{"fabric-loader", "quilt-loader", "forge", "neoforge", "neo-forge"} {
		value := strings.TrimSpace(deps[key])
		if value == "" {
			continue
		}
		kind := normalizeLoader(key)
		if kind == "" {
			continue
		}
		return kind, value
	}
	return "vanilla", ""
}

// mrpackDependencyKey 把加载器标识映射成 Modrinth 清单的依赖键。
func mrpackDependencyKey(loader string) string {
	switch loader {
	case "fabric":
		return "fabric-loader"
	case "quilt":
		return "quilt-loader"
	case "forge":
		return "forge"
	case "neoforge":
		return "neoforge"
	default:
		return ""
	}
}

// sha1Of 取清单里某个文件的 sha1（没有时为空串）。
func (f mrpackFile) sha1Of() string {
	return strings.ToLower(strings.TrimSpace(f.Hashes["sha1"]))
}
