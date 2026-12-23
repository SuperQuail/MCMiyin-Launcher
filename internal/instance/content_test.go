package instance

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

// writeZip 在测试环境里造一个 zip 文件。
func (e *testEnv) writeZip(path string, entries map[string]string) string {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatalf("建目录失败: %v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		e.t.Fatalf("创建 zip 失败: %v", err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			e.t.Fatalf("写 zip 条目失败: %v", err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			e.t.Fatalf("写 zip 内容失败: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		e.t.Fatalf("关闭 zip 失败: %v", err)
	}
	return path
}

// contentInstance 建一个带内容的实例，返回它的 id。
func contentInstance(t *testing.T) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	root := filepath.Join(e.gameDir, "versions", "1.20.1")

	// 模组：fabric.mod.json、mods.toml、无元数据、已禁用各一个。
	e.writeZip(filepath.Join(root, "mods", "sodium-0.5.8.jar"), map[string]string{
		"fabric.mod.json": `{"schemaVersion":1,"id":"sodium","name":"Sodium","version":"0.5.8"}`,
	})
	e.writeZip(filepath.Join(root, "mods", "forge-mod.jar"), map[string]string{
		"META-INF/mods.toml": "modLoader=\"javafml\"\n[[mods]]\nmodId=\"example\"\nversion=\"1.2.3\"\ndisplayName=\"Example Mod\"\n",
	})
	e.writeFile(filepath.Join(root, "mods", "plain.jar"), []byte("not a zip"))
	e.writeFile(filepath.Join(root, "mods", "disabled.jar.disabled"), []byte("x"))
	e.writeFile(filepath.Join(root, "mods", "readme.txt"), []byte("忽略非 jar 文件"))

	// 资源包：zip、目录、已禁用的 zip。
	e.writeZip(filepath.Join(root, "resourcepacks", "pack.zip"), map[string]string{
		"pack.mcmeta": `{"pack":{"pack_format":15,"description":"测试资源包"}}`,
	})
	e.writeFile(filepath.Join(root, "resourcepacks", "dirmode", "pack.mcmeta"),
		[]byte(`{"pack":{"pack_format":15,"description":{"text":"目录资源包"}}}`))
	e.writeFile(filepath.Join(root, "resourcepacks", "off.zip.disabled"), []byte("zip"))

	// 光影。
	e.writeZip(filepath.Join(root, "shaderpacks", "shader.zip"), map[string]string{"shaders/a.fsh": "x"})
	e.writeFile(filepath.Join(root, "shaderpacks", "note.txt"), []byte("忽略"))

	// 存档（带 level.dat）。
	world := filepath.Join(root, "saves", "世界一")
	e.writeFile(filepath.Join(world, levelDatName), buildLevelDat("新的世界"))
	e.writeFile(filepath.Join(world, "region", "r.0.0.mca"), []byte("region"))
	e.writeFile(filepath.Join(root, "saves", "空存档", "level.dat"), []byte("garbage"))

	// 截图。
	e.writeFile(filepath.Join(root, "screenshots", "2024-01-01_12.00.00.png"), []byte("png"))
	e.writeFile(filepath.Join(root, "screenshots", "note.txt"), []byte("忽略"))

	// 服务器列表。
	e.writeFile(filepath.Join(root, datFileName), buildServersDat([][2]string{
		{"我的服务器", "mc.example.com"},
	}))
	return e
}

func TestContentScan(t *testing.T) {
	e := contentInstance(t)
	content, err := e.m.Content("1.20.1")
	if err != nil {
		t.Fatalf("Content 失败: %v", err)
	}

	if len(content.Mods) != 4 {
		t.Fatalf("模组数量 = %d，期望 4: %+v", len(content.Mods), content.Mods)
	}
	byFile := map[string]ContentItem{}
	for _, item := range content.Mods {
		byFile[item.FileName] = item
	}
	sodium := byFile["sodium-0.5.8.jar"]
	if sodium.Name != "Sodium" || sodium.Extra != "0.5.8" || !sodium.Enabled {
		t.Errorf("fabric 模组解析不对: %+v", sodium)
	}
	forge := byFile["forge-mod.jar"]
	if forge.Name != "Example Mod" || forge.Extra != "1.2.3" {
		t.Errorf("forge 模组解析不对: %+v", forge)
	}
	plain := byFile["plain.jar"]
	if plain.Name != "plain" || plain.Extra != "" {
		t.Errorf("无元数据的模组应退回文件名: %+v", plain)
	}
	disabled := byFile["disabled.jar.disabled"]
	if disabled.Enabled || disabled.BaseName != "disabled.jar" {
		t.Errorf("已禁用的模组解析不对: %+v", disabled)
	}

	if len(content.ResourcePacks) != 3 {
		t.Fatalf("资源包数量 = %d，期望 3: %+v", len(content.ResourcePacks), content.ResourcePacks)
	}
	packs := map[string]ContentItem{}
	for _, item := range content.ResourcePacks {
		packs[item.FileName] = item
	}
	if got := packs["pack.zip"]; got.Extra != "测试资源包" || !got.Enabled {
		t.Errorf("zip 资源包解析不对: %+v", got)
	}
	if got := packs["dirmode"]; got.Extra != "目录资源包" {
		t.Errorf("目录资源包解析不对: %+v", got)
	}
	if got := packs["off.zip.disabled"]; got.Enabled || got.BaseName != "off.zip" {
		t.Errorf("已禁用的资源包解析不对: %+v", got)
	}

	if len(content.ShaderPacks) != 1 || content.ShaderPacks[0].BaseName != "shader.zip" {
		t.Errorf("光影解析不对: %+v", content.ShaderPacks)
	}

	if len(content.Worlds) != 2 {
		t.Fatalf("存档数量 = %d，期望 2: %+v", len(content.Worlds), content.Worlds)
	}
	worlds := map[string]ContentItem{}
	for _, item := range content.Worlds {
		worlds[item.FileName] = item
	}
	if got := worlds["世界一"]; got.Extra != "新的世界" || got.Size == 0 {
		t.Errorf("存档解析不对: %+v", got)
	}
	if got := worlds["空存档"]; got.Extra != "" {
		t.Errorf("level.dat 损坏时 Extra 应为空: %+v", got)
	}

	if len(content.Screenshots) != 1 || content.Screenshots[0].FileName != "2024-01-01_12.00.00.png" {
		t.Errorf("截图解析不对: %+v", content.Screenshots)
	}

	if len(content.Servers) != 1 {
		t.Fatalf("服务器数量 = %d，期望 1: %+v", len(content.Servers), content.Servers)
	}
	if content.Servers[0].Name != "我的服务器" || content.Servers[0].Extra != "mc.example.com" {
		t.Errorf("服务器解析不对: %+v", content.Servers[0])
	}
}

func TestContentScanEmptyDirs(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))

	content, err := e.m.Content("1.20.1")
	if err != nil {
		t.Fatalf("Content 失败: %v", err)
	}
	if content.Mods == nil || content.ResourcePacks == nil || content.ShaderPacks == nil ||
		content.Worlds == nil || content.Screenshots == nil || content.Servers == nil {
		t.Errorf("空目录时应返回空切片而不是 nil: %+v", content)
	}
}

// TestContentScanWithoutIsolation 断言关闭版本隔离时内容在游戏根目录下。
func TestContentScanWithoutIsolation(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	e.writeFile(filepath.Join(e.gameDir, "mods", "root.jar"), []byte("jar"))
	if err := e.m.SaveSettings("1.20.1", InstanceSettings{VersionIsolation: false}); err != nil {
		t.Fatalf("SaveSettings 失败: %v", err)
	}

	content, err := e.m.Content("1.20.1")
	if err != nil {
		t.Fatalf("Content 失败: %v", err)
	}
	if len(content.Mods) != 1 || content.Mods[0].FileName != "root.jar" {
		t.Errorf("关闭隔离时应扫描游戏根目录下的 mods: %+v", content.Mods)
	}
}

func TestSetContentEnabled(t *testing.T) {
	e := contentInstance(t)
	root := filepath.Join(e.gameDir, "versions", "1.20.1")

	// 禁用模组。
	if err := e.m.SetContentEnabled("1.20.1", KindMods, "sodium-0.5.8.jar", false); err != nil {
		t.Fatalf("禁用模组失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "mods", "sodium-0.5.8.jar.disabled")); err != nil {
		t.Errorf("禁用后应加上 .disabled 后缀: %v", err)
	}
	// 重复禁用是幂等的。
	if err := e.m.SetContentEnabled("1.20.1", KindMods, "sodium-0.5.8.jar.disabled", false); err != nil {
		t.Errorf("重复禁用应成功: %v", err)
	}
	// 启用回来。
	if err := e.m.SetContentEnabled("1.20.1", KindMods, "sodium-0.5.8.jar.disabled", true); err != nil {
		t.Fatalf("启用模组失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "mods", "sodium-0.5.8.jar")); err != nil {
		t.Errorf("启用后应去掉 .disabled 后缀: %v", err)
	}

	// 资源包目录同样支持。
	if err := e.m.SetContentEnabled("1.20.1", KindResourcePack, "dirmode", false); err != nil {
		t.Fatalf("禁用目录资源包失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "resourcepacks", "dirmode.disabled")); err != nil {
		t.Errorf("目录资源包禁用后应改名: %v", err)
	}

	// 光影。
	if err := e.m.SetContentEnabled("1.20.1", KindShaderPack, "shader.zip", false); err != nil {
		t.Fatalf("禁用光影失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "shaderpacks", "shader.zip.disabled")); err != nil {
		t.Errorf("光影禁用后应改名: %v", err)
	}

	// 不支持的分类与路径穿越都要拒绝。
	if err := e.m.SetContentEnabled("1.20.1", KindWorlds, "世界一", false); err == nil {
		t.Errorf("worlds 不支持启用禁用，应报错")
	}
	if err := e.m.SetContentEnabled("1.20.1", KindMods, "../evil.jar", false); err == nil {
		t.Errorf("路径穿越应报错")
	}
	if err := e.m.SetContentEnabled("1.20.1", KindMods, "missing.jar", false); err == nil {
		t.Errorf("文件不存在时应报错")
	}
}

func TestDeleteContent(t *testing.T) {
	e := contentInstance(t)
	root := filepath.Join(e.gameDir, "versions", "1.20.1")

	if err := e.m.DeleteContent("1.20.1", KindMods, "plain.jar"); err != nil {
		t.Fatalf("删除模组失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "mods", "plain.jar")); err == nil {
		t.Errorf("模组应已删除")
	}

	if err := e.m.DeleteContent("1.20.1", KindResourcePack, "dirmode"); err != nil {
		t.Fatalf("删除目录资源包失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "resourcepacks", "dirmode")); err == nil {
		t.Errorf("目录资源包应已删除")
	}

	if err := e.m.DeleteContent("1.20.1", KindWorlds, "世界一"); err != nil {
		t.Fatalf("删除存档失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "saves", "世界一")); err == nil {
		t.Errorf("存档目录应已删除")
	}

	if err := e.m.DeleteContent("1.20.1", KindScreenshots, "2024-01-01_12.00.00.png"); err != nil {
		t.Fatalf("删除截图失败: %v", err)
	}
	if err := e.m.DeleteContent("1.20.1", KindScreenshots, "saves"); err == nil {
		t.Errorf("截图分类不接受目录")
	}
	if err := e.m.DeleteContent("1.20.1", KindMods, "../../etc/passwd"); err == nil {
		t.Errorf("路径穿越应报错")
	}
	if err := e.m.DeleteContent("1.20.1", KindServers, "servers.dat"); err == nil {
		t.Errorf("servers 不支持删除")
	}
	if err := e.m.DeleteContent("1.20.1", KindMods, "missing.jar"); err == nil {
		t.Errorf("文件不存在时应报错")
	}
}

func TestDeleteContentRejectsAbsolutePath(t *testing.T) {
	e := contentInstance(t)
	if err := e.m.DeleteContent("1.20.1", KindMods, filepath.Join(e.gameDir, "mods", "plain.jar")); err == nil {
		t.Errorf("绝对路径应被拒绝")
	}
}
