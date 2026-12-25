package main

// 本文件是支持类绑定：皮肤文件选择、打开数据 / 日志目录、导出启动器日志与文本、
// 刷新账号令牌。绑定只做参数校验与转发，账号逻辑在 internal/auth 里。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// 启动器日志目录与日志文件名（位于数据目录 <dataDir> 下）。
const (
	launcherLogDirName  = "logs"
	launcherLogFileName = "launcher.log"
)

// 以下三个变量是文件对话框与打开目录的入口，单测替换它们避免弹出系统窗口。
var (
	appSupportOpenFileDialog = runtime.OpenFileDialog
	appSupportSaveFileDialog = runtime.SaveFileDialog
	appSupportOpenPath       = openPath
)

// launcherLogsDir 返回启动器日志目录 <dataDir>/logs；数据目录未就绪时返回空串。
func (a *App) launcherLogsDir() string {
	dir := strings.TrimSpace(a.dataDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, launcherLogDirName)
}

// launcherLogFile 返回可导出的启动器日志文件路径。
//
// 优先 <dataDir>/logs/launcher.log；没有时退回日志目录里修改时间最新的 *.log；
// 目录不存在或没有日志文件时返回空串。
func (a *App) launcherLogFile() string {
	dir := a.launcherLogsDir()
	if dir == "" {
		return ""
	}
	primary := filepath.Join(dir, launcherLogFileName)
	if info, err := os.Stat(primary); err == nil && info.Mode().IsRegular() {
		return primary
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	newest := ""
	var newestTime time.Time
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".log") {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if newest == "" || info.ModTime().After(newestTime) {
			newest = filepath.Join(dir, entry.Name())
			newestTime = info.ModTime()
		}
	}
	return newest
}

// PickSkinFile 弹出文件选择框选择皮肤图片（PNG）；用户取消时返回空字符串。
func (a *App) PickSkinFile() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}
	selected, err := appSupportOpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择皮肤文件",
		Filters: []runtime.FileFilter{
			{DisplayName: "图片 (*.png)", Pattern: "*.png"},
		},
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(selected), nil
}

// OpenDataDir 用系统文件管理器打开启动器数据目录（<dataDir>，不存在时先创建）。
func (a *App) OpenDataDir() error {
	dir := strings.TrimSpace(a.dataDir)
	if dir == "" {
		return errors.New("数据目录尚未就绪")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录 %q 失败：%w", dir, err)
	}
	return appSupportOpenPath(dir)
}

// OpenLogsDir 用系统文件管理器打开启动器日志目录（<dataDir>/logs，不存在时先创建）。
func (a *App) OpenLogsDir() error {
	dir := a.launcherLogsDir()
	if dir == "" {
		return errors.New("数据目录尚未就绪")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录 %q 失败：%w", dir, err)
	}
	return appSupportOpenPath(dir)
}

// ExportLauncherLog 把启动器日志导出到用户选择的文件，返回保存路径；
// 用户取消时返回空字符串；还没有日志文件时返回错误。
func (a *App) ExportLauncherLog() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}
	source := a.launcherLogFile()
	if source == "" {
		return "", errors.New("还没有启动器日志文件")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return "", fmt.Errorf("读取启动器日志失败：%w", err)
	}
	selected, err := appSupportSaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出启动器日志",
		DefaultFilename: "miyin-launcher.log",
		Filters: []runtime.FileFilter{
			{DisplayName: "日志文件 (*.log)", Pattern: "*.log"},
		},
	})
	if err != nil {
		return "", err
	}
	selected = strings.TrimSpace(selected)
	if selected == "" {
		return "", nil
	}
	if err := os.WriteFile(selected, data, 0o644); err != nil {
		return "", fmt.Errorf("写入日志文件失败：%w", err)
	}
	return selected, nil
}

// ExportTextFile 把一段文本写入用户选择的文件，返回保存路径；用户取消时返回空字符串。
//
// suggestedName 是保存对话框里的默认文件名，空或非法时用 log.txt。
func (a *App) ExportTextFile(content string, suggestedName string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}
	name := sanitizeFileName(suggestedName)
	if name == "" {
		name = "log.txt"
	}
	selected, err := appSupportSaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "保存文件",
		DefaultFilename: name,
		Filters: []runtime.FileFilter{
			{DisplayName: "文本文件 (*.txt;*.log)", Pattern: "*.txt;*.log"},
		},
	})
	if err != nil {
		return "", err
	}
	selected = strings.TrimSpace(selected)
	if selected == "" {
		return "", nil
	}
	if err := os.WriteFile(selected, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("写入文件失败：%w", err)
	}
	return selected, nil
}

// RefreshAccount 刷新指定账号的访问令牌并保存，返回更新后的账号。
//
// 微软账号用 refresh_token 换新令牌；外置账号先校验令牌，失效时用 clientToken
// 刷新；离线账号不需要刷新，返回错误提示。
func (a *App) RefreshAccount(accountID string) (auth.Account, error) {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return auth.Account{}, errors.New("未指定账号")
	}
	account, err := auth.Find(a.dataDir, id)
	if err != nil {
		if errors.Is(err, auth.ErrAccountNotFound) {
			return auth.Account{}, errors.New("未找到账号")
		}
		return auth.Account{}, err
	}

	switch account.Type {
	case auth.TypeMicrosoft:
		return a.refreshMicrosoftAccount(account)
	case auth.TypeAuthlib:
		return a.refreshAuthlibAccount(account)
	default:
		return auth.Account{}, errors.New("离线账号无需刷新")
	}
}

// refreshMicrosoftAccount 用 refresh_token 换新微软令牌并写回账号文件。
func (a *App) refreshMicrosoftAccount(account auth.Account) (auth.Account, error) {
	client := a.microsoftClient()
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()

	session, err := client.Refresh(ctx, account.RefreshToken)
	if err != nil {
		return auth.Account{}, err
	}

	updated := account
	updated.AccessToken = session.AccessToken
	if strings.TrimSpace(session.RefreshToken) != "" {
		updated.RefreshToken = session.RefreshToken
	}
	updated.ExpiresAt = session.ExpiresAt
	if strings.TrimSpace(session.UUID) != "" {
		updated.UUID = session.UUID
	}
	if strings.TrimSpace(session.Name) != "" {
		updated.Name = session.Name
	}
	saved, err := auth.Update(a.dataDir, updated)
	if err != nil {
		return auth.Account{}, err
	}
	return saved, nil
}

// refreshAuthlibAccount 校验外置账号的令牌，失效时用 clientToken 刷新并写回账号文件。
//
// 校验请求本身失败（网络或服务端异常）时返回错误；令牌仍有效时账号保持原样。
func (a *App) refreshAuthlibAccount(account auth.Account) (auth.Account, error) {
	server := strings.TrimSpace(account.AuthServer)
	if server == "" {
		return auth.Account{}, errors.New("外置账号缺少认证服务器地址，请重新登录")
	}
	client := a.authlibClient()
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()

	if strings.TrimSpace(account.AccessToken) != "" {
		valid, err := client.Validate(ctx, server, account.AccessToken, account.ClientToken)
		if err != nil {
			return auth.Account{}, err
		}
		if valid {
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
	updated.Type = auth.TypeAuthlib
	updated.AuthServer = server
	updated.AccessToken = refreshed.AccessToken
	if strings.TrimSpace(refreshed.ClientToken) != "" {
		updated.ClientToken = refreshed.ClientToken
	}
	if strings.TrimSpace(refreshed.UUID) != "" {
		updated.UUID = refreshed.UUID
	}
	if strings.TrimSpace(refreshed.Name) != "" {
		updated.Name = refreshed.Name
	}
	if len(refreshed.UserProperties) > 0 {
		updated.UserProperties = refreshed.UserProperties
	}
	saved, err := auth.Update(a.dataDir, updated)
	if err != nil {
		return auth.Account{}, err
	}
	return saved, nil
}
