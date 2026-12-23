package launch

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// nativesMu 串行化「清空 + 解压」natives 目录的过程。
//
// 每个实例有自己独立的 natives 目录，通常不会互相干扰；但 Prepare 可能被并发调用
// （例如连续两次启动不同实例），清空目录属于破坏性操作，因此对其串行化。
var nativesMu sync.Mutex

// prepareNativesDir 清空并重建 natives 目录，然后把 tasks 里的 jar 解压进去。
//
// 对齐 HMCL DefaultLauncher.decompressNatives：先清空目标目录，再逐个解压，
// 已存在且大小相同的文件跳过重写（setReplaceExistentFile(false)）。
// 即使没有任何 natives 包也会创建空目录，因为 -Djava.library.path 指向该目录。
func prepareNativesDir(nativesDir string, tasks []nativeTask) error {
	nativesMu.Lock()
	defer nativesMu.Unlock()

	if err := os.MkdirAll(nativesDir, 0o755); err != nil {
		return fmt.Errorf("创建 natives 目录 %q 失败：%v", nativesDir, err)
	}
	// 先清空：不同架构 / 不同版本的 natives 混在一起，游戏会加载到错误的 dll。
	if err := cleanDir(nativesDir); err != nil {
		return fmt.Errorf("清空 natives 目录 %q 失败：%v", nativesDir, err)
	}
	for _, task := range tasks {
		// 缺失的 natives 包已在启动前校验中报告，此处跳过。
		if !isRegularFile(task.jarPath) {
			continue
		}
		if err := extractNatives(task.jarPath, nativesDir, task.excludes); err != nil {
			return fmt.Errorf("解压本地库 %s 失败：%v", task.lib.Name, err)
		}
	}
	return nil
}

// cleanDir 删除 dir 下的所有条目（保留 dir 本身）。
func cleanDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// extractNatives 把 natives 压缩包解压到 destDir。
//
// 跳过目录条目、META-INF/、extract.exclude 列出的前缀，以及 .sha1 / .git 结尾的文件
// （对齐 HMCL 的解压过滤），并拒绝绝对路径与「..」条目（zip-slip）。
// 目标位置已是同样大小的普通文件时跳过重写。
func extractNatives(zipPath, destDir string, excludes []string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开压缩包 %q 失败：%v", filepath.Base(zipPath), err)
	}
	defer zr.Close()

	root := filepath.Clean(destDir)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("创建解压目录 %q 失败：%v", root, err)
	}
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if name == "" || strings.HasSuffix(name, "/") || f.FileInfo().IsDir() {
			continue
		}
		if strings.HasPrefix(name, "META-INF/") || matchesAnyPrefix(name, excludes) {
			continue
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".sha1", ".git":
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
			return fmt.Errorf("解压 %q 失败：%v", f.Name, err)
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
