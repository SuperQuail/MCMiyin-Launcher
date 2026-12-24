//go:build windows

package launch

import (
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// currentVersionKey 是 Windows 版本信息所在的注册表键。
const currentVersionKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion`

// 进程优先级对应的 Windows 优先级类。
const (
	processSetInformation    = 0x0200
	highPriorityClass        = 0x00000080
	belowNormalPriorityClass = 0x00004000
	idlePriorityClass        = 0x00000040
)

var (
	kernel32DLL            = syscall.NewLazyDLL("kernel32.dll")
	procSetPriorityClass   = kernel32DLL.NewProc("SetPriorityClass")
	procGlobalMemoryStatus = kernel32DLL.NewProc("GlobalMemoryStatusEx")
)

// systemVersion 读取 Windows 版本号（如 "10.0.22631"），用于规则的 os.version 匹配。
//
// 取值来自注册表 CurrentVersion 键：Windows 10 及以上有 CurrentMajorVersionNumber /
// CurrentMinorVersionNumber / CurrentBuildNumber；更早的系统只有 CurrentVersion
// （6.1 / 6.3 等），此时原样返回（6.4 与 10.x 按 Windows 10 处理，这两种写法
// 都来自受兼容性清单影响的老程序视角）。探测失败时返回空串，此时忽略 os.version 规则。
func systemVersion() string {
	major, ok := regDWORD(currentVersionKey, "CurrentMajorVersionNumber")
	if ok {
		minor, _ := regDWORD(currentVersionKey, "CurrentMinorVersionNumber")
		version := strconv.FormatUint(uint64(major), 10) + "." + strconv.FormatUint(uint64(minor), 10)
		if build, _ := regString(currentVersionKey, "CurrentBuildNumber"); build != "" {
			version += "." + build
		}
		return version
	}

	current, _ := regString(currentVersionKey, "CurrentVersion")
	current = strings.TrimSpace(current)
	switch {
	case current == "":
		return ""
	case strings.HasPrefix(current, "6.4"), strings.HasPrefix(current, "10."):
		return "10.0"
	default:
		return current
	}
}

// regDWORD 读取注册表里的 DWORD 值。
func regDWORD(path, name string) (uint32, bool) {
	data, typ, ok := regQuery(path, name)
	if !ok || typ != syscall.REG_DWORD || len(data) < 4 {
		return 0, false
	}
	return uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16 | uint32(data[3])<<24, true
}

// regString 读取注册表里的字符串值。
func regString(path, name string) (string, bool) {
	data, typ, ok := regQuery(path, name)
	if !ok {
		return "", false
	}
	if typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return "", false
	}
	return syscall.UTF16ToString(bytesToUTF16(data)), true
}

// regQuery 读取 HKLM 下某个键的值（原始字节）。
func regQuery(path, name string) ([]byte, uint32, bool) {
	keyPath, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, 0, false
	}
	var handle syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, keyPath, 0, syscall.KEY_READ, &handle); err != nil {
		return nil, 0, false
	}
	defer syscall.RegCloseKey(handle)

	valueName, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, 0, false
	}
	size := uint32(256)
	typ := uint32(0)
	for attempt := 0; attempt < 2; attempt++ {
		buf := make([]byte, size)
		err = syscall.RegQueryValueEx(handle, valueName, nil, &typ, &buf[0], &size)
		if err == syscall.ERROR_MORE_DATA {
			// 缓冲区不够：按系统写回需要的长度再读一次。
			size += 256
			continue
		}
		if err != nil {
			return nil, 0, false
		}
		return buf[:size], typ, true
	}
	return nil, 0, false
}

// bytesToUTF16 把注册表里的 UTF-16LE 字节转成 uint16 序列。
func bytesToUTF16(data []byte) []uint16 {
	n := len(data) / 2
	out := make([]uint16, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, uint16(data[i*2])|uint16(data[i*2+1])<<8)
	}
	return out
}

// memoryStatusEx 是 GlobalMemoryStatusEx 的输出结构。
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var (
	physicalMemoryOnce sync.Once
	physicalMemoryInfo PhysicalMemoryStatus
)

// queryPhysicalMemory 读取主机物理内存总量与可用量（GlobalMemoryStatusEx）；
// 调用失败时返回 Total=0、Available=-1。
func queryPhysicalMemory() PhysicalMemoryStatus {
	physicalMemoryOnce.Do(func() {
		var status memoryStatusEx
		status.Length = uint32(unsafe.Sizeof(status))
		r, _, _ := procGlobalMemoryStatus.Call(uintptr(unsafe.Pointer(&status)))
		if r == 0 {
			physicalMemoryInfo = PhysicalMemoryStatus{Available: -1}
			return
		}
		physicalMemoryInfo = PhysicalMemoryStatus{
			Total:     int64(status.TotalPhys),
			Available: int64(status.AvailPhys),
		}
	})
	return physicalMemoryInfo
}

// physicalMemoryBytes 返回主机物理内存总量（字节）；探测失败时返回 0。
//
// 调优参数里的代码缓存一组按 HMCL 的做法只在 64 位 Java 且物理内存大于 4 GiB
// 时追加，探测不到时按 0 处理（不追加）。
func physicalMemoryBytes() uint64 {
	status := queryPhysicalMemory()
	if status.Total <= 0 {
		return 0
	}
	return uint64(status.Total)
}

// applyProcessPriority 在进程创建后设置它的优先级（对齐 HMCL 的 HIGH / BELOW_NORMAL /
// LOW 三档；normal 不做处理）。失败只影响优先级本身，调用方只记日志。
func applyProcessPriority(pid int, priority string) error {
	if pid <= 0 {
		return nil
	}
	var class uintptr
	switch priority {
	case priorityHigh:
		class = highPriorityClass
	case priorityBelowNormal:
		class = belowNormalPriorityClass
	case priorityLow:
		class = idlePriorityClass
	default:
		return nil
	}

	r, _, err := procOpenProcess.Call(processSetInformation, 1, uintptr(pid))
	if r == 0 {
		return err
	}
	handle := syscall.Handle(r)
	defer syscall.CloseHandle(handle)
	if ok, _, err := procSetPriorityClass.Call(uintptr(handle), class); ok == 0 {
		return err
	}
	return nil
}

var procOpenProcess = kernel32DLL.NewProc("OpenProcess")
