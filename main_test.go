package main

import (
	"bytes"
	"image/png"
	"os"
	"runtime"
	"testing"

	"github.com/wailsapp/wails/v2/pkg/options/linux"
)

// 断言 Linux 窗口使用内嵌的 appicon，并且保留 Wails 在 Linux 上默认关闭 GPU 加速的行为。
func TestAppOptionsEmbedLinuxIcon(t *testing.T) {
	opts := appOptions(NewApp())
	if opts.Linux == nil {
		t.Fatal("缺少 Linux 选项，窗口与任务栏拿不到图标")
	}
	if opts.Linux.WebviewGpuPolicy != linux.WebviewGpuPolicyNever {
		t.Errorf("WebviewGpuPolicy = %v，期望 WebviewGpuPolicyNever", opts.Linux.WebviewGpuPolicy)
	}
	if len(opts.Linux.Icon) == 0 {
		t.Fatal("Linux.Icon 为空")
	}
	if _, err := png.Decode(bytes.NewReader(opts.Linux.Icon)); err != nil {
		t.Fatalf("Linux.Icon 不是合法 PNG：%v", err)
	}
}

func TestPreferX11Backend(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("GDK 后端只在 Linux 上相关")
	}
	tests := []struct {
		name    string
		wayland string
		display string
		backend string
		want    string
	}{
		{name: "Wayland 会话有 XWayland", wayland: "wayland-0", display: ":0", want: "x11,wayland"},
		{name: "用户显式设置的 GDK_BACKEND 保持不变", wayland: "wayland-0", display: ":0", backend: "wayland", want: "wayland"},
		{name: "没有 XWayland 时保持 Wayland", wayland: "wayland-0", display: "", want: ""},
		{name: "纯 X11 会话不干预", wayland: "", display: ":0", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("WAYLAND_DISPLAY", test.wayland)
			t.Setenv("DISPLAY", test.display)
			t.Setenv("GDK_BACKEND", test.backend)

			preferX11Backend()

			if got := os.Getenv("GDK_BACKEND"); got != test.want {
				t.Errorf("GDK_BACKEND = %q，期望 %q", got, test.want)
			}
		})
	}
}
