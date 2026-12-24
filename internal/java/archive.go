package java

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// 解压相关的常量。
const (
	// extractPerm / extractExecPerm 是解压出来的文件权限：普通文件 0644，
	// 可执行文件（bin/java 等）与目录 0755。
	extractPerm     = 0o644
	extractExecPerm = 0o755
	// maxArchiveEntries 是单个压缩包允许的条目数上限，避免畸形包耗尽文件句柄。
	maxArchiveEntries = 1 << 16
)

// verifySHA256 校验文件的 sha256 摘要（小写十六进制）。
func verifySHA256(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("校验下载文件失败：%w", err)
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return fmt.Errorf("校验下载文件失败：%w", err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, strings.TrimSpace(want)) {
		return fmt.Errorf("校验下载文件失败：sha256 期望 %s，实际 %s（%d 字节）", want, got, n)
	}
	return nil
}

// extractArchive 按压缩包扩展名解压到 dir：.zip 走 zip，其余（.tar.gz / .tgz）走 tar.gz。
//
// onProgress 收到已解压的条目数与条目总数（tar.gz 无法预知条目数，Total 为 0）。
// 所有条目路径都会校验是否越出 dir（zip-slip 防护）。
func extractArchive(archive, dir string, onProgress func(done, total int64)) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建解压目录失败：%w", err)
	}
	name := strings.ToLower(filepath.Base(archive))
	switch {
	case strings.HasSuffix(name, ".zip"):
		return extractZip(archive, dir, onProgress)
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		return extractTarGz(archive, dir, onProgress)
	default:
		return fmt.Errorf("不支持的压缩包格式：%s", filepath.Base(archive))
	}
}

// extractZip 解压 zip 包。
func extractZip(archive, dir string, onProgress func(done, total int64)) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("打开 zip 失败：%w", err)
	}
	defer func() { _ = zr.Close() }()

	root, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("解析解压目录失败：%w", err)
	}
	total := int64(len(zr.File))
	if total > maxArchiveEntries {
		return fmt.Errorf("压缩包条目过多（%d 个）", total)
	}

	var done int64
	for _, f := range zr.File {
		target, terr := safeExtractPath(root, f.Name)
		if terr != nil {
			return terr
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, extractExecPerm); err != nil {
				return fmt.Errorf("创建目录 %s 失败：%w", target, err)
			}
			done++
			if onProgress != nil {
				onProgress(done, total)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), extractExecPerm); err != nil {
			return fmt.Errorf("创建目录 %s 失败：%w", filepath.Dir(target), err)
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = extractPerm
		}
		if err := extractZipEntry(f, target, mode); err != nil {
			return err
		}
		done++
		if onProgress != nil {
			onProgress(done, total)
		}
	}
	return nil
}

// extractZipEntry 把 zip 里的一个条目写到 target。
func extractZipEntry(f *zip.File, target string, mode os.FileMode) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("读取压缩包条目 %s 失败：%w", f.Name, err)
	}
	defer func() { _ = rc.Close() }()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("创建文件 %s 失败：%w", target, err)
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, rc); err != nil {
		return fmt.Errorf("解压 %s 失败：%w", f.Name, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("写入 %s 失败：%w", target, err)
	}
	return nil
}

// extractTarGz 解压 tar.gz 包，支持目录、普通文件、符号链接与硬链接。
//
// 指向解压目录之外的符号链接 / 硬链接会被拒绝，防止压缩包在磁盘上留出越界路径。
func extractTarGz(archive, dir string, onProgress func(done, total int64)) error {
	f, err := os.Open(archive)
	if err != nil {
		return fmt.Errorf("打开压缩包失败：%w", err)
	}
	defer func() { _ = f.Close() }()

	zr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("解压 gzip 流失败：%w", err)
	}
	defer func() { _ = zr.Close() }()

	root, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("解析解压目录失败：%w", err)
	}

	tr := tar.NewReader(zr)
	var done int64
	for {
		hdr, rerr := tr.Next()
		if errors.Is(rerr, io.EOF) {
			return nil
		}
		if rerr != nil {
			return fmt.Errorf("读取 tar 条目失败：%w", rerr)
		}
		if done >= maxArchiveEntries {
			return fmt.Errorf("压缩包条目过多（超过 %d 个）", maxArchiveEntries)
		}
		target, terr := safeExtractPath(root, hdr.Name)
		if terr != nil {
			return terr
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, extractExecPerm); err != nil {
				return fmt.Errorf("创建目录 %s 失败：%w", target, err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), extractExecPerm); err != nil {
				return fmt.Errorf("创建目录 %s 失败：%w", filepath.Dir(target), err)
			}
			if err := extractTarEntry(tr, target, tarMode(hdr)); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := extractSymlink(root, target, hdr.Linkname); err != nil {
				return err
			}
		case tar.TypeLink:
			source, serr := safeExtractPath(root, hdr.Linkname)
			if serr != nil {
				return serr
			}
			if err := os.MkdirAll(filepath.Dir(target), extractExecPerm); err != nil {
				return fmt.Errorf("创建目录 %s 失败：%w", filepath.Dir(target), err)
			}
			if err := linkOrCopy(source, target); err != nil {
				return err
			}
		default:
			// 设备文件、FIFO 等条目对运行时无用，直接跳过。
		}
		done++
		if onProgress != nil {
			onProgress(done, 0)
		}
	}
}

// extractTarEntry 把 tar 里的一个普通文件写到 target。
func extractTarEntry(r io.Reader, target string, mode os.FileMode) error {
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("创建文件 %s 失败：%w", target, err)
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, r); err != nil {
		return fmt.Errorf("解压 %s 失败：%w", target, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("写入 %s 失败：%w", target, err)
	}
	return nil
}

// extractSymlink 在 target 创建指向 linkname 的符号链接。
//
// linkname 是相对条目所在目录的路径或绝对路径：解析后必须仍在 root 内，
// 越界时拒绝（防止压缩包在解压目录之外放置符号链接）。
func extractSymlink(root, target, linkname string) error {
	if strings.TrimSpace(linkname) == "" {
		return nil
	}
	resolved := linkname
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(target), linkname)
	}
	if !isUnder(root, filepath.Clean(resolved)) && filepath.Clean(resolved) != root {
		return fmt.Errorf("压缩包内的符号链接 %s 指向解压目录之外（%s）", target, linkname)
	}
	if err := os.MkdirAll(filepath.Dir(target), extractExecPerm); err != nil {
		return fmt.Errorf("创建目录 %s 失败：%w", filepath.Dir(target), err)
	}
	_ = os.Remove(target)
	if err := os.Symlink(linkname, target); err != nil {
		return fmt.Errorf("创建符号链接 %s 失败：%w", target, err)
	}
	return nil
}

// linkOrCopy 优先创建硬链接，失败时（跨分区、文件系统不支持）退回复制。
func linkOrCopy(source, target string) error {
	_ = os.Remove(target)
	if err := os.Link(source, target); err == nil {
		return nil
	}
	in, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("读取硬链接源文件 %s 失败：%w", source, err)
	}
	defer func() { _ = in.Close() }()
	return extractTarEntry(in, target, extractPerm)
}

// tarMode 取 tar 条目对应的文件权限：可执行位保留，其余按普通文件处理。
func tarMode(hdr *tar.Header) os.FileMode {
	mode := os.FileMode(hdr.Mode).Perm()
	if mode&0o111 != 0 {
		return mode | extractExecPerm
	}
	return mode | extractPerm
}

// safeExtractPath 把压缩包里的条目名解析成 root 内的绝对路径。
//
// 绝对路径、包含「..」而越出 root 的条目一律拒绝（zip-slip 防护）。
func safeExtractPath(root, name string) (string, error) {
	cleaned := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("压缩包条目路径非法：%s", name)
	}
	cleaned = filepath.Clean(filepath.FromSlash(cleaned))
	if cleaned == "." || cleaned == ".." || filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("压缩包条目路径非法：%s", name)
	}
	target := filepath.Join(root, cleaned)
	if target != root && !isUnder(root, target) {
		return "", fmt.Errorf("压缩包条目越出解压目录：%s", name)
	}
	return target, nil
}

// findJavaExecutable 在解压出来的目录里找 java 可执行文件（按层宽优先）。
//
// 覆盖的布局：Windows 的 bin/java.exe、类 Unix 的 bin/java，以及 macOS 的
// <name>.jdk/Contents/Home/bin/java。找不到时返回 ok=false。
func findJavaExecutable(root string) (string, bool) {
	maxDepth := 4
	level := []string{root}
	for depth := 0; depth <= maxDepth && len(level) > 0; depth++ {
		next := make([]string, 0, len(level)*4)
		for _, dir := range level {
			candidate := filepath.Join(dir, "bin", javaExeName())
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, true
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				if entry.IsDir() {
					next = append(next, filepath.Join(dir, entry.Name()))
				}
			}
		}
		level = next
	}
	return "", false
}

// ensureExecutable 在类 Unix 平台上给 java 可执行文件补上可执行权限。
//
// 压缩包里的权限位在部分打包工具下会丢失（解压后是 0644），补上后再执行才不会
// 出现「权限不足」。
func ensureExecutable(path string) {
	if runtime.GOOS == "windows" {
		return
	}
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o111 != 0 {
		return
	}
	_ = os.Chmod(path, extractExecPerm)
}

// normalizePath 把路径规整成绝对路径（解析符号链接失败时保留原路径）。
func normalizePath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(trimmed); err == nil {
		trimmed = resolved
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return filepath.Clean(trimmed)
	}
	return abs
}

// samePath 判断两个路径是否指向同一个文件（Windows 上大小写不敏感）。
func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// isUnder 判断 path 是否在 root 之下（不含 root 自身）。
func isUnder(root, path string) bool {
	root = filepath.Clean(root)
	path = filepath.Clean(path)
	prefix := root + string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		return strings.HasPrefix(strings.ToLower(path), strings.ToLower(prefix))
	}
	return strings.HasPrefix(path, prefix)
}

// writeFileAtomic 用「同目录临时文件 + rename」原子写文件。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录 %s 失败：%w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败：%w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入临时文件失败：%w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("刷盘临时文件失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败：%w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换文件 %s 失败：%w", path, err)
	}
	return nil
}
