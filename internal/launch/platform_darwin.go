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
	darwinMemory      uint64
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

// physicalMemoryBytes 在 macOS 上通过 sysctl 读取物理内存总量（字节）；
// 读取失败返回 0，此时不追加按物理内存决定的调优参数。
func physicalMemoryBytes() uint64 {
	darwinMemoryOnce.Do(func() {
		out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
		if err != nil {
			return
		}
		value, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
		if err != nil {
			return
		}
		darwinMemory = value
	})
	return darwinMemory
}

// applyProcessPriority 在 macOS 上不处理进程优先级：优先级由启动命令的 nice 前缀实现。
func applyProcessPriority(pid int, priority string) error {
	return nil
}
