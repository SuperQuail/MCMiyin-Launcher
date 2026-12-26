package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/nbt"
)

// 本文件提供下载缓存接线、Java 自动下载与管理、NBT 文件读写的 App 绑定。
//
// App 结构的定义在 app.go 里，这里的方法都挂在同一个 *App 上；Java 下载安装的运行期
// 状态（取消函数、进行中的主版本号）放在本文件的包级变量里。

// ---------- 下载缓存 ----------

// initDownloadCache 把下载缓存接到数据目录，供下载引擎与元数据客户端共用。
//
// 缓存目录固定为 <dataDir>/cache：下载管理器以自己的 dataDir 建立同一份仓库，
// 加载器元数据与内容接口的客户端通过缺省缓存仓库共用它（索引与缓存对象都按目录
// 共享，不会互相覆盖）。dataDir 未知时不做任何事。
func (a *App) initDownloadCache() {
	dir := strings.TrimSpace(a.dataDir)
	if dir == "" {
		return
	}
	repo := download.ConfigureCache(filepath.Join(dir, "cache"))
	if dl := a.downloaderInstance(); dl != nil && dl.Cache() != repo {
		dl.SetCache(repo)
	}
}

// ---------- Java 运行时管理 ----------

// Java 运行时的来源取值（JavaRuntime.Source）。
const (
	javaSourceDetected   = "detected"
	javaSourceDownloaded = "downloaded"
	javaSourceCustom     = "custom"
)

// javaInstallTimeout 是「取消后等待安装 goroutine 收尾」的最长时间。
const javaInstallTimeout = 10 * time.Second

// JavaRuntime 是前端可见的一个 Java 运行时。
type JavaRuntime struct {
	// Path 是 java 可执行文件的绝对路径。
	Path string `json:"path"`
	// Version 是版本号字符串（如 "17.0.11"、"1.8.0_392"）。
	Version string `json:"version"`
	// Major 是主版本号（8、17、21……）。
	Major int `json:"major"`
	// Vendor 是发行商（路径关键词、release IMPLEMENTOR 或 java.vendor，取不到时为 "未知"）。
	Vendor string `json:"vendor"`
	// Arch 是架构（x86_64 / x86 / arm64，取不到时为空）。
	Arch string `json:"arch"`
	// Source 是来源："detected"（自动探测）| "downloaded"（启动器下载）| "custom"（用户指定）。
	Source string `json:"source"`
	// Label 是用于展示的简短描述，如 "Java 17（17.0.11）"。
	Label string `json:"label"`
}

// JavaInstallRequest 是自动下载 Java 的请求。
type JavaInstallRequest struct {
	// Major 是主版本号，支持 8–30。
	Major int `json:"major"`
	// ImageType 是镜像类型："jre"（默认）或 "jdk"。
	ImageType string `json:"image_type"`
}

// javaInstallRun 是一次正在进行的 Java 下载安装。
type javaInstallRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// javaInstallState 是进程内的 Java 下载安装状态（单进程单实例，不挂在 App 上）。
type javaInstallState struct {
	mu      sync.Mutex
	running map[int]*javaInstallRun
}

// appJava 保存正在进行的 Java 下载安装。
var appJava = &javaInstallState{running: map[int]*javaInstallRun{}}

// javaInstaller 构造 Java 管理安装器：管理目录取数据目录，下载委托给下载管理器，
// 接口请求走网络代理设置。
func (a *App) javaInstaller() *java.Installer {
	settings := a.GetSettings()
	ins := java.NewInstaller(a.dataDir)
	ins.HTTP = httpClientFor(settings.Network)
	if dl := a.downloaderInstance(); dl != nil {
		ins.Fetcher = dl
	}
	return ins
}

// ListJavaRuntimes 列出可用的 Java 运行时：用户指定的（设置里的 Java 路径与手动
// 添加的列表）、启动器下载的（<dataDir>/java/<major>）与系统探测到的。
//
// 结果按来源排序（custom → downloaded → detected），按规范化路径去重；单个路径不可
// 用（不存在、无法运行）时跳过，不影响其它条目。
func (a *App) ListJavaRuntimes() ([]JavaRuntime, error) {
	settings := a.GetSettings()
	ins := a.javaInstaller()

	out := make([]JavaRuntime, 0, 8)
	seen := make(map[string]bool, 8)
	add := func(item JavaRuntime) {
		key := java.CanonicalPath(item.Path)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, item)
	}

	// 用户指定的路径：设置里的 Java 路径与手动添加的列表。
	custom := make([]string, 0, 4)
	if p := strings.TrimSpace(settings.JavaPath); p != "" {
		custom = append(custom, p)
	}
	custom = append(custom, ins.CustomPaths()...)
	for _, p := range custom {
		probed, err := java.VerifyExecutable(p)
		if err != nil {
			continue
		}
		add(javaRuntimeFrom(probed, javaSourceCustom, resolveJavaVendor(probed)))
	}

	// 启动器下载到管理目录的运行时。
	for _, rt := range ins.Scan() {
		add(javaRuntimeFrom(java.Java{Path: rt.Path, Version: rt.Version, Major: rt.Major, Arch: rt.Arch},
			javaSourceDownloaded, rt.Vendor))
	}

	// 系统里探测到的运行时（JAVA_HOME、PATH、注册表、常见安装目录与官方运行时），
	// 以及游戏目录下的 runtime。
	extra := make([]string, 0, 1)
	if dir := strings.TrimSpace(a.settingsRaw().GameDir); dir != "" {
		extra = append(extra, filepath.Join(dir, "runtime"))
	}
	for _, probed := range java.DetectAllIn(settings.JavaPath, extra...) {
		add(javaRuntimeFrom(probed, javaSourceDetected, resolveJavaVendor(probed)))
	}
	return out, nil
}

// javaRuntimeFrom 把内部探测结果转成前端可见的运行时条目。
func javaRuntimeFrom(probed java.Java, source, vendor string) JavaRuntime {
	if strings.TrimSpace(vendor) == "" {
		vendor = "未知"
	}
	return JavaRuntime{
		Path:    probed.Path,
		Version: probed.Version,
		Major:   probed.Major,
		Vendor:  vendor,
		Arch:    probed.Arch,
		Source:  source,
		Label:   probed.Label(),
	}
}

// resolveJavaVendor 按路径关键词 → 探测元数据的顺序确定发行商，仍取不到时返回空串，
// 由 javaRuntimeFrom 统一显示为“未知”。
func resolveJavaVendor(probed java.Java) string {
	if vendor := guessJavaVendor(probed.Path); vendor != "" {
		return vendor
	}
	return probed.Vendor
}

// guessJavaVendor 按路径里的厂商目录名推断发行商，识别不出时返回空串。
func guessJavaVendor(path string) string {
	lower := strings.ToLower(filepath.ToSlash(path))
	vendors := []struct {
		keyword string
		name    string
	}{
		{"temurin", "Eclipse Temurin"},
		{"adoptium", "Eclipse Temurin"},
		{"adoptopenjdk", "Eclipse Temurin"},
		{"zulu", "Azul Zulu"},
		{"corretto", "Amazon Corretto"},
		{"graalvm", "GraalVM"},
		{"bellsoft", "BellSoft Liberica"},
		{"liberica", "BellSoft Liberica"},
		{"microsoft", "Microsoft OpenJDK"},
		{"semeru", "IBM Semeru"},
		{"ibm", "IBM"},
		{"sapmachine", "SAP Machine"},
		{"oracle", "Oracle"},
	}
	for _, vendor := range vendors {
		if strings.Contains(lower, vendor.keyword) {
			return vendor.name
		}
	}
	return ""
}

// InstallJava 在后台下载并安装指定主版本的 Java 运行时。
//
// 立即返回；进度通过 java:progress（major / phase / done / total / message）、
// 完成通过 java:done（major / runtime）、失败通过 java:error（major / error）事件通知。
// 同一主版本已有安装在进行时返回错误；被取消时清理临时文件且不发事件。
func (a *App) InstallJava(req JavaInstallRequest) error {
	major := req.Major
	if !java.ValidMajor(major) {
		return fmt.Errorf("不支持的 Java 主版本：%d（支持 %d–%d）", major, java.MinManagedMajor, java.MaxManagedMajor)
	}
	if _, err := normalizeJavaImage(req.ImageType); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(a.baseCtx())
	run, err := appJava.begin(major, cancel)
	if err != nil {
		cancel()
		return err
	}
	ins := a.javaInstaller()

	go func() {
		defer close(run.done)
		defer cancel()

		installed, ierr := ins.Install(ctx, major, req.ImageType, func(p java.Progress) {
			a.emit("java:progress", map[string]any{
				"major":   major,
				"phase":   p.Phase,
				"done":    p.Done,
				"total":   p.Total,
				"message": p.Message,
			})
		})
		appJava.finish(major, run)
		if ierr != nil {
			if ctx.Err() != nil {
				// 用户取消：不再发事件，临时文件已由安装器清理。
				return
			}
			a.emit("java:error", map[string]any{"major": major, "error": ierr.Error()})
			return
		}
		a.emit("java:done", map[string]any{
			"major": major,
			"runtime": javaRuntimeFrom(
				java.Java{Path: installed.Path, Version: installed.Version, Major: installed.Major, Arch: installed.Arch},
				javaSourceDownloaded, installed.Vendor),
		})
	}()
	return nil
}

// CancelJavaInstall 取消某个主版本的 Java 下载安装：取消后不推事件，临时文件被清理，
// 已有的运行时保持不变。没有正在进行的安装时返回错误。
func (a *App) CancelJavaInstall(major int) error {
	run, ok := appJava.cancel(major)
	if !ok {
		return fmt.Errorf("Java %d 没有正在进行的下载", major)
	}
	// 等安装 goroutine 收尾，避免紧接着再次安装时状态还没释放。
	select {
	case <-run.done:
	case <-time.After(javaInstallTimeout):
	}
	return nil
}

// AddJavaPath 把手动选择的 java 可执行文件加入可用列表。
//
// 路径必须存在且能实际运行（会执行一次 java），成功后记录到 <dataDir>/java/custom.json。
func (a *App) AddJavaPath(path string) error {
	probed, err := java.VerifyExecutable(path)
	if err != nil {
		return err
	}
	return a.javaInstaller().AddCustomPath(probed.Path)
}

// RemoveJava 移除一个 Java 条目。
//
// 手动添加的路径只从列表里移除（磁盘上的文件保留）；启动器下载的运行时删除整个
// <dataDir>/java/<major> 目录；系统探测到的运行时无法移除，返回错误。
func (a *App) RemoveJava(path string) error {
	ins := a.javaInstaller()
	target := java.CanonicalPath(path)
	if target == "" {
		return errors.New("未指定 Java 路径")
	}

	for _, custom := range ins.CustomPaths() {
		if java.CanonicalPath(custom) == target {
			return ins.RemoveCustomPath(custom)
		}
	}
	if rt, ok := ins.Runtime(target); ok {
		return ins.Remove(rt.Major)
	}
	return fmt.Errorf("只能移除由启动器下载或手动添加的 Java：%s", strings.TrimSpace(path))
}

// OpenJavaFolder 打开 Java 管理目录（<dataDir>/java，不存在时先创建）。
func (a *App) OpenJavaFolder() error {
	root := java.ManagedRoot(a.dataDir)
	if root == "" {
		return errors.New("数据目录尚未就绪")
	}
	return openPath(root)
}

// normalizeJavaImage 规整镜像类型（空表示 jre）。
func normalizeJavaImage(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", java.ImageTypeJRE:
		return java.ImageTypeJRE, nil
	case java.ImageTypeJDK:
		return java.ImageTypeJDK, nil
	default:
		return "", fmt.Errorf("不支持的 Java 镜像类型：%s（可填 jre 或 jdk）", strings.TrimSpace(value))
	}
}

// begin 登记一次新的安装；同一主版本已在安装时返回错误。
//
// cancel 在登记时就写进运行凭据，避免「已登记但还不能取消」的窗口。
func (s *javaInstallState) begin(major int, cancel context.CancelFunc) (*javaInstallRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.running[major]; exists {
		return nil, fmt.Errorf("Java %d 正在下载中", major)
	}
	run := &javaInstallRun{cancel: cancel, done: make(chan struct{})}
	s.running[major] = run
	return run, nil
}

// finish 结束一次安装（只有登记的那一次才会移除记录）。
func (s *javaInstallState) finish(major int, run *javaInstallRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.running[major]; ok && cur == run {
		delete(s.running, major)
	}
}

// cancel 取消一次安装并返回它的运行凭据。
func (s *javaInstallState) cancel(major int) (*javaInstallRun, bool) {
	s.mu.Lock()
	run, ok := s.running[major]
	cancel := context.CancelFunc(nil)
	if ok {
		cancel = run.cancel
	}
	s.mu.Unlock()
	if !ok || cancel == nil {
		return nil, false
	}
	cancel()
	return run, true
}

// ---------- NBT 文件 ----------

// NBT 文件分类（NBTFileEntry.Kind）。
const (
	nbtKindWorld  = "world"
	nbtKindPlayer = "player"
	nbtKindServer = "server"
)

// NBT 文件与目录名。
const (
	nbtSavesDirName   = "saves"
	nbtPlayerDataName = "playerdata"
	nbtLevelDatName   = "level.dat"
	nbtServersDatName = "servers.dat"
	nbtFileExt        = ".dat"
)

// NBTFileEntry 是实例工作目录里的一个 NBT 文件。
type NBTFileEntry struct {
	// Path 是相对实例工作目录的路径（以 / 分隔）。
	Path string `json:"path"`
	// Name 是展示名：世界与玩家数据带上级目录（如 "MyWorld/level.dat"）。
	Name string `json:"name"`
	// Kind 分类："world" | "player" | "server"。
	Kind string `json:"kind"`
	// Size 文件字节数。
	Size int64 `json:"size"`
	// Modified 最后修改时间（RFC3339，UTC）。
	Modified string `json:"modified"`
}

// NBTNode 是 NBT 标签树的一个节点。
//
// Value 只对标签量（byte / short / int / long / float / double / string）与数组
// （byte_array / int_array / long_array）有意义：数字是十进制文本，字符串原样，
// 数组是逗号分隔的十进制整数。Children 承载 compound 的子项（带 Name）与 list 的
// 元素（Name 为空，按顺序）。ElementType 是 list 的元素类型名，空列表也靠它保留
// 原类型（空字符串对应 NBT 的 TAG_End）。
type NBTNode struct {
	Name        string    `json:"name"`
	Type        string    `json:"type"`
	Value       string    `json:"value,omitempty"`
	Children    []NBTNode `json:"children,omitempty"`
	ElementType string    `json:"element_type,omitempty"`
}

// ListNBTFiles 扫描实例工作目录里的 NBT 文件：存档的 level.dat、存档下的玩家数据
// 与根目录的 servers.dat。
//
// 工作目录按实例的版本隔离设置解析：隔离开启时是实例目录，关闭时是游戏根目录。
// 结果按分类、名字排序；目录不存在时返回空列表。
func (a *App) ListNBTFiles(instanceID string) ([]NBTFileEntry, error) {
	workDir, err := a.instanceWorkDir(instanceID)
	if err != nil {
		return nil, err
	}
	out := make([]NBTFileEntry, 0, 8)

	savesDir := filepath.Join(workDir, nbtSavesDirName)
	worlds, err := os.ReadDir(savesDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取存档目录失败：%w", err)
	}
	for _, world := range worlds {
		if !world.IsDir() {
			continue
		}
		worldName := world.Name()
		levelPath := filepath.Join(savesDir, worldName, nbtLevelDatName)
		if entry, ok := nbtFileEntry(workDir, levelPath, nbtKindWorld, worldName+"/"+nbtLevelDatName); ok {
			out = append(out, entry)
		}
		playerDir := filepath.Join(savesDir, worldName, nbtPlayerDataName)
		players, perr := os.ReadDir(playerDir)
		if perr != nil {
			continue
		}
		for _, player := range players {
			if player.IsDir() || !strings.EqualFold(filepath.Ext(player.Name()), nbtFileExt) {
				continue
			}
			rel := nbtPlayerDataName + "/" + player.Name()
			if entry, ok := nbtFileEntry(workDir, filepath.Join(playerDir, player.Name()), nbtKindPlayer, worldName+"/"+rel); ok {
				out = append(out, entry)
			}
		}
	}

	if entry, ok := nbtFileEntry(workDir, filepath.Join(workDir, nbtServersDatName), nbtKindServer, nbtServersDatName); ok {
		out = append(out, entry)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// nbtFileEntry 读取一个文件的元信息并组装成条目；文件不存在时返回 ok=false。
//
// Path 是相对工作目录的路径（以 / 分隔），Name 是展示名。
func nbtFileEntry(workDir, fullPath, kind, name string) (NBTFileEntry, bool) {
	info, err := os.Stat(fullPath)
	if err != nil || !info.Mode().IsRegular() {
		return NBTFileEntry{}, false
	}
	rel, rerr := filepath.Rel(workDir, fullPath)
	if rerr != nil {
		return NBTFileEntry{}, false
	}
	return NBTFileEntry{
		Path:     filepath.ToSlash(rel),
		Name:     name,
		Kind:     kind,
		Size:     info.Size(),
		Modified: info.ModTime().UTC().Format(time.RFC3339),
	}, true
}

// ReadNBTFile 读取实例工作目录里的一个 NBT 文件，返回根节点（根必须是 compound）。
//
// relativePath 是相对工作目录的路径：不接受 .. 与绝对路径，且只能读写 .dat 文件。
func (a *App) ReadNBTFile(instanceID, relativePath string) (NBTNode, error) {
	target, err := a.resolveNBTFile(instanceID, relativePath)
	if err != nil {
		return NBTNode{}, err
	}
	info, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return NBTNode{}, fmt.Errorf("文件不存在：%s", relativePath)
		}
		return NBTNode{}, fmt.Errorf("读取文件信息失败：%w", err)
	}
	if !info.Mode().IsRegular() {
		return NBTNode{}, fmt.Errorf("不是普通文件：%s", relativePath)
	}
	root, _, err := nbt.ReadFile(target)
	if err != nil {
		return NBTNode{}, fmt.Errorf("解析 NBT 文件失败：%w", err)
	}
	return nbtNodeFromValue(root), nil
}

// WriteNBTFile 把根节点写回实例工作目录里的一个 NBT 文件。
//
// 路径限制与 ReadNBTFile 相同；写入保留原文件的压缩方式（原文件未压缩就写未压缩，
// 文件不存在时按 gzip 写），并采用「临时文件 + 替换」的原子写。
func (a *App) WriteNBTFile(instanceID, relativePath string, root NBTNode) error {
	target, err := a.resolveNBTFile(instanceID, relativePath)
	if err != nil {
		return err
	}
	value, err := nbtValueFromNode(root)
	if err != nil {
		return err
	}
	if value.Type != nbt.TagCompound {
		return errors.New("NBT 根节点必须是 compound 类型")
	}

	compress := true
	if data, rerr := os.ReadFile(target); rerr == nil {
		compress = nbt.IsGzip(data)
	} else if !errors.Is(rerr, os.ErrNotExist) {
		return fmt.Errorf("读取原文件失败：%w", rerr)
	}
	if err := nbt.WriteFile(target, &value, compress); err != nil {
		return fmt.Errorf("写入 NBT 文件失败：%w", err)
	}
	return nil
}

// instanceWorkDir 返回实例的游戏工作目录：版本隔离开启时是实例目录，关闭时是游戏根目录。
func (a *App) instanceWorkDir(instanceID string) (string, error) {
	settings := a.settingsRaw()
	mgr := a.instanceManager()
	instSettings, err := mgr.Settings(instanceID)
	if err != nil {
		return "", err
	}
	if instSettings.VersionIsolation {
		return mgr.InstanceDir(strings.TrimSpace(instanceID)), nil
	}
	gameDir := strings.TrimSpace(settings.GameDir)
	if gameDir == "" {
		return "", errors.New("未设置游戏目录，请先在设置里选择游戏目录")
	}
	return gameDir, nil
}

// resolveNBTFile 把相对路径解析成实例工作目录内的绝对路径，并做安全限制。
func (a *App) resolveNBTFile(instanceID, relativePath string) (string, error) {
	workDir, err := a.instanceWorkDir(instanceID)
	if err != nil {
		return "", err
	}
	return resolveUnderWorkDir(workDir, relativePath)
}

// resolveUnderWorkDir 把相对路径解析成工作目录内的绝对路径：拒绝 ..、绝对路径与
// 非 .dat 文件。
func resolveUnderWorkDir(workDir, relativePath string) (string, error) {
	rel := strings.TrimSpace(relativePath)
	if rel == "" {
		return "", errors.New("未指定文件路径")
	}
	rel = strings.ReplaceAll(rel, "\\", "/")
	if strings.HasPrefix(rel, "/") {
		return "", errors.New("必须是相对工作目录的路径")
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return "", errors.New("路径不能包含 ..")
		}
	}
	if len(rel) > 1 && rel[1] == ':' {
		return "", errors.New("必须是相对工作目录的路径")
	}
	clean := path.Clean(rel)
	if !strings.EqualFold(filepath.Ext(clean), nbtFileExt) {
		return "", errors.New("只能读写 .dat 结尾的 NBT 文件")
	}

	root, err := filepath.Abs(workDir)
	if err != nil {
		return "", fmt.Errorf("解析实例工作目录失败：%w", err)
	}
	target, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(clean)))
	if err != nil {
		return "", fmt.Errorf("解析文件路径失败：%w", err)
	}
	if !hasPathPrefix(root, target) {
		return "", errors.New("路径超出实例工作目录")
	}
	return target, nil
}

// hasPathPrefix 判断 target 是否位于 root 之下（不含 root 自身）。
func hasPathPrefix(root, target string) bool {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	prefix := root + string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		return strings.HasPrefix(strings.ToLower(target), strings.ToLower(prefix))
	}
	return strings.HasPrefix(target, prefix)
}

// ---------- NBT 节点转换 ----------

// nbtNodeFromValue 把内部的 NBT 标签转换成前端节点。
func nbtNodeFromValue(v *nbt.Value) NBTNode {
	if v == nil {
		return NBTNode{}
	}
	node := NBTNode{Name: v.Name, Type: nbt.TypeName(v.Type)}
	switch v.Type {
	case nbt.TagByte, nbt.TagShort, nbt.TagInt, nbt.TagLong:
		node.Value = strconv.FormatInt(v.Int, 10)
	case nbt.TagFloat:
		node.Value = nbt.FormatFloat(v.Float, 32)
	case nbt.TagDouble:
		node.Value = nbt.FormatFloat(v.Float, 64)
	case nbt.TagString:
		node.Value = v.Str
	case nbt.TagByteArray:
		items := make([]string, 0, len(v.Bytes))
		for _, b := range v.Bytes {
			items = append(items, strconv.FormatInt(int64(int8(b)), 10))
		}
		node.Value = strings.Join(items, ",")
	case nbt.TagIntArray:
		items := make([]string, 0, len(v.Ints))
		for _, n := range v.Ints {
			items = append(items, strconv.FormatInt(int64(n), 10))
		}
		node.Value = strings.Join(items, ",")
	case nbt.TagLongArray:
		items := make([]string, 0, len(v.Longs))
		for _, n := range v.Longs {
			items = append(items, strconv.FormatInt(n, 10))
		}
		node.Value = strings.Join(items, ",")
	case nbt.TagList:
		if v.ElemType != nbt.TagEnd {
			node.ElementType = nbt.TypeName(v.ElemType)
		}
		if len(v.List) > 0 {
			node.Children = make([]NBTNode, 0, len(v.List))
			for i := range v.List {
				child := nbtNodeFromValue(&v.List[i])
				child.Name = ""
				node.Children = append(node.Children, child)
			}
		}
	case nbt.TagCompound:
		if len(v.Compound) > 0 {
			node.Children = make([]NBTNode, 0, len(v.Compound))
			for i := range v.Compound {
				node.Children = append(node.Children, nbtNodeFromValue(&v.Compound[i]))
			}
		}
	}
	return node
}

// nbtValueFromNode 把前端节点转换成内部 NBT 标签，同时校验类型与取值。
func nbtValueFromNode(node NBTNode) (nbt.Value, error) {
	tagType, err := nbt.ParseType(strings.ToLower(strings.TrimSpace(node.Type)))
	if err != nil {
		return nbt.Value{}, err
	}
	value := nbt.Value{Type: tagType, Name: node.Name}
	switch tagType {
	case nbt.TagEnd:
		return nbt.Value{}, fmt.Errorf("标签 %q 的类型不能是 end", node.Name)
	case nbt.TagByte:
		n, perr := parseNBTInt(node, 8)
		if perr != nil {
			return nbt.Value{}, perr
		}
		value.Int = n
	case nbt.TagShort:
		n, perr := parseNBTInt(node, 16)
		if perr != nil {
			return nbt.Value{}, perr
		}
		value.Int = n
	case nbt.TagInt:
		n, perr := parseNBTInt(node, 32)
		if perr != nil {
			return nbt.Value{}, perr
		}
		value.Int = n
	case nbt.TagLong:
		n, perr := parseNBTInt(node, 64)
		if perr != nil {
			return nbt.Value{}, perr
		}
		value.Int = n
	case nbt.TagFloat:
		f, perr := parseNBTFloat(node, 32)
		if perr != nil {
			return nbt.Value{}, perr
		}
		value.Float = f
	case nbt.TagDouble:
		f, perr := parseNBTFloat(node, 64)
		if perr != nil {
			return nbt.Value{}, perr
		}
		value.Float = f
	case nbt.TagString:
		value.Str = node.Value
	case nbt.TagByteArray:
		items, perr := parseNBTIntList(node, 8)
		if perr != nil {
			return nbt.Value{}, perr
		}
		value.Bytes = make([]byte, 0, len(items))
		for _, n := range items {
			value.Bytes = append(value.Bytes, byte(int8(n)))
		}
	case nbt.TagIntArray:
		items, perr := parseNBTIntList(node, 32)
		if perr != nil {
			return nbt.Value{}, perr
		}
		value.Ints = make([]int32, 0, len(items))
		for _, n := range items {
			value.Ints = append(value.Ints, int32(n))
		}
	case nbt.TagLongArray:
		items, perr := parseNBTIntList(node, 64)
		if perr != nil {
			return nbt.Value{}, perr
		}
		value.Longs = items
	case nbt.TagList:
		elemType, terr := nbt.ParseType(strings.ToLower(strings.TrimSpace(node.ElementType)))
		if terr != nil {
			return nbt.Value{}, terr
		}
		value.ElemType = elemType
		value.List = make([]nbt.Value, 0, len(node.Children))
		for i, child := range node.Children {
			child.Name = ""
			item, cerr := nbtValueFromNode(child)
			if cerr != nil {
				return nbt.Value{}, fmt.Errorf("列表 %q 的第 %d 个元素：%w", node.Name, i, cerr)
			}
			value.List = append(value.List, item)
		}
	case nbt.TagCompound:
		value.Compound = make([]nbt.Value, 0, len(node.Children))
		for _, child := range node.Children {
			item, cerr := nbtValueFromNode(child)
			if cerr != nil {
				return nbt.Value{}, cerr
			}
			value.Compound = append(value.Compound, item)
		}
	default:
		return nbt.Value{}, fmt.Errorf("不支持的 NBT 类型：%s", node.Type)
	}
	return value, nil
}

// parseNBTInt 解析标量整数并按位宽校验范围。
func parseNBTInt(node NBTNode, bits int) (int64, error) {
	text := strings.TrimSpace(node.Value)
	if text == "" {
		return 0, fmt.Errorf("标签 %q（%s）缺少取值", node.Name, node.Type)
	}
	n, err := strconv.ParseInt(text, 10, bits)
	if err != nil {
		return 0, fmt.Errorf("标签 %q 的取值 %q 不是合法的 %s 整数", node.Name, node.Value, node.Type)
	}
	return n, nil
}

// parseNBTFloat 解析标量浮点数。
func parseNBTFloat(node NBTNode, bits int) (float64, error) {
	text := strings.TrimSpace(node.Value)
	if text == "" {
		return 0, fmt.Errorf("标签 %q（%s）缺少取值", node.Name, node.Type)
	}
	f, err := strconv.ParseFloat(text, bits)
	if err != nil {
		return 0, fmt.Errorf("标签 %q 的取值 %q 不是合法的 %s 数字", node.Name, node.Value, node.Type)
	}
	return f, nil
}

// parseNBTIntList 解析逗号分隔的整数列表（空串表示空数组）。
func parseNBTIntList(node NBTNode, bits int) ([]int64, error) {
	text := strings.TrimSpace(node.Value)
	if text == "" {
		return []int64{}, nil
	}
	parts := strings.Split(text, ",")
	out := make([]int64, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			return nil, fmt.Errorf("标签 %q 的数组取值里有多余的逗号", node.Name)
		}
		n, err := strconv.ParseInt(item, 10, bits)
		if err != nil {
			return nil, fmt.Errorf("标签 %q 的数组元素 %q 不是合法的 %s 整数", node.Name, item, node.Type)
		}
		out = append(out, n)
	}
	return out, nil
}

// ---------- 供测试使用的辅助 ----------

// downloadCacheDir 返回数据目录下的下载缓存目录（空表示数据目录未就绪）。
func (a *App) downloadCacheDir() string {
	dir := strings.TrimSpace(a.dataDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "cache")
}
