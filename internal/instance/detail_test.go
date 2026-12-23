package instance

import (
	"path/filepath"
	"testing"
)

func TestDetailFabricInstance(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	e.writeVersion("fabric-loader-0.15.11-1.20.1", fabricVersion("fabric-loader-0.15.11-1.20.1", "1.20.1"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "fabric-loader-0.15.11-1.20.1", "mods", "a.jar"), []byte("mod"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "fabric-loader-0.15.11-1.20.1", "mods", "b.jar"), []byte("mod"))

	detail, err := e.m.Detail("fabric-loader-0.15.11-1.20.1")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if detail.Instance.ID != "fabric-loader-0.15.11-1.20.1" {
		t.Errorf("Instance.ID = %q", detail.Instance.ID)
	}
	if detail.Instance.Version != "1.20.1" {
		t.Errorf("Instance.Version = %q，期望 1.20.1", detail.Instance.Version)
	}
	if detail.Instance.Loader != "fabric" {
		t.Errorf("Instance.Loader = %q，期望 fabric", detail.Instance.Loader)
	}
	if detail.JavaMajor != 17 || detail.JavaRequirementMajor != 17 {
		t.Errorf("Java 主版本 = %d / %d，期望 17 / 17", detail.JavaMajor, detail.JavaRequirementMajor)
	}
	if len(detail.Loaders) != 1 {
		t.Fatalf("加载器 = %+v，期望 1 条", detail.Loaders)
	}
	loader := detail.Loaders[0]
	if loader.Kind != "fabric" || loader.Version != "0.15.11" || loader.ID != "fabric-loader-0.15.11-1.20.1" {
		t.Errorf("加载器解析不对: %+v", loader)
	}
	if detail.ContentCounts[KindMods] != 2 {
		t.Errorf("模组数量 = %d，期望 2", detail.ContentCounts[KindMods])
	}
	if detail.SizeBytes <= 0 {
		t.Errorf("SizeBytes = %d，期望大于 0", detail.SizeBytes)
	}
	if !detail.Settings.VersionIsolation {
		t.Errorf("默认设置应开启版本隔离")
	}
}

func TestDetailForgeInstance(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	forge := map[string]any{
		"id":           "1.20.1-forge-47.2.0",
		"inheritsFrom": "1.20.1",
		"mainClass":    "cpw.mods.bootstraplauncher.BootstrapLauncher",
		"libraries": []any{
			map[string]any{"name": "net.minecraftforge:forge:1.20.1-47.2.0:universal", "url": "https://maven.minecraftforge.net/"},
			map[string]any{"name": "net.minecraftforge:fmlloader:1.20.1-47.2.0", "url": "https://maven.minecraftforge.net/"},
		},
	}
	e.writeVersion("1.20.1-forge-47.2.0", forge)

	detail, err := e.m.Detail("1.20.1-forge-47.2.0")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if len(detail.Loaders) != 1 {
		t.Fatalf("加载器 = %+v，期望 1 条", detail.Loaders)
	}
	loader := detail.Loaders[0]
	if loader.Kind != "forge" || loader.Version != "47.2.0" {
		t.Errorf("Forge 加载器解析不对: %+v", loader)
	}
}

func TestDetailNeoForgeInstance(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.21.1", vanillaVersion("1.21.1"))
	e.writeVersion("neoforge-21.1.72", map[string]any{
		"id":           "neoforge-21.1.72",
		"inheritsFrom": "1.21.1",
		"mainClass":    "cpw.mods.bootstraplauncher.BootstrapLauncher",
		"libraries": []any{
			map[string]any{"name": "net.neoforged:neoforge:21.1.72:universal", "url": "https://maven.neoforged.net/releases/"},
		},
	})

	detail, err := e.m.Detail("neoforge-21.1.72")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if len(detail.Loaders) != 1 || detail.Loaders[0].Kind != "neoforge" || detail.Loaders[0].Version != "21.1.72" {
		t.Errorf("NeoForge 加载器解析不对: %+v", detail.Loaders)
	}
	if detail.JavaRequirementMajor != 21 {
		t.Errorf("1.21.1 应要求 Java 21，实际 %d", detail.JavaRequirementMajor)
	}
}

func TestDetailVanillaHasNoLoaders(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))

	detail, err := e.m.Detail("1.20.1")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if len(detail.Loaders) != 0 {
		t.Errorf("原版实例不该识别出加载器: %+v", detail.Loaders)
	}
	if detail.Instance.Loader != "vanilla" {
		t.Errorf("Instance.Loader = %q", detail.Instance.Loader)
	}
	if _, err := e.m.Detail("missing"); err == nil {
		t.Errorf("实例不存在时应报错")
	}
}

// TestDetailTwoLoadersInChain 断言继承链上有两个加载器时都能识别出来（子在前）。
func TestDetailTwoLoadersInChain(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	e.writeVersion("fabric-loader-0.15.11-1.20.1", fabricVersion("fabric-loader-0.15.11-1.20.1", "1.20.1"))
	e.writeVersion("1.20.1-OptiFine_HD_U_I6", map[string]any{
		"id":           "1.20.1-OptiFine_HD_U_I6",
		"inheritsFrom": "fabric-loader-0.15.11-1.20.1",
		"libraries": []any{
			map[string]any{"name": "optifine:OptiFine:1.20.1_HD_U_I6"},
		},
	})

	detail, err := e.m.Detail("1.20.1-OptiFine_HD_U_I6")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if len(detail.Loaders) != 2 {
		t.Fatalf("加载器 = %+v，期望 2 条", detail.Loaders)
	}
	if detail.Loaders[0].Kind != "optifine" || detail.Loaders[1].Kind != "fabric" {
		t.Errorf("加载器顺序或类型不对: %+v", detail.Loaders)
	}
}
