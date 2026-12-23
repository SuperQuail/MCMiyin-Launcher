package content

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// installWorld 把世界压缩包下载到临时文件后解压到 saves 目录下的新存档目录。
//
// 存档目录名取自文件名去掉 .zip 后缀；解压时校验条目路径，拒绝绝对路径与「..」
// 造成的目录穿越（zip-slip）。
func (c *Client) installWorld(ctx context.Context, file VersionFile, fileName, savesDir string) error {
	worldName := worldNameOf(fileName)
	if worldName == "" {
		return errors.New("无法从文件名确定存档名，请更换版本后重试")
	}

	if err := os.MkdirAll(savesDir, 0o755); err != nil {
		return fmt.Errorf("创建存档目录失败：%w", err)
	}

	tmpDir, err := os.MkdirTemp("", "miyin-world-")
	if err != nil {
		return fmt.Errorf("创建临时目录失败：%w", err)
	}
	defer os.RemoveAll(tmpDir)

	zipPath := filepath.Join(tmpDir, fileName)
	if err := c.Fetcher.Fetch(ctx, file.URL, zipPath, file.SHA1, nil); err != nil {
		return fmt.Errorf("下载 %s 失败：%w", fileName, err)
	}

	dest := joinUnder(savesDir, worldName)
	if dest == "" {
		return fmt.Errorf("存档名 %q 非法，无法安装", worldName)
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return fmt.Errorf("创建存档目录失败：%w", err)
	}
	if err := extractZip(zipPath, dest); err != nil {
		_ = os.RemoveAll(dest)
		return err
	}
	return nil
}

// worldNameOf 从压缩包文件名得到存档目录名（去掉 .zip 后缀并做安全校验）。
func worldNameOf(fileName string) string {
	base := strings.TrimSpace(fileName)
	if strings.EqualFold(filepath.Ext(base), ".zip") {
		base = base[:len(base)-len(".zip")]
	}
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == ".." {
		return ""
	}
	if strings.ContainsAny(base, `/\:`) || strings.Contains(base, "..") {
		return ""
	}
	for _, r := range base {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return base
}

// maxZipEntries 是一次解压允许的最大条目数（防止异常压缩包）。
const maxZipEntries = 50000

// extractZip 把 zip 解压到 dest 目录，拒绝绝对路径与目录穿越条目。
func extractZip(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开压缩包失败：%w", err)
	}
	defer zr.Close()

	cleanDest := filepath.Clean(dest)
	if len(zr.File) > maxZipEntries {
		return fmt.Errorf("压缩包条目过多（%d 个），已放弃解压", len(zr.File))
	}

	for _, entry := range zr.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		// 去掉 zip 里常见的前导 "./"。
		name = strings.TrimPrefix(name, "./")
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		clean := path.Clean(name)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") ||
			strings.HasPrefix(clean, "/") || strings.Contains(clean, ":") {
			return fmt.Errorf("压缩包包含不安全的路径：%s", entry.Name)
		}

		target := filepath.Join(cleanDest, filepath.FromSlash(clean))
		if !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("压缩包包含不安全的路径：%s", entry.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("创建目录失败：%w", err)
		}
		if err := writeZipEntry(entry, target); err != nil {
			return err
		}
	}
	return nil
}

// writeZipEntry 把一个 zip 条目解压到 target。
func writeZipEntry(entry *zip.File, target string) error {
	rc, err := entry.Open()
	if err != nil {
		return fmt.Errorf("读取压缩包条目 %s 失败：%w", entry.Name, err)
	}
	defer rc.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("写入 %s 失败：%w", filepath.Base(target), err)
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return fmt.Errorf("写入 %s 失败：%w", filepath.Base(target), err)
	}
	return out.Close()
}
