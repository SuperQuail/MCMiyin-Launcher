package install

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// patchesManifestForTest 造一份 HMCL 3.17 风格的根清单：客户端下载信息写在 game patch 里，
// 加载器库写在加载器 patch 里，顶层没有 libraries / downloads / mainClass。
func patchesManifestForTest(id string, client downloadInfo, loaderLib string) map[string]any {
	gamePatch := map[string]any{
		"id":       "game",
		"version":  "1.20.1",
		"priority": 0,
		"downloads": map[string]any{
			"client": map[string]any{
				"url":  client.URL,
				"sha1": client.SHA1,
				"size": client.Size,
				"path": client.Path,
			},
		},
	}
	loaderPatch := map[string]any{
		"id":        "fabric",
		"version":   "0.16.10",
		"priority":  30000,
		"mainClass": "net.fabricmc.loader.impl.launch.knot.KnotClient",
	}
	if loaderLib != "" {
		loaderPatch["libraries"] = []any{
			map[string]any{"name": loaderLib},
		}
	}
	return map[string]any{
		"id":      id,
		"root":    true,
		"patches": []any{loaderPatch, gamePatch},
	}
}

// writePatchesInstance 把 patches 清单写进 versions/<id>/<id>.json，返回版本描述文件路径。
func writePatchesInstance(t *testing.T, gameDir, id string, manifest any) string {
	t.Helper()
	dir := filepath.Join(gameDir, "versions", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建实例目录失败: %v", err)
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("序列化清单失败: %v", err)
	}
	path := filepath.Join(dir, id+".json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("写版本描述文件失败: %v", err)
	}
	return path
}

// TestReadVersionJSONResolvesPatches 断言 readVersionJSON 会把 patches 清单重建为标准
// 版本描述：库、主类与基础游戏版本号都来自 patches。
func TestReadVersionJSONResolvesPatches(t *testing.T) {
	dir := t.TempDir()
	id := "1.20.1-fabric"
	manifest := patchesManifestForTest(id, downloadInfo{URL: urlClientJar, SHA1: "abc", Size: 3, Path: "1.20.1.json"}, "net.fabricmc:fabric-loader:0.16.10")
	path := writePatchesInstance(t, dir, id, manifest)

	v, err := readVersionJSON(path)
	if err != nil {
		t.Fatalf("readVersionJSON 失败: %v", err)
	}
	if v.MainClass != "net.fabricmc.loader.impl.launch.knot.KnotClient" {
		t.Errorf("MainClass = %q，期望加载器 patch 的主类", v.MainClass)
	}
	if v.GameVersion != "1.20.1" {
		t.Errorf("GameVersion = %q，期望 game patch 的 1.20.1", v.GameVersion)
	}
	if v.Jar != id {
		t.Errorf("Jar = %q，期望默认成实例 id", v.Jar)
	}
	if v.Downloads.Client.URL != urlClientJar {
		t.Errorf("Downloads.Client.URL = %q，期望来自 game patch", v.Downloads.Client.URL)
	}
	if len(v.Libraries) != 1 || v.Libraries[0].Name != "net.fabricmc:fabric-loader:0.16.10" {
		t.Errorf("Libraries = %+v，期望加载器 patch 的库", v.Libraries)
	}
}

// TestRepairVersionPatchesInstance 断言补全流程能读取 HMCL 3.17 风格的 patches 实例：
// 文件齐全时不发起下载，缺客户端 jar 时按 game patch 里的下载信息补回。
func TestRepairVersionPatchesInstance(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	id := "1.20.1-patches"

	client := downloadInfo{
		URL:  urlClientJar,
		SHA1: sha1HexOf(f.clientJar),
		Size: int64(len(f.clientJar)),
		Path: "1.20.1-patches.json",
	}
	manifest := patchesManifestForTest(id, client, "net/fabricmc:fabric-loader:0.16.10")
	writePatchesInstance(t, f.gameDir, id, manifest)

	// 客户端 jar 在实例自己的目录里（根清单的 jar 默认成实例 id）。
	clientJarPath := f.path("versions/" + id + "/" + id + ".jar")
	writeTestFile(t, clientJarPath, f.clientJar)
	// 加载器库已就位。
	loaderLibPath := f.path("libraries/net/fabricmc/fabric-loader/0.16.10/fabric-loader-0.16.10.jar")
	writeTestFile(t, loaderLibPath, jarBytes(t, "fabric.txt", "fabric-loader"))

	before := f.fetcher.startedCount()
	rec := &progressRecorder{}
	if err := inst.RepairVersion(context.Background(), id, true, rec.add); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	if got := f.fetcher.startedCount(); got != before {
		t.Fatalf("文件齐全时不应发起下载，实际新增 %d 次: %v", got-before, f.fetcher.urls())
	}
	if last := rec.last(t); last.Stage != StageDone || last.Message != "游戏文件完整" {
		t.Fatalf("收尾事件不符: %+v", last)
	}

	// 删掉客户端 jar 后按 patches 里 game 组件的下载信息补回。
	if err := os.Remove(clientJarPath); err != nil {
		t.Fatalf("删除客户端 jar 失败: %v", err)
	}
	rec = &progressRecorder{}
	if err := inst.RepairVersion(context.Background(), id, false, rec.add); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	assertFile(t, clientJarPath, f.clientJar)
	if got := f.fetcher.startedCount() - before; got != 1 {
		t.Fatalf("只应补下客户端 jar 一个文件，实际 %d 次请求: %v", got, f.fetcher.urls())
	}
}

// writeTestFile 写一个测试文件（自动建目录）。
func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
}
