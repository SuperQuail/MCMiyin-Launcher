package instance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

// TestAutoMemoryNormalize 断言 auto_memory 三态的取值范围校验。
func TestAutoMemoryNormalize(t *testing.T) {
	cases := []struct {
		name    string
		in      InstanceSettings
		wantErr bool
	}{
		{
			name: "自动分配且不填内存",
			in:   InstanceSettings{VersionIsolation: true, AutoMemory: boolPtr(true)},
		},
		{
			name: "自动分配保留合法的手动值",
			in:   InstanceSettings{VersionIsolation: true, AutoMemory: boolPtr(true), MaxMemoryMB: 4096},
		},
		{
			name:    "自动分配但内存越界",
			in:      InstanceSettings{VersionIsolation: true, AutoMemory: boolPtr(true), MaxMemoryMB: 100},
			wantErr: true,
		},
		{
			name:    "手动分配未填内存",
			in:      InstanceSettings{VersionIsolation: true, AutoMemory: boolPtr(false)},
			wantErr: true,
		},
		{
			name: "手动分配填了合法内存",
			in:   InstanceSettings{VersionIsolation: true, AutoMemory: boolPtr(false), MaxMemoryMB: 8192},
		},
		{
			name:    "手动分配内存越界",
			in:      InstanceSettings{VersionIsolation: true, AutoMemory: boolPtr(false), MaxMemoryMB: 100000},
			wantErr: true,
		},
		{
			name: "旧语义不填内存",
			in:   InstanceSettings{VersionIsolation: true},
		},
		{
			name: "旧语义填了合法内存",
			in:   InstanceSettings{VersionIsolation: true, MaxMemoryMB: 2048},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.in
			err := s.Normalize()
			if tc.wantErr && err == nil {
				t.Fatalf("应报错，实际通过: %+v", tc.in)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("不应报错: %v", err)
			}
		})
	}
}

// TestStoreKeepsAutoMemoryTriState 断言 nil / true / false 三态在存取后保持不变。
func TestStoreKeepsAutoMemoryTriState(t *testing.T) {
	store := NewStore(t.TempDir())

	items := map[string]InstanceSettings{
		"inherit": {VersionIsolation: true},
		"auto":    {VersionIsolation: true, AutoMemory: boolPtr(true)},
		"manual":  {VersionIsolation: true, AutoMemory: boolPtr(false), MaxMemoryMB: 4096},
	}
	for id, s := range items {
		if err := store.Set(id, s); err != nil {
			t.Fatalf("Set %s 失败: %v", id, err)
		}
	}

	for id, want := range items {
		got, err := store.Get(id)
		if err != nil {
			t.Fatalf("Get %s 失败: %v", id, err)
		}
		switch {
		case want.AutoMemory == nil:
			if got.AutoMemory != nil {
				t.Errorf("%s: AutoMemory = %v，期望 nil", id, *got.AutoMemory)
			}
		default:
			if got.AutoMemory == nil || *got.AutoMemory != *want.AutoMemory {
				t.Errorf("%s: AutoMemory = %v，期望 %v", id, got.AutoMemory, *want.AutoMemory)
			}
		}
	}

	// 落盘形态：nil 不写该字段，true / false 显式写出。
	data, err := os.ReadFile(filepath.Join(store.dataDir, instanceSettingsFileName))
	if err != nil {
		t.Fatalf("读取设置文件失败: %v", err)
	}
	var raw map[string]map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("解析设置文件失败: %v", err)
	}
	if _, ok := raw["inherit"]["auto_memory"]; ok {
		t.Error("nil 状态不应写出 auto_memory 字段")
	}
	if got := string(raw["auto"]["auto_memory"]); got != "true" {
		t.Errorf("自动分配的 auto_memory = %s，期望 true", got)
	}
	if got := string(raw["manual"]["auto_memory"]); got != "false" {
		t.Errorf("手动分配的 auto_memory = %s，期望 false", got)
	}
}

// TestStoreOldFileWithoutAutoMemory 断言旧设置文件没有 auto_memory 字段时按 nil 读取。
func TestStoreOldFileWithoutAutoMemory(t *testing.T) {
	dataDir := t.TempDir()
	content := `{"1.20.1": {"max_memory_mb": 4096, "version_isolation": true}}`
	if err := os.WriteFile(filepath.Join(dataDir, instanceSettingsFileName), []byte(content), 0o644); err != nil {
		t.Fatalf("写设置文件失败: %v", err)
	}
	got, err := NewStore(dataDir).Get("1.20.1")
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if got.AutoMemory != nil {
		t.Errorf("旧文件应读出 nil，实际 %v", *got.AutoMemory)
	}
	if got.MaxMemoryMB != 4096 {
		t.Errorf("MaxMemoryMB = %d，期望 4096", got.MaxMemoryMB)
	}
}

// TestMergeAutoMemory 断言合并后的生效设置：全局为手动时只有显式 true 才是自动分配。
func TestMergeAutoMemory(t *testing.T) {
	global := Global{MaxMemoryMB: 2048}
	cases := []struct {
		name string
		auto *bool
		want bool
	}{
		{name: "nil 且未填内存沿用全局（手动）", auto: nil, want: false},
		{name: "自动分配", auto: boolPtr(true), want: true},
		{name: "手动分配", auto: boolPtr(false), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := InstanceSettings{VersionIsolation: true, AutoMemory: tc.auto}
			got := s.Merge(global)
			if got.AutoMemory != tc.want {
				t.Errorf("AutoMemory = %v，期望 %v", got.AutoMemory, tc.want)
			}
			if got.MaxMemoryMB != 2048 {
				t.Errorf("MaxMemoryMB = %d，期望沿用全局的 2048", got.MaxMemoryMB)
			}
		})
	}

	// 自动分配且填了手动值时，合并后仍带出该值（自动分配失败时作为回退）。
	auto := InstanceSettings{VersionIsolation: true, AutoMemory: boolPtr(true), MaxMemoryMB: 6144}
	got := auto.Merge(global)
	if !got.AutoMemory || got.MaxMemoryMB != 6144 {
		t.Errorf("合并结果 = %+v，期望 AutoMemory=true、MaxMemoryMB=6144", got)
	}
}

// TestStoreAutoMemoryPointerIsCopied 断言保存后修改调用方的布尔值不会影响已存设置。
func TestStoreAutoMemoryPointerIsCopied(t *testing.T) {
	store := NewStore(t.TempDir())
	flag := true
	if err := store.Set("inst", InstanceSettings{VersionIsolation: true, AutoMemory: &flag}); err != nil {
		t.Fatalf("Set 失败: %v", err)
	}
	flag = false

	got, err := store.Get("inst")
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if got.AutoMemory == nil || !*got.AutoMemory {
		t.Errorf("AutoMemory = %v，期望保持 true", got.AutoMemory)
	}
}

// TestMergeMemoryPolicy 断言全局 auto_memory 与实例三态的叠加结果。
//
// 优先级：实例 auto_memory → 实例 max_memory_mb（旧语义按手动）→ 全局 auto_memory；
// 自动分配下 MaxMemoryMB 是探测失败时的回退值（实例填了非 0 用实例值，否则用全局值）。
func TestMergeMemoryPolicy(t *testing.T) {
	cases := []struct {
		name        string
		global      Global
		auto        *bool
		maxMemoryMB int
		wantAuto    bool
		wantMax     int
	}{
		{
			name:     "全局默认自动且实例未覆盖",
			global:   Global{MaxMemoryMB: 2048, AutoMemory: true},
			wantAuto: true,
			wantMax:  2048,
		},
		{
			name:     "全局手动且实例未覆盖",
			global:   Global{MaxMemoryMB: 4096, AutoMemory: false},
			wantAuto: false,
			wantMax:  4096,
		},
		{
			name:     "实例自动优先于全局手动",
			global:   Global{MaxMemoryMB: 4096, AutoMemory: false},
			auto:     boolPtr(true),
			wantAuto: true,
			wantMax:  4096,
		},
		{
			name:        "实例自动且带自己的回退值",
			global:      Global{MaxMemoryMB: 2048, AutoMemory: true},
			auto:        boolPtr(true),
			maxMemoryMB: 6144,
			wantAuto:    true,
			wantMax:     6144,
		},
		{
			name:        "实例手动优先于全局自动",
			global:      Global{MaxMemoryMB: 2048, AutoMemory: true},
			auto:        boolPtr(false),
			maxMemoryMB: 8192,
			wantAuto:    false,
			wantMax:     8192,
		},
		{
			name:        "实例未覆盖但填了内存按手动",
			global:      Global{MaxMemoryMB: 2048, AutoMemory: true},
			maxMemoryMB: 3072,
			wantAuto:    false,
			wantMax:     3072,
		},
		{
			name:     "实例未覆盖且未填内存沿用全局自动",
			global:   Global{MaxMemoryMB: 3072, AutoMemory: true},
			wantAuto: true,
			wantMax:  3072,
		},
		{
			name:     "实例未覆盖且未填内存沿用全局手动",
			global:   Global{MaxMemoryMB: 5120, AutoMemory: false},
			wantAuto: false,
			wantMax:  5120,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := InstanceSettings{
				VersionIsolation: true,
				AutoMemory:       tc.auto,
				MaxMemoryMB:      tc.maxMemoryMB,
			}
			got := s.Merge(tc.global)
			if got.AutoMemory != tc.wantAuto {
				t.Errorf("AutoMemory = %v，期望 %v", got.AutoMemory, tc.wantAuto)
			}
			if got.MaxMemoryMB != tc.wantMax {
				t.Errorf("MaxMemoryMB = %d，期望 %d", got.MaxMemoryMB, tc.wantMax)
			}
		})
	}
}
