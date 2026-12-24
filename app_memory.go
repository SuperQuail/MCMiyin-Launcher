package main

import "github.com/SuperQuail/MCMiyin-Launcher/internal/launch"

// SystemMemory 是主机物理内存与自动分配建议（界面展示用）。
type SystemMemory struct {
	// TotalBytes 物理内存总量（字节）；0 表示探测失败。
	TotalBytes int64 `json:"total_bytes"`
	// AvailableBytes 当前可用物理内存（字节）；-1 表示无法获取。
	AvailableBytes int64 `json:"available_bytes"`
	// UsedBytes 已用物理内存（字节）；可用量未知时为 0。
	UsedBytes int64 `json:"used_bytes"`
	// AutoAllocateMB 按 64 位 Java 规则自动分配的堆上限（MiB）；无法计算时为 0。
	AutoAllocateMB int `json:"auto_allocate_mb"`
}

// appQuerySystemMemory 是设备内存的探测入口，单测替换它即可固定主机内存。
var appQuerySystemMemory = launch.QueryPhysicalMemory

// GetSystemMemory 读取主机物理内存与自动分配建议。
//
// 自动分配建议与启动装配使用同一套规则（见 launch.AutoAllocateMemoryMB），
// 只是这里按 64 位 Java 计算，供设置界面展示滑块默认值。
func (a *App) GetSystemMemory() SystemMemory {
	status := appQuerySystemMemory()
	out := SystemMemory{
		TotalBytes:     status.Total,
		AvailableBytes: status.Available,
		AutoAllocateMB: launch.AutoAllocateMemoryMB(status.Total, status.Available, 64),
	}
	if status.Available >= 0 {
		if used := status.Total - status.Available; used > 0 {
			out.UsedBytes = used
		}
	}
	return out
}
