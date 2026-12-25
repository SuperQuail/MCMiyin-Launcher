package modpack

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/install"
)

// Update 按导入时记录的整合包文件更新实例内容。
//
// 只核对并更新整合包内容：缺失或 sha1 不符的文件重新下载，重新解压覆盖文件，
// 之前由整合包放进来、现在清单里已不再列出的文件会被删除（用户自己放进实例的
// 文件不在受管列表里，不会被删）。原版与加载器不重装，实例设置也不改动。
//
// 进度通过 onProgress 上报（Version 字段是实例 id，阶段归入 assets / libraries）。
func Update(ctx context.Context, instanceID string, opts Options, prev Record, onProgress func(install.StageProgress)) (Record, error) {
	id := strings.TrimSpace(instanceID)
	if !game.ValidInstanceID(id) {
		return Record{}, fmt.Errorf("实例 id %q 非法", instanceID)
	}
	if strings.TrimSpace(opts.GameDir) == "" {
		return Record{}, errors.New("未设置游戏目录，请先在设置里选择游戏目录")
	}
	if opts.Fetcher == nil {
		return Record{}, errors.New("下载器尚未就绪")
	}

	source := strings.TrimSpace(prev.SourcePath)
	if source == "" {
		return Record{}, errors.New("该实例没有整合包记录，无法更新")
	}
	if info, err := os.Stat(source); err != nil || info.IsDir() {
		return Record{}, errors.New("找不到整合包文件，无法更新")
	}

	parsed, err := parseFile(source)
	if err != nil {
		return Record{}, err
	}
	if preview := parsed.preview; len(preview.MinecraftVersion) > 0 && preview.Format == FormatCurseForge && opts.CurseForge == nil {
		return Record{}, errors.New("CurseForge 接口不可用，无法更新 CurseForge 整合包")
	}

	report := func(stage, message string, done, total int64) {
		if onProgress == nil {
			return
		}
		onProgress(install.StageProgress{
			Version: id,
			Stage:   stage,
			Message: message,
			Done:    done,
			Total:   total,
		})
	}

	contentDir := contentDirFor(opts.GameDir, opts.DataDir, id)
	managed, err := applyPackContent(ctx, source, parsed, opts, contentDir, report)
	if err != nil {
		return Record{}, err
	}

	// 刷新实例目录里的整合包标记（内容与版本可能已变化）。
	if err := writeMarker(opts.GameDir, id, parsed.preview, source); err != nil {
		report(install.StageAssets, "整合包标记保存失败，界面可能无法识别这是整合包实例", 1, 1)
	}

	// 清理上一版受管、这一版已不再列出的文件（以及它们留下的空目录）。
	stale := staleManagedFiles(prev.ManagedFiles, managed)
	if len(stale) > 0 {
		report(install.StageAssets, "清理整合包里已移除的文件", 0, int64(len(stale)))
		removed := removeManagedFiles(contentDir, stale)
		report(install.StageAssets, fmt.Sprintf("已清理 %d 个文件", removed), int64(len(stale)), int64(len(stale)))
	}

	record := Record{
		InstanceID:   id,
		Format:       parsed.preview.Format,
		SourcePath:   source,
		Name:         parsed.preview.Name,
		Version:      parsed.preview.Version,
		UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
		ManagedFiles: managed,
	}
	if strings.TrimSpace(opts.DataDir) != "" {
		if err := SaveRecord(opts.DataDir, record); err != nil {
			return Record{}, err
		}
	}
	report(install.StageDone, "整合包已更新", 1, 1)
	return record, nil
}

// staleManagedFiles 返回旧受管列表里已不在新列表中的路径（去重、排序）。
func staleManagedFiles(prev, current []string) []string {
	keep := make(map[string]bool, len(current))
	for _, rel := range current {
		keep[normalizeRelPath(rel)] = true
	}
	seen := make(map[string]bool, len(prev))
	out := make([]string, 0, len(prev))
	for _, rel := range prev {
		clean := normalizeRelPath(rel)
		if clean == "" || keep[clean] || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	sort.Strings(out)
	return out
}

// removeManagedFiles 删除受管文件并清理它们留下的空目录，返回实际删除的文件数。
//
// 路径必须落在 contentDir 内（拒绝目录穿越）；删除失败（文件已不存在等）跳过。
func removeManagedFiles(contentDir string, rels []string) int {
	removed := 0
	root := filepath.Clean(contentDir)
	for _, rel := range rels {
		target := joinUnder(root, rel)
		if target == "" {
			continue
		}
		info, err := os.Stat(target)
		if err != nil || info.IsDir() {
			continue
		}
		if err := os.Remove(target); err != nil {
			continue
		}
		removed++
		pruneEmptyDirs(root, filepath.Dir(target))
	}
	return removed
}

// pruneEmptyDirs 从 dir 开始向上删除空目录，直到 contentDir 为止。
func pruneEmptyDirs(root, dir string) {
	root = filepath.Clean(root)
	for current := filepath.Clean(dir); strings.HasPrefix(current, root+string(os.PathSeparator)); current = filepath.Dir(current) {
		entries, err := os.ReadDir(current)
		if err != nil || len(entries) > 0 {
			return
		}
		if err := os.Remove(current); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return
		}
	}
}
