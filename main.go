package main

import (
	"context"
	"embed"
	"log"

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
	app := NewApp()

	err := wails.Run(appOptions(app))
	if err != nil {
		log.Fatal(err)
	}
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
