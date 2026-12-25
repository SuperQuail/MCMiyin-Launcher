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
)

// 世界管理相关的约定。
//
// 存档目录 <工作目录>/saves 下每个子目录是一个世界。世界名就是目录名，因此必须
// 是安全的单层目录名（不能含路径分隔符、盘符、「..」与控制字符），并且不区分
// 大小写地保证唯一（Windows 文件系统本身不区分大小写）。
const (
	// maxWorldNameLen 是世界目录名的字节数上限。
	maxWorldNameLen = 64
	// defaultWorldName 是导入时取不到名字的兜底世界名。
	defaultWorldName = "world"
	// maxImportEntries 是导入世界 zip 的条目数上限（防解压炸弹）。
	maxImportEntries = 20000
	// maxImportBytes 是导入世界 zip 解压后的总字节数上限（防解压炸弹）。
	maxImportBytes = 1 << 30
)

// checkWorldName 校验一个新的世界名：去空白后非空、是安全的单层目录名、长度受限。
func checkWorldName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("世界名不能为空")
	}
	if len(name) > maxWorldNameLen {
		return "", fmt.Errorf("世界名 %q 过长（最多 %d 个字符）", name, maxWorldNameLen)
	}
	if !isSafeName(name) {
		return "", fmt.Errorf("世界名 %q 含非法字符，不能包含 / \\ : 或 ..", name)
	}
	return name, nil
}

// worldDirPath 返回存档目录下某个世界的目录路径，并拒绝不安全的目录名。
func worldDirPath(savesDir, world string) (string, error) {
	if !isSafeName(world) {
		return "", fmt.Errorf("世界名 %q 含非法字符，不能包含 / \\ : 或 ..", world)
	}
	target, err := safeJoin(savesDir, world)
	if err != nil {
		return "", fmt.Errorf("世界名 %q 含非法字符，不能包含 / \\ : 或 ..", world)
	}
	return target, nil
}

// worldExistsFold 判断存档目录里是否已有同名世界（不区分大小写）。
//
// 忽略以「.」开头的临时目录（导入/恢复过程中的中间目录）。
func worldExistsFold(savesDir, name string) bool {
	entries, err := os.ReadDir(savesDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if strings.EqualFold(entry.Name(), name) {
			return true
		}
	}
	return false
}

// uniqueWorldName 为导入的世界挑一个不冲突的目录名：base、base-2、base-3……
func uniqueWorldName(savesDir, base string) string {
	if !worldExistsFold(savesDir, base) {
		return base
	}
	for seq := 2; seq < 1000; seq++ {
		candidate := fmt.Sprintf("%s-%d", base, seq)
		if len(candidate) > maxWorldNameLen {
			candidate = candidate[:maxWorldNameLen]
		}
		if !worldExistsFold(savesDir, candidate) {
			return candidate
		}
	}
	return base
}

// CopyWorld 把存档 world 复制为同目录下的 newName，返回规范化后的新世界名。
//
// 递归复制世界目录里的所有子目录与普通文件（保持相对目录结构，符号链接等非常规
// 文件跳过）；复制失败时清理半成品目录，不留残留。
func (m *Manager) CopyWorld(id, world, newName string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	savesDir, err := m.savesDir(id)
	if err != nil {
		return "", err
	}
	world = strings.TrimSpace(world)
	srcDir, err := worldDirPath(savesDir, world)
	if err != nil {
		return "", err
	}
	if !isDir(srcDir) {
		return "", fmt.Errorf("未找到存档 %s", world)
	}
	newName, err = checkWorldName(newName)
	if err != nil {
		return "", err
	}
	if worldExistsFold(savesDir, newName) {
		return "", fmt.Errorf("存档 %s 已存在", newName)
	}

	dstDir := filepath.Join(savesDir, newName)
	if err := copyWorldDir(srcDir, dstDir); err != nil {
		_ = os.RemoveAll(dstDir)
		return "", fmt.Errorf("复制存档失败：%w", err)
	}
	return newName, nil
}

// RenameWorld 把存档 world 重命名为 newName，返回规范化后的新世界名。
func (m *Manager) RenameWorld(id, world, newName string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	savesDir, err := m.savesDir(id)
	if err != nil {
		return "", err
	}
	world = strings.TrimSpace(world)
	srcDir, err := worldDirPath(savesDir, world)
	if err != nil {
		return "", err
	}
	if !isDir(srcDir) {
		return "", fmt.Errorf("未找到存档 %s", world)
	}
	newName, err = checkWorldName(newName)
	if err != nil {
		return "", err
	}
	if newName == world {
		return world, nil
	}
	if worldExistsFold(savesDir, newName) {
		return "", fmt.Errorf("存档 %s 已存在", newName)
	}

	dstDir := filepath.Join(savesDir, newName)
	if err := os.Rename(srcDir, dstDir); err != nil {
		return "", fmt.Errorf("重命名存档失败：%w", err)
	}
	return newName, nil
}

// ExportWorld 把存档 world 打包成 zip 写到 target，返回写入的路径。
//
// 压缩包结构与 BackupWorld 一致：条目都以 <世界名>/ 开头，可以被 RestoreWorldBackup
// 直接恢复，也能被本包的导入逻辑识别。
func (m *Manager) ExportWorld(id, world, target string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	savesDir, err := m.savesDir(id)
	if err != nil {
		return "", err
	}
	world = strings.TrimSpace(world)
	srcDir, err := worldDirPath(savesDir, world)
	if err != nil {
		return "", err
	}
	if !isDir(srcDir) {
		return "", fmt.Errorf("未找到存档 %s", world)
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return "", errors.New("未指定保存路径")
	}
	if dir := filepath.Dir(target); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("创建导出目录失败：%w", err)
		}
	}
	if err := zipDir(srcDir, world, target); err != nil {
		_ = os.Remove(target)
		return "", err
	}
	return target, nil
}

// ImportWorld 把 zip 文件导入实例的存档目录，返回导入后的世界名。
//
// zip 里的条目路径全部先校验（拒绝绝对路径、目录穿越与盘符），解压到存档目录下的
// 临时目录，再整目录搬到最终世界名。世界名优先取压缩包里唯一的根目录名，否则取
// zip 文件名；与已有世界重名时自动加序号（不覆盖已有世界）。
func (m *Manager) ImportWorld(id, zipPath string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	zipPath = strings.TrimSpace(zipPath)
	if zipPath == "" {
		return "", errors.New("未指定世界压缩包")
	}
	if !isRegularFile(zipPath) {
		return "", errors.New("世界压缩包不存在")
	}
	savesDir, err := m.savesDir(id)
	if err != nil {
		return "", err
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", errors.New("不是有效的 zip 压缩包")
	}
	defer zr.Close()

	entries, err := planImportEntries(zr)
	if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "", errors.New("压缩包里没有可导入的世界内容")
	}

	if err := os.MkdirAll(savesDir, 0o755); err != nil {
		return "", fmt.Errorf("创建存档目录失败：%w", err)
	}
	tmpDir, err := os.MkdirTemp(savesDir, ".import-")
	if err != nil {
		return "", fmt.Errorf("创建导入目录失败：%w", err)
	}
	if err := extractImportEntries(entries, tmpDir); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", err
	}

	// 内容来源：压缩包里唯一的顶层目录，否则就是解压目录本身。
	source := tmpDir
	if root := singleTopDir(entries); root != "" {
		source = filepath.Join(tmpDir, root)
	}
	if !isDir(source) {
		_ = os.RemoveAll(tmpDir)
		return "", errors.New("压缩包格式不正确：缺少世界目录")
	}

	name := checkImportedWorldName(zipBaseName(zipPath))
	if root := singleTopDir(entries); root != "" {
		if candidate, cerr := checkWorldName(root); cerr == nil {
			name = candidate
		}
	}
	name = uniqueWorldName(savesDir, name)

	target := filepath.Join(savesDir, name)
	if err := os.Rename(source, target); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("导入存档失败：%w", err)
	}
	_ = os.RemoveAll(tmpDir)
	return name, nil
}

// importEntry 是导入计划里的一条 zip 条目：相对路径（以 / 分隔）与文件信息。
type importEntry struct {
	rel  string
	file *zip.File
}

// planImportEntries 校验 zip 条目并生成导入计划。
//
// 规则：拒绝目录穿越 / 绝对路径 / 盘符（zip-slip）、跳过目录项与「.」开头的垃圾
// 文件、限制条目数与解压后总字节数（防解压炸弹）。
func planImportEntries(zr *zip.ReadCloser) ([]importEntry, error) {
	if len(zr.File) > maxImportEntries {
		return nil, fmt.Errorf("压缩包条目过多（%d 个，上限 %d）", len(zr.File), maxImportEntries)
	}
	out := make([]importEntry, 0, len(zr.File))
	var total int64
	for _, entry := range zr.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		name = strings.TrimPrefix(name, "./")
		if name == "" || strings.HasSuffix(name, "/") || entry.FileInfo().IsDir() {
			continue
		}
		rel := path.Clean(name)
		if rel == "." || rel == ".." || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "../") || strings.Contains(rel, ":") {
			return nil, fmt.Errorf("压缩包内含有不安全的路径：%s", entry.Name)
		}
		if hasHiddenPart(rel) {
			// 跳过「.DS_Store」「__MACOSX/」这类垃圾条目。
			continue
		}
		total += int64(entry.UncompressedSize64)
		if total > maxImportBytes {
			return nil, fmt.Errorf("压缩包解压后超过 %d 字节上限", int64(maxImportBytes))
		}
		out = append(out, importEntry{rel: rel, file: entry})
	}
	return out, nil
}

// hasHiddenPart 判断相对路径里是否有以「.」或「__」开头的片段（点文件与垃圾目录）。
func hasHiddenPart(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." {
			continue
		}
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "__") {
			return true
		}
	}
	return false
}

// singleTopDir 返回所有条目共有的第一层目录名；条目不在同一目录下时返回空串。
func singleTopDir(entries []importEntry) string {
	root := ""
	for _, entry := range entries {
		parts := strings.SplitN(entry.rel, "/", 2)
		if len(parts) < 2 {
			return ""
		}
		if root == "" {
			root = parts[0]
			continue
		}
		if root != parts[0] {
			return ""
		}
	}
	return root
}

// extractImportEntries 把导入计划里的条目解压到 dest（路径已在计划阶段校验过）。
func extractImportEntries(entries []importEntry, dest string) error {
	cleanDest := filepath.Clean(dest)
	var written int64
	for _, entry := range entries {
		target := filepath.Join(cleanDest, filepath.FromSlash(entry.rel))
		if !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("压缩包内含有不安全的路径：%s", entry.file.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("创建目录失败：%w", err)
		}
		rc, err := entry.file.Open()
		if err != nil {
			return fmt.Errorf("读取压缩包条目 %s 失败：%w", entry.file.Name, err)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return fmt.Errorf("写入 %s 失败：%w", filepath.Base(target), err)
		}
		// 按剩余额度限流，避免条目实际大小与声明不符时写爆磁盘。
		limit := int64(maxImportBytes) - written
		if limit < 0 {
			limit = 0
		}
		copied, copyErr := io.Copy(out, io.LimitReader(rc, limit+1))
		rc.Close()
		written += copied
		if closeErr := out.Close(); copyErr == nil {
			copyErr = closeErr
		}
		if copyErr != nil {
			return fmt.Errorf("写入 %s 失败：%w", filepath.Base(target), copyErr)
		}
		if written > int64(maxImportBytes) {
			return fmt.Errorf("压缩包解压后超过 %d 字节上限", int64(maxImportBytes))
		}
	}
	return nil
}

// zipBaseName 返回 zip 文件的基名并去掉扩展名。
func zipBaseName(zipPath string) string {
	base := filepath.Base(zipPath)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	return base
}

// checkImportedWorldName 把导入时的候选世界名规范化：不合法时用兜底名。
func checkImportedWorldName(name string) string {
	if candidate, err := checkWorldName(name); err == nil {
		return candidate
	}
	return defaultWorldName
}

// copyWorldDir 递归复制世界目录：子目录与普通文件复制，非常规文件（符号链接等）跳过。
func copyWorldDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s 不是目录", src)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyWorldDir(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		// 符号链接等非常规文件不复制（避免跨目录复制或复制出坏文件）。
		if !entry.Type().IsRegular() {
			continue
		}
		if err := copyFile(srcPath, dstPath); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
	}
	return nil
}
