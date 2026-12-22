package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()

	err := wails.Run(&options.App{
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
		OnStartup: app.startup,
		Bind:      []interface{}{app},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableFramelessWindowDecorations: true,
			SingleInstanceLock: &windows.SingleInstanceLock{
				UniqueId: "6a1f0e0c-6f56-4f5e-9a2a-6d0d7f1a3c11",
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
