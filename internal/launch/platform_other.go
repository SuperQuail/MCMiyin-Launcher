//go:build !windows && !darwin

package launch

import (
	"os"
	"strings"
	"sync"
)

var (
	systemVersionOnce  sync.Once
	systemVersionValue string
	memoryOnce         sync.Once
	memoryInfo         PhysicalMemoryStatus
)

// systemVersion 在非 Windows 平台上读取系统发行版版本号，用于规则的 os.version 匹配。
//
// Linux 取 /proc/sys/kernel/osrelease（对齐 HMCL 用 JVM 的 os.version 作比较来源）；
// 其它平台与探测失败时返回空串，此时忽略 os.version 规则。
func systemVersion() string {
	systemVersionOnce.Do(func() {
		data, err := os.ReadFile("/proc/sys/kernel/osrelease")
		if err != nil {
			return
		}
		systemVersionValue = strings.TrimSpace(string(data))
	})
	return systemVersionValue
}

// queryPhysicalMemory 在非 Windows 平台上读取物理内存总量与可用量。
//
// Linux 解析 /proc/meminfo（MemTotal 与 MemAvailable）；读取或解析失败时返回
// Total=0、Available=-1。
func queryPhysicalMemory() PhysicalMemoryStatus {
	memoryOnce.Do(func() {
		data, err := os.ReadFile("/proc/meminfo")
		if err != nil {
			memoryInfo = PhysicalMemoryStatus{Available: -1}
			return
		}
		memoryInfo = parseMeminfo(string(data))
	})
	return memoryInfo
}

// physicalMemoryBytes 返回主机物理内存总量（字节）；探测失败时返回 0，
// 此时不追加按物理内存决定的调优参数。
func physicalMemoryBytes() uint64 {
	status := queryPhysicalMemory()
	if status.Total <= 0 {
		return 0
	}
	return uint64(status.Total)
}

// applyProcessPriority 在非 Windows 平台上不处理进程优先级：优先级由启动命令的
// nice 前缀实现（见 Start）。
func applyProcessPriority(pid int, priority string) error {
	return nil
}
