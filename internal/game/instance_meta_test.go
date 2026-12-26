package game

import (
	"os"
	"path/filepath"
	"testing"
)

// scanOne 在 versions/ 目录里扫描并返回指定 id 的实例。
func scanOne(t *testing.T, root, id string) Instance {
	t.Helper()
	instances, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan 出错: %v", err)
	}
	for _, inst := range instances {
		if inst.ID == id {
			return inst
		}
	}
	t.Fatalf("结果里找不到实例 %q（共 %d 个）", id, len(instances))
	return Instance{}
}

// TestScanLoaderVersionFromLibraries 断言加载器版本号从版本链的库坐标解析，
// 并去掉前面的游戏版本前缀。
func TestScanLoaderVersionFromLibraries(t *testing.T) {
	tests := []struct {
		name        string
		dirName     string
		parent      string
		parentJSON  string
		versionJSON string
		wantLoader  string
		wantVersion string
	}{
		{
			name:    "Forge 现代",
			dirName: "1.20.1-forge-47.2.0",
			parent:  "1.20.1",
			versionJSON: `{
				"id": "1.20.1-forge-47.2.0",
				"inheritsFrom": "1.20.1",
				"libraries": [{"name": "net.minecraftforge:forge:1.20.1-47.2.0:universal"}]
			}`,
			wantLoader:  "forge",
			wantVersion: "47.2.0",
		},
		{
			name:    "Forge 旧版带后缀",
			dirName: "1.7.10-forge",
			parent:  "1.7.10",
			versionJSON: `{
				"id": "1.7.10-forge",
				"inheritsFrom": "1.7.10",
				"libraries": [{"name": "net.minecraftforge:forge:1.7.10-10.13.4.1614-1.7.10"}]
			}`,
			wantLoader:  "forge",
			wantVersion: "10.13.4.1614",
		},
		{
			name:    "Forge 只有 fmlloader",
			dirName: "1.17.1-forge",
			parent:  "1.17.1",
			versionJSON: `{
				"id": "1.17.1-forge",
				"inheritsFrom": "1.17.1",
				"libraries": [{"name": "net.minecraftforge:fmlloader:37.1.1"}]
			}`,
			wantLoader:  "forge",
			wantVersion: "37.1.1",
		},
		{
			name:    "Forge 库在父版本上",
			dirName: "forge-patch",
			parent:  "1.20.1-forge-47.2.0",
			parentJSON: `{
				"id": "1.20.1-forge-47.2.0",
				"inheritsFrom": "1.20.1",
				"libraries": [{"name": "net.minecraftforge:forge:1.20.1-47.2.0"}]
			}`,
			versionJSON: `{"id": "forge-patch", "inheritsFrom": "1.20.1-forge-47.2.0"}`,
			wantLoader:  "forge",
			wantVersion: "47.2.0",
		},
		{
			name:    "NeoForge",
			dirName: "neoforge-21.1.72",
			parent:  "1.21.1",
			versionJSON: `{
				"id": "neoforge-21.1.72",
				"inheritsFrom": "1.21.1",
				"libraries": [{"name": "net.neoforged:neoforge:21.1.72:universal"}]
			}`,
			wantLoader:  "neoforge",
			wantVersion: "21.1.72",
		},
		{
			name:    "NeoForge 1.20.1 旧坐标",
			dirName: "1.20.1-neoforge-47.1.106",
			parent:  "1.20.1",
			versionJSON: `{
				"id": "1.20.1-neoforge-47.1.106",
				"inheritsFrom": "1.20.1",
				"libraries": [{"name": "net.neoforged:forge:1.20.1-47.1.106"}]
			}`,
			wantLoader:  "neoforge",
			wantVersion: "47.1.106",
		},
		{
			name:    "Fabric",
			dirName: "1.20.1-fabric",
			parent:  "1.20.1",
			versionJSON: `{
				"id": "1.20.1-fabric",
				"inheritsFrom": "1.20.1",
				"libraries": [{"name": "net.fabricmc:fabric-loader:0.16.10"}]
			}`,
			wantLoader:  "fabric",
			wantVersion: "0.16.10",
		},
		{
			name:    "Quilt",
			dirName: "quilt-loader-0.20.0-1.19.4",
			parent:  "1.19.4",
			versionJSON: `{
				"id": "quilt-loader-0.20.0-1.19.4",
				"inheritsFrom": "1.19.4",
				"libraries": [{"name": "org.quiltmc:quilt-loader:0.20.0"}]
			}`,
			wantLoader:  "quilt",
			wantVersion: "0.20.0",
		},
		{
			name:    "LegacyFabric",
			dirName: "1.8.9-legacyfabric",
			parent:  "1.8.9",
			versionJSON: `{
				"id": "1.8.9-legacyfabric",
				"inheritsFrom": "1.8.9",
				"libraries": [
					{"name": "net.fabricmc:fabric-loader:0.16.9", "url": "https://maven.legacyfabric.net/"}
				]
			}`,
			wantLoader:  "legacyfabric",
			wantVersion: "0.16.9",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := newVersionsDir(t)
			if tc.parent != "" {
				parentJSON := tc.parentJSON
				if parentJSON == "" {
					parentJSON = `{"id": "` + tc.parent + `"}`
				}
				writeInstanceJSON(t, root, tc.parent, "", parentJSON)
			}
			writeInstanceJSON(t, root, tc.dirName, "", tc.versionJSON)

			inst := scanOne(t, root, tc.dirName)
			if inst.Loader != tc.wantLoader {
				t.Errorf("Loader = %q，期望 %q", inst.Loader, tc.wantLoader)
			}
			if inst.LoaderVersion != tc.wantVersion {
				t.Errorf("LoaderVersion = %q，期望 %q", inst.LoaderVersion, tc.wantVersion)
			}
		})
	}
}

// TestScanLoaderVersionFromID 断言库坐标解析不出时退回版本 id 里的常见命名
// （端到端：这些加载器本身也能从 id 识别出来）。
func TestScanLoaderVersionFromID(t *testing.T) {
	tests := []struct {
		id          string
		versionJSON string
		wantLoader  string
		wantVersion string
	}{
		{
			id:          "1.20.1-forge-47.2.0",
			versionJSON: `{"id": "1.20.1-forge-47.2.0", "inheritsFrom": "1.20.1"}`,
			wantLoader:  "forge",
			wantVersion: "47.2.0",
		},
		{
			id:          "1.20.4-neoforge-20.4.237",
			versionJSON: `{"id": "1.20.4-neoforge-20.4.237", "inheritsFrom": "1.20.4"}`,
			wantLoader:  "neoforge",
			wantVersion: "20.4.237",
		},
		{
			id:          "1.12.2-OptiFine_HD_U_G5",
			versionJSON: `{"id": "1.12.2-OptiFine_HD_U_G5", "inheritsFrom": "1.12.2"}`,
			wantLoader:  "optifine",
			wantVersion: "HD_U_G5",
		},
		{
			id:          "1.12.2-optifine",
			versionJSON: `{"id": "1.12.2-optifine", "inheritsFrom": "1.12.2"}`,
			wantLoader:  "optifine",
			wantVersion: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			root := newVersionsDir(t)
			writeInstanceJSON(t, root, "base", "", `{"id": "base"}`)
			writeInstanceJSON(t, root, tc.id, "", tc.versionJSON)

			inst := scanOne(t, root, tc.id)
			if inst.Loader != tc.wantLoader {
				t.Errorf("Loader = %q，期望 %q", inst.Loader, tc.wantLoader)
			}
			if inst.LoaderVersion != tc.wantVersion {
				t.Errorf("LoaderVersion = %q，期望 %q", inst.LoaderVersion, tc.wantVersion)
			}
		})
	}
}

// TestDetectLoaderVersionIDFallback 直接验证各加载器的版本 id 回退规则
// （Fabric / Quilt 的加载器判定依赖库坐标，这里直接喂版本链测版本号解析）。
func TestDetectLoaderVersionIDFallback(t *testing.T) {
	tests := []struct {
		name   string
		loader string
		id     string
		parent string
		want   string
	}{
		{name: "Fabric 带游戏版本后缀", loader: loaderFabric, id: "fabric-loader-0.15.11-1.20.1", parent: "1.20.1", want: "0.15.11"},
		{name: "Fabric 用户命名", loader: loaderFabric, id: "1.20.1-fabric", parent: "1.20.1", want: ""},
		{name: "Quilt", loader: loaderQuilt, id: "quilt-loader-0.20.0-1.19.4", parent: "1.19.4", want: "0.20.0"},
		{name: "Forge 不误判 neoforge", loader: loaderForge, id: "1.20.4-neoforge-20.4.237", parent: "1.20.4", want: ""},
		{name: "Forge", loader: loaderForge, id: "1.20.1-forge-47.2.0", parent: "1.20.1", want: "47.2.0"},
		{name: "Cleanroom", loader: loaderCleanroom, id: "1.12.2-cleanroom-0.2.5", parent: "1.12.2", want: "0.2.5"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			chain := []versionFile{{ID: tc.id, InheritsFrom: tc.parent}, {ID: tc.parent}}
			if got := detectLoaderVersion(tc.loader, chain, tc.parent); got != tc.want {
				t.Errorf("detectLoaderVersion = %q，期望 %q", got, tc.want)
			}
		})
	}
}

// TestScanOptiFineField 断言 OptiFine 版本独立解析：只装 OptiFine 与
// Forge + OptiFine 组合都能取到版本，且不覆盖主加载器与它的版本号。
func TestScanOptiFineField(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "1.12.2", "", `{"id": "1.12.2"}`)
	writeInstanceJSON(t, root, "1.12.2-optifine", "", `{
		"id": "1.12.2-optifine",
		"inheritsFrom": "1.12.2",
		"libraries": [{"name": "optifine:OptiFine:1.12.2_HD_U_G5"}]
	}`)
	writeInstanceJSON(t, root, "1.12.2-forge-optifine", "", `{
		"id": "1.12.2-forge-optifine",
		"inheritsFrom": "1.12.2",
		"libraries": [
			{"name": "net.minecraftforge:forge:1.12.2-14.23.5.2860"},
			{"name": "optifine:OptiFine:1.12.2_HD_U_G5"},
			{"name": "optifine:launchwrapper-of:2.3"}
		]
	}`)

	only := scanOne(t, root, "1.12.2-optifine")
	if only.Loader != "optifine" || only.LoaderVersion != "HD_U_G5" || only.OptiFine != "" {
		t.Errorf("只装 OptiFine 的实例 = %+v", only)
	}

	combo := scanOne(t, root, "1.12.2-forge-optifine")
	if combo.Loader != "forge" {
		t.Errorf("组合实例 Loader = %q，期望 forge", combo.Loader)
	}
	if combo.LoaderVersion != "14.23.5.2860" {
		t.Errorf("组合实例 LoaderVersion = %q，期望 14.23.5.2860", combo.LoaderVersion)
	}
	if combo.OptiFine != "HD_U_G5" {
		t.Errorf("组合实例 OptiFine = %q，期望 HD_U_G5", combo.OptiFine)
	}
}

// TestScanVanillaHasNoLoaderVersion 断言原版实例没有加载器版本号与 OptiFine 版本。
func TestScanVanillaHasNoLoaderVersion(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "1.20.1", "", `{
		"id": "1.20.1",
		"libraries": [{"name": "net.minecraft:client:1.20.1"}]
	}`)
	inst := scanOne(t, root, "1.20.1")
	if inst.Loader != "vanilla" || inst.LoaderVersion != "" || inst.OptiFine != "" {
		t.Errorf("原版实例 = %+v", inst)
	}
}

// TestScanModpackMarker 断言实例目录里的 .miyin-modpack.json 决定 Modpack 字段。
func TestScanModpackMarker(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "1.20.1-fabric", "", `{
		"id": "1.20.1-fabric",
		"inheritsFrom": "1.20.1",
		"libraries": [{"name": "net.fabricmc:fabric-loader:0.16.10"}]
	}`)
	writeInstanceJSON(t, root, "1.20.1", "", `{"id": "1.20.1"}`)
	writeInstanceFile(t, root, "1.20.1-fabric", ModpackMarkerFile, `{"name":"示例整合包","version":"1.0"}`)

	inst := scanOne(t, root, "1.20.1-fabric")
	if !inst.Modpack {
		t.Errorf("有标记文件的实例 Modpack 应为 true: %+v", inst)
	}
	plain := scanOne(t, root, "1.20.1")
	if plain.Modpack {
		t.Errorf("没有标记文件的实例 Modpack 应为 false: %+v", plain)
	}
}

// TestScanDotFilesIgnoredAsVersionJSON 断言以点开头的文件（含整合包标记）不会被当成
// 版本 JSON，目录里只有唯一一个非目录名 json 时仍能识别实例。
func TestScanDotFilesIgnoredAsVersionJSON(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "renamed", "weird.json", `{"id": "1.19.4-quilt-0.20.0", "inheritsFrom": "1.19.4"}`)
	writeInstanceJSON(t, root, "1.19.4", "", `{"id": "1.19.4"}`)
	writeInstanceFile(t, root, "renamed", ModpackMarkerFile, `{"name":"整合包"}`)
	writeInstanceFile(t, root, "renamed", ".other.json", `{}`)

	inst := scanOne(t, root, "renamed")
	if inst.Name != "1.19.4-quilt-0.20.0" {
		t.Errorf("Name = %q，期望取到唯一的版本 JSON", inst.Name)
	}
	if !inst.Modpack {
		t.Error("标记文件应让 Modpack 为 true")
	}
}

// TestScanDotMarkerDirectoryOnly 断言只有标记文件、没有版本 JSON 的目录不算实例。
func TestScanDotMarkerDirectoryOnly(t *testing.T) {
	root := newVersionsDir(t)
	dir := filepath.Join(root, "only-marker")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	writeInstanceFile(t, root, "only-marker", ModpackMarkerFile, `{"name":"x"}`)
	if got, err := Scan(root); err != nil || len(got) != 0 {
		t.Fatalf("只有标记文件的目录不应算实例: %+v（%v）", got, err)
	}
}
