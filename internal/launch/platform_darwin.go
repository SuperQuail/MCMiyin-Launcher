//go:build darwin

package launch

import (
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

var (
	darwinVersionOnce sync.Once
	darwinVersion     string
	darwinMemoryOnce  sync.Once
	darwinMemoryInfo  PhysicalMemoryStatus
)

// systemVersion 在 macOS 上读取系统版本号（sw_vers -productVersion），用于规则的
// os.version 匹配；探测失败时返回空串，此时忽略 os.version 规则。
func systemVersion() string {
	darwinVersionOnce.Do(func() {
		out, err := exec.Command("sw_vers", "-productVersion").Output()
		if err != nil {
			return
		}
		darwinVersion = strings.TrimSpace(string(out))
	})
	return darwinVersion
}

// queryPhysicalMemory 在 macOS 上读取物理内存总量与可用量。
//
// 总量取 sysctl hw.memsize；可用量用 vm_stat 的「空闲 + 非活跃 + 推测」页数估算，
// 页大小取 vm_stat 输出头部（缺失时用 hw.pagesize，再退回 4096）。总量探测失败时
// 返回 Total=0、Available=-1；只有可用量无法估算时 Available=-1。
func queryPhysicalMemory() PhysicalMemoryStatus {
	darwinMemoryOnce.Do(func() {
		out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
		if err != nil {
			darwinMemoryInfo = PhysicalMemoryStatus{Available: -1}
			return
		}
		total, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
		if err != nil || total <= 0 {
			darwinMemoryInfo = PhysicalMemoryStatus{Available: -1}
			return
		}
		status := PhysicalMemoryStatus{Total: total, Available: -1}
		pageSize := int64(4096)
		if out, err := exec.Command("sysctl", "-n", "hw.pagesize").Output(); err == nil {
			if v, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); err == nil && v > 0 {
				pageSize = v
			}
		}
		if out, err := exec.Command("vm_stat").Output(); err == nil {
			if available, ok := parseVMStat(string(out), pageSize); ok {
				status.Available = available
			}
		}
		darwinMemoryInfo = status
	})
	return darwinMemoryInfo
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

// applyProcessPriority 在 macOS 上不处理进程优先级：优先级由启动命令的 nice 前缀实现。
func applyProcessPriority(pid int, priority string) error {
	return nil
}
