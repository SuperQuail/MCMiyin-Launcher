package instance

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
)

// TestDetailCarriesLoaderVersionAndOptiFine 断言实例详情里的 Instance 带上解析出的
// 主加载器版本号与 OptiFine 版本，同时 Loaders 列表按「主加载器 + OptiFine」给出。
func TestDetailCarriesLoaderVersionAndOptiFine(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.12.2", vanillaVersion("1.12.2"))
	e.writeVersion("1.12.2-forge-optifine", map[string]any{
		"id":           "1.12.2-forge-optifine",
		"inheritsFrom": "1.12.2",
		"libraries": []any{
			map[string]any{"name": "net.minecraftforge:forge:1.12.2-14.23.5.2860"},
			map[string]any{"name": "optifine:OptiFine:1.12.2_HD_U_G5"},
		},
	})

	detail, err := e.m.Detail("1.12.2-forge-optifine")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if detail.Instance.Loader != "forge" {
		t.Errorf("Instance.Loader = %q，期望 forge", detail.Instance.Loader)
	}
	if detail.Instance.LoaderVersion != "14.23.5.2860" {
		t.Errorf("Instance.LoaderVersion = %q，期望 14.23.5.2860", detail.Instance.LoaderVersion)
	}
	if detail.Instance.OptiFine != "HD_U_G5" {
		t.Errorf("Instance.OptiFine = %q，期望 HD_U_G5", detail.Instance.OptiFine)
	}
	if len(detail.Loaders) != 2 {
		t.Fatalf("组合实例应识别出 2 个加载器: %+v", detail.Loaders)
	}
	if detail.Loaders[0].Kind != "forge" || detail.Loaders[0].Version != "14.23.5.2860" {
		t.Errorf("主加载器解析不对: %+v", detail.Loaders[0])
	}
	if detail.Loaders[1].Kind != "optifine" || detail.Loaders[1].Version != "HD_U_G5" {
		t.Errorf("OptiFine 解析不对: %+v", detail.Loaders[1])
	}
}

// TestDetailCarriesModpackFlag 断言实例目录里有整合包标记时详情里的 Modpack 为 true。
func TestDetailCarriesModpackFlag(t *testing.T) {
	e := newTestEnv(t)
	writeFabric := func(id string) {
		e.writeVersion(id, fabricVersion(id, "1.20.1"))
	}
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	writeFabric("整合包实例")
	writeFabric("普通实例")
	e.writeFile(filepath.Join(e.gameDir, "versions", "整合包实例", game.ModpackMarkerFile), []byte(`{"name":"x"}`))

	pack, err := e.m.Detail("整合包实例")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if !pack.Instance.Modpack {
		t.Error("有标记文件的实例 Modpack 应为 true")
	}
	if pack.Instance.LoaderVersion != "0.15.11" {
		t.Errorf("Fabric 实例 LoaderVersion = %q，期望 0.15.11", pack.Instance.LoaderVersion)
	}

	plain, err := e.m.Detail("普通实例")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if plain.Instance.Modpack {
		t.Error("没有标记文件的实例 Modpack 应为 false")
	}
}

// TestDuplicateDropsModpackMarker 断言复制整合包实例时不复制标记文件（副本没有
// 整合包导入记录），原实例的标记保持不变。
func TestDuplicateDropsModpackMarker(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	e.writeVersion("整合包实例", fabricVersion("整合包实例", "1.20.1"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "整合包实例", game.ModpackMarkerFile), []byte(`{"name":"x"}`))

	if err := e.m.Duplicate("整合包实例", "副本实例"); err != nil {
		t.Fatalf("Duplicate 失败: %v", err)
	}

	original, err := e.m.Detail("整合包实例")
	if err != nil || !original.Instance.Modpack {
		t.Errorf("原实例应保持整合包标记: %+v（%v）", original.Instance, err)
	}
	copied, err := e.m.Detail("副本实例")
	if err != nil {
		t.Fatalf("Detail 副本失败: %v", err)
	}
	if copied.Instance.Modpack {
		t.Error("复制出的实例不应带整合包标记")
	}
	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "副本实例", game.ModpackMarkerFile)); err == nil {
		t.Error("副本目录里不应有整合包标记文件")
	}
}

// TestRenameKeepsModpackMarker 断言改名后整合包标记随实例目录保留。
func TestRenameKeepsModpackMarker(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	e.writeVersion("整合包实例", fabricVersion("整合包实例", "1.20.1"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "整合包实例", game.ModpackMarkerFile), []byte(`{"name":"x"}`))

	if err := e.m.Rename("整合包实例", "改名实例"); err != nil {
		t.Fatalf("Rename 失败: %v", err)
	}
	renamed, err := e.m.Detail("改名实例")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if !renamed.Instance.Modpack {
		t.Error("改名后应保留整合包标记")
	}
}

// TestDetailOldForgeVersionStripsSuffix 断言旧版 Forge 库坐标里的游戏版本后缀被去掉。
func TestDetailOldForgeVersionStripsSuffix(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.7.10", vanillaVersion("1.7.10"))
	e.writeVersion("1.7.10-forge", map[string]any{
		"id":           "1.7.10-forge",
		"inheritsFrom": "1.7.10",
		"libraries": []any{
			map[string]any{"name": "net.minecraftforge:forge:1.7.10-10.13.4.1614-1.7.10"},
		},
	})

	detail, err := e.m.Detail("1.7.10-forge")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if detail.Instance.LoaderVersion != "10.13.4.1614" {
		t.Errorf("Instance.LoaderVersion = %q，期望 10.13.4.1614", detail.Instance.LoaderVersion)
	}
	if len(detail.Loaders) != 1 || detail.Loaders[0].Version != "10.13.4.1614" {
		t.Errorf("Loaders = %+v，期望 Forge 版本 10.13.4.1614", detail.Loaders)
	}
}
