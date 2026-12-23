package modpack

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/instance"
)

// 导出时的固定取值。
const (
	// exportFormatVersion 是 Modrinth 整合包清单格式版本。
	exportFormatVersion = 1
	// exportPackVersion 是导出的整合包版本号。
	exportPackVersion = "1.0.0"
	// exportOverridesDir 是导出时存放本地文件的目录（Modrinth 规范的 overrides）。
	exportOverridesDir = "overrides"
)

// exportExcludedDirs 是不导出的实例目录：存档、日志、崩溃报告、natives 与截图
// 属于本机数据，不进整合包。以 "." 开头的隐藏目录（如加载器的 .fabric 缓存）
// 也一并跳过。
var exportExcludedDirs = map[string]bool{
	"saves":         true,
	"logs":          true,
	"crash-reports": true,
	"natives":       true,
	"screenshots":   true,
}

// exportExcluded 判断实例顶层路径是否不导出。
func exportExcluded(top string) bool {
	return exportExcludedDirs[top] || strings.HasPrefix(top, ".")
}

// ExportOptions 是导出整合包的参数。
type ExportOptions struct {
	// InstanceID 要导出的实例 id。
	InstanceID string
	// GameDir 游戏根目录。
	GameDir string
	// DataDir 启动器数据目录。
	DataDir string
	// Target 输出文件路径（.mrpack）。
	Target string
}

// Export 把实例导出为 Modrinth 整合包（.mrpack）。
//
// 清单里写明游戏版本与加载器版本；实例目录下的模组、配置、资源包、光影等文件打进
// overrides/，存档、日志、崩溃报告与 natives 不导出。
func Export(ctx context.Context, opts ExportOptions) error {
	if strings.TrimSpace(opts.Target) == "" {
		return errors.New("未指定导出路径")
	}
	id := strings.TrimSpace(opts.InstanceID)
	if id == "" {
		return errors.New("未指定要导出的实例")
	}

	detail, err := instance.NewManager(opts.GameDir, opts.DataDir).Detail(id)
	if err != nil {
		return err
	}
	gameVersion := strings.TrimSpace(detail.Instance.Version)
	if gameVersion == "" {
		gameVersion = detail.Instance.ID
	}

	dependencies := map[string]string{"minecraft": gameVersion}
	for _, loader := range detail.Loaders {
		key := mrpackDependencyKey(loader.Kind)
		if key == "" || strings.TrimSpace(loader.Version) == "" {
			continue
		}
		dependencies[key] = strings.TrimSpace(loader.Version)
		break
	}

	manifest := mrpackIndex{
		FormatVersion: exportFormatVersion,
		Game:          mrpackGame,
		VersionID:     exportPackVersion,
		Name:          id,
		Files:         []mrpackFile{},
		Dependencies:  dependencies,
	}
	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化整合包清单失败：%w", err)
	}
	manifestData = append(manifestData, '\n')

	contentDir := contentDirFor(opts.GameDir, opts.DataDir, id)
	if err := os.MkdirAll(filepath.Dir(opts.Target), 0o755); err != nil {
		return fmt.Errorf("创建导出目录失败：%w", err)
	}

	file, err := os.Create(opts.Target)
	if err != nil {
		return fmt.Errorf("创建整合包文件失败：%w", err)
	}
	success := false
	defer func() {
		file.Close()
		if !success {
			_ = os.Remove(opts.Target)
		}
	}()

	zw := zip.NewWriter(file)
	if err := writeZipBytes(zw, mrpackIndexName, manifestData); err != nil {
		zw.Close()
		return err
	}
	if err := ctx.Err(); err != nil {
		zw.Close()
		return err
	}
	if err := addOverrides(ctx, zw, contentDir, id); err != nil {
		zw.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("写入整合包失败：%w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("写入整合包失败：%w", err)
	}
	success = true
	return nil
}

// addOverrides 把实例目录下要导出的文件写进 overrides/。
func addOverrides(ctx context.Context, zw *zip.Writer, contentDir, instanceID string) error {
	if _, err := os.Stat(contentDir); err != nil {
		// 实例目录不存在时只导出清单。
		return nil
	}
	instanceFiles := map[string]bool{
		instanceID + ".json": true,
		instanceID + ".jar":  true,
		".launching":         true,
	}
	return filepath.WalkDir(contentDir, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if current == contentDir {
			return nil
		}
		rel, rerr := filepath.Rel(contentDir, current)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		top := strings.SplitN(rel, "/", 2)[0]

		if entry.IsDir() {
			if exportExcluded(top) {
				return filepath.SkipDir
			}
			return nil
		}
		if top == rel && instanceFiles[rel] {
			return nil
		}
		if exportExcluded(top) {
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}

		in, oerr := os.Open(current)
		if oerr != nil {
			return nil
		}
		defer in.Close()

		header := &zip.FileHeader{
			Name:   exportOverridesDir + "/" + rel,
			Method: zip.Deflate,
		}
		writer, werr := zw.CreateHeader(header)
		if werr != nil {
			return fmt.Errorf("写入整合包失败：%w", werr)
		}
		if _, cerr := io.Copy(writer, in); cerr != nil {
			return fmt.Errorf("写入整合包失败：%w", cerr)
		}
		return nil
	})
}

// writeZipBytes 把一个内存里的文件写进 zip。
func writeZipBytes(zw *zip.Writer, name string, data []byte) error {
	writer, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
	if err != nil {
		return fmt.Errorf("写入整合包失败：%w", err)
	}
	if _, err := writer.Write(data); err != nil {
		return fmt.Errorf("写入整合包失败：%w", err)
	}
	return nil
}
