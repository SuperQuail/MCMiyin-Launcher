package main

import (
	"context"
	"embed"
	"log"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIconPNG []byte

func main() {
	preferX11Backend()
	app := NewApp()

	err := wails.Run(appOptions(app))
	if err != nil {
		log.Fatal(err)
	}
}

// preferX11Backend 在 Wayland 会话里同时有 XWayland 时优先使用 X11。
//
// GTK3 的 Wayland 后端不会把窗口图标交给合成器，Wails 的 Linux.Icon 只写入 X11 的
// _NET_WM_ICON；因此没有安装桌面入口时，Wayland 下的任务栏只能显示桌面环境的默认图标。
// x11,wayland 会在 X11 不可用时回退到 Wayland；用户显式设置 GDK_BACKEND 时保持原样。
func preferX11Backend() {
	if runtime.GOOS != "linux" || os.Getenv("GDK_BACKEND") != "" {
		return
	}
	if os.Getenv("WAYLAND_DISPLAY") == "" || os.Getenv("DISPLAY") == "" {
		return
	}
	_ = os.Setenv("GDK_BACKEND", "x11,wayland")
}

// appOptions 构造 Wails 应用选项。单独抽出来，测试可以直接检查 Linux 图标等配置。
func appOptions(app *App) *options.App {
	return &options.App{
		Title:       "弥音启动器",
		Width:       1100,
		Height:      720,
		MinWidth:    900,
		MinHeight:   600,
		Frameless:   true,
		AssetServer: &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{
			R: 251, G: 252, B: 255, A: 1,
		},
		OnStartup: func(ctx context.Context) {
			app.startup(ctx)
			// 数据目录在 startup 里确定，下载缓存要在此之后接线。
			app.initDownloadCache()
		},
		// 关闭窗口（含自定义标题栏关闭按钮走 runtime.Quit）前先终止启动流程：
		// 取消还在补全 / 装配的启动，结束刚拉起但尚未进入运行状态的游戏进程。
		OnBeforeClose: func(ctx context.Context) bool {
			app.shutdown()
			return false
		},
		OnShutdown: func(ctx context.Context) {
			app.shutdown()
		},
		Bind: []interface{}{app},
		Linux: &linux.Options{
			// 窗口与任务栏图标使用同一张 appicon（build/appicon.png）。
			Icon: appIconPNG,
			// Wails 在 Linux 上默认关闭 GPU 加速（issue #2977）；显式写出，
			// 避免因为新增 Linux 选项而无意切换成按需启用。
			WebviewGpuPolicy: linux.WebviewGpuPolicyNever,
		},
		Windows: &windows.Options{
			WebviewIsTransparent:              false,
			WindowIsTranslucent:               false,
			DisableFramelessWindowDecorations: true,
		},
	}
}
