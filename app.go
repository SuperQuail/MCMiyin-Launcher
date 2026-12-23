package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/config"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/install"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/launch"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/update"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/version"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App 是暴露给前端（Wails 绑定）的入口。
//
// 只做参数校验、状态持有与转发；具体逻辑在各 internal 包里。
type App struct {
	ctx context.Context

	mu       sync.Mutex
	dataDir  string
	settings config.Settings
	staged   *update.Staged

	downloader *download.Manager
	installer  *install.Installer

	installingMu  sync.Mutex
	installing    string
	installCancel context.CancelFunc
	installDone   chan struct{}

	// launches 保存每个实例的启动会话（运行中或最近一次）与它的日志环形缓冲。
	launchesMu sync.Mutex
	launches   map[string]*launchEntry
}

// NewApp 构造应用对象，供 main.go 在 wails.Run 前调用。
func NewApp() *App {
	return &App{}
}

// startup 在窗口创建后由 Wails 调用。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	a.launchesMu.Lock()
	if a.launches == nil {
		a.launches = make(map[string]*launchEntry)
	}
	a.launchesMu.Unlock()

	dataDir, err := config.DataDir()
	if err != nil {
		// 极端情况下取不到可执行文件目录，退回当前目录下的 data，
		// 避免启动过程中断。
		fallback, _ := os.Getwd()
		dataDir = filepath.Join(fallback, "data")
		_ = os.MkdirAll(dataDir, 0o755)
	}
	a.dataDir = dataDir

	settings, err := config.Load(dataDir)
	if err != nil {
		// Load 出错时返回「默认值 + 错误」，此处照常使用默认值启动。
		_ = err
	}
	a.mu.Lock()
	a.settings = settings
	a.mu.Unlock()

	dl := download.NewManager(dataDir, downloadSettings(settings.Download))
	dl.SetEvents(download.Events{OnUpdate: func(task download.Task) {
		a.emit("download:update", task)
	}})
	dl.SetProxy(proxyFunc(settings.Network))

	a.mu.Lock()
	a.downloader = dl
	a.installer = install.NewInstaller(settings.GameDir, dl, install.Options{UseMirrors: settings.Network.UseMirrors})
	a.mu.Unlock()

	// 窗口关闭或应用退出时结束仍在运行的游戏进程，避免留下孤儿进程。
	go func() {
		<-ctx.Done()
		a.stopAllLaunches()
	}()
}

// emit 向前端发送事件；窗口尚未就绪时忽略。
func (a *App) emit(name string, payload any) {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, name, payload)
}

// baseCtx 返回后台任务使用的上下文（窗口就绪前退到 Background）。
func (a *App) baseCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// downloadSettings 把配置里的下载设置转成下载器使用的形式。
func downloadSettings(d config.Download) download.Settings {
	return download.Settings{
		Enabled:   d.Enabled,
		Threads:   d.Threads,
		ChunkSize: d.ChunkSize,
		Retries:   d.Retries,
	}.Normalized()
}

// proxyFunc 把网络代理设置转成 net/http 使用的代理函数。
func proxyFunc(n config.Network) func(*http.Request) (*url.URL, error) {
	switch n.ProxyMode {
	case config.ProxyOff:
		return nil
	case config.ProxyManual:
		parsed, err := url.Parse(strings.TrimSpace(n.ProxyURL))
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return http.ProxyFromEnvironment
		}
		return http.ProxyURL(parsed)
	default:
		return http.ProxyFromEnvironment
	}
}

func (a *App) downloaderInstance() *download.Manager {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.downloader
}

func (a *App) installerInstance() *install.Installer {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.installer == nil {
		return nil
	}
	// 拷贝一份使用，避免与设置更新竞态。
	copied := *a.installer
	return &copied
}

// ---------- 基础信息 ----------

// GetVersion 返回启动器当前版本号。
func (a *App) GetVersion() string {
	return version.Current()
}

// ---------- 设置 ----------

// GetSettings 返回启动器配置。
func (a *App) GetSettings() config.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

// SaveSettings 保存启动器配置（写盘前归一化）。
func (a *App) SaveSettings(s config.Settings) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	s.Normalize(a.dataDir)
	if err := config.Save(a.dataDir, s); err != nil {
		return err
	}
	a.settings = s
	if a.downloader != nil {
		a.downloader.SetSettings(downloadSettings(s.Download))
		a.downloader.SetProxy(proxyFunc(s.Network))
	}
	if a.installer == nil {
		a.installer = install.NewInstaller(s.GameDir, a.downloader, install.Options{UseMirrors: s.Network.UseMirrors})
	} else {
		a.installer.GameDir = s.GameDir
		a.installer.Options = install.Options{UseMirrors: s.Network.UseMirrors}
	}
	return nil
}

// ---------- 远程更新 ----------

func (a *App) reporter() update.Reporter {
	return update.Reporter{
		Log: func(msg string) {
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "update:log", msg)
			}
		},
		Progress: func(done, total int64) {
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "update:progress", map[string]int64{
					"done":  done,
					"total": total,
				})
			}
		},
	}
}

// netSettings 把配置里的网络设置转成更新器使用的形式。
func (a *App) netSettings() update.NetworkSettings {
	a.mu.Lock()
	network := a.settings.Network
	a.mu.Unlock()

	return update.NetworkSettings{
		ProxyMode:                network.ProxyMode,
		ProxyURL:                 network.ProxyURL,
		UseMirrors:               network.UseMirrors,
		ReceivePrereleaseUpdates: network.ReceivePrereleaseUpdates,
	}.Normalized()
}

// CheckUpdate 检查是否存在新版本。网络失败记录在返回值的 Error 字段，不作为 error 返回。
func (a *App) CheckUpdate() update.UpdateCheck {
	return update.Check(version.Current(), a.netSettings(), a.reporter())
}

// DownloadUpdate 下载指定版本的更新包并解压到暂存目录。
func (a *App) DownloadUpdate(target string) (update.Staged, error) {
	if target == "" {
		return update.Staged{}, errors.New("未指定要下载的版本")
	}

	settings := a.netSettings()
	reporter := a.reporter()

	// 重新查一次，避免界面把过期的下载地址传回来。
	quiet := update.Reporter{}
	found := update.Check(version.Current(), settings, quiet)
	if found.Latest == nil {
		if found.Error != "" {
			return update.Staged{}, fmt.Errorf("无法获取版本信息：%s", found.Error)
		}
		return update.Staged{}, errors.New("未找到可用版本，请重新检查更新")
	}
	if found.Latest.Version != target {
		return update.Staged{}, fmt.Errorf("未找到版本 %s，请重新检查更新", target)
	}

	asset := found.Latest.PlatformAsset()
	if asset == nil {
		return update.Staged{}, errors.New("该版本没有可用的 Windows 更新包")
	}

	staged, err := update.Stage(*asset, settings, a.dataDir, target, reporter)
	if err != nil {
		return update.Staged{}, err
	}

	a.mu.Lock()
	a.staged = &staged
	a.mu.Unlock()

	return staged, nil
}

// ApplyUpdate 运行替换脚本并退出当前进程。
func (a *App) ApplyUpdate() error {
	a.mu.Lock()
	staged := a.staged
	dataDir := a.dataDir
	a.mu.Unlock()

	if staged == nil {
		return errors.New("尚未下载更新")
	}

	currentExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("找不到当前程序路径：%w", err)
	}

	if err := update.Apply(*staged, currentExe, dataDir, a.reporter()); err != nil {
		return err
	}

	// 留出替换脚本启动的时间，随后退出进程以释放 exe 的占用。
	go func() {
		time.Sleep(600 * time.Millisecond)
		if a.ctx != nil {
			runtime.Quit(a.ctx)
		}
	}()
	return nil
}

// ---------- 实例 ----------

// ListInstances 扫描游戏目录下的 versions/ 并返回实例列表。
func (a *App) ListInstances() ([]game.Instance, error) {
	a.mu.Lock()
	gameDir := a.settings.GameDir
	a.mu.Unlock()

	versionsDir := filepath.Join(gameDir, "versions")
	instances, err := game.Scan(versionsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []game.Instance{}, nil
		}
		return nil, err
	}
	return instances, nil
}

// ---------- 账号 ----------

// ListAccounts 返回全部账号。
func (a *App) ListAccounts() ([]auth.Account, error) {
	accounts, err := auth.List(a.dataDir)
	if err != nil {
		return nil, err
	}
	if accounts == nil {
		accounts = []auth.Account{}
	}
	return accounts, nil
}

// AddOfflineAccount 新建一个离线账号。
func (a *App) AddOfflineAccount(name string) (auth.Account, error) {
	account, err := auth.AddOffline(a.dataDir, name)
	if err != nil {
		return auth.Account{}, err
	}
	a.syncSelectedAccount()
	return account, nil
}

// RemoveAccount 删除账号。
func (a *App) RemoveAccount(id string) error {
	if err := auth.Remove(a.dataDir, id); err != nil {
		return err
	}
	a.syncSelectedAccount()
	return nil
}

// SelectAccount 切换当前账号。
func (a *App) SelectAccount(id string) error {
	if err := auth.Select(a.dataDir, id); err != nil {
		return err
	}
	a.syncSelectedAccount()
	return nil
}

// ---------- 启动 ----------

// launchEntry 是一个实例的启动会话状态：日志环形缓冲与正在运行的进程。
//
// 每个实例一份，进程退出后仍然保留（日志窗口挂载较晚时可由 GetLaunchLog 补齐），
// 直到下次启动同一实例才换用新的日志缓冲。
type launchEntry struct {
	mu sync.Mutex
	// logs 是这个实例最近一次会话的日志环形缓冲。
	logs *launch.LogRing
	// session 是正在运行的会话；没在运行时为 nil。
	session *launch.Session
	// starting 表示启动流程仍在进行中（已占位但还没有 session）。
	starting bool
	// stopRequested 表示「启动流程尚未完成，就绪后立即结束」。
	stopRequested bool
	// cancel 结束正在进行的启动准备（检查与补全、装配阶段被 StopLaunch 打断）。
	cancel context.CancelFunc
}

// logRing 返回这个条目的日志缓冲（可能是 nil）。
func (e *launchEntry) logRing() *launch.LogRing {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.logs
}

// running 判断这个条目是否有正在运行的会话（含正在启动中的）。
func (e *launchEntry) running() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.session != nil || e.starting
}

// attach 把刚创建好的会话挂到条目上，返回「启动期间是否已经被要求结束」。
func (e *launchEntry) attach(session *launch.Session) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.session = session
	e.starting = false
	e.cancel = nil
	return e.stopRequested
}

// finish 清掉会话占位（进程结束或启动失败后调用），日志缓冲保留。
func (e *launchEntry) finish() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.session = nil
	e.starting = false
	e.stopRequested = false
	e.cancel = nil
}

// stopRequestedNow 返回当前是否已经请求过结束（不清除标记）。
func (e *launchEntry) stopRequestedNow() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stopRequested
}

// launchSlot 返回（必要时创建）实例对应的会话条目。
func (a *App) launchSlot(instanceID string) *launchEntry {
	a.launchesMu.Lock()
	defer a.launchesMu.Unlock()
	if a.launches == nil {
		a.launches = make(map[string]*launchEntry)
	}
	entry, ok := a.launches[instanceID]
	if !ok {
		entry = &launchEntry{}
		a.launches[instanceID] = entry
	}
	return entry
}

// lookupLaunch 取实例的会话条目，没有时返回 nil。
func (a *App) lookupLaunch(instanceID string) *launchEntry {
	a.launchesMu.Lock()
	defer a.launchesMu.Unlock()
	return a.launches[instanceID]
}

// launchProgress 是 launch:progress 事件的载荷：启动前检查与自动补全的进度。
//
// 字段与 install.StageProgress 一一对应（Version 换成实例 id），前端按 Stage 展示
// 当前补全阶段，按 Done / Total / BytesDone / BytesTotal / Speed 画进度与速度。
type launchProgress struct {
	InstanceID string `json:"instance_id"`
	Stage      string `json:"stage"`
	Message    string `json:"message"`
	Done       int64  `json:"done"`
	Total      int64  `json:"total"`
	BytesDone  int64  `json:"bytes_done"`
	BytesTotal int64  `json:"bytes_total"`
	Speed      int64  `json:"speed"`
}

// launchMarkerName 是「实例正在启动」标记的文件名，位于实例目录下。
const launchMarkerName = ".launching"

// launchMarkerPath 返回实例的启动标记文件路径。
func launchMarkerPath(gameDir, instanceID string) string {
	return filepath.Join(gameDir, "versions", instanceID, launchMarkerName)
}

// consumeLaunchMarker 读取并删除上次启动留下的标记，返回上次是否异常退出。
//
// 标记存在说明上次进程没有正常结束：本次启动据此做全量 sha1 校验。
func consumeLaunchMarker(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	_ = os.Remove(path)
	return true
}

// writeLaunchMarker 打上启动标记（进程创建前调用）。
func writeLaunchMarker(path string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(path, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o644)
}

// LaunchInstance 启动指定实例。
//
// 同步阶段只做快速校验（实例存在、未在运行、有选中账号），失败时返回带中文说明的
// error；通过后异步执行「检查并补全游戏文件 → 装配启动方案 → 创建进程」并立即返回 nil。
// 过程通过 launch:progress / launch:log / launch:done / launch:error 事件通知前端。
func (a *App) LaunchInstance(instanceID string) error {
	return a.launchInstance(instanceID, false)
}

// TestGame 以 HMCL 的「测试游戏」模式启动实例：游戏参数追加 --demo，
// 其余流程（校验、事件、日志）与 LaunchInstance 完全一致。
func (a *App) TestGame(instanceID string) error {
	return a.launchInstance(instanceID, true)
}

// launchInstance 是 LaunchInstance / TestGame 的共同实现。
func (a *App) launchInstance(instanceID string, testMode bool) error {
	id, err := a.checkInstanceID(instanceID)
	if err != nil {
		return err
	}

	entry := a.launchSlot(id)
	if entry.running() {
		return errors.New("该实例已在运行")
	}
	if _, err := a.selectedAccount(); err != nil {
		return err
	}

	ring := launch.NewLogRing(launch.DefaultLogCapacity)
	ctx, cancel := context.WithCancel(a.baseCtx())

	entry.mu.Lock()
	if entry.session != nil || entry.starting {
		entry.mu.Unlock()
		cancel()
		return errors.New("该实例已在运行")
	}
	entry.starting = true
	entry.stopRequested = false
	entry.cancel = cancel
	entry.logs = ring
	entry.mu.Unlock()

	go func() {
		defer cancel()
		a.runLaunch(ctx, entry, id, testMode, ring)
	}()

	return nil
}

// runLaunch 执行一次启动的异步阶段：检查并补全游戏文件、装配启动方案、创建进程。
//
// 事件时序：launch:progress（补全进度）→ launch:log（若干）→ launch:done；
// 失败时发 launch:error；被用户中途停止时发 launch:done（user_stopped=true）。
func (a *App) runLaunch(ctx context.Context, entry *launchEntry, id string, testMode bool, ring *launch.LogRing) {
	settings := a.GetSettings()
	markerPath := launchMarkerPath(settings.GameDir, id)
	// 上次启动异常退出才会留下标记：此时做全量 sha1 校验，否则只查存在性与大小。
	integrityCheck := consumeLaunchMarker(markerPath)

	ins, err := a.repairInstaller(settings)
	if err != nil {
		_ = os.Remove(markerPath)
		a.failLaunch(entry, id, ctx, err)
		return
	}
	err = ins.RepairVersion(ctx, id, integrityCheck, func(p install.StageProgress) {
		a.emit("launch:progress", launchProgress{
			InstanceID: id,
			Stage:      p.Stage,
			Message:    p.Message,
			Done:       p.Done,
			Total:      p.Total,
			BytesDone:  p.BytesDone,
			BytesTotal: p.BytesTotal,
			Speed:      p.Speed,
		})
	})
	if err != nil {
		_ = os.Remove(markerPath)
		a.failLaunch(entry, id, ctx, fmt.Errorf("自动补全游戏文件失败：%w", err))
		return
	}

	plan, err := a.prepareLaunch(id, testMode)
	if err != nil {
		_ = os.Remove(markerPath)
		a.failLaunch(entry, id, ctx, err)
		return
	}

	// 进程创建前打上标记：进程异常退出时保留它，下次启动据此做全量校验。
	writeLaunchMarker(markerPath)
	session, err := launch.Start(a.baseCtx(), plan, launch.Sink{
		OnLog: func(line string) {
			ring.Add(line)
			a.emit("launch:log", map[string]string{
				"instance_id": id,
				"line":        line,
			})
		},
		OnDone: func(result launch.Result) {
			// 崩溃时保留启动标记，正常退出与用户结束都删掉它。
			if !result.Crashed || result.UserStopped {
				_ = os.Remove(markerPath)
			}
			// 先清除「运行中」占位再发送事件：前端收到 launch:done 后立即再次启动
			// 同一实例时，不会被误判为「该实例已在运行」。
			entry.finish()
			a.emit("launch:done", result)
		},
	})
	if err != nil {
		_ = os.Remove(markerPath)
		entry.finish()
		a.emit("launch:error", map[string]string{
			"instance_id": id,
			"error":       err.Error(),
		})
		return
	}
	if entry.attach(session) {
		// 进程创建期间用户已请求结束：会话就绪后立即停止。
		session.Stop()
	}
}

// failLaunch 上报启动流程的失败：用户中途停止按「用户结束」发 launch:done，
// 其余情况发 launch:error。
func (a *App) failLaunch(entry *launchEntry, id string, ctx context.Context, err error) {
	if errors.Is(err, context.Canceled) && (entry.stopRequestedNow() || ctx.Err() != nil) {
		entry.finish()
		a.emit("launch:done", launch.Result{
			InstanceID:  id,
			ExitCode:    -1,
			UserStopped: true,
		})
		return
	}
	entry.finish()
	a.emit("launch:error", map[string]string{
		"instance_id": id,
		"error":       err.Error(),
	})
}

// repairInstaller 构造本次启动使用的安装器（检查与补全游戏文件）。
func (a *App) repairInstaller(settings config.Settings) (*install.Installer, error) {
	if strings.TrimSpace(settings.GameDir) == "" {
		return nil, errors.New("未设置游戏目录，请先在设置里选择游戏目录")
	}
	dl := a.downloaderInstance()
	if dl == nil {
		return nil, errors.New("下载器尚未就绪，请重新启动启动器")
	}
	return install.NewInstaller(settings.GameDir, dl, install.Options{UseMirrors: settings.Network.UseMirrors}), nil
}

// StopLaunch 结束指定实例正在运行的游戏进程（用户主动结束）。
//
// 被它结束的会话在 launch:done 里带 user_stopped=true、crashed=false，前端据此
// 不弹出崩溃窗口。启动流程仍在进行（检查与补全、装配阶段）时，结束请求取消正在
// 进行的准备，同样以 user_stopped=true 的 launch:done 收尾。没有运行中的会话时返回错误。
func (a *App) StopLaunch(instanceID string) error {
	id := strings.TrimSpace(instanceID)
	if id == "" {
		return errors.New("未指定要结束的实例")
	}
	entry := a.lookupLaunch(id)
	if entry == nil {
		return errors.New("该实例没有正在运行的游戏")
	}

	entry.mu.Lock()
	session := entry.session
	starting := entry.starting
	if session == nil && !starting {
		entry.mu.Unlock()
		return errors.New("该实例没有正在运行的游戏")
	}
	if session == nil {
		// 启动流程仍在进行（补全或装配阶段）：记录该请求并取消它，
		// 补全被取消后按「用户结束」上报 launch:done。
		entry.stopRequested = true
		cancel := entry.cancel
		entry.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return nil
	}
	entry.mu.Unlock()

	session.Stop()
	return nil
}

// GetLaunchLog 返回该实例最近一次会话的日志行（从旧到新）。
//
// 后端为每个实例保留最近 5000 行（环形缓冲），日志窗口挂载较晚时可用它补齐
// 启动早期已通过 launch:log 推送的行；没有会话时返回空切片。
func (a *App) GetLaunchLog(instanceID string) []string {
	entry := a.lookupLaunch(strings.TrimSpace(instanceID))
	if entry == nil {
		return []string{}
	}
	ring := entry.logRing()
	if ring == nil {
		return []string{}
	}
	return ring.Lines()
}

// GenerateLaunchScript 用与 LaunchInstance 完全相同的参数装配生成启动脚本，
// 弹出保存对话框由用户选择路径并写盘。
//
// 装配前先做一次只检查存在性与大小的文件补全，使残缺的实例也能生成可用的脚本。
// 返回保存路径；用户取消时返回空字符串（nil error）。
func (a *App) GenerateLaunchScript(instanceID string) (string, error) {
	id, err := a.checkInstanceID(instanceID)
	if err != nil {
		return "", err
	}
	ins, err := a.repairInstaller(a.GetSettings())
	if err != nil {
		return "", err
	}
	if err := ins.RepairVersion(context.Background(), id, false, nil); err != nil {
		return "", fmt.Errorf("自动补全游戏文件失败：%w", err)
	}
	plan, err := a.prepareLaunch(id, false)
	if err != nil {
		return "", err
	}
	script, err := launch.GenerateScript(plan)
	if err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}

	selected, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "保存启动脚本",
		DefaultFilename: "启动脚本-" + id + ".bat",
		Filters: []runtime.FileFilter{
			{DisplayName: "启动脚本 (*.bat)", Pattern: "*.bat"},
		},
	})
	if err != nil {
		return "", err
	}
	if selected == "" {
		return "", nil
	}
	if err := os.WriteFile(selected, []byte(script), 0o644); err != nil {
		return "", fmt.Errorf("写入启动脚本失败：%w", err)
	}
	return selected, nil
}

// stopAllLaunches 结束所有仍在运行的游戏进程（应用退出时调用）。
func (a *App) stopAllLaunches() {
	a.launchesMu.Lock()
	entries := make([]*launchEntry, 0, len(a.launches))
	for _, entry := range a.launches {
		entries = append(entries, entry)
	}
	a.launchesMu.Unlock()

	for _, entry := range entries {
		entry.mu.Lock()
		session := entry.session
		var cancel context.CancelFunc
		if session == nil && entry.starting {
			entry.stopRequested = true
			cancel = entry.cancel
		}
		entry.mu.Unlock()
		if session != nil {
			session.Stop()
		}
		if cancel != nil {
			cancel()
		}
	}
}

// prepareLaunch 组装启动方案（Java 选择 + 必要文件校验 + 参数装配）。
//
// 它同时被 LaunchInstance / TestGame / GenerateLaunchScript 使用，保证三者的
// 参数装配完全一致。
func (a *App) prepareLaunch(instanceID string, testMode bool) (*launch.Plan, error) {
	settings := a.GetSettings()
	account, err := a.selectedAccount()
	if err != nil {
		return nil, err
	}
	return launch.Prepare(&launch.Options{
		GameDir:         settings.GameDir,
		InstanceID:      instanceID,
		JavaPath:        settings.JavaPath,
		MaxMemoryMB:     settings.MaxMemoryMB,
		JVMArgs:         settings.JVMArgs,
		Account:         launch.Account{Name: account.Name, UUID: account.UUID},
		TestMode:        testMode,
		LauncherVersion: version.Current(),
	})
}

// checkInstanceID 校验实例 id 并确认实例存在，返回规范化后的 id。
//
// 实例存在的判据与 game.Scan 一致：<gameDir>/versions/<id>/<id>.json 存在，
// 或 versions/ 下能扫出同 id 的实例。
func (a *App) checkInstanceID(instanceID string) (string, error) {
	id := strings.TrimSpace(instanceID)
	if id == "" {
		return "", errors.New("未指定要启动的实例")
	}
	if !launch.ValidInstanceID(id) {
		return "", fmt.Errorf("实例 id %q 非法", instanceID)
	}
	if _, ok := a.findInstanceDir(id); !ok {
		return "", fmt.Errorf("未找到实例 %s，请重新安装该版本", id)
	}
	return id, nil
}

// findInstanceDir 找实例目录：先看 versions/<id>/<id>.json，再退到 game.Scan。
func (a *App) findInstanceDir(instanceID string) (string, bool) {
	versionsDir := filepath.Join(a.GetSettings().GameDir, "versions")
	dir := filepath.Join(versionsDir, instanceID)
	if info, err := os.Stat(filepath.Join(dir, instanceID+".json")); err == nil && info.Mode().IsRegular() {
		return dir, true
	}
	instances, err := game.Scan(versionsDir)
	if err != nil {
		return "", false
	}
	for _, inst := range instances {
		if inst.ID == instanceID {
			return inst.Path, true
		}
	}
	return "", false
}

// selectedAccount 取当前选中的账号；没有账号 / 没选中时返回可操作的中文提示。
func (a *App) selectedAccount() (auth.Account, error) {
	accounts, err := auth.List(a.dataDir)
	if err != nil {
		return auth.Account{}, err
	}
	if len(accounts) == 0 {
		return auth.Account{}, errors.New("尚未添加账号，请先在账号页添加离线账号")
	}
	for _, account := range accounts {
		if account.Selected {
			return account, nil
		}
	}
	selected := a.GetSettings().SelectedAccount
	for _, account := range accounts {
		if account.ID == selected {
			return account, nil
		}
	}
	return auth.Account{}, errors.New("当前没有选中的账号，请先在账号页选择一个账号")
}

// ---------- 版本下载与安装 ----------

// ListGameVersions 拉取 Minecraft 官方版本清单。
func (a *App) ListGameVersions() (install.Manifest, error) {
	ins := a.installerInstance()
	if ins == nil {
		return install.Manifest{}, errors.New("启动器尚未就绪")
	}
	return ins.ListVersions(a.baseCtx())
}

// InstallVersion 在后台安装指定原版版本，进度通过 install:progress / install:done / install:error 事件通知。
func (a *App) InstallVersion(versionID string) error {
	versionID = strings.TrimSpace(versionID)
	if versionID == "" {
		return errors.New("未指定要安装的版本")
	}
	ins := a.installerInstance()
	if ins == nil {
		return errors.New("启动器尚未就绪")
	}

	a.installingMu.Lock()
	if a.installing != "" {
		running := a.installing
		a.installingMu.Unlock()
		return fmt.Errorf("正在安装 %s，请等待完成", running)
	}
	ctx, cancel := context.WithCancel(a.baseCtx())
	done := make(chan struct{})
	a.installing = versionID
	a.installCancel = cancel
	a.installDone = done
	a.installingMu.Unlock()

	go func() {
		defer func() {
			cancel()
			close(done)
			a.installingMu.Lock()
			a.installing = ""
			a.installCancel = nil
			a.installDone = nil
			a.installingMu.Unlock()
		}()

		err := ins.InstallVersion(ctx, versionID, func(progress install.StageProgress) {
			a.emit("install:progress", progress)
		})
		if err != nil {
			if errors.Is(err, context.Canceled) && ctx.Err() != nil {
				// 用户主动取消：前端按「已取消」处理，不弹出错误窗口。
				a.emit("install:canceled", map[string]string{"version": versionID})
				return
			}
			a.emit("install:error", map[string]string{
				"version": versionID,
				"error":   err.Error(),
			})
			return
		}
		a.emit("install:done", map[string]string{"version": versionID})
	}()

	return nil
}

// CancelInstall 取消正在进行的安装；没有进行中的安装时返回错误。
func (a *App) CancelInstall() error {
	a.installingMu.Lock()
	cancel := a.installCancel
	done := a.installDone
	running := a.installing
	a.installingMu.Unlock()

	if running == "" || cancel == nil {
		return errors.New("没有正在进行的安装")
	}
	cancel()
	if done != nil {
		// 等待安装 goroutine 收尾（下载器响应 ctx 取消后很快返回），避免立即再次安装时与「正在安装」冲突。
		<-done
	}
	return nil
}

// ---------- 多线程下载 ----------

// ListDownloads 返回自定义链接下载任务列表。
func (a *App) ListDownloads() []download.Task {
	dl := a.downloaderInstance()
	if dl == nil {
		return []download.Task{}
	}
	return dl.List()
}

// PickDownloadFile 弹出保存对话框，返回用户选择的目标文件路径；取消时返回空字符串。
func (a *App) PickDownloadFile(defaultName string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}

	name := sanitizeFileName(defaultName)
	if name == "" {
		name = "download.bin"
	}
	selected, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "保存下载文件",
		DefaultFilename: name,
	})
	if err != nil {
		return "", err
	}
	return selected, nil
}

// AddCustomDownload 用内置多线程下载器下载自定义链接。
func (a *App) AddCustomDownload(rawURL, dest string) (download.Task, error) {
	dl := a.downloaderInstance()
	if dl == nil {
		return download.Task{}, errors.New("启动器尚未就绪")
	}
	return dl.AddCustom(strings.TrimSpace(rawURL), strings.TrimSpace(dest))
}

// PauseDownload 暂停下载任务（保留已下载分片，可恢复）。
func (a *App) PauseDownload(id string) error {
	dl := a.downloaderInstance()
	if dl == nil {
		return errors.New("启动器尚未就绪")
	}
	return dl.Pause(id)
}

// ResumeDownload 恢复已暂停的下载任务。
func (a *App) ResumeDownload(id string) error {
	dl := a.downloaderInstance()
	if dl == nil {
		return errors.New("启动器尚未就绪")
	}
	return dl.Resume(id)
}

// RedownloadDownload 清除已下载部分并重新下载。
func (a *App) RedownloadDownload(id string) error {
	dl := a.downloaderInstance()
	if dl == nil {
		return errors.New("启动器尚未就绪")
	}
	return dl.Redownload(id)
}

// CancelDownload 取消下载任务并清理未完成的临时文件。
func (a *App) CancelDownload(id string) error {
	dl := a.downloaderInstance()
	if dl == nil {
		return errors.New("启动器尚未就绪")
	}
	return dl.Cancel(id)
}

// RemoveDownload 从任务列表移除任务。
func (a *App) RemoveDownload(id string) error {
	dl := a.downloaderInstance()
	if dl == nil {
		return errors.New("启动器尚未就绪")
	}
	return dl.Remove(id)
}

// sanitizeFileName 把文件名里的非法字符替换掉。
func sanitizeFileName(name string) string {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	if name == "." || name == ".." || name == "/" {
		return ""
	}
	replacer := strings.NewReplacer("<", "_", ">", "_", ":", "_", "\"", "_", "|", "_", "?", "_", "*", "_")
	name = replacer.Replace(name)
	return strings.TrimSpace(name)
}

// ---------- 自定义背景 ----------

// PickCustomBackground 弹出文件选择框，把用户选中的图片复制到数据目录并设为背景。
//
// 返回该图片的 data URL，前端可直接用于显示；用户取消选择时返回空字符串。
func (a *App) PickCustomBackground() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}

	selected, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择背景图片",
		Filters: []runtime.FileFilter{
			{DisplayName: "图片 (*.png;*.jpg;*.jpeg;*.webp;*.bmp;*.gif)", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.bmp;*.gif"},
		},
	})
	if err != nil {
		return "", err
	}
	if selected == "" {
		return "", nil
	}

	data, err := os.ReadFile(selected)
	if err != nil {
		return "", fmt.Errorf("读取图片失败：%w", err)
	}

	ext := strings.ToLower(filepath.Ext(selected))
	if ext == "" {
		ext = ".png"
	}
	mimeType := mime.TypeByExtension(ext)
	if !strings.HasPrefix(mimeType, "image/") {
		return "", errors.New("请选择图片文件（png / jpg / webp / bmp / gif）")
	}

	backgroundsDir := filepath.Join(a.dataDir, "backgrounds")
	if err := os.MkdirAll(backgroundsDir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(backgroundsDir, "custom"+ext)

	// 清理其它扩展名的既有自定义背景，保证数据目录中只保留当前文件。
	if old, err := filepath.Glob(filepath.Join(backgroundsDir, "custom.*")); err == nil {
		for _, path := range old {
			if path != target {
				_ = os.Remove(path)
			}
		}
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return "", err
	}

	a.mu.Lock()
	a.settings.Background = config.BackgroundCustom
	a.settings.CustomBackground = target
	a.settings.Normalize(a.dataDir)
	saveErr := config.Save(a.dataDir, a.settings)
	a.mu.Unlock()
	if saveErr != nil {
		return "", saveErr
	}

	return dataURL(mimeType, data), nil
}

// LoadCustomBackground 读取已保存的自定义背景，返回 data URL；没有则返回空字符串。
func (a *App) LoadCustomBackground() (string, error) {
	a.mu.Lock()
	path := a.settings.CustomBackground
	a.mu.Unlock()

	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}

	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
	if !strings.HasPrefix(mimeType, "image/") {
		mimeType = "image/png"
	}
	return dataURL(mimeType, data), nil
}

func dataURL(mimeType string, data []byte) string {
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// syncSelectedAccount 把账号列表里的选中项同步到启动器配置。
func (a *App) syncSelectedAccount() {
	accounts, err := auth.List(a.dataDir)
	if err != nil {
		return
	}

	selected := ""
	for _, account := range accounts {
		if account.Selected {
			selected = account.ID
			break
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.SelectedAccount == selected {
		return
	}
	a.settings.SelectedAccount = selected
	_ = config.Save(a.dataDir, a.settings)
}
