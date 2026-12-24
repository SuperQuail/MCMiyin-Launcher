package launch

import (
	"regexp"
	"strconv"
	"strings"
)

// PhysicalMemoryStatus 是主机物理内存快照（字节）；Available 为 -1 表示无法获取可用内存。
type PhysicalMemoryStatus struct {
	// Total 物理内存总量（字节）；0 表示探测失败。
	Total int64 `json:"total"`
	// Available 当前可用物理内存（字节）；-1 表示无法获取。
	Available int64 `json:"available"`
}

// QueryPhysicalMemory 读取当前主机的物理内存总量与可用量。
func QueryPhysicalMemory() PhysicalMemoryStatus {
	return physicalMemoryStatusOf()
}

// AutoAllocateMemoryMB 按 HMCL 的规则计算自动分配的堆上限（MiB）；无法计算时返回 0。
//
// 规则对齐 HMCLGameRepository.getAutoAllocatedMemory：先为堆外内存与启动器自身预留
// 256 MiB，再按可用内存分段取比例（不超过 8 GiB 取 80%，8–16 GiB 段取 40%，
// 超过 16 GiB 段取 20%），结果按 1 MiB 向下对齐（HMCL 的 suggested & ~0xFFFFF），
// 并限制在 [下限, 上限] 之内。
// 32 位 Java 的上限是 768 MiB、下限是 256 MiB，64 位分别是 24 GiB 与 512 MiB。
// 内存总量不超过下限或无法获取可用内存时返回 0。
//
// bits 是 Java 运行时的位数：32 按 32 位处理，其余按 64 位处理。
func AutoAllocateMemoryMB(totalBytes, availableBytes int64, bits int) int {
	const (
		mib        = int64(1 << 20)
		reserved   = 256 * mib
		threshold1 = int64(8) << 30
		threshold2 = int64(16) << 30
		alignment  = int64(1<<20) - 1
	)

	var minHeap, maxHeap int64
	if bits == 32 {
		maxHeap = 768 * mib
		minHeap = 256 * mib
	} else {
		maxHeap = int64(24) << 30
		minHeap = 512 * mib
	}

	if totalBytes <= minHeap || availableBytes < 0 {
		return 0
	}

	usable := availableBytes
	if floor := totalBytes / 16; floor > usable {
		usable = floor
	}
	usable -= reserved
	if usable < 0 {
		usable = 0
	}

	var suggested int64
	switch {
	case usable <= threshold1:
		suggested = int64(float64(usable) * 0.8)
	case usable <= threshold2:
		suggested = int64(float64(threshold1)*0.8 + float64(usable-threshold1)*0.4)
	default:
		suggested = int64(float64(threshold1)*0.8 +
			float64(threshold2-threshold1)*0.4 +
			float64(usable-threshold2)*0.2)
	}

	suggested &^= alignment
	if suggested < minHeap {
		suggested = minHeap
	}
	if suggested > maxHeap {
		suggested = maxHeap
	}
	return int(suggested / mib)
}

// parseMeminfo 解析 Linux /proc/meminfo 的物理内存总量与可用量。
//
// MemTotal / MemAvailable 的单位是 kB。缺少 MemAvailable（3.14 之前的内核）时用
// MemFree + Buffers + Cached 估算。MemTotal 缺失时返回 Total=0、Available=-1。
func parseMeminfo(data string) PhysicalMemoryStatus {
	values := make(map[string]int64, 8)
	for _, line := range strings.Split(data, "\n") {
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		n, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue
		}
		values[strings.TrimSpace(key)] = n
	}

	totalKB := values["MemTotal"]
	if totalKB <= 0 {
		return PhysicalMemoryStatus{Available: -1}
	}
	availKB, ok := values["MemAvailable"]
	if !ok {
		free, hasFree := values["MemFree"]
		if !hasFree {
			return PhysicalMemoryStatus{Total: totalKB * 1024, Available: -1}
		}
		availKB = free + values["Buffers"] + values["Cached"]
	}
	if availKB < 0 {
		return PhysicalMemoryStatus{Total: totalKB * 1024, Available: -1}
	}
	return PhysicalMemoryStatus{Total: totalKB * 1024, Available: availKB * 1024}
}

// vmStatPageSizePattern 匹配 vm_stat 输出头部的页大小（如 "(page size of 16384 bytes)"）。
var vmStatPageSizePattern = regexp.MustCompile(`\(page size of (\d+) bytes\)`)

// parseVMStat 从 macOS vm_stat 的输出估算可用物理内存。
//
// 可用内存按「空闲 + 可回收的非活跃 + 推测分配」页数乘以页大小计算（对齐 HMCL
// MacOSHardwareDetector.getFreeMemorySize）。输出头部的页大小优先，缺失时用
// fallbackPageSize；必需的三项统计有一项缺失时返回 ok=false。
func parseVMStat(data string, fallbackPageSize int64) (available int64, ok bool) {
	pageSize := fallbackPageSize
	if m := vmStatPageSizePattern.FindStringSubmatch(data); m != nil {
		if v, err := strconv.ParseInt(m[1], 10, 64); err == nil && v > 0 {
			pageSize = v
		}
	}
	if pageSize <= 0 {
		return 0, false
	}

	pages := make(map[string]int64, 8)
	for _, line := range strings.Split(data, "\n") {
		key, rest, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		value := strings.TrimSpace(rest)
		value = strings.TrimSuffix(value, ".")
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			continue
		}
		pages[strings.TrimSpace(key)] = n
	}

	free, hasFree := pages["Pages free"]
	inactive, hasInactive := pages["Pages inactive"]
	speculative, hasSpeculative := pages["Pages speculative"]
	if !hasFree || !hasInactive || !hasSpeculative {
		return 0, false
	}
	return (free + inactive + speculative) * pageSize, true
}
