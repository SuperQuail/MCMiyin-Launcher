package instance

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// 存档备份相关的约定。
const (
	backupsDirName = "backups"
	savesDirName   = "saves"
	backupTimeForm = "20060102-150405"
)

// WorldBackup 是一条世界备份记录。
type WorldBackup struct {
	// Path 备份文件的完整路径。
	Path string `json:"path"`
	// World 备份对应的存档目录名。
	World string `json:"world"`
	// Size 备份文件大小（字节）。
	Size int64 `json:"size"`
	// Created 备份时间（RFC3339，UTC）。
	Created string `json:"created"`
}

// backupsDir 返回某个实例的备份目录 <dataDir>/backups/<instanceID>。
func (m *Manager) backupsDir(id string) string {
	return filepath.Join(m.dataDir, backupsDirName, id)
}

// savesDir 返回实例的存档目录（按版本隔离解析）。
func (m *Manager) savesDir(id string) (string, error) {
	root, err := m.contentRoot(id)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, savesDirName), nil
}

// BackupWorld 把实例的一个存档打包成 zip 存到备份目录，返回备份文件路径。
func (m *Manager) BackupWorld(id, world string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	world = strings.TrimSpace(world)
	if !isSafeName(world) {
		return "", fmt.Errorf("存档名 %q 含非法字符，不能包含 / \\ : 或 ..", world)
	}
	savesDir, err := m.savesDir(id)
	if err != nil {
		return "", err
	}
	srcDir := filepath.Join(savesDir, world)
	if !isDir(srcDir) {
		return "", fmt.Errorf("未找到存档 %s", world)
	}

	dir := m.backupsDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建备份目录失败：%w", err)
	}
	// 同一秒内重复备份时补序号，避免覆盖上一次的备份。
	base := world + "-" + time.Now().Format(backupTimeForm)
	target := filepath.Join(dir, base+zipExt)
	for seq := 2; ; seq++ {
		if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
			break
		}
		target = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, seq, zipExt))
	}

	if err := zipDir(srcDir, world, target); err != nil {
		_ = os.Remove(target)
		return "", err
	}
	return target, nil
}

// zipDir 把 srcDir 目录（含子目录）打包成 zip，条目路径以 prefix 开头。
func zipDir(srcDir, prefix, target string) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), filepath.Base(target)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("创建备份文件失败：%w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}

	zw := zip.NewWriter(tmp)
	walkErr := filepath.WalkDir(srcDir, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, current)
		if err != nil {
			return err
		}
		name := prefix
		if rel != "." {
			name = prefix + "/" + filepath.ToSlash(rel)
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = name
		header.Method = zip.Deflate
		writer, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		in, err := os.Open(current)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(writer, in)
		return err
	})
	if walkErr != nil {
		_ = zw.Close()
		cleanup()
		return fmt.Errorf("打包存档失败：%w", walkErr)
	}
	if err := zw.Close(); err != nil {
		cleanup()
		return fmt.Errorf("打包存档失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("写入备份文件失败：%w", err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("保存备份文件失败：%w", err)
	}
	return nil
}

// WorldBackups 列出实例的全部存档备份（按时间倒序：最新的在前）。
func (m *Manager) WorldBackups(id string) ([]WorldBackup, error) {
	id, err := m.checkID(id)
	if err != nil {
		return nil, err
	}
	dir := m.backupsDir(id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []WorldBackup{}, nil
		}
		return nil, fmt.Errorf("读取备份目录失败：%w", err)
	}

	out := make([]WorldBackup, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), zipExt) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out = append(out, WorldBackup{
			Path:    filepath.Join(dir, entry.Name()),
			World:   backupWorldName(entry.Name()),
			Size:    info.Size(),
			Created: info.ModTime().UTC().Format(time.RFC3339),
		})
	}
	// 文件名里的时间是定长格式，按路径倒序即最新的在前。
	sortBackups(out)
	return out, nil
}

// sortBackups 按备份时间倒序排列（路径名里的时间戳定长，可直接比较）。
func sortBackups(items []WorldBackup) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j-1].Path < items[j].Path; j-- {
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
}

// backupWorldName 从备份文件名里取出存档名（去掉末尾的 -yyyyMMdd-HHmmss[-序号].zip）。
func backupWorldName(fileName string) string {
	base := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	parts := strings.Split(base, "-")
	if len(parts) >= 3 {
		// 末尾两段是日期与时间；单次备份时倒数第二段长度为 8。
		if len(parts[len(parts)-2]) == 8 && len(parts[len(parts)-1]) >= 6 {
			return strings.Join(parts[:len(parts)-2], "-")
		}
	}
	return base
}

// BackupPath 校验备份文件路径位于该实例的备份目录内，返回规范化后的绝对路径。
func (m *Manager) BackupPath(id, backupPath string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	candidate := strings.TrimSpace(backupPath)
	if candidate == "" {
		return "", errors.New("未指定备份文件")
	}
	dir, err := filepath.Abs(m.backupsDir(id))
	if err != nil {
		return "", fmt.Errorf("备份目录不可用：%w", err)
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("备份文件路径不可用：%w", err)
	}
	rel, err := filepath.Rel(dir, abs)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.Contains(rel, string(os.PathSeparator)) {
		return "", errors.New("备份文件不在该实例的备份目录内")
	}
	return abs, nil
}

// RestoreWorldBackup 把备份解压回实例的存档目录，返回恢复的世界名。
//
// 先校验压缩包里的所有条目路径都安全（拒绝绝对路径与目录穿越），再解压到存档目录下
// 的临时目录，最后替换同名存档（原存档被完整替换）。
func (m *Manager) RestoreWorldBackup(id, backupPath string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	abs, err := m.BackupPath(id, backupPath)
	if err != nil {
		return "", err
	}
	if !isRegularFile(abs) {
		return "", errors.New("备份文件不存在")
	}
	savesDir, err := m.savesDir(id)
	if err != nil {
		return "", err
	}

	zr, err := zip.OpenReader(abs)
	if err != nil {
		return "", errors.New("备份文件不是有效的 zip 压缩包")
	}
	defer zr.Close()

	world, err := backupWorldFromZip(zr)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(savesDir, 0o755); err != nil {
		return "", fmt.Errorf("创建存档目录失败：%w", err)
	}
	tmpDir, err := os.MkdirTemp(savesDir, ".restore-")
	if err != nil {
		return "", fmt.Errorf("创建恢复目录失败：%w", err)
	}
	if err := extractBackup(zr, tmpDir); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", err
	}

	// 备份里的条目都在 <存档名>/ 之下，解压后取这一层目录替换同名存档。
	extracted := filepath.Join(tmpDir, world)
	if !isDir(extracted) {
		_ = os.RemoveAll(tmpDir)
		return "", errors.New("备份文件格式不正确：缺少存档目录")
	}

	target := filepath.Join(savesDir, world)
	old := ""
	if _, err := os.Stat(target); err == nil {
		old = target + ".old-" + time.Now().Format(backupTimeForm)
		if err := os.Rename(target, old); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", fmt.Errorf("替换存档失败：%w", err)
		}
	}
	if err := os.Rename(extracted, target); err != nil {
		if old != "" {
			_ = os.Rename(old, target)
		}
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("恢复存档失败：%w", err)
	}
	_ = os.RemoveAll(tmpDir)
	if old != "" {
		_ = os.RemoveAll(old)
	}
	return world, nil
}

// backupWorldFromZip 从备份压缩包里取出存档目录名（所有条目共有的第一层目录）。
func backupWorldFromZip(zr *zip.ReadCloser) (string, error) {
	world := ""
	for _, entry := range zr.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		name = strings.TrimPrefix(name, "./")
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		parts := strings.SplitN(name, "/", 2)
		if len(parts) < 2 || !isSafeName(parts[0]) {
			return "", fmt.Errorf("备份文件里含有不安全的路径：%s", entry.Name)
		}
		if world == "" {
			world = parts[0]
		} else if world != parts[0] {
			return "", errors.New("备份文件格式不正确：包含多个存档目录")
		}
	}
	if world == "" {
		return "", errors.New("备份文件是空的")
	}
	return world, nil
}

// extractBackup 把备份压缩包解压到 dest（所有条目已在打开时校验过路径）。
func extractBackup(zr *zip.ReadCloser, dest string) error {
	cleanDest := filepath.Clean(dest)
	for _, entry := range zr.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		name = strings.TrimPrefix(name, "./")
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		rel := path.Clean(name)
		if rel == "." || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "../") || strings.Contains(rel, ":") {
			return fmt.Errorf("备份文件里含有不安全的路径：%s", entry.Name)
		}
		target := filepath.Join(cleanDest, filepath.FromSlash(rel))
		if !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("备份文件里含有不安全的路径：%s", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("创建目录失败：%w", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("创建目录失败：%w", err)
		}
		rc, err := entry.Open()
		if err != nil {
			return fmt.Errorf("读取备份条目 %s 失败：%w", entry.Name, err)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return fmt.Errorf("写入 %s 失败：%w", filepath.Base(target), err)
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		if closeErr := out.Close(); copyErr == nil {
			copyErr = closeErr
		}
		if copyErr != nil {
			return fmt.Errorf("写入 %s 失败：%w", filepath.Base(target), copyErr)
		}
	}
	return nil
}

// DeleteWorldBackup 删除一个备份文件（路径必须在该实例的备份目录内）。
func (m *Manager) DeleteWorldBackup(id, backupPath string) error {
	id, err := m.checkID(id)
	if err != nil {
		return err
	}
	abs, err := m.BackupPath(id, backupPath)
	if err != nil {
		return err
	}
	if err := os.Remove(abs); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errors.New("备份文件不存在")
		}
		return fmt.Errorf("删除备份文件失败：%w", err)
	}
	return nil
}

// WorldName 从备份文件路径里取出它对应的存档名（供界面展示）。
func WorldName(backupPath string) string {
	return backupWorldName(filepath.Base(backupPath))
}
