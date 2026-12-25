package main

// 本文件是实例扩展类绑定：世界管理（复制 / 重命名 / 导出 / 导入）、服务器列表
// （servers.dat 读写）、截图缩略图与实例自定义图标。
//
// 绑定只做参数校验、对话框交互与转发，具体逻辑在 internal/instance 里。

import (
	"errors"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/instance"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// 世界压缩包与图标文件的对话框过滤器。
const (
	worldZipFilterName = "ZIP (*.zip)"
	worldZipFilterPat  = "*.zip"
	iconPNGFilterName  = "PNG 图片 (*.png)"
	iconPNGFilterPat   = "*.png"
	worldZipExt        = ".zip"
)

// InstanceServer 是 servers.dat 里的一台服务器。
//
// 这里是包级别的类型别名：JSON 字段（name / address / icon / accept_textures）
// 由 internal/instance 定义，Wails 直接按这份结构生成前端绑定。
type InstanceServer = instance.InstanceServer

// 以下两个变量是文件对话框的入口，单测替换它们避免弹出系统窗口。
var (
	appExtrasOpenFileDialog = runtime.OpenFileDialog
	appExtrasSaveFileDialog = runtime.SaveFileDialog
)

// CopyWorld 把实例的一个存档复制为新存档，返回规范化后的新存档名。
func (a *App) CopyWorld(instanceID, world, newName string) (string, error) {
	return a.instanceManager().CopyWorld(instanceID, world, newName)
}

// RenameWorld 把实例的一个存档重命名，返回规范化后的新存档名。
func (a *App) RenameWorld(instanceID, world, newName string) (string, error) {
	return a.instanceManager().RenameWorld(instanceID, world, newName)
}

// ExportWorld 弹出保存对话框把存档导出成 zip，返回保存路径；用户取消时返回空字符串。
//
// 压缩包结构与备份一致（条目都以 <存档名>/ 开头），既能被 RestoreWorldBackup 恢复，
// 也能被 ImportWorld 导入。
func (a *App) ExportWorld(instanceID, world string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}
	mgr := a.instanceManager()
	name := strings.TrimSpace(world)
	if name == "" {
		return "", errors.New("未指定存档")
	}
	// 先确认存档存在，避免让用户在对话框里白选一次路径。
	if _, err := mgr.FolderPath(instanceID, ""); err != nil {
		return "", err
	}
	selected, err := appExtrasSaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出存档",
		DefaultFilename: name + worldZipExt,
		Filters: []runtime.FileFilter{
			{DisplayName: worldZipFilterName, Pattern: worldZipFilterPat},
		},
	})
	if err != nil {
		return "", err
	}
	selected = strings.TrimSpace(selected)
	if selected == "" {
		return "", nil
	}
	return mgr.ExportWorld(instanceID, world, selected)
}

// ImportWorld 弹打开文件对话框选一个世界 zip 导入到实例的存档目录，返回导入后的存档名。
//
// 用户取消时返回空字符串。重名时自动加序号（world-2、world-3……），不覆盖已有存档。
func (a *App) ImportWorld(instanceID string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}
	mgr := a.instanceManager()
	if _, err := mgr.FolderPath(instanceID, ""); err != nil {
		return "", err
	}
	selected, err := appExtrasOpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "导入存档",
		Filters: []runtime.FileFilter{
			{DisplayName: worldZipFilterName, Pattern: worldZipFilterPat},
		},
	})
	if err != nil {
		return "", err
	}
	selected = strings.TrimSpace(selected)
	if selected == "" {
		return "", nil
	}
	return mgr.ImportWorld(instanceID, selected)
}

// ListInstanceServers 读取实例的服务器列表（servers.dat）。
//
// 文件不存在时返回空列表；文件损坏时返回错误。
func (a *App) ListInstanceServers(instanceID string) ([]instance.InstanceServer, error) {
	servers, err := a.instanceManager().Servers(instanceID)
	if err != nil {
		return nil, err
	}
	if servers == nil {
		servers = []instance.InstanceServer{}
	}
	return servers, nil
}

// SaveInstanceServers 保存实例的服务器列表到 servers.dat（gzip 压缩的 NBT，原子写）。
func (a *App) SaveInstanceServers(instanceID string, servers []instance.InstanceServer) error {
	return a.instanceManager().SaveServers(instanceID, servers)
}

// GetScreenshotThumbnail 返回截图的缩略图 data URI（最长边不超过 320 像素的 JPEG）。
func (a *App) GetScreenshotThumbnail(instanceID, fileName string) (string, error) {
	return a.instanceManager().ScreenshotThumbnail(instanceID, fileName)
}

// PickInstanceIconFile 弹出文件选择框选择实例图标（PNG）；用户取消时返回空字符串。
func (a *App) PickInstanceIconFile() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}
	selected, err := appExtrasOpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择实例图标",
		Filters: []runtime.FileFilter{
			{DisplayName: iconPNGFilterName, Pattern: iconPNGFilterPat},
		},
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(selected), nil
}

// SetInstanceIcon 把选中的 PNG 图片设为实例图标（复制为实例目录下的 icon.png）。
func (a *App) SetInstanceIcon(instanceID, imagePath string) error {
	return a.instanceManager().SetIcon(instanceID, imagePath)
}

// ClearInstanceIcon 清除实例的自定义图标（图标本来不存在时不报错）。
func (a *App) ClearInstanceIcon(instanceID string) error {
	return a.instanceManager().ClearIcon(instanceID)
}

// GetInstanceIcon 返回实例自定义图标的 data URI；没有自定义图标时返回空字符串。
//
// game.Instance.Icon 只是「有没有 icon.png」的标记（值为 "icon.png"），不能直接当
// URL 用，界面需要用这个绑定取真实的图标数据。
func (a *App) GetInstanceIcon(instanceID string) (string, error) {
	return a.instanceManager().Icon(instanceID)
}
