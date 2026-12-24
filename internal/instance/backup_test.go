package instance

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newBackupFixture 建一个带存档的实例目录，返回管理器与实例 id。
func newBackupFixture(t *testing.T) (*Manager, string, string) {
	t.Helper()
	root := t.TempDir()
	gameDir := filepath.Join(root, "minecraft")
	dataDir := filepath.Join(root, "data")
	id := "1.20.1"
	instanceDir := filepath.Join(gameDir, "versions", id)
	if err := os.MkdirAll(filepath.Join(instanceDir, "saves", "新的世界"), 0o755); err != nil {
		t.Fatalf("创建实例目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(instanceDir, id+".json"), []byte(`{"id":"1.20.1"}`), 0o644); err != nil {
		t.Fatalf("写版本 JSON 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(instanceDir, "saves", "新的世界", "level.dat"), []byte("level"), 0o644); err != nil {
		t.Fatalf("写存档文件失败: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(instanceDir, "saves", "新的世界", "region"), 0o755); err != nil {
		t.Fatalf("创建存档子目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(instanceDir, "saves", "新的世界", "region", "r.0.0.mca"), []byte("region"), 0o644); err != nil {
		t.Fatalf("写存档区域文件失败: %v", err)
	}
	return NewManager(gameDir, dataDir), id, instanceDir
}

// TestBackupWorldRoundTrip 断言打包、列出、恢复、删除的完整流程。
func TestBackupWorldRoundTrip(t *testing.T) {
	m, id, instanceDir := newBackupFixture(t)

	backupPath, err := m.BackupWorld(id, "新的世界")
	if err != nil {
		t.Fatalf("BackupWorld 失败: %v", err)
	}
	if !strings.HasSuffix(backupPath, ".zip") {
		t.Errorf("备份文件应是 zip: %q", backupPath)
	}
	if !strings.HasPrefix(backupPath, filepath.Join(m.dataDir, "backups", id)) {
		t.Errorf("备份应落在 <dataDir>/backups/<实例>/ 下: %q", backupPath)
	}

	backups, err := m.WorldBackups(id)
	if err != nil {
		t.Fatalf("WorldBackups 失败: %v", err)
	}
	if len(backups) != 1 {
		t.Fatalf("备份数量 = %d，期望 1", len(backups))
	}
	if backups[0].World != "新的世界" {
		t.Errorf("World = %q，期望 新的世界", backups[0].World)
	}
	if backups[0].Size <= 0 {
		t.Errorf("Size = %d，期望 > 0", backups[0].Size)
	}
	if _, err := time.Parse(time.RFC3339, backups[0].Created); err != nil {
		t.Errorf("Created 应为 RFC3339: %q（%v）", backups[0].Created, err)
	}

	// 破坏存档后再恢复，文件应回到备份时的内容。
	saveDir := filepath.Join(instanceDir, "saves", "新的世界")
	if err := os.RemoveAll(filepath.Join(saveDir, "region")); err != nil {
		t.Fatalf("删除存档内容失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "level.dat"), []byte("broken"), 0o644); err != nil {
		t.Fatalf("改写存档失败: %v", err)
	}

	world, err := m.RestoreWorldBackup(id, backupPath)
	if err != nil {
		t.Fatalf("RestoreWorldBackup 失败: %v", err)
	}
	if world != "新的世界" {
		t.Errorf("恢复的世界名 = %q，期望 新的世界", world)
	}
	data, err := os.ReadFile(filepath.Join(saveDir, "level.dat"))
	if err != nil || string(data) != "level" {
		t.Errorf("恢复后 level.dat = %q（%v），期望 level", data, err)
	}
	if _, err := os.Stat(filepath.Join(saveDir, "region", "r.0.0.mca")); err != nil {
		t.Errorf("恢复后应带回 region 目录: %v", err)
	}
	// 恢复不应留下临时目录与原存档残骸。
	entries, err := os.ReadDir(filepath.Join(instanceDir, "saves"))
	if err != nil {
		t.Fatalf("读取存档目录失败: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".restore-") || strings.Contains(entry.Name(), ".old-") {
			t.Errorf("恢复了残留的临时目录: %s", entry.Name())
		}
	}

	if err := m.DeleteWorldBackup(id, backupPath); err != nil {
		t.Fatalf("DeleteWorldBackup 失败: %v", err)
	}
	if backups, err := m.WorldBackups(id); err != nil || len(backups) != 0 {
		t.Errorf("删除后备份列表应为空，实际 %v（%v）", backups, err)
	}
}

// TestBackupWorldRejectsUnsafeNames 断言存档名与路径的安全校验。
func TestBackupWorldRejectsUnsafeNames(t *testing.T) {
	m, id, _ := newBackupFixture(t)

	for _, name := range []string{"", "..", "../逃逸", "a/b", `a\b`, "x:y"} {
		if _, err := m.BackupWorld(id, name); err == nil {
			t.Errorf("存档名 %q 应被拒绝", name)
		}
	}
	if _, err := m.BackupWorld(id, "不存在的世界"); err == nil {
		t.Error("不存在的存档应报错")
	}
	if _, err := m.BackupWorld("不存在的实例", "新的世界"); err == nil {
		t.Error("不存在的实例应报错")
	}
}

// TestBackupPathRejectsOutside 断言恢复与删除只接受该实例备份目录内的文件。
func TestBackupPathRejectsOutside(t *testing.T) {
	m, id, _ := newBackupFixture(t)

	outside := filepath.Join(m.dataDir, "outside.zip")
	if err := os.MkdirAll(m.dataDir, 0o755); err != nil {
		t.Fatalf("创建数据目录失败: %v", err)
	}
	if err := os.WriteFile(outside, []byte("not a backup"), 0o644); err != nil {
		t.Fatalf("写外部文件失败: %v", err)
	}
	if _, err := m.RestoreWorldBackup(id, outside); err == nil {
		t.Error("实例备份目录之外的路径应被拒绝")
	}
	if err := m.DeleteWorldBackup(id, outside); err == nil {
		t.Error("删除备份也应拒绝备份目录之外的路径")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("被拒绝的删除不该动到外部文件: %v", err)
	}

	// 另一个实例的备份目录同样不可用。
	other, err := m.BackupWorld(id, "新的世界")
	if err != nil {
		t.Fatalf("BackupWorld 失败: %v", err)
	}
	if _, err := m.BackupPath(id, filepath.Join(m.dataDir, "backups", "别的实例", filepath.Base(other))); err == nil {
		t.Error("其它实例的备份目录应被拒绝")
	}
}

// TestRestoreRejectsZipSlip 断言备份文件里带穿越路径时整体拒绝，不写任何文件。
func TestRestoreRejectsZipSlip(t *testing.T) {
	m, id, instanceDir := newBackupFixture(t)
	dir := m.backupsDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建备份目录失败: %v", err)
	}
	evil := filepath.Join(dir, "evil-20240101-120000.zip")

	out, err := os.Create(evil)
	if err != nil {
		t.Fatalf("创建恶意备份失败: %v", err)
	}
	zw := zip.NewWriter(out)
	entries := map[string]string{
		"world/level.dat":      "level",
		"world/../../evil.txt": "escaped",
	}
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("写 zip 条目失败: %v", err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("写 zip 内容失败: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	if err := out.Close(); err != nil {
		t.Fatalf("关闭文件失败: %v", err)
	}

	if _, err := m.RestoreWorldBackup(id, evil); err == nil {
		t.Fatal("含穿越路径的备份应被拒绝")
	}
	if _, err := os.Stat(filepath.Join(instanceDir, "saves", "evil.txt")); err == nil {
		t.Error("穿越路径不该被写出")
	}
	if _, err := os.Stat(filepath.Join(instanceDir, "evil.txt")); err == nil {
		t.Error("穿越路径不该被写出到实例根目录")
	}
}

// TestBackupWorldIsolationOff 断言关闭版本隔离时备份的是游戏根目录下的存档。
func TestBackupWorldIsolationOff(t *testing.T) {
	root := t.TempDir()
	gameDir := filepath.Join(root, "minecraft")
	dataDir := filepath.Join(root, "data")
	id := "1.20.1"
	if err := os.MkdirAll(filepath.Join(gameDir, "versions", id), 0o755); err != nil {
		t.Fatalf("创建实例目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(gameDir, "versions", id, id+".json"), []byte(`{"id":"1.20.1"}`), 0o644); err != nil {
		t.Fatalf("写版本 JSON 失败: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(gameDir, "saves", "公共世界"), 0o755); err != nil {
		t.Fatalf("创建存档目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(gameDir, "saves", "公共世界", "level.dat"), []byte("level"), 0o644); err != nil {
		t.Fatalf("写存档失败: %v", err)
	}

	m := NewManager(gameDir, dataDir)
	if err := m.SaveSettings(id, InstanceSettings{VersionIsolation: false}); err != nil {
		t.Fatalf("保存实例设置失败: %v", err)
	}
	path, err := m.BackupWorld(id, "公共世界")
	if err != nil {
		t.Fatalf("关闭隔离时应备份游戏根目录下的存档: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("备份文件未生成: %v", err)
	}
}
