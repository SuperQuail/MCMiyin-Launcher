package install

import (
	"archive/zip"
	"context"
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
	url        string
	sha1       string
	dest       string
	excludes   []string
}

// installNatives 下载带 natives 映射的库对应的分类器包，并解压到
// <GameDir>/versions/<id>/natives/。
//
// natives 目录无论有没有内容都会创建，启动器拼 -Djava.library.path 时
// 需要它存在。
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
	for n, task := range tasks {
		if err := ctx.Err(); err != nil {
			return err
		}
		p.emit(StageNatives, fmt.Sprintf("解压本地库 %d/%d", n+1, total), int64(n), total)
		if err := i.fetchWithFallback(ctx, task.url, task.dest, task.sha1, nil); err != nil {
			return fmt.Errorf("install: 下载本地库 %s 失败: %w", task.lib.Name, err)
		}
		if err := extractNatives(task.dest, nativesDir, task.excludes); err != nil {
			return fmt.Errorf("install: 解压本地库 %s 失败: %w", task.lib.Name, err)
		}
	}
	p.emit(StageNatives, fmt.Sprintf("解压本地库 %d/%d", total, total), total, total)
	return nil
}

// nativesPlan 计算当前平台需要下载并解压的 natives 分类器包。
func (i *Installer) nativesPlan(v versionJSON) ([]nativesTask, error) {
	root := filepath.Join(i.GameDir, "libraries")
	platform, archBits := hostOS(), hostArchBits()
	tasks := make([]nativesTask, 0, 4)
	for _, lib := range v.Libraries {
		if len(lib.Natives) == 0 || !rulesAllow(lib.Rules) {
			continue
		}
		cls, ok := nativesClassifier(lib.Natives, platform, archBits)
		if !ok {
			continue
		}
		dl, ok := lib.Downloads.Classifiers[cls]
		if !ok {
			// 版本 JSON 声明了这个平台的 natives，但没有对应的分类器包：跳过。
			continue
		}
		rel := dl.Path
		if rel == "" {
			rel = mavenPathWithClassifier(lib.Name, cls)
		}
		if rel == "" {
			continue
		}
		url := dl.URL
		if url == "" {
			url = DefaultLibraryBase + rel
		}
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
			url:        url,
			sha1:       dl.SHA1,
			dest:       dest,
			excludes:   excludes,
		})
	}
	return tasks, nil
}

// extractNatives 把 natives 压缩包解压到 destDir。
//
// 跳过目录条目、extract.exclude 列出的前缀（如 "META-INF/"）以及 META-INF/，
// 并拒绝绝对路径与「..」条目（zip-slip）。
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
