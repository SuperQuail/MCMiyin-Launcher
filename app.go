package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/config"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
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
}

// NewApp 构造应用对象，供 main.go 在 wails.Run 前调用。
func NewApp() *App {
	return &App{}
}

// startup 在窗口创建后由 Wails 调用。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	dataDir, err := config.DataDir()
	if err != nil {
		// 极端情况下取不到可执行文件目录，退到当前目录下的 data，
		// 不让启动过程因此中断。
		fallback, _ := os.Getwd()
		dataDir = filepath.Join(fallback, "data")
		_ = os.MkdirAll(dataDir, 0o755)
	}
	a.dataDir = dataDir

	settings, err := config.Load(dataDir)
	if err != nil {
		// Load 出错时会返回“默认值 + 错误”，照常使用默认值启动。
		_ = err
	}
	a.mu.Lock()
	a.settings = settings
	a.mu.Unlock()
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

// CheckUpdate 检查有没有新版本。网络失败放在返回值的 Error 字段里，不作为异常抛出。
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

	// 给替换脚本一点时间起来，然后让出 exe 的锁。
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

// ---------- 自定义背景 ----------

// PickCustomBackground 弹出文件选择框，把用户选中的图片复制到数据目录并设为背景。
//
// 返回该图片的 data URL，前端可直接拿来显示；用户取消选择时返回空字符串。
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

	// 清理之前可能留下的其它扩展名的旧自定义图。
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
