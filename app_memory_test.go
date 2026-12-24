package main

import (
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/launch"
)

// TestGetSystemMemory 断言设备内存绑定的字段与当前主机探测结果一致。
func TestGetSystemMemory(t *testing.T) {
	app := newInstanceTestApp(t, t.TempDir())
	got := app.GetSystemMemory()
	status := launch.QueryPhysicalMemory()

	if got.TotalBytes != status.Total {
		t.Errorf("TotalBytes = %d，期望与探测结果 %d 一致", got.TotalBytes, status.Total)
	}
	if got.AvailableBytes != status.Available {
		t.Errorf("AvailableBytes = %d，期望与探测结果 %d 一致", got.AvailableBytes, status.Available)
	}
	wantAuto := launch.AutoAllocateMemoryMB(status.Total, status.Available, 64)
	if got.AutoAllocateMB != wantAuto {
		t.Errorf("AutoAllocateMB = %d，期望 %d", got.AutoAllocateMB, wantAuto)
	}
	if status.Available >= 0 {
		if want := status.Total - status.Available; want > 0 && got.UsedBytes != want {
			t.Errorf("UsedBytes = %d，期望 %d", got.UsedBytes, want)
		}
	} else if got.UsedBytes != 0 {
		t.Errorf("可用内存未知时 UsedBytes 应为 0，实际 %d", got.UsedBytes)
	}
}

// TestGetSystemMemoryFixedHost 断言已用内存按「总量 − 可用量」计算，可用量未知与
// 探测失败时已用内存与自动分配建议都是 0。
func TestGetSystemMemoryFixedHost(t *testing.T) {
	old := appQuerySystemMemory
	t.Cleanup(func() { appQuerySystemMemory = old })

	cases := []struct {
		name      string
		status    launch.PhysicalMemoryStatus
		wantUsed  int64
		wantAuto  int
		checkAuto bool
	}{
		{
			name:      "正常取值",
			status:    launch.PhysicalMemoryStatus{Total: 16 << 30, Available: 8<<30 + 256<<20},
			wantUsed:  8<<30 - 256<<20,
			wantAuto:  6553,
			checkAuto: true,
		},
		{
			name:     "可用量未知",
			status:   launch.PhysicalMemoryStatus{Total: 16 << 30, Available: -1},
			wantUsed: 0,
			wantAuto: 0,
		},
		{
			name:     "探测失败",
			status:   launch.PhysicalMemoryStatus{Total: 0, Available: -1},
			wantUsed: 0,
			wantAuto: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			appQuerySystemMemory = func() launch.PhysicalMemoryStatus { return tc.status }
			app := newInstanceTestApp(t, t.TempDir())
			got := app.GetSystemMemory()
			if got.TotalBytes != tc.status.Total || got.AvailableBytes != tc.status.Available {
				t.Errorf("总量/可用量 = %d/%d，期望 %d/%d",
					got.TotalBytes, got.AvailableBytes, tc.status.Total, tc.status.Available)
			}
			if got.UsedBytes != tc.wantUsed {
				t.Errorf("UsedBytes = %d，期望 %d", got.UsedBytes, tc.wantUsed)
			}
			if tc.checkAuto && got.AutoAllocateMB != tc.wantAuto {
				t.Errorf("AutoAllocateMB = %d，期望 %d", got.AutoAllocateMB, tc.wantAuto)
			}
			if !tc.checkAuto && got.AutoAllocateMB != 0 {
				t.Errorf("无法计算时 AutoAllocateMB 应为 0，实际 %d", got.AutoAllocateMB)
			}
		})
	}
}
