// Package instance 负责实例管理：实例独立设置、重命名 / 复制 / 删除、
// 加载器移除、实例详情，以及实例内容（模组、资源包、光影、世界、截图、服务器）
// 的扫描与增删。
//
// 「实例」是 <gameDir>/versions/<id>/ 目录（与 internal/game 的扫描口径一致）。
// 实例独立设置存在 <dataDir>/instance_settings.json，写入走「临时文件 + rename」
// 的原子替换；未覆盖的项沿用启动器全局设置。只依赖标准库。
package instance

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// 实例设置文件的文件名（位于启动器数据目录 <dataDir> 下）。
const instanceSettingsFileName = "instance_settings.json"

// 实例设置的取值范围。
const (
	// minMemoryMB / maxMemoryMB 是实例独立内存的可填范围（0 表示沿用全局）。
	minMemoryMB = 256
	maxMemoryMB = 65536
	// maxWindowSize 是自定义窗口尺寸的上限（0 表示不启用）。
	maxWindowSize = 8192
)

// 快速进入的类型取值（与 launch 里的取值一致）。
const (
	QuickPlayNone         = ""
	QuickPlaySingleplayer = "singleplayer"
	QuickPlayMultiplayer  = "multiplayer"
)

// InstanceSettings 是单个实例的独立设置，存在 <dataDir>/instance_settings.json。
//
// 未覆盖的项沿用启动器全局设置：JavaPath 为空、MaxMemoryMB 为 0、JVMArgs / GameArgs
// 为 nil 都表示沿用全局；空切片（非 nil）表示显式清空。
type InstanceSettings struct {
	// JavaPath 实例使用的 java 可执行文件；空表示沿用全局设置。
	JavaPath string `json:"java_path"`
	// MaxMemoryMB 实例最大内存（MB）；0 表示沿用全局设置（自动内存模式下为自动计算）。
	MaxMemoryMB int `json:"max_memory_mb"`
	// AutoMemory 是否按设备物理内存自动分配堆上限：nil 表示沿用既有语义
	// （MaxMemoryMB>0 为手动，0 沿用全局的 auto_memory）；true 为自动；false 为手动。
	AutoMemory *bool `json:"auto_memory,omitempty"`
	// JVMArgs 实例附加 JVM 参数；nil 表示沿用全局设置。
	JVMArgs []string `json:"jvm_args"`
	// GameArgs 实例附加游戏参数；nil 表示沿用全局设置。
	GameArgs []string `json:"game_args"`
	// WindowWidth / WindowHeight 自定义窗口尺寸；0 表示不启用。
	WindowWidth  int `json:"window_width"`
	WindowHeight int `json:"window_height"`
	// VersionIsolation 版本隔离：为 true 时游戏工作目录是实例目录
	// （存档、模组等都在实例目录下）。缺省为 true。
	VersionIsolation bool `json:"version_isolation"`
	// QuickPlayType 快速进入类型："" | "singleplayer" | "multiplayer"；空表示不启用。
	QuickPlayType string `json:"quick_play_type"`
	// QuickPlayTarget 快速进入目标：存档目录名（singleplayer）或服务器地址
	// host[:port]（multiplayer）；类型为空时一并清空。
	QuickPlayTarget string `json:"quick_play_target"`
}

// DefaultSettings 返回默认的实例设置：版本隔离开启，其余沿用全局设置。
func DefaultSettings() InstanceSettings {
	return InstanceSettings{VersionIsolation: true}
}

// Normalize 规整取值并校验范围。
//
// 内存为 0（沿用全局或自动分配）或 256–65536 MB；AutoMemory 为 true 时由启动器按
// 设备内存自动分配，为 false 时必须在 256–65536 MB 内填写手动值，nil 沿用既有语义；
// 窗口尺寸为 0（不启用）或 1–8192；参数列表去掉空白项，nil 与空切片分别保留
// （区分「沿用全局」与「显式清空」）。
func (s *InstanceSettings) Normalize() error {
	if s == nil {
		return errors.New("实例设置为空")
	}
	s.JavaPath = strings.TrimSpace(s.JavaPath)
	if s.MaxMemoryMB != 0 && (s.MaxMemoryMB < minMemoryMB || s.MaxMemoryMB > maxMemoryMB) {
		return fmt.Errorf("内存大小需在 %d–%d MB 之间，或留空沿用全局设置", minMemoryMB, maxMemoryMB)
	}
	if s.AutoMemory != nil && !*s.AutoMemory && s.MaxMemoryMB == 0 {
		return fmt.Errorf("手动分配内存时需填写 %d–%d MB", minMemoryMB, maxMemoryMB)
	}
	if s.WindowWidth < 0 || s.WindowWidth > maxWindowSize {
		return fmt.Errorf("窗口宽度需在 1–%d 之间，或留空不启用", maxWindowSize)
	}
	if s.WindowHeight < 0 || s.WindowHeight > maxWindowSize {
		return fmt.Errorf("窗口高度需在 1–%d 之间，或留空不启用", maxWindowSize)
	}
	s.JVMArgs = trimArgs(s.JVMArgs)
	s.GameArgs = trimArgs(s.GameArgs)
	return s.normalizeQuickPlay()
}

// normalizeQuickPlay 校验快速进入设置。
//
// 类型为空时清空目标；singleplayer 的目标是存档目录名（安全字符），multiplayer 的
// 目标是 host 或 host:port（端口为 1–65535 的数字）。
func (s *InstanceSettings) normalizeQuickPlay() error {
	s.QuickPlayType = strings.ToLower(strings.TrimSpace(s.QuickPlayType))
	s.QuickPlayTarget = strings.TrimSpace(s.QuickPlayTarget)

	switch s.QuickPlayType {
	case QuickPlayNone:
		s.QuickPlayTarget = ""
		return nil
	case QuickPlaySingleplayer:
		if s.QuickPlayTarget == "" {
			return errors.New("快速进入存档需要填写存档目录名")
		}
		if !isSafeName(s.QuickPlayTarget) {
			return fmt.Errorf("存档目录名 %q 含非法字符，不能包含 / \\ : 或 ..", s.QuickPlayTarget)
		}
		return nil
	case QuickPlayMultiplayer:
		if err := validateServerAddress(s.QuickPlayTarget); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("不支持的快速进入类型 %q", s.QuickPlayType)
	}
}

// isSafeName 判断名字是否可以作为单层目录名：非空、不含路径分隔符与盘符、不含「..」。
func isSafeName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, `/\:`) || strings.Contains(name, "..") {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// validateServerAddress 校验服务器地址：host 或 host:port（也接受 IPv6 的 [::1]:25565）。
func validateServerAddress(address string) error {
	if address == "" {
		return errors.New("快速进入服务器需要填写服务器地址")
	}
	if strings.ContainsAny(address, " \t\r\n") {
		return fmt.Errorf("服务器地址 %q 不能包含空白", address)
	}
	host := address
	port := ""
	if strings.HasPrefix(address, "[") {
		end := strings.Index(address, "]")
		if end < 0 {
			return fmt.Errorf("服务器地址 %q 格式不正确", address)
		}
		host = address[1:end]
		if rest := address[end+1:]; rest != "" {
			if !strings.HasPrefix(rest, ":") {
				return fmt.Errorf("服务器地址 %q 格式不正确", address)
			}
			port = rest[1:]
		}
	} else if idx := strings.LastIndex(address, ":"); idx >= 0 {
		host, port = address[:idx], address[idx+1:]
	}
	if host == "" {
		return fmt.Errorf("服务器地址 %q 缺少主机名", address)
	}
	if strings.ContainsAny(host, `/\`) || strings.Contains(host, "..") {
		return fmt.Errorf("服务器地址 %q 格式不正确", address)
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("服务器端口 %q 需在 1–65535 之间", port)
		}
	}
	return nil
}

// trimArgs 去掉空白项：nil 保持 nil，非 nil 的空列表返回空切片。
func trimArgs(args []string) []string {
	if args == nil {
		return nil
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		if strings.TrimSpace(a) != "" {
			out = append(out, a)
		}
	}
	return out
}

// settingsFile 是 instance_settings.json 里一项的原始形态。
//
// VersionIsolation 用指针区分「文件里没写该字段」与「显式写了 false」：
// 没写时按 true 返回（版本隔离默认开启）。
type settingsFile struct {
	JavaPath         string   `json:"java_path"`
	MaxMemoryMB      int      `json:"max_memory_mb"`
	AutoMemory       *bool    `json:"auto_memory,omitempty"`
	JVMArgs          []string `json:"jvm_args"`
	GameArgs         []string `json:"game_args"`
	WindowWidth      int      `json:"window_width"`
	WindowHeight     int      `json:"window_height"`
	VersionIsolation *bool    `json:"version_isolation"`
	QuickPlayType    string   `json:"quick_play_type"`
	QuickPlayTarget  string   `json:"quick_play_target"`
}

// toSettings 把文件里的原始形态转成 InstanceSettings。
func (f settingsFile) toSettings() InstanceSettings {
	s := InstanceSettings{
		JavaPath:     f.JavaPath,
		MaxMemoryMB:  f.MaxMemoryMB,
		AutoMemory:   cloneBoolPtr(f.AutoMemory),
		JVMArgs:      f.JVMArgs,
		GameArgs:     f.GameArgs,
		WindowWidth:  f.WindowWidth,
		WindowHeight: f.WindowHeight,
		// 文件里没有该字段时按默认（开启）返回。
		VersionIsolation: f.VersionIsolation == nil || *f.VersionIsolation,
		QuickPlayType:    f.QuickPlayType,
		QuickPlayTarget:  f.QuickPlayTarget,
	}
	_ = s.Normalize()
	return s
}

// toFile 把 InstanceSettings 转成落盘形态（始终显式写出 version_isolation；
// auto_memory 为 nil 时由 json 的 omitempty 省略，从而保留三态）。
func toFile(s InstanceSettings) settingsFile {
	isolation := s.VersionIsolation
	return settingsFile{
		JavaPath:         s.JavaPath,
		MaxMemoryMB:      s.MaxMemoryMB,
		AutoMemory:       cloneBoolPtr(s.AutoMemory),
		JVMArgs:          s.JVMArgs,
		GameArgs:         s.GameArgs,
		WindowWidth:      s.WindowWidth,
		WindowHeight:     s.WindowHeight,
		VersionIsolation: &isolation,
		QuickPlayType:    s.QuickPlayType,
		QuickPlayTarget:  s.QuickPlayTarget,
	}
}

// cloneBoolPtr 复制布尔指针：nil 保持 nil，其余复制一份取值，避免调用方后续改动
// 影响已存下来的设置。
func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// settingsFileMu 串行化对实例设置文件的「读盘 → 改内存 → 原子写盘」。
//
// 每次调用都会新建 Store（游戏目录可能随设置变化），只靠 Store 自己的锁挡不住不同
// Store 实例之间的并发，因此用包级互斥锁。
var settingsFileMu sync.Mutex

// Store 读写 <dataDir>/instance_settings.json。
//
// 每次操作都在互斥锁内「读盘 → 改内存 → 原子写盘」，因此多个调用并发时不会
// 互相覆盖，也能读到外部手工编辑的结果。
type Store struct {
	dataDir string
}

// NewStore 创建实例设置存储。
func NewStore(dataDir string) *Store {
	return &Store{dataDir: dataDir}
}

// Path 返回实例设置文件路径。
func (s *Store) Path() string {
	return filepath.Join(s.dataDir, instanceSettingsFileName)
}

// Get 读取实例的独立设置；没有记录时返回默认设置（版本隔离开启）。
func (s *Store) Get(id string) (InstanceSettings, error) {
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return DefaultSettings(), err
	}
	if item, ok := all[id]; ok {
		return item.toSettings(), nil
	}
	return DefaultSettings(), nil
}

// Set 保存实例的独立设置（写盘前校验范围）。
func (s *Store) Set(id string, v InstanceSettings) error {
	if err := v.Normalize(); err != nil {
		return err
	}
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return err
	}
	all[id] = toFile(v)
	return s.saveLocked(all)
}

// Delete 删除实例的独立设置；没有记录时也返回 nil。
func (s *Store) Delete(id string) error {
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return err
	}
	if _, ok := all[id]; !ok {
		return nil
	}
	delete(all, id)
	return s.saveLocked(all)
}

// Rename 把实例的独立设置迁移到新 id 下。
func (s *Store) Rename(oldID, newID string) error {
	if oldID == newID {
		return nil
	}
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return err
	}
	item, ok := all[oldID]
	if !ok {
		return nil
	}
	delete(all, oldID)
	all[newID] = item
	return s.saveLocked(all)
}

// Duplicate 把实例的独立设置复制一份给新 id。
func (s *Store) Duplicate(srcID, dstID string) error {
	if srcID == dstID {
		return nil
	}
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return err
	}
	item, ok := all[srcID]
	if !ok {
		return nil
	}
	all[dstID] = item
	return s.saveLocked(all)
}

// All 返回全部实例设置（id → 设置）。
func (s *Store) All() (map[string]InstanceSettings, error) {
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	raw, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	out := make(map[string]InstanceSettings, len(raw))
	for id, item := range raw {
		out[id] = item.toSettings()
	}
	return out, nil
}

// loadLocked 读取设置文件；文件不存在时返回空表。
func (s *Store) loadLocked() (map[string]settingsFile, error) {
	data, err := os.ReadFile(s.Path())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return map[string]settingsFile{}, nil
		}
		return nil, fmt.Errorf("读取实例设置失败：%w", err)
	}
	all := map[string]settingsFile{}
	if len(strings.TrimSpace(string(data))) == 0 {
		return all, nil
	}
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("解析实例设置失败：%w", err)
	}
	if all == nil {
		all = map[string]settingsFile{}
	}
	return all, nil
}

// saveLocked 原子写入设置文件。
func (s *Store) saveLocked(all map[string]settingsFile) error {
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return fmt.Errorf("创建数据目录失败：%w", err)
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化实例设置失败：%w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(s.Path(), data)
}

// writeFileAtomic 用「同目录临时文件 + rename」写文件：崩溃时目标文件要么是旧内容，
// 要么是完整的新内容。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败：%w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("写入临时文件失败：%w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("刷盘失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("关闭临时文件失败：%w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("替换文件 %q 失败：%w", path, err)
	}
	return nil
}

// Global 是启动器全局设置里与实例设置对应的部分。
type Global struct {
	JavaPath    string
	MaxMemoryMB int
	// AutoMemory 全局是否按设备物理内存自动分配堆上限（settings.auto_memory）；
	// 实例的 auto_memory 为 nil 且没填具体内存时沿用它。
	AutoMemory bool
	JVMArgs    []string
	GameArgs   []string
}

// Effective 是合并实例设置与全局设置后，启动时实际生效的取值。
type Effective struct {
	JavaPath         string
	MaxMemoryMB      int
	AutoMemory       bool
	JVMArgs          []string
	GameArgs         []string
	WindowWidth      int
	WindowHeight     int
	VersionIsolation bool
	QuickPlayType    string
	QuickPlayTarget  string
}

// Merge 按「实例覆盖全局、未覆盖项沿用全局」的规则合并。
//
// JavaPath 为空、MaxMemoryMB 为 0、参数为 nil 都表示沿用全局；参数为非 nil 的空切片
// 表示显式清空（结果为空切片）。快速进入是实例独有设置，直接取实例取值。
//
// 内存分配方式按「实例 auto_memory → 实例手动值 → 全局 auto_memory」的顺序确定：
// 实例 auto_memory 为 true 时自动分配，为 false 时手动使用实例的 MaxMemoryMB；
// 为 nil 时 MaxMemoryMB 大于 0 仍是手动（沿用旧语义），为 0 才继承全局的 AutoMemory。
// 自动分配下 MaxMemoryMB 是物理内存探测失败时的回退值：实例填了非 0 用它，否则用全局值。
func (s InstanceSettings) Merge(global Global) Effective {
	auto := global.AutoMemory
	switch {
	case s.AutoMemory != nil:
		auto = *s.AutoMemory
	case s.MaxMemoryMB > 0:
		auto = false
	}
	out := Effective{
		JavaPath:         strings.TrimSpace(global.JavaPath),
		MaxMemoryMB:      global.MaxMemoryMB,
		AutoMemory:       auto,
		JVMArgs:          global.JVMArgs,
		GameArgs:         global.GameArgs,
		WindowWidth:      s.WindowWidth,
		WindowHeight:     s.WindowHeight,
		VersionIsolation: s.VersionIsolation,
		QuickPlayType:    s.QuickPlayType,
		QuickPlayTarget:  s.QuickPlayTarget,
	}
	if p := strings.TrimSpace(s.JavaPath); p != "" {
		out.JavaPath = p
	}
	if s.MaxMemoryMB > 0 {
		out.MaxMemoryMB = s.MaxMemoryMB
	}
	if s.JVMArgs != nil {
		out.JVMArgs = s.JVMArgs
	}
	if s.GameArgs != nil {
		out.GameArgs = s.GameArgs
	}
	return out
}
