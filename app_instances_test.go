package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/config"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/instance"
)

// newInstanceTestApp 构造一个指向临时目录的 App（dataDir = root/.miyin，
// 默认游戏目录 = root/.minecraft）。
func newInstanceTestApp(t *testing.T, root string) *App {
	t.Helper()
	dataDir := filepath.Join(root, ".miyin")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatalf("创建数据目录失败: %v", err)
	}
	return &App{dataDir: dataDir, settings: config.Default(dataDir)}
}

// writeTestVersion 在 versions/<id>/ 下写入最小版本 JSON。
func writeTestVersion(t *testing.T, gameDir, id string) {
	t.Helper()
	dir := filepath.Join(gameDir, "versions", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建版本目录失败: %v", err)
	}
	body := `{"id":"` + id + `","type":"release"}`
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(body), 0o644); err != nil {
		t.Fatalf("写版本 JSON 失败: %v", err)
	}
}

// TestListInstancesSelectsFirstActualInstance 断言没有选中项时自动选中实际扫描到的
// 第一个实例，并写回配置（对齐 HMCL refreshSelectedInstance）。
func TestListInstancesSelectsFirstActualInstance(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	gameDir := filepath.Join(root, ".minecraft")
	writeTestVersion(t, gameDir, "1.20.1")
	instances, err := app.ListInstances()
	if err != nil {
		t.Fatalf("ListInstances 失败: %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("实例数量 = %d，期望 1", len(instances))
	}
	if got := app.GetSettings().SelectedInstance; got != "1.20.1" {
		t.Fatalf("SelectedInstance = %q，期望选中实际实例 1.20.1", got)
	}
	saved, err := config.Load(app.dataDir)
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	if saved.SelectedInstance != "1.20.1" {
		t.Fatalf("落盘的 SelectedInstance = %q，期望 1.20.1", saved.SelectedInstance)
	}
}

// TestListInstancesReplacesStaleSelection 断言配置里的旧选中项不存在时改选实际实例。
func TestListInstancesReplacesStaleSelection(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	gameDir := filepath.Join(root, ".minecraft")
	writeTestVersion(t, gameDir, "a")
	writeTestVersion(t, gameDir, "b")
	app.settings.SelectedInstance = "removed-version"
	instances, err := app.ListInstances()
	if err != nil {
		t.Fatalf("ListInstances 失败: %v", err)
	}
	if got := app.GetSettings().SelectedInstance; got != instances[0].ID {
		t.Fatalf("SelectedInstance = %q，期望第一个实际实例 %q", got, instances[0].ID)
	}
}

// TestListInstancesKeepsValidSelection 断言有效选中项保持不变。
func TestListInstancesKeepsValidSelection(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	gameDir := filepath.Join(root, ".minecraft")
	writeTestVersion(t, gameDir, "a")
	writeTestVersion(t, gameDir, "b")
	app.settings.SelectedInstance = "b"
	if _, err := app.ListInstances(); err != nil {
		t.Fatalf("ListInstances 失败: %v", err)
	}
	if got := app.GetSettings().SelectedInstance; got != "b" {
		t.Fatalf("SelectedInstance = %q，期望保持 b", got)
	}
}

// TestListInstancesClearsSelectionWhenEmpty 断言没有任何实例时清空配置里的选中项。
func TestListInstancesClearsSelectionWhenEmpty(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	app.settings.SelectedInstance = "stale"
	if _, err := app.ListInstances(); err != nil {
		t.Fatalf("ListInstances 失败: %v", err)
	}
	if got := app.GetSettings().SelectedInstance; got != "" {
		t.Fatalf("SelectedInstance = %q，期望清空", got)
	}
	saved, err := config.Load(app.dataDir)
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	if saved.SelectedInstance != "" {
		t.Fatalf("落盘的 SelectedInstance = %q，期望清空", saved.SelectedInstance)
	}
}

// TestEffectiveSettingsCarriesAutoMemory 断言实例设置的自动内存开关会进入合并后的
// 生效设置（prepareLaunch 从这里取出传给启动装配）。
func TestEffectiveSettingsCarriesAutoMemory(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	id := "1.20.1"
	writeTestVersion(t, filepath.Join(root, ".minecraft"), id)

	auto := true
	if err := app.SaveInstanceSettings(id, instance.InstanceSettings{
		VersionIsolation: true,
		AutoMemory:       &auto,
		MaxMemoryMB:      4096,
	}); err != nil {
		t.Fatalf("保存实例设置失败: %v", err)
	}

	eff, err := app.instanceManager().EffectiveSettings(id, instance.Global{MaxMemoryMB: 2048})
	if err != nil {
		t.Fatalf("EffectiveSettings 失败: %v", err)
	}
	if !eff.AutoMemory {
		t.Error("自动内存开启时生效设置里 AutoMemory 应为 true")
	}
	if eff.MaxMemoryMB != 4096 {
		t.Errorf("MaxMemoryMB = %d，期望实例的 4096", eff.MaxMemoryMB)
	}

	// 关闭自动内存后回到手动值。
	if err := app.SaveInstanceSettings(id, instance.InstanceSettings{
		VersionIsolation: true,
		MaxMemoryMB:      3072,
	}); err != nil {
		t.Fatalf("保存实例设置失败: %v", err)
	}
	eff, err = app.instanceManager().EffectiveSettings(id, instance.Global{MaxMemoryMB: 2048})
	if err != nil {
		t.Fatalf("EffectiveSettings 失败: %v", err)
	}
	if eff.AutoMemory {
		t.Error("没有开启自动内存时 AutoMemory 应为 false")
	}
	if eff.MaxMemoryMB != 3072 {
		t.Errorf("MaxMemoryMB = %d，期望 3072", eff.MaxMemoryMB)
	}
}

// TestLaunchGlobalSettingsMemoryPolicy 断言全局设置里的 auto_memory 会进入启动装配的
// 合并结果（prepareLaunch 用 launchGlobalSettings 构造合并输入）。
func TestLaunchGlobalSettingsMemoryPolicy(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	id := "1.20.1"
	writeTestVersion(t, filepath.Join(root, ".minecraft"), id)

	// 默认配置：auto_memory 开启，全局最大内存 2048 作为探测失败时的回退值。
	globals := launchGlobalSettings(app.settingsRaw())
	if !globals.AutoMemory || globals.MaxMemoryMB != 2048 {
		t.Fatalf("全局合并输入 = %+v，期望 AutoMemory=true、MaxMemoryMB=2048", globals)
	}
	eff, err := app.instanceManager().EffectiveSettings(id, globals)
	if err != nil {
		t.Fatalf("EffectiveSettings 失败: %v", err)
	}
	if !eff.AutoMemory || eff.MaxMemoryMB != 2048 {
		t.Errorf("默认实例合并结果 = %+v，期望 AutoMemory=true、MaxMemoryMB=2048", eff)
	}

	// 实例填了内存但没设 auto_memory：保持旧语义按手动使用实例值。
	if err := app.SaveInstanceSettings(id, instance.InstanceSettings{
		VersionIsolation: true,
		MaxMemoryMB:      3072,
	}); err != nil {
		t.Fatalf("保存实例设置失败: %v", err)
	}
	eff, err = app.instanceManager().EffectiveSettings(id, globals)
	if err != nil {
		t.Fatalf("EffectiveSettings 失败: %v", err)
	}
	if eff.AutoMemory || eff.MaxMemoryMB != 3072 {
		t.Errorf("实例手动合并结果 = %+v，期望 AutoMemory=false、MaxMemoryMB=3072", eff)
	}

	// 去掉实例的内存设置，全局关闭自动内存：按全局手动值。
	if err := app.SaveInstanceSettings(id, instance.InstanceSettings{VersionIsolation: true}); err != nil {
		t.Fatalf("保存实例设置失败: %v", err)
	}
	settings := app.settingsRaw()
	settings.AutoMemory = false
	settings.MaxMemoryMB = 6144
	eff, err = app.instanceManager().EffectiveSettings(id, launchGlobalSettings(settings))
	if err != nil {
		t.Fatalf("EffectiveSettings 失败: %v", err)
	}
	if eff.AutoMemory || eff.MaxMemoryMB != 6144 {
		t.Errorf("全局手动合并结果 = %+v，期望 AutoMemory=false、MaxMemoryMB=6144", eff)
	}

	// 实例显式开启自动内存：全局手动时仍自动，回退值取实例自己的内存。
	auto := true
	if err := app.SaveInstanceSettings(id, instance.InstanceSettings{
		VersionIsolation: true,
		AutoMemory:       &auto,
		MaxMemoryMB:      5120,
	}); err != nil {
		t.Fatalf("保存实例设置失败: %v", err)
	}
	eff, err = app.instanceManager().EffectiveSettings(id, launchGlobalSettings(settings))
	if err != nil {
		t.Fatalf("EffectiveSettings 失败: %v", err)
	}
	if !eff.AutoMemory || eff.MaxMemoryMB != 5120 {
		t.Errorf("实例自动合并结果 = %+v，期望 AutoMemory=true、MaxMemoryMB=5120", eff)
	}
}
