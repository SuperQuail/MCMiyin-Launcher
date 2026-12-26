package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/avatar"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/config"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/content"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/install"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/instance"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/launch"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/launcherlog"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/modloader"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/modpack"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/netproxy"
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
	loader     *modloader.Client

	installingMu  sync.Mutex
	installing    string
	installCancel context.CancelFunc
	installDone   chan struct{}

	// microsoftMu 保护当前微软登录任务：取消后轮询立即结束且不发送结果事件。
	microsoftMu     sync.Mutex
	microsoftCancel *microsoftLoginTask

	// microsoftNewClient 构造微软登录客户端；nil 时用 auth.NewMicrosoftClient。
	microsoftNewClient func(*http.Client) *auth.MicrosoftClient

	// authlibMu 保护待选角色的外置登录会话（票据 → 会话）。
	authlibMu      sync.Mutex
	authlibPending map[string]pendingAuthlibLogin

	// authlibNewClient 构造外置登录客户端；nil 时用默认配置（网络代理 + 镜像偏好）。
	authlibNewClient func(*http.Client) *auth.AuthlibClient

	// avatarNewClient 构造账号头像客户端；nil 时用默认配置（缓存目录 + 网络代理设置）。
	avatarNewClient func(*http.Client) *avatar.Client

	// emitHook 是测试用的发送钩子；非 nil 时 emit 改由它记录事件。
	emitHook func(name string, payload any)

	// launches 保存每个实例的启动会话（运行中或最近一次）与它的日志环形缓冲。
	launchesMu sync.Mutex
	launches   map[string]*launchEntry

	// appLog 写启动器自己的文本日志（<dataDir>/logs/launcher.log）；窗口就绪前为 nil，
	// 所有写入方法在 nil 上安全。
	appLog *launcherlog.Logger

	// shuttingDown 标记启动器正在退出：退出后不再接受新的启动请求。
	shuttingDown atomic.Bool
	shutdownOnce sync.Once
}

// microsoftLoginTask 是一次微软登录的取消句柄。
type microsoftLoginTask struct {
	cancel context.CancelFunc
}

// NewApp 构造应用对象，供 main.go 在 wails.Run 前调用。
func NewApp() *App {
	return &App{}
}

// resolveDataDir 返回启动器数据目录；极端情况下取不到可执行文件目录时，
// 退回当前目录下的 data，避免启动过程中断。
func resolveDataDir() string {
	dataDir, err := config.DataDir()
	if err == nil {
		return dataDir
	}
	fallback, _ := os.Getwd()
	dataDir = filepath.Join(fallback, "data")
	_ = os.MkdirAll(dataDir, 0o755)
	return dataDir
}

// startup 在窗口创建后由 Wails 调用。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	a.launchesMu.Lock()
	if a.launches == nil {
		a.launches = make(map[string]*launchEntry)
	}
	a.launchesMu.Unlock()

	dataDir := resolveDataDir()
	a.dataDir = dataDir

	// 启动器自己的文本日志：<dataDir>/logs/launcher.log（界面上的「打开日志目录」
	// 与「导出日志」都读它）。打开失败不阻断启动，后续写入在 nil 日志器上自动跳过。
	if logger, logErr := launcherlog.Open(dataDir); logErr == nil {
		a.appLog = logger
	}
	a.appLog.Info("启动器启动（版本 %s），数据目录 %s", version.Current(), dataDir)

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
	a.loader = newLoaderClient(settings.Network)
	a.mu.Unlock()

	// 窗口关闭或应用退出时结束仍在运行的游戏进程，避免留下孤儿进程。
	go func() {
		<-ctx.Done()
		a.stopAllLaunches()
		a.appLog.Info("启动器退出")
		_ = a.appLog.Close()
	}()
}

// emit 向前端发送事件；窗口尚未就绪时忽略。
func (a *App) emit(name string, payload any) {
	if a.emitHook != nil {
		a.emitHook(name, payload)
		return
	}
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
//
// auto 模式对齐 HMCL 的 SYSTEM 代理：环境变量之后回退到 Windows 系统代理
// （Internet Settings），不再只读环境变量导致系统代理开启时登录直连失败。
func proxyFunc(n config.Network) func(*http.Request) (*url.URL, error) {
	return netproxy.Func(n.ProxyMode, n.ProxyURL)
}

// newLoaderClient 构造加载器元数据客户端（元数据请求直连官方源，走网络代理设置）。
func newLoaderClient(n config.Network) *modloader.Client {
	return modloader.NewClient(httpClientFor(n))
}

// httpClientFor 按网络设置构造 HTTP 客户端（走代理设置）。
//
// 以 DefaultTransport 的副本为底，保留其拨号 / TLS 握手 / 空闲连接超时与 HTTP/2
// 支持，只替换 Proxy；零值 Transport 不会启用 HTTP/2，也没有这些超时。
func httpClientFor(n config.Network) *http.Client {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.Proxy = proxyFunc(n)
	return &http.Client{Transport: transport}
}

// microsoftClient 构造微软登录客户端（使用内置的公共客户端 ID，走网络代理设置）。
func (a *App) microsoftClient() *auth.MicrosoftClient {
	httpClient := httpClientFor(a.settingsRaw().Network)
	if a.microsoftNewClient != nil {
		return a.microsoftNewClient(httpClient)
	}
	return auth.NewMicrosoftClient(httpClient)
}

// authlibClient 构造 authlib-injector 客户端（认证服务器与注入器下载都走代理设置，
// 并按「优先使用镜像源」决定注入器的下载顺序）。
func (a *App) authlibClient() *auth.AuthlibClient {
	settings := a.settingsRaw()
	httpClient := httpClientFor(settings.Network)
	if a.authlibNewClient != nil {
		return a.authlibNewClient(httpClient)
	}
	client := auth.NewAuthlibClient(httpClient)
	client.PreferMirror = settings.Network.UseMirrors
	return client
}

func (a *App) downloaderInstance() *download.Manager {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.downloader
}

// loaderClient 返回加载器元数据客户端；窗口尚未就绪时为 nil。
func (a *App) loaderClient() *modloader.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.loader
}

// installerInstance 构造本次操作使用的安装器（注入下载器、加载器客户端与当前设置）。
func (a *App) installerInstance() *install.Installer {
	settings := a.settingsRaw()
	dl := a.downloaderInstance()
	if dl == nil {
		return nil
	}
	return install.NewInstaller(settings.GameDir, dl, install.Options{
		UseMirrors: settings.Network.UseMirrors,
		Loader:     a.loaderClient(),
		JavaPath:   settings.JavaPath,
		JavaDirs:   javaSearchDirs(a.dataDir, settings.GameDir),
	})
}

// ---------- 基础信息 ----------

// GetVersion 返回启动器当前版本号。
func (a *App) GetVersion() string {
	return version.Current()
}

// ---------- 设置 ----------

// GetSettings 返回启动器配置（提供给界面）。
//
// GameDir 是展示形式：默认游戏目录返回相对值 ".minecraft"（复制启动器后仍指向
// 新位置的默认目录），自定义目录返回绝对路径。内部逻辑用 settingsRaw 取解析后的
// 绝对路径。
func (a *App) GetSettings() config.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.settings
	s.GameDir = config.PortableGameDir(a.dataDir, s.GameDir)
	return s
}

// settingsRaw 返回内部使用的配置副本：GameDir 是解析后的绝对路径。
func (a *App) settingsRaw() config.Settings {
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
	if a.loader != nil {
		// 客户端构造后不再改动（并发请求中替换字段会有竞态），直接换一个新的客户端。
		a.loader = newLoaderClient(s.Network)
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
			a.reconcileSelectedInstance(nil)
			return []game.Instance{}, nil
		}
		return nil, err
	}
	a.reconcileSelectedInstance(instances)
	return instances, nil
}

// reconcileSelectedInstance 按 versions/ 实际扫描到的实例修正选中项（对齐 HMCL
// refreshSelectedInstance）：选中项不在实际实例里时选第一个实例，没有实例时清空；
// 有变化时写回配置，避免配置里的旧选中项指向已删除或不存在的版本。
func (a *App) reconcileSelectedInstance(instances []game.Instance) {
	a.mu.Lock()
	selected := strings.TrimSpace(a.settings.SelectedInstance)
	found := ""
	for _, inst := range instances {
		if inst.ID == selected {
			found = selected
			break
		}
	}
	if found == "" && len(instances) > 0 {
		found = instances[0].ID
	}
	changed := found != a.settings.SelectedInstance
	if changed {
		a.settings.SelectedInstance = found
	}
	dataDir := a.dataDir
	settings := a.settings
	a.mu.Unlock()
	if changed && dataDir != "" {
		_ = config.Save(dataDir, settings)
	}
}

// instanceManager 构造实例管理器（使用当前游戏目录与启动器数据目录）。
func (a *App) instanceManager() *instance.Manager {
	settings := a.settingsRaw()
	return instance.NewManager(settings.GameDir, a.dataDir)
}

// RenameInstance 重命名实例：目录、版本描述文件与客户端 jar 一并改名。
func (a *App) RenameInstance(id, newName string) error {
	if err := a.instanceManager().Rename(id, newName); err != nil {
		return err
	}
	oldID, newID := strings.TrimSpace(id), strings.TrimSpace(newName)
	a.syncSelectedInstance(oldID, newID)
	// 整合包记录随实例改名迁移；写盘失败不影响改名结果。
	_ = modpack.RenameRecord(a.dataDir, oldID, newID)
	return nil
}

// DuplicateInstance 把实例复制为新实例（不含 natives 目录）。
func (a *App) DuplicateInstance(id, newName string) error {
	return a.instanceManager().Duplicate(id, newName)
}

// DeleteInstance 删除实例及其独立设置；删除的是选中实例时清空选中项。
func (a *App) DeleteInstance(id string) error {
	if err := a.instanceManager().Delete(id); err != nil {
		return err
	}
	a.syncSelectedInstance(strings.TrimSpace(id), "")
	// 实例不在了，整合包记录一并清理。
	_ = modpack.DeleteRecord(a.dataDir, id)
	return nil
}

// OpenInstanceFolder 打开实例目录或其子目录（mods / resourcepacks / shaderpacks /
// saves / screenshots / logs / crash-reports），目录不存在时先创建。
func (a *App) OpenInstanceFolder(id, sub string) error {
	path, err := a.instanceManager().FolderPath(id, sub)
	if err != nil {
		return err
	}
	return openPath(path)
}

// OpenGameDir 打开游戏根目录。
func (a *App) OpenGameDir() error {
	gameDir := strings.TrimSpace(a.settingsRaw().GameDir)
	if gameDir == "" {
		return errors.New("未设置游戏目录，请先在设置里选择游戏目录")
	}
	return openPath(gameDir)
}

// GetInstanceSettings 返回实例的独立设置（没有记录时返回默认设置）。
func (a *App) GetInstanceSettings(id string) (instance.InstanceSettings, error) {
	return a.instanceManager().Settings(id)
}

// SaveInstanceSettings 保存实例的独立设置。
func (a *App) SaveInstanceSettings(id string, s instance.InstanceSettings) error {
	return a.instanceManager().SaveSettings(id, s)
}

// GetInstanceDetail 返回实例详情（加载器、Java 版本要求、内容数量与目录大小）。
func (a *App) GetInstanceDetail(id string) (instance.InstanceDetail, error) {
	return a.instanceManager().Detail(id)
}

// RemoveLoader 移除实例的加载器，把实例降级为基础版本。
func (a *App) RemoveLoader(instanceID string) error {
	return a.instanceManager().RemoveLoader(instanceID)
}

// ListInstanceContent 扫描实例内容：模组、资源包、光影、存档、截图与服务器列表。
func (a *App) ListInstanceContent(id string) (instance.InstanceContent, error) {
	return a.instanceManager().Content(id)
}

// SetContentEnabled 启用或禁用一项内容（模组 / 资源包 / 光影）。
func (a *App) SetContentEnabled(instanceID, kind, fileName string, enabled bool) error {
	return a.instanceManager().SetContentEnabled(instanceID, kind, fileName, enabled)
}

// DeleteContent 删除一项内容（模组 / 资源包 / 光影 / 截图 / 存档）。
func (a *App) DeleteContent(instanceID, kind, fileName string) error {
	return a.instanceManager().DeleteContent(instanceID, kind, fileName)
}

// BackupWorld 把一个存档打包备份到 <dataDir>/backups/<实例>/ 下，返回备份文件路径。
func (a *App) BackupWorld(instanceID, world string) (string, error) {
	return a.instanceManager().BackupWorld(instanceID, world)
}

// ListWorldBackups 列出实例的全部存档备份（最新的在前）。
func (a *App) ListWorldBackups(instanceID string) ([]instance.WorldBackup, error) {
	return a.instanceManager().WorldBackups(instanceID)
}

// RestoreWorldBackup 把备份恢复回实例的存档目录，返回恢复的存档名。
func (a *App) RestoreWorldBackup(instanceID, backupPath string) (string, error) {
	return a.instanceManager().RestoreWorldBackup(instanceID, backupPath)
}

// DeleteWorldBackup 删除一个存档备份文件。
func (a *App) DeleteWorldBackup(instanceID, backupPath string) error {
	return a.instanceManager().DeleteWorldBackup(instanceID, backupPath)
}

// syncSelectedInstance 在实例重命名或删除后同步配置里的选中实例。
//
// newID 为空表示被删除；选中的不是 oldID 时不做改动。
func (a *App) syncSelectedInstance(oldID, newID string) {
	if oldID == "" || oldID == newID {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.SelectedInstance != oldID {
		return
	}
	a.settings.SelectedInstance = newID
	_ = config.Save(a.dataDir, a.settings)
}

// openPath 用系统文件管理器打开目录（不存在时先创建）。
func openPath(path string) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return fmt.Errorf("创建目录 %q 失败：%w", path, err)
	}
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("打开目录 %q 失败：%w", path, err)
	}
	// 文件管理器的退出码不可靠（explorer 成功时也可能返回 1），只回收进程。
	go func() { _ = cmd.Wait() }()
	return nil
}

// ---------- 账号 ----------

// authRequestTimeout 是账号相关请求（认证服务器、微软登录、令牌刷新）的超时。
const authRequestTimeout = 30 * time.Second

// launchStartupGrace 是进程启动后等待「游戏确实已启动」日志标记的宽限期。
// 宽限期内关闭启动器会终止游戏启动流程；超过之后视为已进入运行状态。
const launchStartupGrace = 60 * time.Second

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

// 微软登录方式（StartMicrosoftLogin 的 flow 参数）。
const (
	microsoftFlowBrowser = "browser"
	microsoftFlowDevice  = "device"
)

// MicrosoftLogin 是微软账号登录的展示信息。
//
// Flow 为 browser 时用户在浏览器打开 URL 完成授权；为 device 时用户在 VerificationURI
// 输入 UserCode，或扫码打开 QRData，启动器按 Interval 轮询登录结果。
type MicrosoftLogin struct {
	Flow            string `json:"flow"`                       // browser | device
	URL             string `json:"url"`                        // browser：授权页地址；device：验证页地址
	UserCode        string `json:"user_code,omitempty"`        // device：用户码
	VerificationURI string `json:"verification_uri,omitempty"` // device：验证页地址
	QRData          string `json:"qr_data,omitempty"`          // device：二维码内容
	ExpiresIn       int    `json:"expires_in,omitempty"`       // device：设备码有效期（秒）
	Interval        int    `json:"interval,omitempty"`         // device：轮询间隔（秒）
}

// microsoftLoginEvent 是 auth:microsoft-login 事件的载荷。
type microsoftLoginEvent struct {
	OK      bool          `json:"ok"`
	Account *auth.Account `json:"account"`
	Error   string        `json:"error"`
}

// microsoftProgressEvent 是 auth:microsoft-progress 事件的载荷：用户已完成授权，
// 启动器正在执行后续登录步骤。
type microsoftProgressEvent struct {
	Flow  string `json:"flow"`
	Stage string `json:"stage"`
}

// StartMicrosoftLogin 开始微软账号登录（使用内置的公共客户端 ID）。
//
// flow 为空或 browser 时走浏览器授权码流程：同步返回授权页地址，后台等待本地回调；
// flow 为 device 时走设备码流程：同步返回用户码、验证页地址与二维码内容，后台轮询。
// 登录成功后保存账号、设为选中账号并发送 auth:microsoft-login 事件（ok=true 与账号）；
// 失败时发送同名的失败事件；被 CancelMicrosoftLogin 取消时不发送事件。
func (a *App) StartMicrosoftLogin(flow string) (MicrosoftLogin, error) {
	flow = strings.ToLower(strings.TrimSpace(flow))
	if flow == "" {
		flow = microsoftFlowBrowser
	}
	if flow != microsoftFlowBrowser && flow != microsoftFlowDevice {
		return MicrosoftLogin{}, errors.New("不支持的微软登录方式")
	}

	client := a.microsoftClient()
	ctx, cancel := context.WithCancel(a.baseCtx())
	task := &microsoftLoginTask{cancel: cancel}

	switch flow {
	case microsoftFlowBrowser:
		login, err := client.StartBrowserLogin(ctx)
		if err != nil {
			cancel()
			return MicrosoftLogin{}, err
		}
		login.OnAuthorized = func() {
			a.emit("auth:microsoft-progress", microsoftProgressEvent{Flow: microsoftFlowBrowser, Stage: "browser-authorized"})
		}
		a.setMicrosoftTask(task)
		go func() {
			defer cancel()
			defer login.Close()
			session, err := login.Wait(ctx)
			a.finishMicrosoftLogin(ctx, task, session, err)
		}()
		return MicrosoftLogin{Flow: microsoftFlowBrowser, URL: login.URL}, nil

	default:
		code, err := client.StartDeviceCode(ctx)
		if err != nil {
			cancel()
			return MicrosoftLogin{}, err
		}
		a.setMicrosoftTask(task)
		go func() {
			defer cancel()
			session, err := client.WaitForDeviceLogin(ctx, code, func() {
				a.emit("auth:microsoft-progress", microsoftProgressEvent{Flow: microsoftFlowDevice, Stage: "device-authorized"})
			})
			a.finishMicrosoftLogin(ctx, task, session, err)
		}()
		return MicrosoftLogin{
			Flow:            microsoftFlowDevice,
			URL:             code.VerificationURI,
			UserCode:        code.UserCode,
			VerificationURI: code.VerificationURI,
			QRData:          code.ScanURL(),
			Interval:        code.Interval,
			ExpiresIn:       code.ExpiresIn,
		}, nil
	}
}

// setMicrosoftTask 登记当前登录任务，并取消上一次尚未结束的登录。
func (a *App) setMicrosoftTask(task *microsoftLoginTask) {
	a.microsoftMu.Lock()
	prev := a.microsoftCancel
	a.microsoftCancel = task
	a.microsoftMu.Unlock()
	if prev != nil {
		prev.cancel()
	}
}

// finishMicrosoftLogin 收尾一次微软登录：保存账号并发送结果事件。
//
// 被取消（上下文已结束）时不发送事件；注册失败也按失败事件回报。
func (a *App) finishMicrosoftLogin(ctx context.Context, task *microsoftLoginTask, session auth.MicrosoftSession, loginErr error) {
	a.microsoftMu.Lock()
	if a.microsoftCancel == task {
		a.microsoftCancel = nil
	}
	a.microsoftMu.Unlock()

	if loginErr != nil {
		if ctx.Err() != nil {
			// 用户取消：不发送结果事件。
			return
		}
		a.appLog.Error("微软登录失败：%v", loginErr)
		a.emit("auth:microsoft-login", microsoftLoginEvent{Error: loginErr.Error()})
		return
	}
	account, err := auth.Upsert(a.dataDir, session.Account())
	if err != nil {
		a.appLog.Error("保存微软账号失败：%v", err)
		a.emit("auth:microsoft-login", microsoftLoginEvent{Error: err.Error()})
		return
	}
	a.syncSelectedAccount()
	a.appLog.Info("微软登录成功：%s（%s）", account.Name, account.UUID)
	a.emit("auth:microsoft-login", microsoftLoginEvent{OK: true, Account: &account})
}

// CancelMicrosoftLogin 停止正在进行的微软账号登录（不发送结果事件），并关闭回调服务器。
func (a *App) CancelMicrosoftLogin() {
	a.microsoftMu.Lock()
	task := a.microsoftCancel
	a.microsoftCancel = nil
	a.microsoftMu.Unlock()
	if task != nil {
		task.cancel()
	}
}

// ListAuthServers 返回已保存的外置登录认证服务器列表。
func (a *App) ListAuthServers() ([]auth.AuthServer, error) {
	return auth.ListAuthServers(a.dataDir)
}

// AddAuthServer 添加一个外置登录认证服务器：请求它的元数据拿到名称与注册地址后保存。
//
// 地址已存在时更新它的名称与注册地址（按 URL 去重）。元数据原文同时写入缓存，
// 启动外置账号时随 -Dauthlibinjector.yggdrasil.prefetched 传给游戏。
func (a *App) AddAuthServer(rawURL string) (auth.AuthServer, error) {
	client := a.authlibClient()
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()

	server, metadata, err := client.LocateServerWithMetadata(ctx, rawURL)
	if err != nil {
		return auth.AuthServer{}, err
	}
	if _, err := auth.SaveAuthServer(a.dataDir, server); err != nil {
		return auth.AuthServer{}, err
	}
	// 元数据缓存写入失败不影响服务器添加：启动时会重新拉取元数据。
	_ = auth.SaveMetadataCache(a.dataDir, server.URL, metadata)
	return server, nil
}

// RemoveAuthServer 删除一个外置登录认证服务器，并清理它名下的外置账号与待选角色会话。
//
// 认证服务器被删掉后，它名下的账号无法再刷新令牌，因此与 HMCL 一样一并移除，
// 并把选中账号同步到配置。
func (a *App) RemoveAuthServer(rawURL string) error {
	if err := auth.RemoveAuthServer(a.dataDir, rawURL); err != nil {
		return err
	}
	a.dropAuthlibPendingForServer(rawURL)
	if err := auth.RemoveAuthlibAccountsForServer(a.dataDir, rawURL); err != nil {
		return err
	}
	a.syncSelectedAccount()
	return nil
}

// BeginAuthlibLogin 用用户名密码登录外置认证服务器。
//
// 服务器已经选定角色时直接返回保存后的账号并设为选中；服务器没有选定角色时返回
// 待选角色列表与票据，改由 CompleteAuthlibLogin 完成选角。凭证错误报「用户名或密码错误」。
func (a *App) BeginAuthlibLogin(serverURL, username, password string) (auth.AuthlibLoginResult, error) {
	client := a.authlibClient()
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()

	session, err := client.AuthenticateSession(ctx, serverURL, username, password)
	if err != nil {
		return auth.AuthlibLoginResult{}, err
	}
	loginName := strings.TrimSpace(username)
	if session.SelectedProfile != nil {
		saved, err := a.saveAuthlibAccount(session.AccountFor(*session.SelectedProfile, loginName))
		if err != nil {
			return auth.AuthlibLoginResult{}, err
		}
		return auth.AuthlibLoginResult{Account: &saved}, nil
	}
	if len(session.AvailableProfiles) == 0 {
		return auth.AuthlibLoginResult{}, errors.New("认证服务器没有返回可用的角色，请先在服务器上创建角色")
	}
	ticket, err := a.storeAuthlibPending(pendingAuthlibLogin{
		serverURL:   session.ServerURL,
		accessToken: session.AccessToken,
		clientToken: session.ClientToken,
		loginName:   loginName,
		profiles:    session.AvailableProfiles,
	})
	if err != nil {
		return auth.AuthlibLoginResult{}, err
	}
	return auth.AuthlibLoginResult{Profiles: session.AvailableProfiles, Ticket: ticket}, nil
}

// CompleteAuthlibLogin 用票据与选定的角色完成外置登录。
//
// 按选定的角色刷新令牌（请求体里带 selectedProfile），保存账号并设为选中账号。
// 票据不存在或已过期报「登录会话已过期，请重新登录」；角色不在列表里报
// 「所选角色不存在，请重新登录」。
func (a *App) CompleteAuthlibLogin(ticket, profileID string) (auth.Account, error) {
	pending, ok := a.peekAuthlibPending(ticket)
	if !ok {
		return auth.Account{}, errors.New("登录会话已过期，请重新登录")
	}
	want := compactUUID(profileID)
	var target *auth.AuthProfile
	for i := range pending.profiles {
		if compactUUID(pending.profiles[i].ID) == want {
			profile := pending.profiles[i]
			target = &profile
			break
		}
	}
	if target == nil {
		return auth.Account{}, errors.New("所选角色不存在，请重新登录")
	}

	client := a.authlibClient()
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()

	account, err := client.RefreshWithProfile(ctx, pending.serverURL, pending.accessToken, pending.clientToken, *target)
	if err != nil {
		return auth.Account{}, err
	}
	account.LoginName = pending.loginName
	saved, err := a.saveAuthlibAccount(account)
	if err != nil {
		return auth.Account{}, err
	}
	a.dropAuthlibPending(ticket)
	return saved, nil
}

// AddAuthlibAccount 用用户名密码登录外置认证服务器，保存账号并设为选中账号。
//
// 服务器已经选定角色时用该角色，否则取第一个可用角色；需要选角时改用
// BeginAuthlibLogin / CompleteAuthlibLogin。
func (a *App) AddAuthlibAccount(serverURL, username, password string) (auth.Account, error) {
	client := a.authlibClient()
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()

	account, err := client.Authenticate(ctx, serverURL, username, password)
	if err != nil {
		return auth.Account{}, err
	}
	return a.saveAuthlibAccount(account)
}

// saveAuthlibAccount 保存外置账号并把账号列表里的选中项同步到配置。
func (a *App) saveAuthlibAccount(account auth.Account) (auth.Account, error) {
	saved, err := auth.Upsert(a.dataDir, account)
	if err != nil {
		return auth.Account{}, err
	}
	a.syncSelectedAccount()
	return saved, nil
}

// authlibPendingTTL 是外置登录待选角色会话的有效期。
const authlibPendingTTL = 10 * time.Minute

// pendingAuthlibLogin 是一次已通过密码校验、等待玩家选择角色的外置登录会话。
type pendingAuthlibLogin struct {
	serverURL   string
	accessToken string
	clientToken string
	loginName   string
	profiles    []auth.AuthProfile
	createdAt   time.Time
}

// storeAuthlibPending 登记一次待选角色会话，返回对应的票据（16 字节随机数的十六进制）。
func (a *App) storeAuthlibPending(pending pendingAuthlibLogin) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成登录票据失败：%w", err)
	}
	ticket := hex.EncodeToString(buf)
	now := time.Now()
	pending.createdAt = now

	a.authlibMu.Lock()
	defer a.authlibMu.Unlock()
	if a.authlibPending == nil {
		a.authlibPending = make(map[string]pendingAuthlibLogin)
	}
	for key, item := range a.authlibPending {
		if now.Sub(item.createdAt) > authlibPendingTTL {
			delete(a.authlibPending, key)
		}
	}
	a.authlibPending[ticket] = pending
	return ticket, nil
}

// peekAuthlibPending 按票据取待选角色会话；不存在或已过期时返回 false。
func (a *App) peekAuthlibPending(ticket string) (pendingAuthlibLogin, bool) {
	a.authlibMu.Lock()
	defer a.authlibMu.Unlock()
	pending, ok := a.authlibPending[ticket]
	if !ok {
		return pendingAuthlibLogin{}, false
	}
	if time.Since(pending.createdAt) > authlibPendingTTL {
		delete(a.authlibPending, ticket)
		return pendingAuthlibLogin{}, false
	}
	return pending, true
}

// dropAuthlibPending 删除指定票据的待选角色会话。
func (a *App) dropAuthlibPending(ticket string) {
	a.authlibMu.Lock()
	defer a.authlibMu.Unlock()
	delete(a.authlibPending, ticket)
}

// dropAuthlibPendingForServer 删除属于指定认证服务器的待选角色会话（服务器被移除时清理）。
func (a *App) dropAuthlibPendingForServer(serverURL string) {
	a.authlibMu.Lock()
	defer a.authlibMu.Unlock()
	for key, item := range a.authlibPending {
		if auth.SameAuthServerURL(item.serverURL, serverURL) {
			delete(a.authlibPending, key)
		}
	}
}

// compactUUID 把 UUID 规整成 32 位小写十六进制（去掉连字符），用于角色 id 比较。
func compactUUID(value string) string {
	cleaned := strings.ToLower(strings.TrimSpace(value))
	return strings.ReplaceAll(cleaned, "-", "")
}

// OpenURL 用系统浏览器打开外部链接（只接受 http/https）。
func (a *App) OpenURL(rawURL string) error {
	value := strings.TrimSpace(rawURL)
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return errors.New("链接无效")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return errors.New("只支持打开 http/https 链接")
	}
	if a.ctx == nil {
		return errors.New("窗口尚未就绪")
	}
	runtime.BrowserOpenURL(a.ctx, value)
	return nil
}

// OpenUrl 与 OpenURL 行为相同，供前端按这个绑定名调用。
func (a *App) OpenUrl(rawURL string) error {
	return a.OpenURL(rawURL)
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
	// logged 表示已收到游戏进程的第一行日志（前端此时从「启动中」进入「运行中」）。
	// 退出启动器时只终止尚未进入运行状态的启动流程，已经在运行的游戏继续运行。
	logged bool
	// stopRequested 表示「启动流程尚未完成，就绪后立即结束」。
	stopRequested bool
	// cancel 取消本次启动的上下文（准备阶段取消会中止补全与装配；进程启动后
	// 取消会由 exec.CommandContext 结束进程，进程结束后清掉）。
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
	return e.stopRequested
}

// markLogged 记录游戏已经完成启动标志（进入运行状态）。
func (e *launchEntry) markLogged() {
	e.mu.Lock()
	e.logged = true
	e.mu.Unlock()
}

// loggedNow 返回当前是否已经进入运行状态。
func (e *launchEntry) loggedNow() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.logged
}

// markReadyIfSession 在同一个会话仍在运行时把它标记为已进入运行状态；
// 用于没有捕获到启动日志标记的进程（例如 GUI 子系统不输出日志）的超时兜底。
func (e *launchEntry) markReadyIfSession(session *launch.Session) {
	e.mu.Lock()
	if e.session == session {
		e.logged = true
	}
	e.mu.Unlock()
}

// finish 清掉会话占位（进程结束或启动失败后调用），日志缓冲保留。
//
// 同时取消本次启动的上下文，释放与进程绑定的资源。
func (e *launchEntry) finish() {
	e.mu.Lock()
	cancel := e.cancel
	e.session = nil
	e.starting = false
	e.logged = false
	e.stopRequested = false
	e.cancel = nil
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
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
	if a.shuttingDown.Load() {
		return errors.New("启动器正在退出，无法启动游戏")
	}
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

	a.appLog.Info("请求启动实例 %s（测试模式：%v）", id, testMode)

	// 取消权交给 launchEntry：准备阶段由 StopLaunch / 退出流程取消，进程结束后由
	// finish 清理；这里不能 defer cancel，否则游戏刚启动上下文就会被取消。
	go a.runLaunch(ctx, entry, id, testMode, ring)

	return nil
}

// runLaunch 执行一次启动的异步阶段：检查并补全游戏文件、装配启动方案、创建进程。
//
// 事件时序：launch:progress（补全进度）→ launch:log（若干）→ launch:done；
// 失败时发 launch:error；被用户中途停止时发 launch:done（user_stopped=true）。
func (a *App) runLaunch(ctx context.Context, entry *launchEntry, id string, testMode bool, ring *launch.LogRing) {
	settings := a.settingsRaw()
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

	plan, err := a.prepareLaunchContext(ctx, id, testMode)
	if err != nil {
		_ = os.Remove(markerPath)
		a.failLaunch(entry, id, ctx, err)
		return
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(markerPath)
		a.failLaunch(entry, id, ctx, err)
		return
	}

	// 进程创建前打上标记：进程异常退出时保留它，下次启动据此做全量校验。
	writeLaunchMarker(markerPath)
	session, err := launch.Start(ctx, plan, launch.Sink{
		OnLog: func(line string) {
			if launch.LooksLaunched(line) {
				entry.markLogged()
			}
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
			if result.Crashed {
				a.appLog.Error("实例 %s 崩溃退出（退出码 %d）：%s", id, result.ExitCode, result.Reason)
			} else {
				a.appLog.Info("实例 %s 已退出（退出码 %d，用户结束：%v）", id, result.ExitCode, result.UserStopped)
			}
			// 先清除「运行中」占位再发送事件：前端收到 launch:done 后立即再次启动
			// 同一实例时，不会被误判为「该实例已在运行」。
			entry.finish()
			a.emit("launch:done", result)
		},
	})
	if err != nil {
		_ = os.Remove(markerPath)
		// 用户中途停止 / 启动器退出时上下文被取消，按「用户结束」收尾而不是报启动失败。
		a.failLaunch(entry, id, ctx, err)
		return
	}
	a.appLog.Info("实例 %s 已启动（Java %s，PID %d）", id, plan.Java.Path, session.PID())
	if entry.attach(session) {
		// 进程创建期间用户已请求结束：会话就绪后立即停止。
		session.Stop()
		return
	}
	// 超过启动宽限期仍未见到启动日志标记时视为已进入运行状态，避免关闭启动器
	// 时把已经在跑的游戏当成「启动中」结束掉。
	if !entry.loggedNow() {
		time.AfterFunc(launchStartupGrace, func() {
			entry.markReadyIfSession(session)
		})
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
	a.appLog.Error("实例 %s 启动失败：%v", id, err)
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
	return install.NewInstaller(settings.GameDir, dl, install.Options{
		UseMirrors: settings.Network.UseMirrors,
		Loader:     a.loaderClient(),
		JavaPath:   settings.JavaPath,
		JavaDirs:   javaSearchDirs(a.dataDir, settings.GameDir),
	}), nil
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
	ins, err := a.repairInstaller(a.settingsRaw())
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

	ext := ".bat"
	displayName := "启动脚本 (*.bat)"
	pattern := "*.bat"
	if goruntime.GOOS != "windows" {
		ext = ".sh"
		displayName = "启动脚本 (*.sh)"
		pattern = "*.sh"
	}
	selected, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "保存启动脚本",
		DefaultFilename: "启动脚本-" + id + ext,
		Filters: []runtime.FileFilter{
			{DisplayName: displayName, Pattern: pattern},
		},
	})
	if err != nil {
		return "", err
	}
	if selected == "" {
		return "", nil
	}
	mode := os.FileMode(0o644)
	if goruntime.GOOS != "windows" {
		mode = 0o755
	}
	if err := os.WriteFile(selected, []byte(script), mode); err != nil {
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
// 参数装配完全一致。实例独立设置覆盖全局设置，未覆盖项沿用全局。
func (a *App) prepareLaunch(instanceID string, testMode bool) (*launch.Plan, error) {
	return a.prepareLaunchContext(a.baseCtx(), instanceID, testMode)
}

// prepareLaunchContext 与 prepareLaunch 相同，但账号刷新、认证服务器元数据等
// 网络步骤跟随传入的启动上下文，用户中途停止或退出启动器时可以及时取消。
func (a *App) prepareLaunchContext(ctx context.Context, instanceID string, testMode bool) (*launch.Plan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	settings := a.settingsRaw()
	account, err := a.selectedAccount()
	if err != nil {
		return nil, err
	}
	launchAccount, agents, extraJVMArgs, err := a.prepareAccountContext(ctx, account)
	if err != nil {
		return nil, err
	}
	effective, err := a.instanceManager().EffectiveSettings(instanceID, launchGlobalSettings(settings))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return launch.Prepare(&launch.Options{
		GameDir:          settings.GameDir,
		InstanceID:       instanceID,
		InstanceName:     a.instanceName(settings.GameDir, instanceID),
		JavaPath:         effective.JavaPath,
		ExtraJavaDirs:    javaSearchDirs(a.dataDir, settings.GameDir),
		MaxMemoryMB:      effective.MaxMemoryMB,
		AutoMemory:       effective.AutoMemory,
		MinMemoryMB:      settings.Launch.MinMemoryMB,
		MetaspaceMB:      settings.Launch.MetaspaceMB,
		JVMArgs:          effective.JVMArgs,
		GameArgs:         effective.GameArgs,
		JavaAgents:       agents,
		ExtraJVMArgs:     extraJVMArgs,
		Tuning:           settings.Launch.Tuning,
		PreCommand:       settings.Launch.PreCommand,
		PostCommand:      settings.Launch.PostCommand,
		ProcessPriority:  settings.Launch.ProcessPriority,
		UseJavaw:         settings.Launch.UseJavaw,
		Proxy:            launch.ProxySettings{Mode: settings.Network.ProxyMode, URL: settings.Network.ProxyURL},
		VersionIsolation: effective.VersionIsolation,
		WindowWidth:      effective.WindowWidth,
		WindowHeight:     effective.WindowHeight,
		QuickPlayType:    effective.QuickPlayType,
		QuickPlayTarget:  effective.QuickPlayTarget,
		Account:          launchAccount,
		TestMode:         testMode,
		LauncherVersion:  version.Current(),
		Language:         settings.Language,
	})
}

// javaSearchDirs 返回启动时额外参与 Java 探测的目录：启动器托管的 Java 目录
// （<dataDir>/java）与游戏目录下的 runtime（官方启动器把运行时放在这里）。
func javaSearchDirs(dataDir, gameDir string) []string {
	dirs := make([]string, 0, 2)
	if managed := java.ManagedRoot(dataDir); managed != "" {
		dirs = append(dirs, managed)
	}
	if dir := strings.TrimSpace(gameDir); dir != "" {
		dirs = append(dirs, filepath.Join(dir, "runtime"))
	}
	return dirs
}

// launchGlobalSettings 返回参与实例设置合并的全局设置部分。
//
// 全局的 auto_memory / max_memory_mb 只在实例没有自行指定内存时生效（见
// instance.InstanceSettings.Merge）；全局最大内存同时是自动分配无法计算时的回退值。
func launchGlobalSettings(settings config.Settings) instance.Global {
	return instance.Global{
		JavaPath:    settings.JavaPath,
		MaxMemoryMB: settings.MaxMemoryMB,
		AutoMemory:  settings.AutoMemory,
		JVMArgs:     settings.JVMArgs,
	}
}

// instanceName 返回实例的展示名（版本 JSON 的 id 字段，取不到时用实例 id）。
func (a *App) instanceName(gameDir, instanceID string) string {
	instances, err := game.Scan(filepath.Join(gameDir, "versions"))
	if err != nil {
		return instanceID
	}
	for _, inst := range instances {
		if inst.ID == instanceID && strings.TrimSpace(inst.Name) != "" {
			return inst.Name
		}
	}
	return instanceID
}

// microsoftRefreshWindow 是微软令牌的提前刷新窗口：距过期不足该时长就先用
// refresh_token 换新令牌，避免游戏启动到一半令牌失效。
const microsoftRefreshWindow = 5 * time.Minute

// prepareAccount 把启动器账号转成启动参数里的账号，并按需刷新令牌、准备注入器。
//
// 离线账号沿用原有参数（AccessToken 为空即 "0"、UserType 为空即 "legacy"）；微软账号
// 与 HMCL 一致使用 userType=msa；外置账号额外追加 authlib-injector 的 -javaagent、
// -Dauthlibinjector.side=client 与预取的认证服务器元数据（-Dauthlibinjector.yggdrasil.prefetched）。
func (a *App) prepareAccount(account auth.Account) (launch.Account, []string, []string, error) {
	return a.prepareAccountContext(a.baseCtx(), account)
}

// prepareAccountContext 与 prepareAccount 相同，令牌刷新 / 注入器准备 / 元数据
// 请求跟随启动上下文。
func (a *App) prepareAccountContext(ctx context.Context, account auth.Account) (launch.Account, []string, []string, error) {
	switch account.Type {
	case auth.TypeMicrosoft:
		refreshed, err := a.ensureMicrosoftTokenContext(ctx, account)
		if err != nil {
			return launch.Account{}, nil, nil, err
		}
		return launch.Account{
			Name:        refreshed.Name,
			UUID:        refreshed.UUID,
			AccessToken: refreshed.AccessToken,
			// 对齐 HMCL MicrosoftSession.toAuthInfo：微软账号的 userType 是 msa。
			UserType: "msa",
		}, nil, nil, nil

	case auth.TypeAuthlib:
		refreshed, err := a.ensureAuthlibTokenContext(ctx, account)
		if err != nil {
			return launch.Account{}, nil, nil, err
		}
		server := strings.TrimSpace(refreshed.AuthServer)
		if server == "" {
			return launch.Account{}, nil, nil, errors.New("外置账号缺少认证服务器地址，请重新登录")
		}
		jar, err := a.ensureInjectorContext(ctx)
		if err != nil {
			return launch.Account{}, nil, nil, err
		}
		metadata, err := a.authlibMetadataContext(ctx, server)
		if err != nil {
			return launch.Account{}, nil, nil, err
		}
		extra := []string{
			"-Dauthlibinjector.side=client",
			"-Dauthlibinjector.yggdrasil.prefetched=" + base64.StdEncoding.EncodeToString(metadata),
		}
		return launch.Account{
			Name:        refreshed.Name,
			UUID:        refreshed.UUID,
			AccessToken: refreshed.AccessToken,
			// 对齐 HMCL YggdrasilSession.toAuthInfo：外置账号的 userType 同样是 msa。
			UserType:       "msa",
			UserProperties: authlibUserPropertiesJSON(refreshed.UserProperties),
		}, []string{jar + "=" + server}, extra, nil

	default:
		return launch.Account{Name: account.Name, UUID: account.UUID}, nil, nil, nil
	}
}

// authlibMetadataTimeout 是启动前预取认证服务器元数据的超时。
const authlibMetadataTimeout = 10 * time.Second

// authlibMetadata 取认证服务器的元数据原文：优先联网取最新的一份并写入缓存，
// 请求失败时退回缓存（对齐 HMCL 启动前预取元数据、缓存元数据的做法）。
func (a *App) authlibMetadata(server string) ([]byte, error) {
	return a.authlibMetadataContext(a.baseCtx(), server)
}

func (a *App) authlibMetadataContext(parent context.Context, server string) ([]byte, error) {
	client := a.authlibClient()
	ctx, cancel := context.WithTimeout(parent, authlibMetadataTimeout)
	defer cancel()

	data, err := client.FetchMetadata(ctx, server)
	if err == nil {
		_ = auth.SaveMetadataCache(a.dataDir, server, data)
		return data, nil
	}
	if parent.Err() != nil {
		return nil, parent.Err()
	}
	if cached, ok := auth.LoadMetadataCache(a.dataDir, server); ok {
		return cached, nil
	}
	return nil, fmt.Errorf("获取认证服务器元数据失败：%v", err)
}

// authlibUserPropertiesJSON 把账号的用户属性转成 ${user_properties} 的取值。
//
// 对齐 HMCL YggdrasilSession.toAuthInfo：输出 {"name":["value"]} 形态的 JSON
// （每个属性名对应单元素数组）；没有属性时输出 "{}"。
func authlibUserPropertiesJSON(props map[string]string) string {
	if len(props) == 0 {
		return "{}"
	}
	out := make(map[string][]string, len(props))
	for name, value := range props {
		out[name] = []string{value}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// ensureMicrosoftToken 在微软账号的令牌已过期或即将过期时用 refresh_token 换新令牌。
//
// 刷新成功后把新令牌写回账号文件；刷新失败返回可操作的错误（提示重新登录）。
func (a *App) ensureMicrosoftToken(account auth.Account) (auth.Account, error) {
	return a.ensureMicrosoftTokenContext(a.baseCtx(), account)
}

func (a *App) ensureMicrosoftTokenContext(parent context.Context, account auth.Account) (auth.Account, error) {
	if strings.TrimSpace(account.AccessToken) != "" && account.ExpiresAt > 0 &&
		time.Until(time.UnixMilli(account.ExpiresAt)) > microsoftRefreshWindow {
		return account, nil
	}

	client := a.microsoftClient()
	ctx, cancel := context.WithTimeout(parent, authRequestTimeout)
	defer cancel()

	session, err := client.Refresh(ctx, account.RefreshToken)
	if err != nil {
		return auth.Account{}, err
	}

	updated := account
	updated.AccessToken = session.AccessToken
	updated.RefreshToken = session.RefreshToken
	updated.ExpiresAt = session.ExpiresAt
	updated.UUID = session.UUID
	updated.Name = session.Name
	if saved, err := auth.Update(a.dataDir, updated); err == nil {
		return saved, nil
	}
	// 写盘失败不阻断启动：本次仍用刚换到的新令牌。
	return updated, nil
}

// ensureAuthlibToken 在外置账号的令牌失效时用 clientToken 刷新。
//
// 先校验令牌：有效或校验请求本身失败（网络问题）时沿用原令牌；服务器明确判定失效时
// 用 refresh 换新令牌并写回账号文件，刷新失败提示重新登录。刷新只覆盖令牌、角色与
// 用户属性，登录名等账号字段保持不变。
func (a *App) ensureAuthlibToken(account auth.Account) (auth.Account, error) {
	return a.ensureAuthlibTokenContext(a.baseCtx(), account)
}

func (a *App) ensureAuthlibTokenContext(parent context.Context, account auth.Account) (auth.Account, error) {
	server := strings.TrimSpace(account.AuthServer)
	if server == "" {
		return auth.Account{}, errors.New("外置账号缺少认证服务器地址，请重新登录")
	}

	client := a.authlibClient()
	ctx, cancel := context.WithTimeout(parent, authRequestTimeout)
	defer cancel()

	if strings.TrimSpace(account.AccessToken) != "" {
		valid, err := client.Validate(ctx, server, account.AccessToken, account.ClientToken)
		if err != nil || valid {
			return account, nil
		}
	}

	if strings.TrimSpace(account.ClientToken) == "" {
		return auth.Account{}, errors.New("外置账号登录已过期，请重新登录")
	}
	refreshed, err := client.Refresh(ctx, server, account.AccessToken, account.ClientToken)
	if err != nil {
		return auth.Account{}, fmt.Errorf("外置账号登录已过期，请重新登录（%v）", err)
	}

	updated := account
	updated.AccessToken = refreshed.AccessToken
	updated.ClientToken = refreshed.ClientToken
	if strings.TrimSpace(refreshed.UUID) != "" {
		updated.UUID = refreshed.UUID
	}
	if strings.TrimSpace(refreshed.Name) != "" {
		updated.Name = refreshed.Name
	}
	updated.AuthServer = server
	if len(refreshed.UserProperties) > 0 {
		updated.UserProperties = refreshed.UserProperties
	}
	if saved, err := auth.Update(a.dataDir, updated); err == nil {
		return saved, nil
	}
	return updated, nil
}

// ensureInjector 准备 authlib-injector 的 jar（已是最新版本时不重复下载）。
func (a *App) ensureInjector() (string, error) {
	return a.ensureInjectorContext(a.baseCtx())
}

func (a *App) ensureInjectorContext(parent context.Context) (string, error) {
	client := a.authlibClient()
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()

	jar, err := client.EnsureInjector(ctx, a.dataDir)
	if err != nil {
		return "", fmt.Errorf("准备 authlib-injector 失败：%w", err)
	}
	return jar, nil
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
	versionsDir := filepath.Join(a.settingsRaw().GameDir, "versions")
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
		return auth.Account{}, errors.New("尚未添加账号，请先在账号页添加账号")
	}
	for _, account := range accounts {
		if account.Selected {
			return account, nil
		}
	}
	selected := a.settingsRaw().SelectedAccount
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

// ListLoaders 返回指定游戏版本可选的加载器与各自的版本列表。
//
// 原版永远可用且版本列表为空；单个加载器的元数据拉取失败只把该加载器标为不可用。
func (a *App) ListLoaders(mcVersion string) ([]modloader.LoaderOption, error) {
	client := a.loaderClient()
	if client == nil {
		return nil, errors.New("启动器尚未就绪")
	}
	return client.ListLoaders(a.baseCtx(), mcVersion)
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
	return a.runInstallTask(versionID, versionID, func(ctx context.Context, onProgress func(install.StageProgress)) error {
		return ins.InstallVersion(ctx, versionID, onProgress)
	})
}

// InstallGame 安装游戏：先装原版 Version，再按需安装加载器并生成实例。
//
// 事件与 InstallVersion 相同（install:progress / install:done / install:error /
// install:canceled），事件里的 version 字段是实例 id。参数错误与实例重名同步返回。
func (a *App) InstallGame(req install.InstallGameRequest) error {
	ins := a.installerInstance()
	if ins == nil {
		return errors.New("启动器尚未就绪")
	}
	instanceID, err := ins.CheckInstallGame(req)
	if err != nil {
		return err
	}
	return a.runInstallTask(instanceID, instanceID, func(ctx context.Context, onProgress func(install.StageProgress)) error {
		return ins.InstallGame(ctx, req, onProgress)
	})
}

// runInstallTask 在「同一时刻只装一个」的闸门下异步执行一次安装。
//
// label 用于「正在安装 …」的提示，versionID 是 install:* 事件里的 version 字段
// （原版安装是版本 id，加载器安装是实例 id）。取消、失败与完成的收尾事件都在这里发。
func (a *App) runInstallTask(label, versionID string, run func(ctx context.Context, onProgress func(install.StageProgress)) error) error {
	a.installingMu.Lock()
	if a.installing != "" {
		running := a.installing
		a.installingMu.Unlock()
		return fmt.Errorf("正在安装 %s，请等待完成", running)
	}
	ctx, cancel := context.WithCancel(a.baseCtx())
	done := make(chan struct{})
	a.installing = label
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

		err := run(ctx, func(progress install.StageProgress) {
			a.emit("install:progress", progress)
		})
		if err != nil {
			if errors.Is(err, context.Canceled) && ctx.Err() != nil {
				// 用户主动取消：前端按「已取消」处理，不弹出错误窗口。
				a.appLog.Info("安装 %s 已取消", label)
				a.emit("install:canceled", map[string]string{"version": versionID})
				return
			}
			a.appLog.Error("安装 %s 失败：%v", label, err)
			a.emit("install:error", map[string]string{
				"version": versionID,
				"error":   err.Error(),
			})
			return
		}
		a.appLog.Info("安装 %s 完成", label)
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

// ---------- 整合包 ----------

// PickModpackFile 弹出文件选择框选择整合包文件（.mrpack / .zip）；取消时返回空字符串。
func (a *App) PickModpackFile() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}
	selected, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择整合包",
		Filters: []runtime.FileFilter{
			{DisplayName: "整合包 (*.mrpack;*.zip)", Pattern: "*.mrpack;*.zip"},
		},
	})
	if err != nil {
		return "", err
	}
	return selected, nil
}

// PreviewModpack 读取整合包并返回预览信息（不改动磁盘）。
func (a *App) PreviewModpack(path string) (modpack.Preview, error) {
	zipPath := strings.TrimSpace(path)
	if zipPath == "" {
		return modpack.Preview{}, errors.New("未选择整合包文件")
	}
	return modpack.PreviewFile(zipPath)
}

// modpackOptions 组装导入整合包所需的依赖（安装器、下载器与 CurseForge 接口）。
func (a *App) modpackOptions() (modpack.Options, error) {
	settings := a.settingsRaw()
	ins := a.installerInstance()
	if ins == nil {
		return modpack.Options{}, errors.New("启动器尚未就绪")
	}
	dl := a.downloaderInstance()
	if dl == nil {
		return modpack.Options{}, errors.New("下载器尚未就绪")
	}
	opts := modpack.Options{
		GameDir:   settings.GameDir,
		DataDir:   a.dataDir,
		Installer: ins,
		Fetcher:   dl,
		CurseForge: &modpack.CurseForgeClient{
			HTTP: httpClientFor(settings.Network),
		},
	}
	return opts, nil
}

// ImportModpack 导入整合包：先装原版与加载器，再放入整合包内容，完成后选中新实例。
//
// 校验（文件、格式、实例名、加载器）同步返回；通过后在后台执行，
// 通过 install:progress / install:done / install:error / install:canceled 事件汇报，
// 事件里的 version 字段是新实例 id。
func (a *App) ImportModpack(path, instanceName string) error {
	zipPath := strings.TrimSpace(path)
	if zipPath == "" {
		return errors.New("未选择整合包文件")
	}
	opts, err := a.modpackOptions()
	if err != nil {
		return err
	}
	target, err := modpack.Check(zipPath, instanceName, opts)
	if err != nil {
		return err
	}
	instanceID := target.InstanceID
	return a.runInstallTask(instanceID, instanceID, func(ctx context.Context, onProgress func(install.StageProgress)) error {
		if err := modpack.Import(ctx, zipPath, instanceName, opts, onProgress); err != nil {
			return err
		}
		a.setSelectedInstance(instanceID)
		return nil
	})
}

// UpdateModpack 按导入时记录的整合包文件更新实例内容。
//
// 校验（实例存在、有整合包记录、整合包文件还在、没有其他安装任务）同步返回；
// 通过后在后台执行，通过 install:progress / install:done / install:error /
// install:canceled 事件汇报，事件里的 version 字段是实例 id。
func (a *App) UpdateModpack(instanceID string) error {
	id := strings.TrimSpace(instanceID)
	if id == "" {
		return errors.New("未指定要更新的实例")
	}
	if _, err := a.checkInstanceID(id); err != nil {
		return err
	}
	record, ok, err := modpack.FindRecord(a.dataDir, id)
	if err != nil {
		return err
	}
	if !ok || strings.TrimSpace(record.SourcePath) == "" {
		return errors.New("该实例没有整合包记录，无法更新")
	}
	if info, err := os.Stat(record.SourcePath); err != nil || info.IsDir() {
		return errors.New("找不到整合包文件，无法更新")
	}
	opts, err := a.modpackOptions()
	if err != nil {
		return err
	}
	return a.runInstallTask(id, id, func(ctx context.Context, onProgress func(install.StageProgress)) error {
		_, err := modpack.Update(ctx, id, opts, record, onProgress)
		return err
	})
}

// ExportModpack 把实例导出为 Modrinth 整合包（.mrpack）。
//
// 弹出保存对话框由用户选择路径；用户取消时返回空字符串。
func (a *App) ExportModpack(instanceID string) (string, error) {
	id := strings.TrimSpace(instanceID)
	if id == "" {
		return "", errors.New("未指定要导出的实例")
	}
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}
	selected, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出整合包",
		DefaultFilename: id + ".mrpack",
		Filters: []runtime.FileFilter{
			{DisplayName: "Modrinth 整合包 (*.mrpack)", Pattern: "*.mrpack"},
		},
	})
	if err != nil {
		return "", err
	}
	if selected == "" {
		return "", nil
	}
	settings := a.settingsRaw()
	if err := modpack.Export(a.baseCtx(), modpack.ExportOptions{
		InstanceID: id,
		GameDir:    settings.GameDir,
		DataDir:    a.dataDir,
		Target:     selected,
	}); err != nil {
		return "", err
	}
	return selected, nil
}

// setSelectedInstance 把配置里的选中实例设为 id（安装与导入完成后自动选中）。
func (a *App) setSelectedInstance(id string) {
	if id == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.SelectedInstance == id {
		return
	}
	a.settings.SelectedInstance = id
	_ = config.Save(a.dataDir, a.settings)
}

// ---------- 远程内容 ----------

// contentClient 构造远程内容客户端（走网络设置）。
func (a *App) contentClient() (*content.Client, error) {
	settings := a.settingsRaw()
	dl := a.downloaderInstance()
	if dl == nil {
		return nil, errors.New("下载器尚未就绪")
	}
	client := content.NewClient(httpClientFor(settings.Network))
	client.Fetcher = dl
	// 对齐 HMCL「优先使用镜像源」：内容接口与文件下载跟随全局下载源设置。
	client.SetMirrors(settings.Network.UseMirrors)
	return client, nil
}

// SearchContent 在 Modrinth / CurseForge 上搜索内容。
func (a *App) SearchContent(req content.SearchRequest) (content.SearchResult, error) {
	client, err := a.contentClient()
	if err != nil {
		return content.SearchResult{}, err
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()
	return client.Search(ctx, req)
}

// ListContentVersions 查询远程项目的可用版本列表。
func (a *App) ListContentVersions(req content.VersionsRequest) ([]content.Version, error) {
	client, err := a.contentClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()
	return client.Versions(ctx, req)
}

// InstallContent 下载并安装一个远程内容的指定版本到实例的对应目录。
//
// 目录按实例的版本隔离设置解析（模组 / 资源包 / 光影 / 存档），文件已存在且 sha1
// 一致时直接跳过。
func (a *App) InstallContent(req content.InstallRequest) error {
	client, err := a.contentClient()
	if err != nil {
		return err
	}
	id := strings.TrimSpace(req.InstanceID)
	if id == "" {
		return errors.New("未指定实例")
	}
	dir, err := a.instanceManager().ContentDir(id, req.Kind)
	if err != nil {
		return err
	}
	// 自动安装必需依赖时按目标实例的游戏版本与加载器筛选版本。
	gameVersion, loader := a.instanceGameVersionAndLoader(id)
	if strings.TrimSpace(req.GameVersion) == "" {
		req.GameVersion = gameVersion
	}
	if strings.TrimSpace(req.Loader) == "" {
		req.Loader = loader
	}
	return client.Install(a.baseCtx(), req, dir)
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
