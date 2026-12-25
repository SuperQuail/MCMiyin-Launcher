package modpack

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
)

// TestImportWritesModpackMarker 断言导入整合包后在实例目录写入标记文件，
// 实例扫描据此把实例识别为整合包实例。
func TestImportWritesModpackMarker(t *testing.T) {
	gameDir, _, _, fetcher, opts := newTestEnv(t)
	fetcher.files["https://cdn.example.test/sodium.jar"] = "sodium-bytes"

	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writeTestZip(t, path, mrpackFixture())

	if err := Import(context.Background(), path, "标记整合包", opts, nil); err != nil {
		t.Fatalf("Import 失败: %v", err)
	}

	markerFile := filepath.Join(gameDir, "versions", "标记整合包", game.ModpackMarkerFile)
	data, err := os.ReadFile(markerFile)
	if err != nil {
		t.Fatalf("导入后应写入整合包标记: %v", err)
	}
	var marker Marker
	if err := json.Unmarshal(data, &marker); err != nil {
		t.Fatalf("解析标记失败: %v", err)
	}
	if marker.Format != FormatMRPack || marker.Name != "示例整合包" || marker.Version != "1.2.3" {
		t.Errorf("标记内容不符: %+v", marker)
	}
	if marker.Source != path {
		t.Errorf("标记来源 = %q，期望 %q", marker.Source, path)
	}

	instances, err := game.Scan(filepath.Join(gameDir, "versions"))
	if err != nil {
		t.Fatalf("Scan 失败: %v", err)
	}
	found := false
	for _, inst := range instances {
		if inst.ID == "标记整合包" {
			found = true
			if !inst.Modpack {
				t.Errorf("整合包实例 Modpack 应为 true: %+v", inst)
			}
		} else if inst.Modpack {
			t.Errorf("普通实例 %q 不应标为整合包", inst.ID)
		}
	}
	if !found {
		t.Fatalf("Scan 结果里找不到整合包实例: %+v", instances)
	}
}

// TestUpdateRefreshesModpackMarker 断言更新整合包后标记仍在且内容被刷新。
func TestUpdateRefreshesModpackMarker(t *testing.T) {
	gameDir, dataDir, _, fetcher, opts := newTestEnv(t)
	fetcher.files["https://cdn.example.test/sodium.jar"] = "sodium-bytes"

	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writeTestZip(t, path, mrpackFixture())
	if err := Import(context.Background(), path, "更新整合包", opts, nil); err != nil {
		t.Fatalf("Import 失败: %v", err)
	}

	markerFile := filepath.Join(gameDir, "versions", "更新整合包", game.ModpackMarkerFile)
	if err := os.WriteFile(markerFile, []byte(`{"format":"stale"}`), 0o644); err != nil {
		t.Fatalf("改写标记失败: %v", err)
	}

	record, ok, err := FindRecord(dataDir, "更新整合包")
	if err != nil || !ok {
		t.Fatalf("应找到整合包记录: %+v（%v）", record, err)
	}
	if _, err := Update(context.Background(), "更新整合包", opts, record, nil); err != nil {
		t.Fatalf("Update 失败: %v", err)
	}

	data, err := os.ReadFile(markerFile)
	if err != nil {
		t.Fatalf("更新后标记文件应仍在: %v", err)
	}
	var marker Marker
	if err := json.Unmarshal(data, &marker); err != nil {
		t.Fatalf("解析标记失败: %v", err)
	}
	if marker.Format != FormatMRPack || marker.Name != "示例整合包" {
		t.Errorf("更新后标记内容应刷新: %+v", marker)
	}
}

// TestImportFailureLeavesNoMarker 断言导入失败时半成品实例目录（含标记）被清理。
func TestImportFailureLeavesNoMarker(t *testing.T) {
	gameDir, _, _, fetcher, opts := newTestEnv(t)
	// 下载失败让导入在写入标记之前失败。
	fetcher.failOn = "https://cdn.example.test/sodium.jar"

	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writeTestZip(t, path, mrpackFixture())

	if err := Import(context.Background(), path, "失败整合包", opts, nil); err == nil {
		t.Fatal("下载失败时应返回错误")
	}
	markerFile := filepath.Join(gameDir, "versions", "失败整合包", game.ModpackMarkerFile)
	if _, err := os.Stat(markerFile); err == nil {
		t.Error("导入失败后不应留下标记文件")
	}
}
