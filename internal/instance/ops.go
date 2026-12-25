package instance

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
)

// 实例目录与版本描述文件的约定。
const (
	versionsDirName = "versions"
	nativesDirName  = "natives"
	launchMarker    = ".launching"
	jarExt          = ".jar"
	jsonExt         = ".json"
)

// maxChainDepth 限制 inheritsFrom 链的深度，防止环形继承导致读取挂起。
const maxChainDepth = 16

// 实例目录下可打开的子目录（OpenInstanceFolder 的 sub 取值）。
const (
	FolderMods         = "mods"
	FolderResourcePack = "resourcepacks"
	FolderShaderPack   = "shaderpacks"
	FolderSaves        = "saves"
	FolderScreenshots  = "screenshots"
	FolderLogs         = "logs"
	FolderCrashReports = "crash-reports"
)

// openableSubDirs 是 OpenInstanceFolder 允许的子目录名。
var openableSubDirs = map[string]string{
	FolderMods:         FolderMods,
	FolderResourcePack: FolderResourcePack,
	FolderShaderPack:   FolderShaderPack,
	FolderSaves:        FolderSaves,
	FolderScreenshots:  FolderScreenshots,
	FolderLogs:         FolderLogs,
	FolderCrashReports: FolderCrashReports,
}

// Manager 组合游戏目录与实例设置存储，提供实例管理的全部操作。
type Manager struct {
	gameDir string
	dataDir string
	store   *Store
}

// NewManager 创建实例管理器：gameDir 是游戏根目录（.minecraft），
// dataDir 是启动器数据目录（.miyin，实例设置与存档备份都存在其中）。
func NewManager(gameDir, dataDir string) *Manager {
	return &Manager{gameDir: gameDir, dataDir: dataDir, store: NewStore(dataDir)}
}

// Store 返回实例设置存储。
func (m *Manager) Store() *Store {
	return m.store
}

// versionsDir 返回 versions/ 目录。
func (m *Manager) versionsDir() string {
	return filepath.Join(m.gameDir, versionsDirName)
}

// InstanceDir 返回实例目录 <gameDir>/versions/<id>。
func (m *Manager) InstanceDir(id string) string {
	return filepath.Join(m.versionsDir(), id)
}

// Settings 返回实例的独立设置；没有记录时返回默认设置（版本隔离开启）。
func (m *Manager) Settings(id string) (InstanceSettings, error) {
	id, err := m.checkID(id)
	if err != nil {
		return DefaultSettings(), err
	}
	return m.store.Get(id)
}

// SaveSettings 保存实例的独立设置（写盘前校验范围）。
func (m *Manager) SaveSettings(id string, s InstanceSettings) error {
	id, err := m.checkID(id)
	if err != nil {
		return err
	}
	return m.store.Set(id, s)
}

// EffectiveSettings 返回实例设置与全局设置合并后实际生效的取值。
//
// 实例没有记录时按默认设置（版本隔离开启、其余沿用全局）合并。
func (m *Manager) EffectiveSettings(id string, global Global) (Effective, error) {
	settings, err := m.store.Get(id)
	if err != nil {
		return Effective{}, err
	}
	return settings.Merge(global), nil
}

// checkID 校验实例 id 并确认实例目录存在。
func (m *Manager) checkID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", errors.New("未指定实例")
	}
	if !game.ValidInstanceID(id) {
		return "", fmt.Errorf("实例 id %q 非法", id)
	}
	if !isDir(m.InstanceDir(id)) {
		return "", fmt.Errorf("未找到实例 %s", id)
	}
	return id, nil
}

// checkNewName 校验新的实例名：合法且不与已有实例冲突。
func (m *Manager) checkNewName(id, newName string) (string, error) {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return "", errors.New("实例名不能为空")
	}
	if !game.ValidInstanceID(newName) {
		return "", fmt.Errorf("实例名 %q 含非法字符，不能包含 / \\ : 或 ..", newName)
	}
	if newName == id {
		return newName, nil
	}
	if _, err := os.Stat(m.InstanceDir(newName)); err == nil {
		return "", fmt.Errorf("实例 %s 已存在", newName)
	}
	return newName, nil
}

// Rename 把实例重命名为 newName：目录、版本描述文件与客户端 jar 一并改名，
// 版本 JSON 的 id 字段同步更新，实例独立设置随之迁移。
func (m *Manager) Rename(id, newName string) error {
	id, err := m.checkID(id)
	if err != nil {
		return err
	}
	newName, err = m.checkNewName(id, newName)
	if err != nil {
		return err
	}
	if newName == id {
		return nil
	}

	oldDir := m.InstanceDir(id)
	newDir := m.InstanceDir(newName)
	if err := os.Rename(oldDir, newDir); err != nil {
		return fmt.Errorf("重命名实例目录失败：%w", err)
	}
	if err := renameInstanceFiles(newDir, id, newName); err != nil {
		// 文件改名失败时把目录名改回去，不留下半成品。
		_ = os.Rename(newDir, oldDir)
		return err
	}
	if err := m.store.Rename(id, newName); err != nil {
		return fmt.Errorf("迁移实例设置失败：%w", err)
	}
	return nil
}

// Duplicate 把实例复制为新实例 newName：整个实例目录递归复制（natives 与启动标记
// 除外），复制后更新版本 JSON 的 id 与客户端 jar 名，实例独立设置一并复制。
// 整合包标记不复制：副本没有对应的整合包导入记录，不按整合包实例处理。
func (m *Manager) Duplicate(id, newName string) error {
	id, err := m.checkID(id)
	if err != nil {
		return err
	}
	newName, err = m.checkNewName(id, newName)
	if err != nil {
		return err
	}
	if newName == id {
		return errors.New("新实例名不能与原实例相同")
	}

	srcDir := m.InstanceDir(id)
	dstDir := m.InstanceDir(newName)
	if err := copyDir(srcDir, dstDir); err != nil {
		_ = os.RemoveAll(dstDir)
		return fmt.Errorf("复制实例目录失败：%w", err)
	}
	if err := renameInstanceFiles(dstDir, id, newName); err != nil {
		_ = os.RemoveAll(dstDir)
		return err
	}
	if err := m.store.Duplicate(id, newName); err != nil {
		return fmt.Errorf("复制实例设置失败：%w", err)
	}
	return nil
}

// Delete 删除实例：移除实例目录并清理它的独立设置。
func (m *Manager) Delete(id string) error {
	id, err := m.checkID(id)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(m.InstanceDir(id)); err != nil {
		return fmt.Errorf("删除实例目录失败：%w", err)
	}
	if err := m.store.Delete(id); err != nil {
		return fmt.Errorf("清理实例设置失败：%w", err)
	}
	return nil
}

// RemoveLoader 移除实例的加载器：把实例降级为基础版本（去掉 inheritsFrom，
// 版本 JSON 换成根版本的内容，客户端 jar 换成根版本的 jar），实例目录里的
// 存档、模组等内容保持不变。
func (m *Manager) RemoveLoader(id string) error {
	id, err := m.checkID(id)
	if err != nil {
		return err
	}
	dir := m.InstanceDir(id)
	jsonPath, ok := versionJSONPath(dir, id)
	if !ok {
		return fmt.Errorf("实例 %s 缺少版本描述文件", id)
	}
	self, err := readVersionJSON(jsonPath)
	if err != nil {
		return err
	}
	parent := strings.TrimSpace(self.InheritsFrom)
	if parent == "" {
		return errors.New("该实例没有安装加载器")
	}
	rootID := m.rootVersionID(id, parent)
	rootPath, ok := versionJSONPath(m.InstanceDir(rootID), rootID)
	if !ok {
		return fmt.Errorf("实例 %s 继承的基础版本 %s 不存在，无法移除加载器", id, rootID)
	}
	rootData, err := os.ReadFile(rootPath)
	if err != nil {
		return fmt.Errorf("读取基础版本 %s 的版本描述文件失败：%w", rootID, err)
	}
	fields, err := unmarshalObject(rootData)
	if err != nil {
		return fmt.Errorf("解析基础版本 %s 的版本描述文件失败：%w", rootID, err)
	}
	fields["id"] = json.RawMessage(mustMarshalString(id))
	delete(fields, "inheritsFrom")
	if err := writeObjectAtomic(jsonPath, fields); err != nil {
		return err
	}

	// 客户端 jar：基础版本有 jar 就复制一份，否则删掉实例自带的 jar。
	instanceJar := filepath.Join(dir, id+jarExt)
	rootJar := filepath.Join(m.InstanceDir(rootID), rootID+jarExt)
	if isRegularFile(rootJar) {
		if err := copyFile(rootJar, instanceJar); err != nil {
			return fmt.Errorf("复制客户端 jar 失败：%w", err)
		}
	} else if err := os.Remove(instanceJar); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("删除客户端 jar 失败：%w", err)
	}
	return nil
}

// rootVersionID 沿 inheritsFrom 找到继承链最底层的版本 id。
func (m *Manager) rootVersionID(id, firstParent string) string {
	current := firstParent
	seen := map[string]bool{id: true}
	for depth := 0; depth < maxChainDepth; depth++ {
		if current == "" || seen[current] {
			return current
		}
		seen[current] = true
		dir := m.InstanceDir(current)
		path, ok := versionJSONPath(dir, current)
		if !ok {
			return current
		}
		v, err := readVersionJSON(path)
		if err != nil {
			return current
		}
		parent := strings.TrimSpace(v.InheritsFrom)
		if parent == "" {
			return current
		}
		current = parent
	}
	return current
}

// FolderPath 返回要打开的目录：sub 为空时是实例目录本身，否则是实例内容目录下的
// 子目录（版本隔离开启时在实例目录下，关闭时在游戏根目录下）。
func (m *Manager) FolderPath(id, sub string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	sub = strings.ToLower(strings.TrimSpace(sub))
	if sub == "" {
		return m.InstanceDir(id), nil
	}
	name, ok := openableSubDirs[sub]
	if !ok {
		return "", fmt.Errorf("不支持打开目录 %q", sub)
	}
	root, err := m.contentRoot(id)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, name), nil
}

// renameInstanceFiles 在实例目录内把版本描述文件与客户端 jar 从 oldID 改名为 newID，
// 并同步版本 JSON 的 id 字段。
func renameInstanceFiles(dir, oldID, newID string) error {
	jsonPath, ok := versionJSONPath(dir, oldID)
	if !ok {
		return fmt.Errorf("实例 %s 缺少版本描述文件", oldID)
	}
	newJSONPath := filepath.Join(dir, newID+jsonExt)
	if jsonPath != newJSONPath {
		if err := os.Rename(jsonPath, newJSONPath); err != nil {
			return fmt.Errorf("重命名版本描述文件失败：%w", err)
		}
	}
	if err := setVersionJSONID(newJSONPath, newID); err != nil {
		return err
	}
	oldJar := filepath.Join(dir, oldID+jarExt)
	newJar := filepath.Join(dir, newID+jarExt)
	if isRegularFile(oldJar) && oldJar != newJar {
		if err := os.Rename(oldJar, newJar); err != nil {
			return fmt.Errorf("重命名客户端 jar 失败：%w", err)
		}
	}
	return nil
}

// setVersionJSONID 把版本描述文件里的 id 字段改成 id。
func setVersionJSONID(path, id string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取版本描述文件失败：%w", err)
	}
	fields, err := unmarshalObject(data)
	if err != nil {
		return fmt.Errorf("解析版本描述文件 %q 失败：%w", filepath.Base(path), err)
	}
	fields["id"] = json.RawMessage(mustMarshalString(id))
	return writeObjectAtomic(path, fields)
}

// unmarshalObject 把 JSON 对象解析成字段表（保留未识别的字段）。
func unmarshalObject(data []byte) (map[string]json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	return fields, nil
}

// writeObjectAtomic 把字段表按两空格缩进原子写回文件。
func writeObjectAtomic(path string, fields map[string]json.RawMessage) error {
	data, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化版本描述文件失败：%w", err)
	}
	data = append(data, '\n')
	if err := writeFileAtomic(path, data); err != nil {
		return fmt.Errorf("写入版本描述文件失败：%w", err)
	}
	return nil
}

// mustMarshalString 把字符串序列化成 JSON 字面量。
func mustMarshalString(s string) string {
	data, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(data)
}

// versionJSON 是实例管理关心的版本描述字段。
type versionJSON struct {
	ID           string           `json:"id"`
	InheritsFrom string           `json:"inheritsFrom"`
	Libraries    []versionLibrary `json:"libraries"`
	JavaVersion  *struct {
		MajorVersion int `json:"majorVersion"`
	} `json:"javaVersion"`
}

// versionLibrary 是版本描述里 libraries 的一项。
type versionLibrary struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// readVersionJSON 读取并解析版本描述文件。
func readVersionJSON(path string) (versionJSON, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return versionJSON{}, fmt.Errorf("读取版本描述文件失败：%w", err)
	}
	// HMCL 3.17 的 root + patches 版本清单先重建为等价顶层字段再解析。
	if resolved, _, resolveErr := game.ResolveVersionPatches(data); resolveErr == nil {
		data = resolved
	}
	var v versionJSON
	if err := json.Unmarshal(data, &v); err != nil {
		return versionJSON{}, fmt.Errorf("解析版本描述文件 %q 失败：%w", filepath.Base(path), err)
	}
	return v, nil
}

// versionJSONPath 在实例目录里定位版本描述文件：优先 <id>.json，否则取目录里
// 唯一的 *.json（与 internal/game、internal/launch 的定位规则一致）。
func versionJSONPath(dir, id string) (string, bool) {
	preferred := filepath.Join(dir, id+jsonExt)
	if isRegularFile(preferred) {
		return preferred, true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	found := ""
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), jsonExt) {
			continue
		}
		if found != "" {
			// 有多个候选 JSON，无法确定版本描述文件是哪一个。
			return "", false
		}
		found = filepath.Join(dir, entry.Name())
	}
	return found, found != ""
}

// copyDir 递归复制 src 到 dst（dst 不能已存在），跳过 natives 目录与启动标记。
//
// 存档（saves）不参与实例复制：副本里的存档由玩家自己管理。
func copyDir(src, dst string) error {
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
		name := entry.Name()
		if name == nativesDirName || name == launchMarker || name == game.ModpackMarkerFile {
			continue
		}
		srcPath := filepath.Join(src, name)
		dstPath := filepath.Join(dst, name)
		if entry.IsDir() {
			if err := copyDir(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(srcPath, dstPath); err != nil {
			return err
		}
	}
	return nil
}

// copyFile 用 io.Copy 复制单个文件（保留权限位）。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// isDir 判断 path 是否是存在的目录。
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// isRegularFile 判断 path 是否是存在的普通文件。
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
