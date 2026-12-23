package instance

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 内容分类（kind）取值，与 InstanceContent 的字段一一对应。
const (
	KindMods         = "mods"
	KindResourcePack = "resourcepacks"
	KindShaderPack   = "shaderpacks"
	KindWorlds       = "worlds"
	KindScreenshots  = "screenshots"
	KindServers      = "servers"
)

// 内容文件与目录的约定。
const (
	disabledSuffix = ".disabled"
	zipExt         = ".zip"
	datFileName    = "servers.dat"
	levelDatName   = "level.dat"
	packMetaName   = "pack.mcmeta"
	// maxMetaSize 是读取 jar / zip 内元数据文件的大小上限，避免被超大条目拖垮。
	maxMetaSize = 1 << 20
)

// ContentItem 是实例内容列表里的一项。
type ContentItem struct {
	// Name 展示名（模组名、资源包名、存档名、服务器名）。
	Name string `json:"name"`
	// FileName 实际文件名（含 .disabled 后缀）。
	FileName string `json:"file_name"`
	// BaseName 去掉 .disabled 后缀的文件名。
	BaseName string `json:"base_name"`
	// Enabled 是否启用（文件名不带 .disabled 后缀）。
	Enabled bool `json:"enabled"`
	// Size 文件或目录的大小（字节）。
	Size int64 `json:"size"`
	// Modified 最后修改时间（RFC3339，UTC）。
	Modified string `json:"modified"`
	// Extra 简短补充：模组版本、资源包描述、存档名、服务器地址。
	Extra string `json:"extra"`
}

// InstanceContent 是一个实例的内容列表。
type InstanceContent struct {
	Mods          []ContentItem `json:"mods"`
	ResourcePacks []ContentItem `json:"resource_packs"`
	ShaderPacks   []ContentItem `json:"shader_packs"`
	Worlds        []ContentItem `json:"worlds"`
	Screenshots   []ContentItem `json:"screenshots"`
	Servers       []ContentItem `json:"servers"`
}

// Content 扫描实例内容：模组、资源包、光影、存档、截图与服务器列表。
//
// 目录位置由版本隔离决定：隔离开启（默认）时都在实例目录下，关闭时都在游戏根目录下。
func (m *Manager) Content(id string) (InstanceContent, error) {
	id, err := m.checkID(id)
	if err != nil {
		return InstanceContent{}, err
	}
	root, err := m.contentRoot(id)
	if err != nil {
		return InstanceContent{}, err
	}
	return InstanceContent{
		Mods:          scanMods(filepath.Join(root, FolderMods)),
		ResourcePacks: scanPacks(filepath.Join(root, FolderResourcePack)),
		ShaderPacks:   scanPacks(filepath.Join(root, FolderShaderPack)),
		Worlds:        scanWorlds(filepath.Join(root, FolderSaves)),
		Screenshots:   scanScreenshots(filepath.Join(root, FolderScreenshots)),
		Servers:       scanServers(root),
	}, nil
}

// contentRoot 返回实例内容目录的根：版本隔离开启时是实例目录，关闭时是游戏根目录。
func (m *Manager) contentRoot(id string) (string, error) {
	settings, err := m.store.Get(id)
	if err != nil {
		// 设置读不出来时按默认（版本隔离）处理，不影响内容扫描。
		settings = DefaultSettings()
	}
	if settings.VersionIsolation {
		return m.InstanceDir(id), nil
	}
	return m.gameDir, nil
}

// SetContentEnabled 启用或禁用一项内容：只支持模组、资源包与光影。
//
// 启用时去掉文件名的 .disabled 后缀，禁用时追加该后缀（目录同样适用）；
// 已经处于目标状态时不做任何操作。
func (m *Manager) SetContentEnabled(id, kind, fileName string, enabled bool) error {
	switch kind {
	case KindMods, KindResourcePack, KindShaderPack:
	default:
		return fmt.Errorf("不支持启用或禁用 %s", kind)
	}
	dir, err := m.contentDir(id, kind)
	if err != nil {
		return err
	}
	target, err := safeJoin(dir, fileName)
	if err != nil {
		return err
	}
	current := filepath.Base(target)
	if isDisabledName(current) == !enabled {
		// 已处于目标状态。
		return nil
	}
	next := enabledName(current)
	if !enabled {
		next = current + disabledSuffix
	}
	if next == current {
		return nil
	}
	if _, err := os.Stat(target); err != nil {
		return fmt.Errorf("未找到内容文件 %s", current)
	}
	dest := filepath.Join(dir, next)
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("同名文件 %s 已存在", next)
	}
	if err := os.Rename(target, dest); err != nil {
		return fmt.Errorf("重命名 %s 失败：%w", current, err)
	}
	return nil
}

// DeleteContent 删除一项内容：支持模组、资源包、光影、截图（只删文件）与存档
// （删除整个存档目录）。
func (m *Manager) DeleteContent(id, kind, fileName string) error {
	dir, err := m.contentDir(id, kind)
	if err != nil {
		return err
	}
	target, err := safeJoin(dir, fileName)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("未找到内容文件 %s", filepath.Base(target))
	}
	if kind == KindScreenshots && info.IsDir() {
		return fmt.Errorf("%s 不是截图文件", filepath.Base(target))
	}
	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("删除 %s 失败：%w", filepath.Base(target), err)
	}
	return nil
}

// ContentDir 返回某一类内容所在的目录（按实例的版本隔离设置解析），目录不存在时不创建。
//
// kind 接受启动器内部取值（mods / resourcepacks / shaderpacks / worlds）以及
// 远程内容来源使用的取值（mod / resourcepack / shader / world）。
func (m *Manager) ContentDir(id, kind string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "mod", "mods":
		return m.contentDir(id, KindMods)
	case "resourcepack", "resourcepacks":
		return m.contentDir(id, KindResourcePack)
	case "shader", "shaderpacks":
		return m.contentDir(id, KindShaderPack)
	case "world", "worlds":
		return m.contentDir(id, KindWorlds)
	case "modpack", "modpacks":
		return "", fmt.Errorf("整合包请通过导入整合包功能安装")
	default:
		return "", fmt.Errorf("不支持的内容类型：%s", kind)
	}
}

// contentDir 返回某一类内容所在的目录，并校验分类是否允许该操作。
func (m *Manager) contentDir(id, kind string) (string, error) {
	switch kind {
	case KindMods, KindResourcePack, KindShaderPack, KindScreenshots, KindWorlds:
	default:
		return "", fmt.Errorf("不支持的内容类型：%s", kind)
	}
	if _, err := m.checkID(id); err != nil {
		return "", err
	}
	root, err := m.contentRoot(id)
	if err != nil {
		return "", err
	}
	switch kind {
	case KindMods:
		return filepath.Join(root, FolderMods), nil
	case KindResourcePack:
		return filepath.Join(root, FolderResourcePack), nil
	case KindShaderPack:
		return filepath.Join(root, FolderShaderPack), nil
	case KindScreenshots:
		return filepath.Join(root, FolderScreenshots), nil
	default:
		return filepath.Join(root, FolderSaves), nil
	}
}

// safeJoin 把内容文件名拼到目录下，拒绝绝对路径、分隔符与「..」。
func safeJoin(dir, name string) (string, error) {
	if !validContentName(name) {
		return "", fmt.Errorf("文件名 %q 非法", name)
	}
	cleanDir := filepath.Clean(dir)
	target := filepath.Join(cleanDir, name)
	if !strings.HasPrefix(target, cleanDir+string(os.PathSeparator)) {
		return "", fmt.Errorf("文件名 %q 非法", name)
	}
	return target, nil
}

// validContentName 校验内容文件名：不能为空、不能含路径分隔符与盘符、不能是
// 「.」「..」或含「..」。
func validContentName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, `/\:`) {
		return false
	}
	if strings.Contains(name, "..") {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// isDisabledName 判断文件名是否带 .disabled 后缀。
func isDisabledName(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), disabledSuffix)
}

// enabledName 返回去掉 .disabled 后缀的文件名。
func enabledName(name string) string {
	if !isDisabledName(name) {
		return name
	}
	return name[:len(name)-len(disabledSuffix)]
}

// scanMods 扫描 mods 目录：取 .jar 与 .jar.disabled 文件。
func scanMods(dir string) []ContentItem {
	items := make([]ContentItem, 0, 8)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return items
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		base := enabledName(name)
		if !strings.EqualFold(filepath.Ext(base), jarExt) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		display, version := modDisplayName(filepath.Join(dir, base), base)
		items = append(items, ContentItem{
			Name:     display,
			FileName: name,
			BaseName: base,
			Enabled:  !isDisabledName(name),
			Size:     info.Size(),
			Modified: formatTime(info.ModTime()),
			Extra:    version,
		})
	}
	sortContent(items)
	return items
}

// modDisplayName 从模组 jar 里取展示名与版本（fabric.mod.json 或 mods.toml），
// 取不到时退回去掉扩展名的文件名。
func modDisplayName(jarPath, baseName string) (name, version string) {
	fallback := strings.TrimSuffix(baseName, filepath.Ext(baseName))
	if data := readZipEntry(jarPath, "fabric.mod.json"); data != nil {
		var meta struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		if err := json.Unmarshal(data, &meta); err == nil {
			if strings.TrimSpace(meta.Name) != "" {
				name, version = strings.TrimSpace(meta.Name), strings.TrimSpace(meta.Version)
				return name, version
			}
		}
	}
	for _, entry := range []string{"META-INF/mods.toml", "META-INF/neoforge.mods.toml"} {
		if data := readZipEntry(jarPath, entry); data != nil {
			display, ver := parseModsToml(string(data))
			if display != "" || ver != "" {
				if display == "" {
					display = fallback
				}
				return display, ver
			}
		}
	}
	return fallback, ""
}

// parseModsToml 从 Forge / NeoForge 的 mods.toml 里取第一个 displayName 与 version。
func parseModsToml(content string) (displayName, version string) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch strings.TrimSpace(key) {
		case "displayName":
			if displayName == "" {
				displayName = value
			}
		case "version":
			if version == "" {
				version = value
			}
		}
	}
	return displayName, version
}

// scanPacks 扫描资源包 / 光影目录：取 .zip、目录及带 .disabled 后缀的同类项。
func scanPacks(dir string) []ContentItem {
	items := make([]ContentItem, 0, 8)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return items
	}
	for _, entry := range entries {
		name := entry.Name()
		base := enabledName(name)
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if entry.IsDir() {
			if strings.HasPrefix(base, ".") {
				continue
			}
		} else if !strings.EqualFold(filepath.Ext(base), zipExt) {
			continue
		}
		item := ContentItem{
			Name:     base,
			FileName: name,
			BaseName: base,
			Enabled:  !isDisabledName(name),
			Modified: formatTime(info.ModTime()),
		}
		if entry.IsDir() {
			item.Size = dirSize(filepath.Join(dir, name))
		} else {
			item.Size = info.Size()
		}
		if desc := packDescription(filepath.Join(dir, name), entry.IsDir()); desc != "" {
			item.Extra = desc
		}
		items = append(items, item)
	}
	sortContent(items)
	return items
}

// packDescription 读取资源包的 pack.mcmeta 描述（zip 或目录形式），取不到时返回空串。
func packDescription(path string, isDirectory bool) string {
	var data []byte
	if isDirectory {
		raw, err := os.ReadFile(filepath.Join(path, packMetaName))
		if err != nil || len(raw) > maxMetaSize {
			return ""
		}
		data = raw
	} else {
		data = readZipEntry(path, packMetaName)
	}
	if data == nil {
		return ""
	}
	var meta struct {
		Pack struct {
			Description json.RawMessage `json:"description"`
		} `json:"pack"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return ""
	}
	return shortText(meta.Pack.Description)
}

// shortText 从 JSON 值里取一段可读文本：字符串直接返回，对象取 text 字段。
func shortText(raw json.RawMessage) string {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var obj struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return strings.TrimSpace(obj.Text)
	}
	return ""
}

// scanWorlds 扫描 saves 目录下的存档目录，Extra 放 level.dat 里的存档名。
func scanWorlds(dir string) []ContentItem {
	items := make([]ContentItem, 0, 4)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return items
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		info, err := entry.Info()
		if err != nil {
			continue
		}
		worldDir := filepath.Join(dir, name)
		extra := ""
		if data, err := os.ReadFile(filepath.Join(worldDir, levelDatName)); err == nil && len(data) <= 4<<20 {
			if level, ok := worldLevelName(data); ok {
				extra = level
			}
		}
		items = append(items, ContentItem{
			Name:     name,
			FileName: name,
			BaseName: name,
			Enabled:  true,
			Size:     dirSize(worldDir),
			Modified: formatTime(info.ModTime()),
			Extra:    extra,
		})
	}
	sortContent(items)
	return items
}

// scanScreenshots 扫描 screenshots 目录下的图片文件（png / jpg / jpeg）。
func scanScreenshots(dir string) []ContentItem {
	items := make([]ContentItem, 0, 8)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return items
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".png", ".jpg", ".jpeg":
		default:
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		items = append(items, ContentItem{
			Name:     entry.Name(),
			FileName: entry.Name(),
			BaseName: entry.Name(),
			Enabled:  true,
			Size:     info.Size(),
			Modified: formatTime(info.ModTime()),
		})
	}
	sortContent(items)
	return items
}

// scanServers 解析根目录下的 servers.dat，返回服务器列表。
//
// 文件不存在或解析失败时返回空列表（存档里的服务器列表不是必需内容）。
func scanServers(root string) []ContentItem {
	items := make([]ContentItem, 0, 4)
	path := filepath.Join(root, datFileName)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return items
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 4<<20 {
		return items
	}
	servers, err := parseServersDat(data)
	if err != nil {
		return items
	}
	for _, server := range servers {
		name := server.Name
		if name == "" {
			name = server.IP
		}
		items = append(items, ContentItem{
			Name:     name,
			FileName: datFileName,
			BaseName: datFileName,
			Enabled:  true,
			Size:     info.Size(),
			Modified: formatTime(info.ModTime()),
			Extra:    server.IP,
		})
	}
	return items
}

// readZipEntry 读取 zip / jar 里指定条目的内容（最多 maxMetaSize 字节）；
// 文件打不开或没有该条目时返回 nil。
func readZipEntry(path string, names ...string) []byte {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil
	}
	defer zr.Close()
	for _, name := range names {
		for _, file := range zr.File {
			if file.Name != name {
				continue
			}
			rc, err := file.Open()
			if err != nil {
				return nil
			}
			data, err := io.ReadAll(io.LimitReader(rc, maxMetaSize))
			rc.Close()
			if err != nil {
				return nil
			}
			return data
		}
	}
	return nil
}

// dirSize 统计目录下所有普通文件的大小之和（读不到的条目跳过）。
func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// formatTime 把时间格式化成 RFC3339（UTC）。
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// sortContent 按展示名排序（不区分大小写），名字相同时按文件名定序。
func sortContent(items []ContentItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := strings.ToLower(items[i].Name), strings.ToLower(items[j].Name)
		if a != b {
			return a < b
		}
		return items[i].FileName < items[j].FileName
	})
}
