package instance

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStoreDefaultsToVersionIsolation(t *testing.T) {
	store := NewStore(t.TempDir())

	got, err := store.Get("1.20.1")
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if !got.VersionIsolation {
		t.Errorf("没有记录时应返回版本隔离（true），实际 false")
	}
	if got.JavaPath != "" || got.MaxMemoryMB != 0 || got.JVMArgs != nil || got.GameArgs != nil {
		t.Errorf("默认设置应全部沿用全局: %+v", got)
	}
}

// TestStoreMissingFieldDefaultsTrue 断言文件里缺 version_isolation 字段时按 true 返回，
// 显式写了 false 时按 false 返回。
func TestStoreMissingFieldDefaultsTrue(t *testing.T) {
	dataDir := t.TempDir()
	path := filepath.Join(dataDir, instanceSettingsFileName)
	content := `{
  "old-instance": {"java_path": "C:\\jdk17\\bin\\java.exe"},
  "off-instance": {"version_isolation": false}
}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写设置文件失败: %v", err)
	}

	store := NewStore(dataDir)
	old, err := store.Get("old-instance")
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if !old.VersionIsolation {
		t.Errorf("缺字段时 version_isolation 应为 true")
	}
	if old.JavaPath != `C:\jdk17\bin\java.exe` {
		t.Errorf("JavaPath = %q", old.JavaPath)
	}

	off, err := store.Get("off-instance")
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if off.VersionIsolation {
		t.Errorf("显式写了 false 时应返回 false")
	}
}

// TestStoreRoundTripKeepsNilAndEmpty 断言 nil 与空切片在保存后仍能区分。
func TestStoreRoundTripKeepsNilAndEmpty(t *testing.T) {
	store := NewStore(t.TempDir())

	if err := store.Set("inherit", InstanceSettings{VersionIsolation: true}); err != nil {
		t.Fatalf("Set 失败: %v", err)
	}
	if err := store.Set("clear", InstanceSettings{VersionIsolation: false, JVMArgs: []string{}, GameArgs: []string{}}); err != nil {
		t.Fatalf("Set 失败: %v", err)
	}

	inherit, err := store.Get("inherit")
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if inherit.JVMArgs != nil || inherit.GameArgs != nil {
		t.Errorf("沿用全局的实例参数应保持 nil: %+v", inherit)
	}

	clear, err := store.Get("clear")
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if clear.JVMArgs == nil || len(clear.JVMArgs) != 0 {
		t.Errorf("显式清空的实例参数应是空切片: %#v", clear.JVMArgs)
	}
	if clear.GameArgs == nil || len(clear.GameArgs) != 0 {
		t.Errorf("显式清空的游戏参数应是空切片: %#v", clear.GameArgs)
	}
}

// TestStoreValidation 断言内存与窗口尺寸的范围校验。
func TestStoreValidation(t *testing.T) {
	store := NewStore(t.TempDir())

	bad := []InstanceSettings{
		{MaxMemoryMB: 100, VersionIsolation: true},
		{MaxMemoryMB: 100000, VersionIsolation: true},
		{WindowWidth: -1, VersionIsolation: true},
		{WindowWidth: 9000, VersionIsolation: true},
		{WindowHeight: 9000, VersionIsolation: true},
	}
	for _, s := range bad {
		if err := store.Set("inst", s); err == nil {
			t.Errorf("应拒绝非法设置: %+v", s)
		}
	}

	good := []InstanceSettings{
		{MaxMemoryMB: 0, VersionIsolation: true},
		{MaxMemoryMB: 256, VersionIsolation: true},
		{MaxMemoryMB: 65536, VersionIsolation: true},
		{WindowWidth: 1920, WindowHeight: 1080, VersionIsolation: true},
		{WindowWidth: 8192, WindowHeight: 8192, VersionIsolation: true},
	}
	for _, s := range good {
		if err := store.Set("inst", s); err != nil {
			t.Errorf("应接受合法设置 %+v: %v", s, err)
		}
	}
}

func TestStoreRenameDuplicateDelete(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Set("old", InstanceSettings{MaxMemoryMB: 4096, VersionIsolation: true}); err != nil {
		t.Fatalf("Set 失败: %v", err)
	}

	if err := store.Rename("old", "new"); err != nil {
		t.Fatalf("Rename 失败: %v", err)
	}
	if _, err := store.Get("old"); err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if got, _ := store.Get("old"); got.MaxMemoryMB != 0 {
		t.Errorf("重命名后旧 id 应回到默认设置，实际 %+v", got)
	}
	moved, _ := store.Get("new")
	if moved.MaxMemoryMB != 4096 {
		t.Errorf("重命名后新 id 应继承设置，实际 %+v", moved)
	}

	if err := store.Duplicate("new", "copy"); err != nil {
		t.Fatalf("Duplicate 失败: %v", err)
	}
	copied, _ := store.Get("copy")
	if copied.MaxMemoryMB != 4096 {
		t.Errorf("复制后新 id 应有相同设置，实际 %+v", copied)
	}

	if err := store.Delete("new"); err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}
	if got, _ := store.Get("new"); got.MaxMemoryMB != 0 {
		t.Errorf("删除后应回到默认设置，实际 %+v", got)
	}
	all, err := store.All()
	if err != nil {
		t.Fatalf("All 失败: %v", err)
	}
	if _, ok := all["new"]; ok {
		t.Errorf("删除后设置表里不该还有 new")
	}
}

func TestSettingsMerge(t *testing.T) {
	global := Global{
		JavaPath:    `C:\global\bin\java.exe`,
		MaxMemoryMB: 2048,
		JVMArgs:     []string{"-XX:+UseG1GC"},
	}

	// 未覆盖任何项：全部沿用全局。
	inherited := InstanceSettings{VersionIsolation: true}.Merge(global)
	if inherited.JavaPath != global.JavaPath {
		t.Errorf("JavaPath = %q，期望沿用全局", inherited.JavaPath)
	}
	if inherited.MaxMemoryMB != 2048 {
		t.Errorf("MaxMemoryMB = %d，期望沿用全局", inherited.MaxMemoryMB)
	}
	if len(inherited.JVMArgs) != 1 || inherited.JVMArgs[0] != "-XX:+UseG1GC" {
		t.Errorf("JVMArgs = %v，期望沿用全局", inherited.JVMArgs)
	}
	if !inherited.VersionIsolation {
		t.Errorf("VersionIsolation 应为 true")
	}

	// 全部覆盖。
	override := InstanceSettings{
		JavaPath:         `C:\jdk8\bin\java.exe`,
		MaxMemoryMB:      4096,
		JVMArgs:          []string{"-Dfml.ignoreInvalidMinecraftCertificates=true"},
		GameArgs:         []string{"--fullscreen"},
		WindowWidth:      1280,
		WindowHeight:     720,
		VersionIsolation: false,
	}.Merge(global)
	if override.JavaPath != `C:\jdk8\bin\java.exe` || override.MaxMemoryMB != 4096 {
		t.Errorf("实例覆盖没生效: %+v", override)
	}
	if len(override.JVMArgs) != 1 || override.JVMArgs[0] != "-Dfml.ignoreInvalidMinecraftCertificates=true" {
		t.Errorf("JVMArgs 覆盖没生效: %v", override.JVMArgs)
	}
	if len(override.GameArgs) != 1 || override.GameArgs[0] != "--fullscreen" {
		t.Errorf("GameArgs 覆盖没生效: %v", override.GameArgs)
	}
	if override.WindowWidth != 1280 || override.WindowHeight != 720 {
		t.Errorf("窗口尺寸没带上: %+v", override)
	}
	if override.VersionIsolation {
		t.Errorf("VersionIsolation 应为 false")
	}

	// 显式清空参数：结果为空切片而不是沿用全局。
	cleared := InstanceSettings{JVMArgs: []string{}, VersionIsolation: true}.Merge(global)
	if cleared.JVMArgs == nil || len(cleared.JVMArgs) != 0 {
		t.Errorf("显式清空 JVMArgs 应得到空切片，实际 %#v", cleared.JVMArgs)
	}
}

// TestStoreConcurrentWrites 断言并发保存不同实例的设置不会互相覆盖（每次调用都会
// 新建 Store，因此串行化必须跨 Store 实例生效）。
func TestStoreConcurrentWrites(t *testing.T) {
	dataDir := t.TempDir()
	const n = 8

	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store := NewStore(dataDir)
			id := fmt.Sprintf("inst-%d", i)
			if err := store.Set(id, InstanceSettings{MaxMemoryMB: 1024 + i, VersionIsolation: true}); err != nil {
				t.Errorf("Set 失败: %v", err)
			}
		}(i)
	}
	wg.Wait()

	all, err := NewStore(dataDir).All()
	if err != nil {
		t.Fatalf("All 失败: %v", err)
	}
	if len(all) != n {
		t.Fatalf("并发保存后条目数 = %d，期望 %d", len(all), n)
	}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("inst-%d", i)
		if all[id].MaxMemoryMB != 1024+i {
			t.Errorf("%s 的内存 = %d，期望 %d", id, all[id].MaxMemoryMB, 1024+i)
		}
	}
}

// TestQuickPlayValidation 断言快速进入设置的校验与清空规则。
func TestQuickPlayValidation(t *testing.T) {
	valid := []InstanceSettings{
		{VersionIsolation: true, QuickPlayType: "singleplayer", QuickPlayTarget: "新的世界"},
		{VersionIsolation: true, QuickPlayType: "multiplayer", QuickPlayTarget: "play.example.com"},
		{VersionIsolation: true, QuickPlayType: "multiplayer", QuickPlayTarget: "play.example.com:25565"},
		{VersionIsolation: true, QuickPlayType: "multiplayer", QuickPlayTarget: "[::1]:25565"},
	}
	for _, s := range valid {
		got := s
		if err := got.Normalize(); err != nil {
			t.Errorf("%+v 应当合法，实际报错: %v", s, err)
		}
	}

	// 类型为空时目标一并清空。
	empty := InstanceSettings{VersionIsolation: true, QuickPlayTarget: "世界"}
	if err := empty.Normalize(); err != nil {
		t.Fatalf("清空类型应当合法: %v", err)
	}
	if empty.QuickPlayTarget != "" {
		t.Errorf("类型为空时应清空目标，实际 %q", empty.QuickPlayTarget)
	}

	invalid := []InstanceSettings{
		{VersionIsolation: true, QuickPlayType: "singleplayer"},
		{VersionIsolation: true, QuickPlayType: "singleplayer", QuickPlayTarget: "../逃逸"},
		{VersionIsolation: true, QuickPlayType: "multiplayer"},
		{VersionIsolation: true, QuickPlayType: "multiplayer", QuickPlayTarget: "host:99999"},
		{VersionIsolation: true, QuickPlayType: "multiplayer", QuickPlayTarget: "host:abc"},
		{VersionIsolation: true, QuickPlayType: "multiplayer", QuickPlayTarget: "有 空格"},
		{VersionIsolation: true, QuickPlayType: "realms", QuickPlayTarget: "x"},
	}
	for _, s := range invalid {
		got := s
		if err := got.Normalize(); err == nil {
			t.Errorf("%+v 应当报错", s)
		}
	}
}

// TestMergeCarriesQuickPlay 断言快速进入是实例独有设置，合并后原样带入。
func TestMergeCarriesQuickPlay(t *testing.T) {
	s := InstanceSettings{
		VersionIsolation: true,
		QuickPlayType:    "multiplayer",
		QuickPlayTarget:  "mc.example.com:25565",
	}
	got := s.Merge(Global{JavaPath: `C:\jdk17\bin\java.exe`, MaxMemoryMB: 2048})
	if got.QuickPlayType != "multiplayer" || got.QuickPlayTarget != "mc.example.com:25565" {
		t.Errorf("合并后快速进入设置丢失: %+v", got)
	}
	if got.MaxMemoryMB != 2048 || got.JavaPath == "" {
		t.Errorf("全局设置未被沿用: %+v", got)
	}
}

// TestStoreQuickPlayRoundTrip 断言快速进入设置能原样存取。
func TestStoreQuickPlayRoundTrip(t *testing.T) {
	store := NewStore(t.TempDir())
	want := InstanceSettings{
		VersionIsolation: true,
		QuickPlayType:    "singleplayer",
		QuickPlayTarget:  "新的世界",
	}
	if err := store.Set("1.20.1", want); err != nil {
		t.Fatalf("Set 失败: %v", err)
	}
	got, err := NewStore(store.dataDir).Get("1.20.1")
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if got.QuickPlayType != want.QuickPlayType || got.QuickPlayTarget != want.QuickPlayTarget {
		t.Errorf("快速进入设置未原样保存: %+v", got)
	}
}
