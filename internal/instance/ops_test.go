package instance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testEnv 是实例测试的公共环境：临时游戏目录 + 临时数据目录 + 管理器。
type testEnv struct {
	t       *testing.T
	gameDir string
	dataDir string
	m       *Manager
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	gameDir := filepath.Join(t.TempDir(), "minecraft")
	dataDir := filepath.Join(t.TempDir(), "miyin")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatalf("建游戏目录失败: %v", err)
	}
	return &testEnv{t: t, gameDir: gameDir, dataDir: dataDir, m: NewManager(gameDir, dataDir)}
}

// writeFile 在测试环境里写一个文件（自动建目录）。
func (e *testEnv) writeFile(path string, data []byte) string {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatalf("建目录失败: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		e.t.Fatalf("写文件失败: %v", err)
	}
	return path
}

// writeVersion 写入一个版本描述文件。
func (e *testEnv) writeVersion(id string, fields map[string]any) string {
	e.t.Helper()
	data, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		e.t.Fatalf("序列化版本 JSON 失败: %v", err)
	}
	return e.writeFile(filepath.Join(e.gameDir, "versions", id, id+".json"), data)
}

// readVersion 读回版本描述文件。
func (e *testEnv) readVersion(id string) map[string]any {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.gameDir, "versions", id, id+".json"))
	if err != nil {
		e.t.Fatalf("读取版本 JSON 失败: %v", err)
	}
	out := map[string]any{}
	if err := json.Unmarshal(data, &out); err != nil {
		e.t.Fatalf("解析版本 JSON 失败: %v", err)
	}
	return out
}

// vanillaVersion 返回一个原版版本 JSON。
func vanillaVersion(id string) map[string]any {
	return map[string]any{
		"id":        id,
		"type":      "release",
		"mainClass": "net.minecraft.client.main.Main",
		"javaVersion": map[string]any{
			"majorVersion": 17,
		},
	}
}

// fabricVersion 返回一个 Fabric 加载器版本 JSON（继承基础版本）。
func fabricVersion(id, base string) map[string]any {
	return map[string]any{
		"id":           id,
		"inheritsFrom": base,
		"mainClass":    "net.fabricmc.loader.impl.launch.knot.KnotClient",
		"libraries": []any{
			map[string]any{"name": "net.fabricmc:fabric-loader:0.15.11", "url": "https://maven.fabricmc.net/"},
		},
	}
}

func TestRenameInstance(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "1.20.1", "1.20.1.jar"), []byte("jar"))
	if err := e.m.SaveSettings("1.20.1", InstanceSettings{MaxMemoryMB: 4096, VersionIsolation: true}); err != nil {
		t.Fatalf("SaveSettings 失败: %v", err)
	}

	if err := e.m.Rename("1.20.1", "我的世界"); err != nil {
		t.Fatalf("Rename 失败: %v", err)
	}

	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "1.20.1")); err == nil {
		t.Errorf("旧目录仍然存在")
	}
	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "我的世界", "我的世界.json")); err != nil {
		t.Errorf("新版本描述文件不存在: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "我的世界", "我的世界.jar")); err != nil {
		t.Errorf("新客户端 jar 不存在: %v", err)
	}
	v := e.readVersion("我的世界")
	if v["id"] != "我的世界" {
		t.Errorf("版本 JSON 的 id = %v，期望 我的世界", v["id"])
	}

	// 设置随实例迁移。
	if got, _ := e.m.Store().Get("1.20.1"); got.MaxMemoryMB != 0 {
		t.Errorf("旧 id 的设置应已迁走: %+v", got)
	}
	if got, _ := e.m.Store().Get("我的世界"); got.MaxMemoryMB != 4096 {
		t.Errorf("新 id 应带上原设置: %+v", got)
	}
}

func TestRenameInstanceValidation(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("a", vanillaVersion("a"))
	e.writeVersion("b", vanillaVersion("b"))

	if err := e.m.Rename("a", "b"); err == nil {
		t.Errorf("重名时应报错")
	}
	if err := e.m.Rename("a", "x/y"); err == nil {
		t.Errorf("非法名字应报错")
	}
	if err := e.m.Rename("missing", "c"); err == nil {
		t.Errorf("实例不存在时应报错")
	}
	if err := e.m.Rename("a", "a"); err != nil {
		t.Errorf("改成同名应是空操作: %v", err)
	}
}

func TestDuplicateInstance(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "1.20.1", "1.20.1.jar"), []byte("jar"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "1.20.1", "natives", "lwjgl.dll"), []byte("dll"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "1.20.1", "mods", "a.jar"), []byte("mod"))
	if err := e.m.SaveSettings("1.20.1", InstanceSettings{MaxMemoryMB: 3072, VersionIsolation: true}); err != nil {
		t.Fatalf("SaveSettings 失败: %v", err)
	}

	if err := e.m.Duplicate("1.20.1", "副本"); err != nil {
		t.Fatalf("Duplicate 失败: %v", err)
	}

	dstDir := filepath.Join(e.gameDir, "versions", "副本")
	if _, err := os.Stat(filepath.Join(dstDir, "副本.json")); err != nil {
		t.Errorf("副本缺少版本描述文件: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "副本.jar")); err != nil {
		t.Errorf("副本缺少客户端 jar: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "mods", "a.jar")); err != nil {
		t.Errorf("副本应带上 mods: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "natives")); err == nil {
		t.Errorf("副本不该复制 natives 目录")
	}
	if v := e.readVersion("副本"); v["id"] != "副本" {
		t.Errorf("副本版本 JSON 的 id = %v", v["id"])
	}
	if got, _ := e.m.Store().Get("副本"); got.MaxMemoryMB != 3072 {
		t.Errorf("副本应带上原实例设置: %+v", got)
	}
	if err := e.m.Duplicate("1.20.1", "副本"); err == nil {
		t.Errorf("目标已存在时应报错")
	}
}

func TestDeleteInstance(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "1.20.1", "mods", "a.jar"), []byte("mod"))
	if err := e.m.SaveSettings("1.20.1", InstanceSettings{MaxMemoryMB: 3072, VersionIsolation: true}); err != nil {
		t.Fatalf("SaveSettings 失败: %v", err)
	}

	if err := e.m.Delete("1.20.1"); err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "1.20.1")); err == nil {
		t.Errorf("实例目录应已删除")
	}
	all, err := e.m.Store().All()
	if err != nil {
		t.Fatalf("All 失败: %v", err)
	}
	if _, ok := all["1.20.1"]; ok {
		t.Errorf("实例设置应已清理")
	}
	if err := e.m.Delete("1.20.1"); err == nil {
		t.Errorf("实例不存在时应报错")
	}
	if err := e.m.Delete("../evil"); err == nil {
		t.Errorf("非法 id 应报错")
	}
}

func TestRemoveLoader(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "1.20.1", "1.20.1.jar"), []byte("vanilla jar"))
	e.writeVersion("1.20.1-fabric-0.15.11", fabricVersion("1.20.1-fabric-0.15.11", "1.20.1"))
	e.writeFile(filepath.Join(e.gameDir, "versions", "1.20.1-fabric-0.15.11", "mods", "a.jar"), []byte("mod"))

	if err := e.m.RemoveLoader("1.20.1-fabric-0.15.11"); err != nil {
		t.Fatalf("RemoveLoader 失败: %v", err)
	}

	v := e.readVersion("1.20.1-fabric-0.15.11")
	if _, ok := v["inheritsFrom"]; ok {
		t.Errorf("移除加载器后不该再有 inheritsFrom")
	}
	if v["mainClass"] != "net.minecraft.client.main.Main" {
		t.Errorf("mainClass 应恢复成基础版本: %v", v["mainClass"])
	}
	if v["id"] != "1.20.1-fabric-0.15.11" {
		t.Errorf("id 应保留为实例 id: %v", v["id"])
	}
	jar := filepath.Join(e.gameDir, "versions", "1.20.1-fabric-0.15.11", "1.20.1-fabric-0.15.11.jar")
	if data, err := os.ReadFile(jar); err != nil || string(data) != "vanilla jar" {
		t.Errorf("客户端 jar 应复制自基础版本: %v %q", err, string(data))
	}
	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "1.20.1-fabric-0.15.11", "mods", "a.jar")); err != nil {
		t.Errorf("移除加载器不该动实例内容: %v", err)
	}

	if err := e.m.RemoveLoader("1.20.1"); err == nil {
		t.Errorf("原版实例没有加载器，应报错")
	} else if !strings.Contains(err.Error(), "没有安装加载器") {
		t.Errorf("错误文案 = %q", err.Error())
	}
}

func TestFolderPath(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))

	// 版本隔离开启（默认）：子目录都在实例目录下。
	got, err := e.m.FolderPath("1.20.1", "mods")
	if err != nil {
		t.Fatalf("FolderPath 失败: %v", err)
	}
	want := filepath.Join(e.gameDir, "versions", "1.20.1", "mods")
	if got != want {
		t.Errorf("FolderPath(mods) = %q，期望 %q", got, want)
	}

	// 关闭隔离：子目录在游戏根目录下，实例目录本身不变。
	if err := e.m.SaveSettings("1.20.1", InstanceSettings{VersionIsolation: false}); err != nil {
		t.Fatalf("SaveSettings 失败: %v", err)
	}
	got, err = e.m.FolderPath("1.20.1", "saves")
	if err != nil {
		t.Fatalf("FolderPath 失败: %v", err)
	}
	if want := filepath.Join(e.gameDir, "saves"); got != want {
		t.Errorf("关闭隔离时 FolderPath(saves) = %q，期望 %q", got, want)
	}
	got, err = e.m.FolderPath("1.20.1", "")
	if err != nil {
		t.Fatalf("FolderPath 失败: %v", err)
	}
	if want := filepath.Join(e.gameDir, "versions", "1.20.1"); got != want {
		t.Errorf("FolderPath(空) = %q，期望实例目录 %q", got, want)
	}

	if _, err := e.m.FolderPath("1.20.1", "evil"); err == nil {
		t.Errorf("不支持的子目录应报错")
	}
}
