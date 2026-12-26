package main

import (
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/config"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
)

// TestAppOptionsLauncherGPUAcceleration 断言配置开关映射到各平台的 WebView GPU 选项。
func TestAppOptionsLauncherGPUAcceleration(t *testing.T) {
	tests := []struct {
		name         string
		enabled      bool
		wantDisabled bool
		wantPolicy   linux.WebviewGpuPolicy
	}{
		{
			name:    "开启",
			enabled: true,
			// Wails v2.17.4 的 C 层把 Go 的 Always(1) 映射为 WebKit 的 ON_DEMAND，
			// 原因见 linuxLauncherGpuPolicy 的注释。
			wantPolicy: linux.WebviewGpuPolicyAlways,
		},
		{
			name:         "关闭",
			enabled:      false,
			wantDisabled: true,
			wantPolicy:   linux.WebviewGpuPolicyNever,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			opts := appOptions(NewApp(), config.Settings{LauncherGPUAcceleration: test.enabled})
			if opts.Windows == nil {
				t.Fatal("缺少 Windows 选项")
			}
			if opts.Linux == nil {
				t.Fatal("缺少 Linux 选项")
			}
			if got := opts.Windows.WebviewGpuIsDisabled; got != test.wantDisabled {
				t.Errorf("WebviewGpuIsDisabled = %t，期望 %t", got, test.wantDisabled)
			}
			if got := opts.Linux.WebviewGpuPolicy; got != test.wantPolicy {
				t.Errorf("WebviewGpuPolicy = %v，期望 %v", got, test.wantPolicy)
			}
		})
	}
}
