package main

import (
	"bytes"
	"image/png"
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
