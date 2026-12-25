package modpack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
)

// Marker 是写在实例目录里的整合包标记（文件名为 game.ModpackMarkerFile）。
//
// 实例扫描只判断标记文件是否存在，据此把实例识别为整合包实例；标记内容是
// 最小化的来源信息，便于排查。
type Marker struct {
	// Format 整合包格式："mrpack" | "curseforge" | "multimc"。
	Format string `json:"format"`
	// Name 整合包名称。
	Name string `json:"name"`
	// Version 整合包版本。
	Version string `json:"version"`
	// Source 导入时使用的整合包文件路径。
	Source string `json:"source"`
}

// markerPath 返回实例目录里的整合包标记文件路径。
func markerPath(gameDir, instanceID string) string {
	return filepath.Join(gameDir, "versions", instanceID, game.ModpackMarkerFile)
}

// writeMarker 把整合包标记写进实例目录（覆盖旧标记，原子写入）。
func writeMarker(gameDir, instanceID string, preview Preview, source string) error {
	path := markerPath(gameDir, instanceID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建实例目录失败：%w", err)
	}
	data, err := json.MarshalIndent(Marker{
		Format:  preview.Format,
		Name:    preview.Name,
		Version: preview.Version,
		Source:  source,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化整合包标记失败：%w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}
