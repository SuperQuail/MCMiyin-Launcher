package game

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// resolvedDoc 把重建结果解成 map 便于断言。
func resolvedDoc(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("解析重建结果失败: %v（原文 %s）", err, data)
	}
	return doc
}

// libraryNames 取 libraries 数组里每项的 name（按顺序）。
func libraryNames(t *testing.T, doc map[string]any) []string {
	t.Helper()
	raw, ok := doc["libraries"].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := entry["name"].(string); ok {
			out = append(out, name)
		}
	}
	return out
}

// argumentStrings 取 arguments.game 里的字符串项（对象项跳过）。
func argumentStrings(t *testing.T, doc map[string]any) []string {
	t.Helper()
	args, ok := doc["arguments"].(map[string]any)
	if !ok {
		return nil
	}
	game, ok := args["game"].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(game))
	for _, item := range game {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// TestResolveVersionPatchesUnchangedWithoutPatches 断言没有 patches 的版本 JSON 原样返回。
func TestResolveVersionPatchesUnchangedWithoutPatches(t *testing.T) {
	data := []byte(`{"id":"1.20.1","mainClass":"net.minecraft.client.main.Main"}`)
	resolved, gameVersion, err := ResolveVersionPatches(data)
	if err != nil {
		t.Fatalf("ResolveVersionPatches 失败: %v", err)
	}
	if gameVersion != "" {
		t.Errorf("gameVersion = %q，期望空", gameVersion)
	}
	if string(resolved) != string(data) {
		t.Errorf("没有 patches 时应原样返回: %s", resolved)
	}

	// 空 patches 数组同样原样返回。
	empty := []byte(`{"id":"1.20.1","patches":[]}`)
	resolved, _, err = ResolveVersionPatches(empty)
	if err != nil {
		t.Fatalf("ResolveVersionPatches 失败: %v", err)
	}
	if string(resolved) != string(empty) {
		t.Errorf("patches 为空时应原样返回: %s", resolved)
	}
}

// TestResolveVersionPatchesRootManifest 断言 HMCL 3.17 风格的根清单（root + patches）
// 按 priority 合并：基础游戏 patch 与加载器 patch 的库、参数、主类、javaVersion 都合并到顶层，
// 加载器的库排在游戏库之前，jar 默认成实例 id，patches 数组不再保留。
func TestResolveVersionPatchesRootManifest(t *testing.T) {
	data := []byte(`{
		"id": "1.20.1-fabric",
		"root": true,
		"libraries": [{"name": "should.be.dropped:dropped:1.0"}],
		"patches": [
			{
				"id": "fabric",
				"version": "0.16.10",
				"priority": 30000,
				"mainClass": "net.fabricmc.loader.impl.launch.knot.KnotClient",
				"libraries": [{"name": "net.fabricmc:fabric-loader:0.16.10"}],
				"arguments": {"game": ["--fabricArg"], "jvm": ["-DFabric=1"]}
			},
			{
				"id": "game",
				"version": "1.20.1",
				"priority": 0,
				"mainClass": "net.minecraft.client.main.Main",
				"minecraftArguments": "--username ${auth_player_name}",
				"javaVersion": {"majorVersion": 17, "component": "java-runtime-gamma"},
				"assetIndex": {"id": "5"},
				"assets": "5",
				"libraries": [{"name": "org.lwjgl:lwjgl:3.3.3"}, {"name": "com.mojang:brigadier:1.1.8"}],
				"arguments": {"game": ["--username", "${auth_player_name}"], "jvm": ["-Djava.library.path=${natives_directory}"]}
			}
		]
	}`)

	resolved, gameVersion, err := ResolveVersionPatches(data)
	if err != nil {
		t.Fatalf("ResolveVersionPatches 失败: %v", err)
	}
	if gameVersion != "1.20.1" {
		t.Errorf("gameVersion = %q，期望 1.20.1", gameVersion)
	}
	doc := resolvedDoc(t, resolved)

	if _, ok := doc["patches"]; ok {
		t.Error("重建结果不应保留 patches 数组")
	}
	if got := doc["id"]; got != "1.20.1-fabric" {
		t.Errorf("id = %v，期望实例 id", got)
	}
	if got := doc["jar"]; got != "1.20.1-fabric" {
		t.Errorf("jar = %v，期望默认成实例 id", got)
	}
	if got := doc["mainClass"]; got != "net.fabricmc.loader.impl.launch.knot.KnotClient" {
		t.Errorf("mainClass = %v，期望加载器的（priority 高的 patch 覆盖）", got)
	}
	if got := doc["minecraftArguments"]; got != "--username ${auth_player_name}" {
		t.Errorf("minecraftArguments = %v，应保留基础游戏 patch 的值", got)
	}
	if got := doc["assets"]; got != "5" {
		t.Errorf("assets = %v，期望 5", got)
	}
	javaVersion, ok := doc["javaVersion"].(map[string]any)
	if !ok || javaVersion["majorVersion"] != float64(17) {
		t.Errorf("javaVersion = %v，期望 majorVersion 17", doc["javaVersion"])
	}
	if idx, ok := doc["assetIndex"].(map[string]any); !ok || idx["id"] != "5" {
		t.Errorf("assetIndex = %v，期望 id 5", doc["assetIndex"])
	}

	// 库：加载器（priority 高）的库排在游戏库之前，根清单自己的顶层库被丢弃。
	libs := libraryNames(t, doc)
	want := []string{"net.fabricmc:fabric-loader:0.16.10", "org.lwjgl:lwjgl:3.3.3", "com.mojang:brigadier:1.1.8"}
	if len(libs) != len(want) {
		t.Fatalf("libraries = %v，期望 %v", libs, want)
	}
	for i := range want {
		if libs[i] != want[i] {
			t.Errorf("libraries[%d] = %q，期望 %q（全部：%v）", i, libs[i], want[i], libs)
		}
	}

	// 参数：基础游戏 patch 在前、加载器 patch 在后。
	gameArgs := argumentStrings(t, doc)
	wantArgs := []string{"--username", "${auth_player_name}", "--fabricArg"}
	if len(gameArgs) != len(wantArgs) {
		t.Fatalf("arguments.game = %v，期望 %v", gameArgs, wantArgs)
	}
	for i := range wantArgs {
		if gameArgs[i] != wantArgs[i] {
			t.Errorf("arguments.game[%d] = %q，期望 %q", i, gameArgs[i], wantArgs[i])
		}
	}
	args, _ := doc["arguments"].(map[string]any)
	jvm, _ := args["jvm"].([]any)
	if len(jvm) != 2 || jvm[0] != "-Djava.library.path=${natives_directory}" || jvm[1] != "-DFabric=1" {
		t.Errorf("arguments.jvm = %v，期望游戏在前、加载器在后", jvm)
	}
}

// TestResolveVersionPatchesSortsByPriority 断言 patches 按 priority 升序合并（输入顺序无关），
// 相同 priority 保持原有顺序。
func TestResolveVersionPatchesSortsByPriority(t *testing.T) {
	data := []byte(`{
		"id": "1.20.1-forge-optifine",
		"root": true,
		"patches": [
			{"id": "optifine", "priority": 40000, "mainClass": "optifine.Main", "libraries": [{"name": "optifine:OptiFine:1.20.1_HD_U_I6"}]},
			{"id": "game", "priority": 0, "mainClass": "net.minecraft.client.main.Main", "libraries": [{"name": "com.mojang:brigadier:1.1.8"}]},
			{"id": "forge", "priority": 30000, "mainClass": "cpw.mods.bootstraplauncher.BootstrapLauncher", "libraries": [{"name": "net.minecraftforge:forge:1.20.1-47.2.0"}]},
			{"id": "extra", "priority": 30000, "libraries": [{"name": "extra:lib:1.0"}]}
		]
	}`)
	resolved, _, err := ResolveVersionPatches(data)
	if err != nil {
		t.Fatalf("ResolveVersionPatches 失败: %v", err)
	}
	doc := resolvedDoc(t, resolved)
	// 高 priority 的库排在前面：每个 patch 的库都插在已有库之前，因此最终顺序是
	// priority 从高到低；priority 相同的两个 patch 里，输入顺序靠后的排在更前面
	// （与 HMCL 的 Lang.merge(patch.libraries, this.libraries) 一致）。
	want := []string{
		"optifine:OptiFine:1.20.1_HD_U_I6",
		"extra:lib:1.0",
		"net.minecraftforge:forge:1.20.1-47.2.0",
		"com.mojang:brigadier:1.1.8",
	}
	libs := libraryNames(t, doc)
	if strings.Join(libs, "|") != strings.Join(want, "|") {
		t.Errorf("libraries = %v，期望 %v", libs, want)
	}
	if doc["mainClass"] != "optifine.Main" {
		t.Errorf("mainClass = %v，期望 priority 最高的 optifine.Main", doc["mainClass"])
	}
}

// TestResolveVersionPatchesKeepsTopLevelFieldsWhenNotRoot 断言非根清单（没有 root=true）
// 保留顶层字段，patch 只覆盖它写了的字段。
func TestResolveVersionPatchesKeepsTopLevelFieldsWhenNotRoot(t *testing.T) {
	data := []byte(`{
		"id": "1.20.1-custom",
		"mainClass": "top.level.Main",
		"libraries": [{"name": "top:lib:1.0"}],
		"patches": [
			{"id": "loader", "priority": 30000, "libraries": [{"name": "loader:lib:2.0"}]}
		]
	}`)
	resolved, _, err := ResolveVersionPatches(data)
	if err != nil {
		t.Fatalf("ResolveVersionPatches 失败: %v", err)
	}
	doc := resolvedDoc(t, resolved)
	if doc["mainClass"] != "top.level.Main" {
		t.Errorf("mainClass = %v，patch 没写时应保留顶层值", doc["mainClass"])
	}
	libs := libraryNames(t, doc)
	if len(libs) != 2 || libs[0] != "loader:lib:2.0" || libs[1] != "top:lib:1.0" {
		t.Errorf("libraries = %v，期望 patch 的库在前、顶层库在后", libs)
	}
}

// TestResolveVersionPatchesInheritsFromKeepsJar 断言带 inheritsFrom 的清单不会把 jar 默认成 id，
// 并把 minimumLauncherVersion 取较大值。
func TestResolveVersionPatchesInheritsFromKeepsJar(t *testing.T) {
	data := []byte(`{
		"id": "1.20.1-fabric",
		"inheritsFrom": "1.20.1",
		"minimumLauncherVersion": 14,
		"patches": [
			{"id": "game", "version": "1.20.1", "minimumLauncherVersion": 21, "libraries": [{"name": "com.mojang:brigadier:1.1.8"}]}
		]
	}`)
	resolved, gameVersion, err := ResolveVersionPatches(data)
	if err != nil {
		t.Fatalf("ResolveVersionPatches 失败: %v", err)
	}
	if gameVersion != "1.20.1" {
		t.Errorf("gameVersion = %q，期望 1.20.1", gameVersion)
	}
	doc := resolvedDoc(t, resolved)
	if _, ok := doc["jar"]; ok {
		t.Errorf("带 inheritsFrom 的清单不应补 jar 字段: %v", doc["jar"])
	}
	if got := doc["minimumLauncherVersion"]; got != float64(21) {
		t.Errorf("minimumLauncherVersion = %v，期望取较大值 21", got)
	}
	if got := doc["inheritsFrom"]; got != "1.20.1" {
		t.Errorf("inheritsFrom = %v，应保留", got)
	}
}

// TestResolveVersionPatchesNullFieldsIgnored 断言 patch 里的 null 字段不覆盖已有值。
func TestResolveVersionPatchesNullFieldsIgnored(t *testing.T) {
	data := []byte(`{
		"id": "1.20.1",
		"mainClass": "top.level.Main",
		"patches": [
			{"id": "game", "mainClass": null, "libraries": null, "arguments": null}
		]
	}`)
	resolved, _, err := ResolveVersionPatches(data)
	if err != nil {
		t.Fatalf("ResolveVersionPatches 失败: %v", err)
	}
	doc := resolvedDoc(t, resolved)
	if doc["mainClass"] != "top.level.Main" {
		t.Errorf("mainClass = %v，null 不应覆盖已有值", doc["mainClass"])
	}
}

// TestResolveVersionPatchesRejectsBrokenJSON 断言非法 JSON 返回错误。
func TestResolveVersionPatchesRejectsBrokenJSON(t *testing.T) {
	if _, _, err := ResolveVersionPatches([]byte("{not json")); err == nil {
		t.Fatal("非法 JSON 应返回错误")
	}
}

// TestScanPatchesManifest 断言 HMCL 3.17 风格的 patches 清单能被实例扫描识别：
// 游戏版本取自 game patch，加载器与版本号取自重建后的库坐标。
func TestScanPatchesManifest(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "1.20.1-fabric")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	manifest := `{
		"id": "1.20.1-fabric",
		"root": true,
		"patches": [
			{
				"id": "game",
				"version": "1.20.1",
				"priority": 0,
				"mainClass": "net.minecraft.client.main.Main",
				"javaVersion": {"majorVersion": 17},
				"libraries": [{"name": "com.mojang:brigadier:1.1.8"}]
			},
			{
				"id": "fabric",
				"version": "0.16.10",
				"priority": 30000,
				"mainClass": "net.fabricmc.loader.impl.launch.knot.KnotClient",
				"libraries": [{"name": "net.fabricmc:fabric-loader:0.16.10"}]
			}
		]
	}`
	if err := os.WriteFile(filepath.Join(dir, "1.20.1-fabric.json"), []byte(manifest), 0o644); err != nil {
		t.Fatalf("写版本 JSON 失败: %v", err)
	}

	inst := scanOne(t, root, "1.20.1-fabric")
	if inst.Version != "1.20.1" {
		t.Errorf("Version = %q，期望取自 game patch 的 1.20.1", inst.Version)
	}
	if inst.Loader != loaderFabric {
		t.Errorf("Loader = %q，期望 fabric", inst.Loader)
	}
	if inst.LoaderVersion != "0.16.10" {
		t.Errorf("LoaderVersion = %q，期望 0.16.10", inst.LoaderVersion)
	}
	if inst.JavaMajor != 17 {
		t.Errorf("JavaMajor = %d，期望 17", inst.JavaMajor)
	}
	if inst.Name != "1.20.1-fabric" {
		t.Errorf("Name = %q，期望实例 id", inst.Name)
	}
}

// TestScanPatchesManifestForgeOptiFine 断言 patches 清单里的 Forge + OptiFine 组合也能识别：
// 主加载器是 forge，OptiFine 版本单独给出。
func TestScanPatchesManifestForgeOptiFine(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "1.20.1-forge-optifine")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	manifest := `{
		"id": "1.20.1-forge-optifine",
		"root": true,
		"patches": [
			{"id": "game", "version": "1.20.1", "priority": 0, "libraries": [{"name": "com.mojang:brigadier:1.1.8"}]},
			{"id": "forge", "version": "47.2.0", "priority": 30000, "libraries": [{"name": "net.minecraftforge:forge:1.20.1-47.2.0"}]},
			{"id": "optifine", "version": "HD_U_I6", "priority": 40000, "libraries": [{"name": "optifine:OptiFine:1.20.1_HD_U_I6"}]}
		]
	}`
	if err := os.WriteFile(filepath.Join(dir, "1.20.1-forge-optifine.json"), []byte(manifest), 0o644); err != nil {
		t.Fatalf("写版本 JSON 失败: %v", err)
	}

	inst := scanOne(t, root, "1.20.1-forge-optifine")
	if inst.Version != "1.20.1" {
		t.Errorf("Version = %q，期望 1.20.1", inst.Version)
	}
	if inst.Loader != loaderForge {
		t.Errorf("Loader = %q，期望 forge", inst.Loader)
	}
	if inst.LoaderVersion != "47.2.0" {
		t.Errorf("LoaderVersion = %q，期望 47.2.0", inst.LoaderVersion)
	}
	if inst.OptiFine != "HD_U_I6" {
		t.Errorf("OptiFine = %q，期望 HD_U_I6", inst.OptiFine)
	}
}

// TestScanPatchesManifestChildOfStandardVersion 断言「标准版本 JSON（带 inheritsFrom）+
// patches」组合：父版本是普通版本 JSON，子版本用 patches 追加加载器。
func TestScanPatchesManifestChildOfStandardVersion(t *testing.T) {
	root := t.TempDir()
	parentDir := filepath.Join(root, "1.12.2")
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	parent := `{"id":"1.12.2","mainClass":"net.minecraft.client.main.Main","javaVersion":{"majorVersion":8}}`
	if err := os.WriteFile(filepath.Join(parentDir, "1.12.2.json"), []byte(parent), 0o644); err != nil {
		t.Fatalf("写父版本 JSON 失败: %v", err)
	}
	childDir := filepath.Join(root, "1.12.2-cleanroom")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	child := `{
		"id": "1.12.2-cleanroom",
		"inheritsFrom": "1.12.2",
		"patches": [
			{"id": "cleanroom", "version": "0.2.5", "priority": 30000, "libraries": [{"name": "com.cleanroommc:cleanroom:0.2.5"}]}
		]
	}`
	if err := os.WriteFile(filepath.Join(childDir, "1.12.2-cleanroom.json"), []byte(child), 0o644); err != nil {
		t.Fatalf("写子版本 JSON 失败: %v", err)
	}

	inst := scanOne(t, root, "1.12.2-cleanroom")
	if inst.Version != "1.12.2" {
		t.Errorf("Version = %q，期望继承链根版本的 1.12.2", inst.Version)
	}
	if inst.Loader != loaderCleanroom {
		t.Errorf("Loader = %q，期望 cleanroom", inst.Loader)
	}
	if inst.LoaderVersion != "0.2.5" {
		t.Errorf("LoaderVersion = %q，期望 0.2.5", inst.LoaderVersion)
	}
	if inst.JavaMajor != 8 {
		t.Errorf("JavaMajor = %d，期望继承父版本的 8", inst.JavaMajor)
	}
}
