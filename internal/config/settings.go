// Package config 管理「弥音版 Minecraft 启动器」的启动器级配置（settings.json）。
//
// 目录约定：便携版把数据放在可执行文件同目录下的 data/ 里，
// 因此所有读写函数都接受一个 dataDir 参数，方便调用方（以及单元测试）
// 指定具体位置，而不依赖当前的进程状态。
//
// 配置文件为 <dataDir>/settings.json，读取时「缺字段用默认值补齐」，
// 写入时走「临时文件 + rename」的原子替换，避免写到一半崩溃留下半个文件。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// 主题取值。
const (
	ThemeDark  = "dark"
	ThemeLight = "light"
)

// 背景取值。
//
// random 表示从内置背景池随机挑一张；miyin / miyin-* 是弥音立绘与插画；
// wallpaper-* 是 HMCL 自带壁纸；melody-* 是「忘却的旋律」启动器背景；
// custom 表示用户自选的图片（路径记在 CustomBackground）。
const (
	BackgroundRandom        = "random"
	BackgroundMiyin         = "miyin"
	BackgroundMiyinSnow     = "miyin-snow"
	BackgroundMiyinMC       = "miyin-mc"
	BackgroundMiyinSmile    = "miyin-smile"
	BackgroundWallpaper2015 = "wallpaper-2015"
	BackgroundWallpaper2016 = "wallpaper-2016"
	BackgroundWallpaper2021 = "wallpaper-2021"
	BackgroundCustom        = "custom"
)

// 代理模式取值。
const (
	ProxyAuto   = "auto"
	ProxyOff    = "off"
	ProxyManual = "manual"
)

// 界面语言取值。
const (
	LanguageChinese = "zh-CN"
	LanguageEnglish = "en-US"
)

// 进程优先级取值（对齐 HMCL 的 ProcessPriority，取 common 的四档）。
const (
	PriorityNormal      = "normal"
	PriorityBelowNormal = "below_normal"
	PriorityLow         = "low"
	PriorityHigh        = "high"
)

// 下载页「游戏」版本类型筛选取值（对齐 HMCL VersionsPage 的 VersionTypeFilter）。
//
// all 不过滤；release / snapshot / april_fools / old 与安装后端
// （internal/install.VersionSummary.Kind）的四档分类一一对应。
const (
	GameFilterAll        = "all"
	GameFilterRelease    = "release"
	GameFilterSnapshot   = "snapshot"
	GameFilterAprilFools = "april_fools"
	GameFilterOld        = "old"
)

// 默认值集中在这里，Default 与 Normalize 共用，保证两处口径一致。
const (
	defaultTheme           = ThemeDark
	defaultBackground      = BackgroundRandom
	defaultProxyMode       = ProxyAuto
	defaultLanguage        = LanguageChinese
	defaultProcessPriority = PriorityNormal
	defaultMaxMemoryMB     = 2048
	defaultDialogOpacity   = 80
	dataDirName            = ".miyin"
	settingsFileName       = "settings.json"
	gameDirName            = ".minecraft"
	defaultDownloadEnabled = true
	defaultThreads         = 8
	maxThreads             = 32
	defaultChunkSize       = 2 << 20
	minChunkSize           = 256 << 10
	maxChunkSize           = 32 << 20
	// defaultRetries 对齐 HMCL：下载任务每个候选源固定重试 5 次。
	defaultRetries    = 5
	maxRetries        = 10
	defaultGameFilter = GameFilterRelease
	// 弹窗不透明度的取值范围（百分比）。弹窗本身还叠在遮罩之上，下限不再压低。
	minDialogOpacity = 50
	maxDialogOpacity = 100
)

// 启动设置里内存与元空间的取值范围（0 都表示不设置）。
const (
	minMinMemoryMB  = 128
	maxMinMemoryMB  = 65536
	minMetaspaceMB  = 16
	maxMetaspaceMB  = 4096
	defaultUseJavaw = true
	defaultTuning   = true
)

// Network 是网络相关设置。
type Network struct {
	// ProxyMode 代理模式："auto" | "off" | "manual"，缺省 "auto"。
	ProxyMode string `json:"proxy_mode"`
	// ProxyURL 手动代理地址（如 http://127.0.0.1:7890），仅 "manual" 时有意义。
	ProxyURL string `json:"proxy_url,omitempty"`
	// UseMirrors 是否优先使用国内镜像源（BMCLAPI 等），缺省 true。
	UseMirrors bool `json:"use_mirrors"`
	// ReceivePrereleaseUpdates 是否接收预发行（alpha/beta）启动器更新，缺省 false ——
	// 默认只接收正式版。
	ReceivePrereleaseUpdates bool `json:"receive_prerelease_updates"`
}

// Download 是多线程下载器配置。
type Download struct {
	// Enabled 是否启用多线程下载器（默认 true）。
	Enabled bool `json:"enabled"`
	// Threads 并发线程数，缺省 8，范围 1..32。
	Threads int `json:"threads"`
	// ChunkSize 单个分片大小（字节），缺省 2 MiB，范围 256 KiB..32 MiB。
	ChunkSize int64 `json:"chunk_size"`
	// Retries 每个分片的重试次数，缺省 5（对齐 HMCL），范围 0..10。
	Retries int `json:"retries"`
	// GameFilter 下载页「游戏」的版本类型筛选："all" | "release" | "snapshot" |
	// "april_fools" | "old"，缺省 "release"（只看正式版）。
	GameFilter string `json:"game_filter"`
}

// LaunchSettings 是全局启动设置（对应 settings.json 的 launch 段）。
//
// 布尔项缺省为 true，文件里没有对应字段时由 Default 保底（Load 先把默认值放进
// 结构体再反序列化，缺字段不会把 true 覆盖成零值）。
type LaunchSettings struct {
	// Tuning 是否追加 JVM 调优参数（G1GC、JIT、堆外代码缓存等），缺省 true。
	Tuning bool `json:"tuning"`
	// MinMemoryMB 初始内存下限（-Xms，MB）；0 表示不设置。
	MinMemoryMB int `json:"min_memory_mb"`
	// MetaspaceMB 元空间 / 永久代大小（MB）；0 表示不设置。
	MetaspaceMB int `json:"metaspace_mb"`
	// PreCommand 启动前执行的命令；空表示不执行。
	PreCommand string `json:"pre_command"`
	// PostCommand 游戏退出后执行的命令；空表示不执行。
	PostCommand string `json:"post_command"`
	// ProcessPriority 进程优先级："normal" | "below_normal" | "low" | "high"，缺省 normal。
	ProcessPriority string `json:"process_priority"`
	// UseJavaw Windows 上优先使用 javaw.exe 启动，缺省 true。
	UseJavaw bool `json:"use_javaw"`
}

// Settings 是启动器全局配置，对应 <dataDir>/settings.json。
type Settings struct {
	// Theme 界面主题："dark" | "light"，缺省 "dark"。
	Theme string `json:"theme"`
	// Language 界面语言："zh-CN" | "en-US"，缺省 "zh-CN"。
	Language string `json:"language"`
	// Launch 启动设置（调优、内存上下限、前后置命令、优先级、javaw）。
	Launch LaunchSettings `json:"launch"`
	// CustomCursor 是否在启动器内使用自定义鼠标指针，缺省 true。
	CustomCursor bool `json:"custom_cursor"`
	// Background 背景："random"（默认，随机背景池）| "miyin" | "miyin-snow" |
	// "miyin-mc" | "miyin-smile" | "wallpaper-2015|2016|2021" | "melody-N" | "custom"。
	Background string `json:"background"`
	// CustomBackground 自定义背景图片的本地路径（Background == "custom" 时使用）。
	CustomBackground string `json:"custom_background,omitempty"`
	// DialogOpacity 弹窗（Sheet）背景的不透明度，百分比 50–100，缺省 80。
	DialogOpacity int `json:"dialog_opacity"`
	// GameDir 游戏根目录（其下应是 versions/、libraries/、assets/），
	// 缺省 <dataDir>/minecraft。
	GameDir string `json:"game_dir"`
	// JavaPath 手动指定的 java 可执行文件；空字符串表示自动探测。
	JavaPath string `json:"java_path"`
	// AutoMemory 是否按设备物理内存自动分配堆上限，缺省 true（对齐 HMCL 的自动内存
	// 分配）；为 false 时按 MaxMemoryMB 手动分配。
	AutoMemory bool `json:"auto_memory"`
	// MaxMemoryMB 手动分配时的全局最大内存（MB），缺省 2048。
	MaxMemoryMB int `json:"max_memory_mb"`
	// JVMArgs 全局附加 JVM 参数。
	JVMArgs []string `json:"jvm_args"`
	// SelectedInstance 当前选中的实例（game.Instance.ID）；空表示未选择。
	SelectedInstance string `json:"selected_instance"`
	// SelectedAccount 当前选中的账号（auth.Account.ID）；空表示未选择。
	SelectedAccount string `json:"selected_account"`
	// Network 网络相关设置。
	Network Network `json:"network"`
	// Download 多线程下载器设置。
	Download Download `json:"download"`
}

// DataDir 返回启动器设置目录：可执行文件同目录下的隐藏文件夹 .miyin/，
// 不存在则创建，并在 Windows 上标记为隐藏。设置以 JSON 存放在其中
// （settings.json、accounts.json 等）。
//
// 返回的是绝对路径。若可执行文件路径无法解析（极罕见），返回错误。
func DataDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("config: 解析可执行文件路径失败: %w", err)
	}
	dir := filepath.Join(filepath.Dir(exe), dataDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("config: 创建设置目录 %q 失败: %w", dir, err)
	}
	// 隐藏属性仅为附加效果，设置失败不影响使用。
	_ = hidePath(dir)
	return dir, nil
}

// defaultGameDir 返回默认游戏目录：设置目录同级的 .minecraft/（与 HMCL 一致）。
func defaultGameDir(dataDir string) string {
	return filepath.Join(filepath.Dir(dataDir), gameDirName)
}

// samePath 比较两个已清理的路径：Windows 下大小写不敏感，其它平台精确比较。
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// resolveGameDir 把配置里的游戏目录解析成绝对路径。
//
// 空值、相对路径（包括默认值 ".minecraft"）相对启动器目录（dataDir 的上一级）解析，
// 因此复制启动器后默认游戏目录仍指向新位置下的 .minecraft（对齐 HMCL 的 PortablePath
// 默认目录）。绝对路径保留原值，但会迁移旧版本写下的默认值：形如
// <原启动器目录>/.minecraft 且其父目录带有 .miyin 数据目录时，视为当前启动器目录下的
// 默认游戏目录。custom 的绝对路径（父目录没有 .miyin）不受影响。
func resolveGameDir(dataDir, raw string) string {
	defaultDir := filepath.Clean(defaultGameDir(dataDir))
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultDir
	}
	if !filepath.IsAbs(raw) {
		return filepath.Clean(filepath.Join(filepath.Dir(dataDir), raw))
	}
	cleaned := filepath.Clean(raw)
	if samePath(cleaned, defaultDir) {
		return defaultDir
	}
	base := filepath.Base(cleaned)
	name := base
	if runtime.GOOS == "windows" {
		name = strings.ToLower(name)
	}
	if name == gameDirName {
		parent := filepath.Dir(cleaned)
		if st, err := os.Stat(filepath.Join(parent, dataDirName)); err == nil && st.IsDir() {
			return defaultDir
		}
	}
	return cleaned
}

// PortableGameDir 返回对外展示（界面输入框、settings.json）的游戏目录：
// 默认目录写成相对值 ".minecraft"，复制启动器后在新目录仍解析到新位置的默认游戏目录；
// 自定义目录保持绝对路径。
func PortableGameDir(dataDir, gameDir string) string {
	return portableGameDir(dataDir, gameDir)
}

// portableGameDir 返回写进 settings.json 的游戏目录：默认目录写成相对值 ".minecraft"，
// 复制启动器后在新目录仍解析到新位置的默认游戏目录；自定义目录保持绝对路径。
func portableGameDir(dataDir, gameDir string) string {
	gameDir = strings.TrimSpace(gameDir)
	if gameDir == "" || samePath(gameDir, defaultGameDir(dataDir)) {
		return gameDirName
	}
	return filepath.Clean(gameDir)
}

// SettingsPath 返回配置文件路径 <dataDir>/settings.json。
func SettingsPath(dataDir string) string {
	return filepath.Join(dataDir, settingsFileName)
}

// Default 返回以 dataDir 为基准的默认配置。
//
// dataDir 只用于推导 GameDir（<dataDir 同级>/.minecraft），其它字段与目录无关。
func Default(dataDir string) Settings {
	return Settings{
		Theme:            defaultTheme,
		Language:         defaultLanguage,
		CustomCursor:     true,
		Background:       defaultBackground,
		DialogOpacity:    defaultDialogOpacity,
		GameDir:          defaultGameDir(dataDir),
		JavaPath:         "",
		AutoMemory:       true,
		MaxMemoryMB:      defaultMaxMemoryMB,
		JVMArgs:          []string{},
		SelectedInstance: "",
		SelectedAccount:  "",
		Launch: LaunchSettings{
			Tuning:          defaultTuning,
			MinMemoryMB:     0,
			MetaspaceMB:     0,
			PreCommand:      "",
			PostCommand:     "",
			ProcessPriority: defaultProcessPriority,
			UseJavaw:        defaultUseJavaw,
		},
		Network: Network{
			ProxyMode:                defaultProxyMode,
			ProxyURL:                 "",
			UseMirrors:               true,
			ReceivePrereleaseUpdates: false,
		},
		Download: Download{
			Enabled:    defaultDownloadEnabled,
			Threads:    defaultThreads,
			ChunkSize:  defaultChunkSize,
			Retries:    defaultRetries,
			GameFilter: defaultGameFilter,
		},
	}
}

// Normalize 补全字段、纠正非法值。
//
// 之所以需要它，是因为 Go 的零值无法区分「用户显式写了 0 / false」和「文件里根本没有该字段」：
// Load 的做法是先构造 Default，再用 JSON 覆盖，因此能保住 bool 默认值 true；
// 但 int/string 的零值（如 max_memory_mb: 0、theme: ""）仍可能来自手工编辑过的文件，
// 这里将其拉回合法范围。
//
// 说明：UseMirrors / CustomCursor / ReceivePrereleaseUpdates / AutoMemory 一律不做
// 「纠正」——false 是合法且常见的选择（如手动分配内存），不能依默认值推断。
// ProxyURL 在非 manual 模式下也保留原值，避免用户临时切换到 auto 后丢失地址。
func (s *Settings) Normalize(dataDir string) {
	if s == nil {
		return
	}

	s.Theme = normalizeEnum(s.Theme, defaultTheme, ThemeDark, ThemeLight)
	s.Language = normalizeLanguage(s.Language)

	s.Background = normalizeBackground(s.Background)
	s.CustomBackground = strings.TrimSpace(s.CustomBackground)
	if s.DialogOpacity <= 0 {
		s.DialogOpacity = defaultDialogOpacity
	}
	if s.DialogOpacity < minDialogOpacity {
		s.DialogOpacity = minDialogOpacity
	}
	if s.DialogOpacity > maxDialogOpacity {
		s.DialogOpacity = maxDialogOpacity
	}

	s.GameDir = resolveGameDir(dataDir, s.GameDir)

	s.JavaPath = strings.TrimSpace(s.JavaPath)

	if s.MaxMemoryMB <= 0 {
		s.MaxMemoryMB = defaultMaxMemoryMB
	}

	if s.JVMArgs == nil {
		s.JVMArgs = []string{}
	}

	s.SelectedInstance = strings.TrimSpace(s.SelectedInstance)
	s.SelectedAccount = strings.TrimSpace(s.SelectedAccount)

	s.Launch.Normalize(s.MaxMemoryMB)

	s.Network.ProxyMode = normalizeEnum(s.Network.ProxyMode, defaultProxyMode, ProxyAuto, ProxyOff, ProxyManual)
	s.Network.ProxyURL = strings.TrimSpace(s.Network.ProxyURL)

	if s.Download.Threads <= 0 {
		s.Download.Threads = defaultThreads
	}
	if s.Download.Threads > maxThreads {
		s.Download.Threads = maxThreads
	}
	if s.Download.ChunkSize <= 0 {
		s.Download.ChunkSize = defaultChunkSize
	}
	if s.Download.ChunkSize < minChunkSize {
		s.Download.ChunkSize = minChunkSize
	}
	if s.Download.ChunkSize > maxChunkSize {
		s.Download.ChunkSize = maxChunkSize
	}
	if s.Download.Retries < 0 {
		s.Download.Retries = defaultRetries
	}
	if s.Download.Retries > maxRetries {
		s.Download.Retries = maxRetries
	}
	s.Download.GameFilter = normalizeEnum(s.Download.GameFilter, defaultGameFilter,
		GameFilterAll, GameFilterRelease, GameFilterSnapshot, GameFilterAprilFools, GameFilterOld)
}

// Normalize 补全并纠正启动设置的取值。
//
// maxMemoryMB 是全局最大内存（MB），用于校验初始内存不超过上限：
// MinMemoryMB 为 0（不设置）或 128–65536 且不超过最大内存；MetaspaceMB 为 0
// 或 16–4096；优先级取值非法时回退 normal。Tuning / UseJavaw 的 false 是合法选择，
// 缺省 true 由 Default 保底，这里不做纠正。
func (l *LaunchSettings) Normalize(maxMemoryMB int) {
	if l == nil {
		return
	}
	if l.MinMemoryMB != 0 && (l.MinMemoryMB < minMinMemoryMB || l.MinMemoryMB > maxMinMemoryMB) {
		l.MinMemoryMB = 0
	}
	if l.MinMemoryMB > 0 && maxMemoryMB > 0 && l.MinMemoryMB > maxMemoryMB {
		l.MinMemoryMB = 0
	}
	if l.MetaspaceMB != 0 && (l.MetaspaceMB < minMetaspaceMB || l.MetaspaceMB > maxMetaspaceMB) {
		l.MetaspaceMB = 0
	}
	l.PreCommand = strings.TrimSpace(l.PreCommand)
	l.PostCommand = strings.TrimSpace(l.PostCommand)
	l.ProcessPriority = normalizeEnum(l.ProcessPriority, defaultProcessPriority,
		PriorityNormal, PriorityBelowNormal, PriorityLow, PriorityHigh)
}

// normalizeBackground 校验背景标识：内置固定值、带前缀的壁纸 / 旋律背景、
// 以及 random / custom。无法识别时回退到默认（随机背景池）。
func normalizeBackground(value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	switch v {
	case BackgroundRandom, BackgroundMiyin, BackgroundMiyinSnow, BackgroundMiyinMC,
		BackgroundMiyinSmile, BackgroundWallpaper2015, BackgroundWallpaper2016,
		BackgroundWallpaper2021, BackgroundCustom:
		return v
	}
	if strings.HasPrefix(v, "melody-") {
		rest := strings.TrimPrefix(v, "melody-")
		if rest != "" && strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
			return v
		}
	}
	return defaultBackground
}

// normalizeLanguage 校验界面语言：大小写不敏感匹配，返回规范写法（zh-CN / en-US）；
// 无法识别时回退中文。
func normalizeLanguage(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "en-us", "en":
		return LanguageEnglish
	case "zh-cn", "zh":
		return LanguageChinese
	default:
		return LanguageChinese
	}
}

// normalizeEnum 去掉首尾空白并转小写；不在 allowed 中则退回 def。
func normalizeEnum(value, def string, allowed ...string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return def
}

// Load 读取 <dataDir>/settings.json。
//
// 文件不存在时返回默认配置且不报错。缺字段用默认值补齐（做法是先构造 Default，
// 再把 JSON 反序列化到它上面，这样 bool 的默认 true 不会被零值覆盖）。
// 若文件存在但内容不是合法 JSON，返回错误，同时返回一份默认配置供调用方兜底。
func Load(dataDir string) (Settings, error) {
	s := Default(dataDir)

	data, err := os.ReadFile(SettingsPath(dataDir))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			s.Normalize(dataDir)
			return s, nil
		}
		return s, fmt.Errorf("config: 读取配置文件 %q 失败: %w", SettingsPath(dataDir), err)
	}

	if err := json.Unmarshal(data, &s); err != nil {
		return Default(dataDir), fmt.Errorf("config: 解析配置文件 %q 失败: %w", SettingsPath(dataDir), err)
	}

	s.Normalize(dataDir)
	return s, nil
}

// Save 把配置写入 <dataDir>/settings.json。
//
// 写前先 Normalize 一次，再用「同目录临时文件 + rename」原子替换：
// 临时文件和目标文件在同一分区，rename 才是原子的；写到一半断电也不会留下半个 JSON。
// dataDir 不存在时会自动创建。
func Save(dataDir string, s Settings) error {
	s.Normalize(dataDir)

	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("config: 创建配置目录 %q 失败: %w", dataDir, err)
	}

	// 序列化时把默认游戏目录写成相对值，保证复制启动器后可移植。
	out := s
	out.GameDir = portableGameDir(dataDir, s.GameDir)
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("config: 序列化配置失败: %w", err)
	}
	data = append(data, '\n')

	if err := writeFileAtomic(SettingsPath(dataDir), data); err != nil {
		return err
	}
	return nil
}

// writeFileAtomic 以「临时文件 + rename」的方式写文件，保证目标文件要么是旧内容、
// 要么是完整的新内容，不会出现半截文件。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)

	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("config: 创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()

	// 任何一个清理分支都要把临时文件删掉，避免脏文件堆积。
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}

	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("config: 写入临时文件失败: %w", err)
	}
	// Sync 之后 rename，降低掉电后拿到空文件的概率。
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("config: 刷盘失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("config: 关闭临时文件失败: %w", err)
	}
	// Go 的 os.Rename 在 Windows 下使用 MoveFileEx(MOVEFILE_REPLACE_EXISTING)，
	// 可以覆盖已存在的文件，因此直接调用即可。
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("config: 替换配置文件 %q 失败: %w", path, err)
	}
	return nil
}
