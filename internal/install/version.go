package install

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
)

// downloadInfo 是版本 JSON 里的一处下载描述（客户端、依赖库、分类器）。
type downloadInfo struct {
	Path string `json:"path"`
	URL  string `json:"url"`
	SHA1 string `json:"sha1"`
	Size int64  `json:"size"`
}

// assetIndexInfo 是版本 JSON 里的 assetIndex 段。
type assetIndexInfo struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	SHA1      string `json:"sha1"`
	Size      int64  `json:"size"`
	TotalSize int64  `json:"totalSize"`
}

// library 是版本 JSON 里 libraries 数组的一项。
type library struct {
	Name string `json:"name"`
	// URL 是库条目自身的仓库基址（Forge / Fabric 等第三方仓库会写），下载信息里
	// 没有 url 时用它拼 Maven 相对路径。
	URL string `json:"url"`
	// SHA1 / Size 是部分仓库（Fabric / Quilt 的 profile）直接写在库条目上的摘要与
	// 文件大小；没有 downloads.artifact 时用它们校验下载结果。
	SHA1      string            `json:"sha1"`
	Size      int64             `json:"size"`
	Downloads libraryDownloads  `json:"downloads"`
	Natives   map[string]string `json:"natives"`
	Rules     []rule            `json:"rules"`
	Extract   *extractRules     `json:"extract"`
}

// libraryDownloads 是依赖库的下载信息。
type libraryDownloads struct {
	Artifact    *downloadInfo           `json:"artifact"`
	Classifiers map[string]downloadInfo `json:"classifiers"`
}

// rule 是一条兼容性规则。
type rule struct {
	Action string  `json:"action"`
	OS     *ruleOS `json:"os"`
	// Features 是特性条件（如 has_custom_resolution）；安装阶段一律按 false 求值。
	Features map[string]bool `json:"features"`
}

// ruleOS 是规则里的操作系统条件。
type ruleOS struct {
	Name    string `json:"name"`    // windows / osx / linux
	Arch    string `json:"arch"`    // x86 / x86_64 / arm64
	Version string `json:"version"` // 系统版本正则；安装阶段没有系统版本信息，忽略该条件
}

// logConfigFile 是版本 JSON 里 logging.<键>.file 的下载信息。
type logConfigFile struct {
	// ID 是日志配置文件名（官方清单为 client-1.12.xml），安装到 assets/log_configs/<ID>。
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

// versionJSON 是版本描述文件里本包关心的字段子集。
type versionJSON struct {
	ID           string         `json:"id"`
	InheritsFrom string         `json:"inheritsFrom"`
	Type         string         `json:"type"`
	MainClass    string         `json:"mainClass"`
	Assets       string         `json:"assets"`
	AssetIndex   assetIndexInfo `json:"assetIndex"`
	Downloads    struct {
		Client downloadInfo `json:"client"`
	} `json:"downloads"`
	Libraries []library `json:"libraries"`
	// Logging 是日志配置（1.7 起的官方清单都带 client 一项）：日志配置文件要下载到
	// assets/log_configs/<id>，启动时把 logging.client.argument 追加进 JVM 参数。
	Logging map[string]loggingInfo `json:"logging"`
	// Jar 指定客户端 jar 用哪个版本的（加载器补丁版本常常没有自己的 jar）。
	Jar string `json:"jar"`
	// GameVersion 是 HMCL 3.17 风格清单里 patches 的 game 组件版本号（基础游戏版本）；
	// 没有 patches 时为空，此时基础游戏版本取继承链最底层节点的 id。
	GameVersion string `json:"-"`
}

// readVersionJSON 读取并解析版本描述文件。
//
// HMCL 3.17 风格的清单带 patches 数组（基础游戏与加载器分写在 patches 里），
// 这里先按 HMCL 语义重建为等价的标准版本描述再解析。
func readVersionJSON(path string) (versionJSON, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return versionJSON{}, fmt.Errorf("install: 读取版本描述文件 %q 失败: %w", path, err)
	}
	resolved, gameVersion, err := game.ResolveVersionPatches(data)
	if err != nil {
		return versionJSON{}, fmt.Errorf("install: 解析版本描述文件 %q 失败: %w", filepath.Base(path), err)
	}
	var v versionJSON
	if err := json.Unmarshal(resolved, &v); err != nil {
		return versionJSON{}, fmt.Errorf("install: 解析版本描述文件 %q 失败: %w", filepath.Base(path), err)
	}
	v.GameVersion = gameVersion
	return v, nil
}

// assetIndexFile 是资源索引（assets/indexes/<id>.json）的结构。
type assetIndexFile struct {
	// Virtual / MapToResources 是老版本（1.6 及更早）资源索引里的标记：那时资源
	// 按原文件名散放，而不是只按 hash 存在 objects/ 下。两者任一为真都要重建
	// 虚拟资源目录（HMCL 的 AssetIndex 把两个都视为「需要虚拟资源」）。
	Virtual        bool                   `json:"virtual"`
	MapToResources bool                   `json:"map_to_resources"`
	Objects        map[string]assetObject `json:"objects"`
}

// assetObject 是资源索引里的一个资源对象。
type assetObject struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

// readAssetIndex 读取并解析资源索引。
func readAssetIndex(path string) (assetIndexFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return assetIndexFile{}, fmt.Errorf("install: 读取资源索引 %q 失败: %w", path, err)
	}
	var idx assetIndexFile
	if err := json.Unmarshal(data, &idx); err != nil {
		return assetIndexFile{}, fmt.Errorf("install: 解析资源索引 %q 失败: %w", filepath.Base(path), err)
	}
	return idx, nil
}
