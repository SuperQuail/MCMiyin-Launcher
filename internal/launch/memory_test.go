package launch

import (
	"runtime"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// TestAutoAllocateMemoryMB 断言自动分配公式的分段、对齐与上下限。
func TestAutoAllocateMemoryMB(t *testing.T) {
	const (
		gib = int64(1) << 30
		mib = int64(1) << 20
	)
	cases := []struct {
		name      string
		total     int64
		available int64
		bits      int
		want      int
	}{
		{
			// 可用 2 GiB + 预留 256 MiB 后按 80% 取，再按 1 MiB 向下对齐。
			name: "64位 8GiB 以内取 80%", total: 8 * gib, available: 2*gib + 256*mib, bits: 64, want: 1638,
		},
		{
			name: "64位 8GiB 边界取 80%", total: 16 * gib, available: 8*gib + 256*mib, bits: 64, want: 6553,
		},
		{
			// 8–16 GiB 段：前 8 GiB 取 80%，超出部分取 40%。
			name: "64位 8GiB 以上分段", total: 32 * gib, available: 12*gib + 256*mib, bits: 64,
			// usable = 12 GiB；6.4 GiB + 4 GiB × 0.4 = 8 GiB，对齐后 8192 MiB。
			want: 8192,
		},
		{
			name: "64位上封顶 24GiB", total: 128 * gib, available: 100 * gib, bits: 64, want: 24576,
		},
		{
			// 可用量极小时用总量的 1/16 兜底，结果低于下限时抬到 512 MiB。
			name: "64位下封底 512MiB", total: 8 * gib, available: 300 * mib, bits: 64, want: 512,
		},
		{
			name: "32位上封顶 768MiB", total: 8 * gib, available: 4 * gib, bits: 32, want: 768,
		},
		{
			name: "32位 8GiB 以内", total: 1 * gib, available: 800 * mib, bits: 32, want: 435,
		},
		{
			name: "内存总量不超过下限", total: 512 * mib, available: 400 * mib, bits: 64, want: 0,
		},
		{
			name: "32位内存总量不超过下限", total: 256 * mib, available: 200 * mib, bits: 32, want: 0,
		},
		{
			name: "无法获取可用内存", total: 16 * gib, available: -1, bits: 64, want: 0,
		},
		{
			name: "探测失败", total: 0, available: -1, bits: 64, want: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := AutoAllocateMemoryMB(tc.total, tc.available, tc.bits)
			if got != tc.want {
				t.Fatalf("AutoAllocateMemoryMB(%d, %d, %d) = %d，期望 %d", tc.total, tc.available, tc.bits, got, tc.want)
			}
		})
	}
}

// TestAutoAllocateMemoryMBBounds 断言结果随可用内存单调不减，并始终落在 [512, 24576] MiB 内。
func TestAutoAllocateMemoryMBBounds(t *testing.T) {
	prev := 0
	for _, available := range []int64{1 << 30, 2 << 30, 3 << 30, 5 << 30, 7 << 30, 9 << 30, 13 << 30, 20 << 30, 40 << 30} {
		got := AutoAllocateMemoryMB(64<<30, available, 64)
		if got < 512 || got > 24576 {
			t.Errorf("可用 %d 时结果 %d 超出 [512, 24576]", available, got)
		}
		if got < prev {
			t.Errorf("可用 %d 时结果 %d 小于前一档的 %d", available, got, prev)
		}
		prev = got
	}
}

// TestParseMeminfo 断言 /proc/meminfo 的解析：MemAvailable 优先、缺失时用三项之和估算。
func TestParseMeminfo(t *testing.T) {
	const sample = "MemTotal:       16324512 kB\n" +
		"MemFree:         1234567 kB\n" +
		"MemAvailable:    7654321 kB\n" +
		"Buffers:          123456 kB\n" +
		"Cached:          2345678 kB\n"
	got := parseMeminfo(sample)
	if want := int64(16324512) * 1024; got.Total != want {
		t.Errorf("Total = %d，期望 %d", got.Total, want)
	}
	if want := int64(7654321) * 1024; got.Available != want {
		t.Errorf("Available = %d，期望 %d", got.Available, want)
	}

	// 没有 MemAvailable 的旧内核：MemFree + Buffers + Cached。
	const old = "MemTotal:        2048000 kB\nMemFree:          256000 kB\nBuffers:           64000 kB\nCached:           512000 kB\n"
	got = parseMeminfo(old)
	if want := int64(2048000) * 1024; got.Total != want {
		t.Errorf("Total = %d，期望 %d", got.Total, want)
	}
	if want := int64(256000+64000+512000) * 1024; got.Available != want {
		t.Errorf("Available = %d，期望 %d", got.Available, want)
	}

	// 缺少 MemFree 且没有 MemAvailable：可用量未知。
	got = parseMeminfo("MemTotal:        2048000 kB\n")
	if got.Total != int64(2048000)*1024 || got.Available != -1 {
		t.Errorf("缺少可用内存字段时得到 %+v，期望 Available=-1", got)
	}

	// 缺少 MemTotal：探测失败。
	if got := parseMeminfo("MemFree: 1 kB\n"); got.Total != 0 || got.Available != -1 {
		t.Errorf("缺少 MemTotal 时得到 %+v，期望 Total=0、Available=-1", got)
	}
}

// TestParseVMStat 断言 macOS vm_stat 输出的解析：页大小取头部、可用量取三项之和。
func TestParseVMStat(t *testing.T) {
	const sample = "Mach Virtual Memory Statistics: (page size of 16384 bytes)\n" +
		"Pages free:                               1000.\n" +
		"Pages active:                            50000.\n" +
		"Pages inactive:                          20000.\n" +
		"Pages speculative:                        3000.\n" +
		"Pages wired down:                        10000.\n"
	got, ok := parseVMStat(sample, 4096)
	if !ok {
		t.Fatal("vm_stat 解析失败")
	}
	if want := int64(1000+20000+3000) * 16384; got != want {
		t.Errorf("可用内存 = %d，期望 %d", got, want)
	}

	// 输出头部没有页大小时用传入的默认页大小。
	noHeader, ok := parseVMStat("Pages free: 10.\nPages inactive: 20.\nPages speculative: 30.\n", 4096)
	if !ok {
		t.Fatal("缺少页大小时解析失败")
	}
	if want := int64(60) * 4096; noHeader != want {
		t.Errorf("可用内存 = %d，期望 %d", noHeader, want)
	}

	// 缺少统计项时返回 ok=false。
	if _, ok := parseVMStat("Pages free: 10.\n", 4096); ok {
		t.Error("缺少统计项时应返回 ok=false")
	}
}

// TestQueryPhysicalMemoryOnHost 断言当前主机的物理内存探测结果。
func TestQueryPhysicalMemoryOnHost(t *testing.T) {
	status := QueryPhysicalMemory()
	switch runtime.GOOS {
	case "windows", "linux", "darwin":
		if status.Total <= 0 {
			t.Fatalf("当前平台应探测到物理内存总量，实际 %d", status.Total)
		}
		if runtime.GOOS == "windows" && status.Available < 0 {
			t.Errorf("Windows 应能取到可用内存，实际 %d", status.Available)
		}
	default:
		if status.Total != 0 || status.Available != -1 {
			t.Errorf("其它平台应返回 Total=0、Available=-1，实际 %+v", status)
		}
	}
	if status.Available > status.Total && status.Available >= 0 {
		t.Errorf("可用内存 %d 不应大于总量 %d", status.Available, status.Total)
	}
}

// TestPrepareAutoMemory 断言开启自动内存时按物理内存计算 -Xmx。
func TestPrepareAutoMemory(t *testing.T) {
	memory := PhysicalMemoryStatus{Total: 16 << 30, Available: 8<<30 + 256<<20}
	plan := prepareModernWithOptions(t, java17(), Options{
		AutoMemory:     true,
		PhysicalMemory: &memory,
		MaxMemoryMB:    2048,
	})
	if !containsArg(plan.Arguments, "-Xmx6553m") {
		t.Fatalf("自动内存应生成 -Xmx6553m，实际参数缺少该值（Xmx 项：%v）", xmxArgs(plan.Arguments))
	}
	if plan.MaxMemoryMB != 6553 {
		t.Errorf("Plan.MaxMemoryMB = %d，期望 6553", plan.MaxMemoryMB)
	}
}

// TestPrepareAutoMemoryFallback 断言无法探测物理内存时回退设置里的最大值。
func TestPrepareAutoMemoryFallback(t *testing.T) {
	memory := PhysicalMemoryStatus{Total: 0, Available: -1}
	plan := prepareModernWithOptions(t, java17(), Options{
		AutoMemory:     true,
		PhysicalMemory: &memory,
		MaxMemoryMB:    3072,
	})
	if !containsArg(plan.Arguments, "-Xmx3072m") {
		t.Fatalf("无法探测内存时应回退 -Xmx3072m（Xmx 项：%v）", xmxArgs(plan.Arguments))
	}
	if plan.MaxMemoryMB != 3072 {
		t.Errorf("Plan.MaxMemoryMB = %d，期望 3072", plan.MaxMemoryMB)
	}
}

// TestPrepareAutoMemory32BitJava 断言 32 位 Java 使用 768 MiB 上限。
func TestPrepareAutoMemory32BitJava(t *testing.T) {
	j := java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86"}
	memory := PhysicalMemoryStatus{Total: 8 << 30, Available: 4 << 30}
	plan := prepareModernWithOptions(t, j, Options{
		AutoMemory:     true,
		PhysicalMemory: &memory,
		MaxMemoryMB:    1024,
	})
	if !containsArg(plan.Arguments, "-Xmx768m") {
		t.Fatalf("32 位 Java 的自动内存应为 -Xmx768m（Xmx 项：%v）", xmxArgs(plan.Arguments))
	}
}

// TestPrepareAutoMemoryRespectsUserXmx 断言自动内存模式下用户参数或版本 JSON 已经
// 写了 -Xmx 时不再追加默认值。
func TestPrepareAutoMemoryRespectsUserXmx(t *testing.T) {
	memory := PhysicalMemoryStatus{Total: 16 << 30, Available: 8<<30 + 256<<20}

	// 用户 JVM 参数里的 -Xmx。
	plan := prepareModernWithOptions(t, java17(), Options{
		AutoMemory:     true,
		PhysicalMemory: &memory,
		MaxMemoryMB:    2048,
		JVMArgs:        []string{"-Xmx3G"},
	})
	if got := xmxArgs(plan.Arguments); len(got) != 1 || got[0] != "-Xmx3G" {
		t.Errorf("用户指定 -Xmx 时只应保留用户参数，实际 %v", got)
	}
	if plan.MaxMemoryMB != 0 {
		t.Errorf("没有追加默认 -Xmx 时 Plan.MaxMemoryMB 应为 0，实际 %d", plan.MaxMemoryMB)
	}

	// 版本 JSON 的 jvm 参数里的 -Xmx。
	g := prepareModernGame(t, modernVersionWithJVMXmx("1.20.1"))
	stubJava(t, java17())
	stubHost(t, "10.0.22631", 16<<30)
	plan, err := Prepare(&Options{
		GameDir:        g.root,
		InstanceID:     "1.20.1",
		AutoMemory:     true,
		PhysicalMemory: &memory,
		MaxMemoryMB:    2048,
		Account:        Account{Name: "Alex"},
		OS:             "windows",
		Arch:           "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if got := xmxArgs(plan.Arguments); len(got) != 1 || got[0] != "-Xmx4G" {
		t.Errorf("版本 JSON 指定 -Xmx 时只应保留该参数，实际 %v", got)
	}
	if plan.MaxMemoryMB != 0 {
		t.Errorf("没有追加默认 -Xmx 时 Plan.MaxMemoryMB 应为 0，实际 %d", plan.MaxMemoryMB)
	}
}

// TestPrepareManualMemoryIgnoresXmxArgs 断言非自动内存模式保持原有行为：
// 即使有用户 -Xmx 也照旧追加设置里的最大内存。
func TestPrepareManualMemoryIgnoresXmxArgs(t *testing.T) {
	plan := prepareModernWithOptions(t, java17(), Options{
		MaxMemoryMB: 2048,
		JVMArgs:     []string{"-Xmx3G"},
	})
	if !containsArg(plan.Arguments, "-Xmx2048m") {
		t.Errorf("手动内存模式应追加 -Xmx2048m（Xmx 项：%v）", xmxArgs(plan.Arguments))
	}
	if plan.MaxMemoryMB != 2048 {
		t.Errorf("Plan.MaxMemoryMB = %d，期望 2048", plan.MaxMemoryMB)
	}
}

// modernVersionWithJVMXmx 在 1.20.1 的版本 JSON 里补一条带 -Xmx 的 jvm 参数。
func modernVersionWithJVMXmx(id string) map[string]any {
	v := modernVersion1201()
	v["id"] = id
	args, ok := v["arguments"].(map[string]any)
	if !ok {
		return v
	}
	jvm, _ := args["jvm"].([]any)
	args["jvm"] = append([]any{"-Xmx4G"}, jvm...)
	return v
}

// xmxArgs 返回参数里所有 -Xmx 开头的项。
func xmxArgs(args []string) []string {
	out := make([]string, 0, 2)
	for _, a := range args {
		if strings.HasPrefix(a, "-Xmx") {
			out = append(out, a)
		}
	}
	return out
}
