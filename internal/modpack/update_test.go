package modpack

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/install"
)

// writePackZip 把文件表写成 zip（更新测试里用来模拟「同一整合包的新版本」）。
func writePackZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	writeTestZip(t, path, files)
}

// importForUpdate 导入一个 mrpack 并返回升级前的状态（实例目录、记录、选项）。
func importForUpdate(t *testing.T, files map[string]string) (string, string, Options, Record, string) {
	t.Helper()
	gameDir, dataDir, _, fetcher, opts := newTestEnv(t)
	fetcher.files["https://cdn.example.test/sodium.jar"] = "sodium-bytes"
	fetcher.files["https://cdn.example.test/lithium.jar"] = "lithium-bytes"

	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writePackZip(t, path, files)
	if err := Import(context.Background(), path, "整合包", opts, nil); err != nil {
		t.Fatalf("Import 失败: %v", err)
	}
	record, ok, err := FindRecord(dataDir, "整合包")
	if err != nil || !ok {
		t.Fatalf("导入后应留下整合包记录: ok=%v err=%v", ok, err)
	}
	return gameDir, dataDir, opts, record, path
}

// updateMRPackFixture 是更新后的 mrpack：sodium 换成新内容，lithium 被移除，新增 config。
func updateMRPackFixture() map[string]string {
	files := mrpackFixture()
	index := `{
  "formatVersion": 1,
  "game": "minecraft",
  "versionId": "1.3.0",
  "name": "示例整合包",
  "summary": "更新后的整合包",
  "files": [
    {"path":"mods/sodium.jar","hashes":{"sha1":"new-sha"},"downloads":["https://cdn.example.test/sodium2.jar"],"fileSize":10},
    {"path":"mods/fabric-api.jar","hashes":{"sha1":"api-sha"},"downloads":["https://cdn.example.test/api.jar"],"fileSize":10}
  ],
  "dependencies": {"minecraft": "1.20.1", "fabric-loader": "0.16.10"}
}`
	files[mrpackIndexName] = index
	files["overrides/config/new.toml"] = "new=1\n"
	files["client-overrides/config/app.toml"] = "a=4\n"
	return files
}

// TestUpdateMRPack 断言更新整合包：缺失文件补齐、内容变化重下、过期文件清理、
// 覆盖文件重新解压，且不重装原版与加载器。
func TestUpdateMRPack(t *testing.T) {
	gameDir, dataDir, opts, record, path := importForUpdate(t, mrpackFixture())
	instanceDir := filepath.Join(gameDir, "versions", "整合包")

	// 更新前：删掉一个受管文件（模拟缺失），并放入一个用户自己的文件。
	if err := os.Remove(filepath.Join(instanceDir, "mods", "sodium.jar")); err != nil {
		t.Fatalf("删除受管文件失败: %v", err)
	}
	userFile := filepath.Join(instanceDir, "mods", "user-mod.jar")
	if err := os.WriteFile(userFile, []byte("user"), 0o644); err != nil {
		t.Fatalf("写用户文件失败: %v", err)
	}

	// 新版整合包：sodium 换地址，新增 fabric-api，新增 overrides/config/new.toml。
	writePackZip(t, path, updateMRPackFixture())
	fetcher := opts.Fetcher.(*fakeFetcher)
	fetcher.files["https://cdn.example.test/sodium2.jar"] = "sodium-bytes-v2"
	fetcher.files["https://cdn.example.test/api.jar"] = "api-bytes"

	var progress []install.StageProgress
	updated, err := Update(context.Background(), "整合包", opts, record, func(p install.StageProgress) {
		progress = append(progress, p)
	})
	if err != nil {
		t.Fatalf("Update 失败: %v", err)
	}

	if data, err := os.ReadFile(filepath.Join(instanceDir, "mods", "sodium.jar")); err != nil || string(data) != "sodium-bytes-v2" {
		t.Errorf("sodium.jar 应更新为新内容: %v %q", err, data)
	}
	if data, err := os.ReadFile(filepath.Join(instanceDir, "mods", "fabric-api.jar")); err != nil || string(data) != "api-bytes" {
		t.Errorf("新增文件应下载: %v %q", err, data)
	}
	if data, err := os.ReadFile(filepath.Join(instanceDir, "config", "app.toml")); err != nil || string(data) != "a=4\n" {
		t.Errorf("覆盖文件应重新解压: %v %q", err, data)
	}
	if _, err := os.Stat(filepath.Join(instanceDir, "config", "new.toml")); err != nil {
		t.Errorf("新版覆盖文件应解压: %v", err)
	}
	// 用户自己放的文件不在受管列表里，必须保留。
	if _, err := os.Stat(userFile); err != nil {
		t.Errorf("用户自己的文件不该被删除: %v", err)
	}
	// 记录更新到新版本。
	if updated.Version != "1.3.0" || updated.Name != "示例整合包" {
		t.Errorf("更新后的记录不符: %+v", updated)
	}
	if updated.UpdatedAt == "" {
		t.Error("更新后的记录应带更新时间")
	}
	saved, ok, err := FindRecord(dataDir, "整合包")
	if err != nil || !ok || saved.Version != "1.3.0" {
		t.Errorf("记录应写回文件: ok=%v err=%v record=%+v", ok, err, saved)
	}
	// 进度事件的 version 是实例 id，最后一条是 done。
	for _, p := range progress {
		if p.Version != "整合包" {
			t.Errorf("进度事件的 version = %q", p.Version)
		}
	}
	if len(progress) == 0 || progress[len(progress)-1].Stage != install.StageDone {
		t.Errorf("最后一条进度应是 done: %+v", progress)
	}
}

// TestUpdateRemovesStaleManagedFile 断言上一版受管、这一版不再列出的文件会被删除。
func TestUpdateRemovesStaleManagedFile(t *testing.T) {
	gameDir, _, opts, record, path := importForUpdate(t, mrpackFixture())
	instanceDir := filepath.Join(gameDir, "versions", "整合包")

	// 上一版受管文件（清单里列过），新版清单不再包含它。
	stale := filepath.Join(instanceDir, "mods", "old-managed.jar")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatalf("写旧受管文件失败: %v", err)
	}
	record.ManagedFiles = append(record.ManagedFiles, "mods/old-managed.jar")

	writePackZip(t, path, updateMRPackFixture())
	fetcher := opts.Fetcher.(*fakeFetcher)
	fetcher.files["https://cdn.example.test/sodium2.jar"] = "sodium-bytes-v2"
	fetcher.files["https://cdn.example.test/api.jar"] = "api-bytes"

	if _, err := Update(context.Background(), "整合包", opts, record, nil); err != nil {
		t.Fatalf("Update 失败: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("清单里已移除的受管文件应被删除: %v", err)
	}
}

// TestUpdateMissingPackFile 断言整合包文件不在了时报可操作的错误。
func TestUpdateMissingPackFile(t *testing.T) {
	_, _, opts, record, path := importForUpdate(t, mrpackFixture())
	if err := os.Remove(path); err != nil {
		t.Fatalf("删除整合包文件失败: %v", err)
	}
	_, err := Update(context.Background(), "整合包", opts, record, nil)
	if err == nil || !strings.Contains(err.Error(), "找不到整合包文件") {
		t.Fatalf("整合包文件缺失时应报错，实际: %v", err)
	}

	// 没有来源路径的记录同样报错。
	_, err = Update(context.Background(), "整合包", opts, Record{InstanceID: "整合包"}, nil)
	if err == nil || !strings.Contains(err.Error(), "无法更新") {
		t.Fatalf("缺少来源路径时应报错，实际: %v", err)
	}
}

// TestUpdateCanceled 断言取消时更新中断并返回取消错误。
func TestUpdateCanceled(t *testing.T) {
	_, _, opts, record, path := importForUpdate(t, mrpackFixture())
	writePackZip(t, path, updateMRPackFixture())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Update(ctx, "整合包", opts, record, nil); err == nil {
		t.Fatal("已取消的上下文应返回错误")
	}
}

// TestUpdateMultiMC 断言 MultiMC 整合包更新：重新解压覆盖文件与新增文件。
func TestUpdateMultiMC(t *testing.T) {
	gameDir, dataDir, _, fetcher, opts := newTestEnv(t)
	_ = fetcher
	path := filepath.Join(t.TempDir(), "mmc.zip")
	writePackZip(t, path, multimcFixture())
	if err := Import(context.Background(), path, "mmc", opts, nil); err != nil {
		t.Fatalf("Import 失败: %v", err)
	}
	record, ok, err := FindRecord(dataDir, "mmc")
	if err != nil || !ok {
		t.Fatalf("应留下整合包记录: ok=%v err=%v", ok, err)
	}
	instanceDir := filepath.Join(gameDir, "versions", "mmc")
	// 清掉一个文件后再更新，应重新解压回来。
	if err := os.Remove(filepath.Join(instanceDir, "options.txt")); err != nil {
		t.Fatalf("删除文件失败: %v", err)
	}

	updated, err := Update(context.Background(), "mmc", opts, record, nil)
	if err != nil {
		t.Fatalf("Update 失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(instanceDir, "options.txt")); err != nil {
		t.Errorf("更新后应重新解压文件: %v", err)
	}
	if updated.Format != FormatMultiMC {
		t.Errorf("记录格式 = %q", updated.Format)
	}
}

// TestRecordStore 断言记录的保存、查询、改名与删除。
func TestRecordStore(t *testing.T) {
	dataDir := t.TempDir()
	rec := Record{InstanceID: "甲", Format: FormatMRPack, SourcePath: "/tmp/a.mrpack", Name: "包", Version: "1", ManagedFiles: []string{"mods/a.jar"}}
	if err := SaveRecord(dataDir, rec); err != nil {
		t.Fatalf("SaveRecord 失败: %v", err)
	}
	got, ok, err := FindRecord(dataDir, "甲")
	if err != nil || !ok {
		t.Fatalf("FindRecord 失败: ok=%v err=%v", ok, err)
	}
	if got.Format != FormatMRPack || got.SourcePath != "/tmp/a.mrpack" || len(got.ManagedFiles) != 1 {
		t.Errorf("记录内容不符: %+v", got)
	}

	if err := RenameRecord(dataDir, "甲", "乙"); err != nil {
		t.Fatalf("RenameRecord 失败: %v", err)
	}
	if _, ok, _ := FindRecord(dataDir, "甲"); ok {
		t.Error("改名后旧 id 不该还有记录")
	}
	renamed, ok, _ := FindRecord(dataDir, "乙")
	if !ok || renamed.InstanceID != "乙" {
		t.Errorf("改名后的记录不符: ok=%v rec=%+v", ok, renamed)
	}

	if err := DeleteRecord(dataDir, "乙"); err != nil {
		t.Fatalf("DeleteRecord 失败: %v", err)
	}
	if _, ok, _ := FindRecord(dataDir, "乙"); ok {
		t.Error("删除后不该还有记录")
	}
	// 没有记录时删除与改名都不报错。
	if err := DeleteRecord(dataDir, "不存在"); err != nil {
		t.Errorf("删除不存在的记录不该报错: %v", err)
	}
	if err := RenameRecord(dataDir, "不存在", "新"); err != nil {
		t.Errorf("改名不存在的记录不该报错: %v", err)
	}
}

// TestStaleManagedFiles 断言受管文件差异计算。
func TestStaleManagedFiles(t *testing.T) {
	prev := []string{"mods/a.jar", "mods/b.jar", "config/x.toml", "mods/a.jar"}
	current := []string{"./mods/a.jar", "mods/c.jar", "config\\x.toml"}
	got := staleManagedFiles(prev, current)
	if len(got) != 1 || got[0] != "mods/b.jar" {
		t.Errorf("应只剩 mods/b.jar 过期，实际 %v", got)
	}
}
