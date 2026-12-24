//go:build !windows && !darwin

package launch

import (
	"os"
	"strconv"
	"strings"
	"sync"
)

var (
	systemVersionOnce  sync.Once
	systemVersionValue string
	memoryOnce         sync.Once
	memoryValue        uint64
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

// physicalMemoryBytes 在非 Windows 平台上读取物理内存总量（字节）。
//
// Linux 取 /proc/meminfo 的 MemTotal（单位 kB）；其它平台或读取失败返回 0，
// 此时不追加按物理内存决定的调优参数。
func physicalMemoryBytes() uint64 {
	memoryOnce.Do(func() {
		data, err := os.ReadFile("/proc/meminfo")
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, "MemTotal:") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 2 {
				return
			}
			kb, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				return
			}
			memoryValue = kb * 1024
			return
		}
	})
	return memoryValue
}

// applyProcessPriority 在非 Windows 平台上不处理进程优先级：优先级由启动命令的
// nice 前缀实现（见 Start）。
func applyProcessPriority(pid int, priority string) error {
	return nil
}
