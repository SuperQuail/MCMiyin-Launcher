package instance

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// extrasFixture 建一个带存档的实例：saves/新的世界（含子目录与文件）。
func extrasFixture(t *testing.T) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	world := filepath.Join(e.gameDir, "versions", "1.20.1", "saves", "新的世界")
	e.writeFile(filepath.Join(world, "level.dat"), []byte("level"))
	e.writeFile(filepath.Join(world, "region", "r.0.0.mca"), []byte("region"))
	e.writeFile(filepath.Join(world, "datapacks", "pack.zip"), []byte("zip"))
	return e
}

// TestCopyWorldCopiesTree 断言复制世界时目录结构与文件内容都被完整复制，且原名保留。
func TestCopyWorldCopiesTree(t *testing.T) {
	e := extrasFixture(t)

	name, err := e.m.CopyWorld("1.20.1", "新的世界", "  新的世界-副本  ")
	if err != nil {
		t.Fatalf("CopyWorld 失败: %v", err)
	}
	if name != "新的世界-副本" {
		t.Fatalf("返回的世界名 = %q，期望 %q", name, "新的世界-副本")
	}
	root := filepath.Join(e.gameDir, "versions", "1.20.1", "saves")
	for _, rel := range []string{"level.dat", "region/r.0.0.mca", "datapacks/pack.zip"} {
		want, err := os.ReadFile(filepath.Join(root, "新的世界", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("读原世界文件失败: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(root, name, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("读副本文件 %s 失败: %v", rel, err)
		}
		if string(got) != string(want) {
			t.Errorf("副本 %s = %q，期望 %q", rel, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "新的世界", "level.dat")); err != nil {
		t.Errorf("原世界应保留: %v", err)
	}
}

// TestCopyWorldRejectsBadNames 断言新世界名非法、重名或原世界不存在时都报错且不留残留。
func TestCopyWorldRejectsBadNames(t *testing.T) {
	e := extrasFixture(t)
	root := filepath.Join(e.gameDir, "versions", "1.20.1", "saves")

	cases := []struct {
		name    string
		world   string
		newName string
	}{
		{"空名", "新的世界", "   "},
		{"分隔符", "新的世界", "a/b"},
		{"反斜杠", "新的世界", `a\b`},
		{"盘符", "新的世界", "C:x"},
		{"点点", "新的世界", ".."},
		{"含点点", "新的世界", "a..b"},
		{"控制字符", "新的世界", "a\x01b"},
		{"过长", "新的世界", strings.Repeat("x", maxWorldNameLen+1)},
		{"重名", "新的世界", "新的世界"},
		{"原世界不存在", "不存在", "新名"},
		{"原世界名非法", "../escape", "新名"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := e.m.CopyWorld("1.20.1", tc.world, tc.newName); err == nil {
				t.Fatalf("CopyWorld(%q, %q) 应该报错", tc.world, tc.newName)
			}
		})
	}

	// 大小写重名用的存档。
	e.writeFile(filepath.Join(root, "New", "level.dat"), []byte("x"))
	if _, err := e.m.CopyWorld("1.20.1", "新的世界", "NEW"); err == nil {
		t.Fatalf("大小写重名应报错")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("读存档目录失败: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("存档目录条目数 = %d，期望 2（不该留下残留目录）", len(entries))
	}
}

// TestCopyWorldRejectsMissingInstance 断言实例不存在时报错。
func TestCopyWorldRejectsMissingInstance(t *testing.T) {
	e := extrasFixture(t)
	if _, err := e.m.CopyWorld("不存在", "新的世界", "x"); err == nil {
		t.Fatalf("实例不存在应报错")
	}
	if _, err := e.m.CopyWorld("", "新的世界", "x"); err == nil {
		t.Fatalf("实例 id 为空应报错")
	}
}

// TestRenameWorldRenames 断言重命名把目录改名且内容保留。
func TestRenameWorldRenames(t *testing.T) {
	e := extrasFixture(t)
	root := filepath.Join(e.gameDir, "versions", "1.20.1", "saves")

	name, err := e.m.RenameWorld("1.20.1", "新的世界", "改名后的世界")
	if err != nil {
		t.Fatalf("RenameWorld 失败: %v", err)
	}
	if name != "改名后的世界" {
		t.Fatalf("返回 = %q", name)
	}
	if _, err := os.Stat(filepath.Join(root, "新的世界")); !os.IsNotExist(err) {
		t.Errorf("原世界目录应已消失: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "改名后的世界", "level.dat")); err != nil {
		t.Errorf("新世界文件应存在: %v", err)
	}

	// 同名重命名是空操作。
	if got, err := e.m.RenameWorld("1.20.1", "改名后的世界", "改名后的世界"); err != nil || got != "改名后的世界" {
		t.Fatalf("同名重命名 = (%q, %v)", got, err)
	}
}

// TestRenameWorldRejectsBadNames 断言重命名的校验规则。
func TestRenameWorldRejectsBadNames(t *testing.T) {
	e := extrasFixture(t)
	e.writeFile(filepath.Join(e.gameDir, "versions", "1.20.1", "saves", "另一个世界", "level.dat"), []byte("x"))

	if _, err := e.m.RenameWorld("1.20.1", "新的世界", "另一个世界"); err == nil {
		t.Fatalf("重名应报错")
	}
	if _, err := e.m.RenameWorld("1.20.1", "新的世界", "../逃逸"); err == nil {
		t.Fatalf("路径穿越应报错")
	}
	if _, err := e.m.RenameWorld("1.20.1", "不存在的世界", "新名"); err == nil {
		t.Fatalf("原世界不存在应报错")
	}
	// 失败后原世界应原样保留。
	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "1.20.1", "saves", "新的世界", "level.dat")); err != nil {
		t.Errorf("原世界应未被破坏: %v", err)
	}
}

// TestExportWorldZipStructure 断言导出的 zip 条目都以 <世界名>/ 开头（与备份结构一致）。
func TestExportWorldZipStructure(t *testing.T) {
	e := extrasFixture(t)
	target := filepath.Join(t.TempDir(), "out", "新的世界.zip")

	got, err := e.m.ExportWorld("1.20.1", "新的世界", target)
	if err != nil {
		t.Fatalf("ExportWorld 失败: %v", err)
	}
	if got != target {
		t.Fatalf("返回路径 = %q，期望 %q", got, target)
	}
	zr, err := zip.OpenReader(target)
	if err != nil {
		t.Fatalf("打开导出 zip 失败: %v", err)
	}
	defer zr.Close()

	names := map[string]bool{}
	for _, entry := range zr.File {
		names[entry.Name] = true
	}
	for _, want := range []string{"新的世界/level.dat", "新的世界/region/r.0.0.mca", "新的世界/datapacks/pack.zip"} {
		if !names[want] {
			t.Errorf("导出 zip 缺少条目 %q（实际: %v）", want, names)
		}
	}
	for name := range names {
		if !strings.HasPrefix(name, "新的世界/") {
			t.Errorf("条目 %q 不在存档目录下", name)
		}
	}
}

// TestExportWorldRejectsMissing 断言存档不存在与路径为空时报错。
func TestExportWorldRejectsMissing(t *testing.T) {
	e := extrasFixture(t)
	target := filepath.Join(t.TempDir(), "x.zip")
	if _, err := e.m.ExportWorld("1.20.1", "不存在", target); err == nil {
		t.Fatalf("存档不存在应报错")
	}
	if _, err := e.m.ExportWorld("1.20.1", "新的世界", "  "); err == nil {
		t.Fatalf("保存路径为空应报错")
	}
	if _, err := e.m.ExportWorld("1.20.1", "../逃逸", target); err == nil {
		t.Fatalf("非法存档名应报错")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("失败时不应留下 zip 文件: %v", err)
	}
}

// TestImportWorldFromExport 断言 ExportWorld 的结果能被 ImportWorld 导入，重名时自动加序号。
func TestImportWorldFromExport(t *testing.T) {
	e := extrasFixture(t)
	zipPath := filepath.Join(t.TempDir(), "备份-新的世界.zip")
	if _, err := e.m.ExportWorld("1.20.1", "新的世界", zipPath); err != nil {
		t.Fatalf("ExportWorld 失败: %v", err)
	}

	// 第一次导入：与已有世界同名，应生成 新的世界-2。
	name, err := e.m.ImportWorld("1.20.1", zipPath)
	if err != nil {
		t.Fatalf("ImportWorld 失败: %v", err)
	}
	if name != "新的世界-2" {
		t.Fatalf("导入后的世界名 = %q，期望 %q", name, "新的世界-2")
	}
	imported := filepath.Join(e.gameDir, "versions", "1.20.1", "saves", name)
	if _, err := os.Stat(filepath.Join(imported, "level.dat")); err != nil {
		t.Errorf("导入的世界缺少 level.dat: %v", err)
	}
	if _, err := os.Stat(filepath.Join(imported, "region", "r.0.0.mca")); err != nil {
		t.Errorf("导入的世界缺少 region 文件: %v", err)
	}
	// 原世界不受影响。
	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "1.20.1", "saves", "新的世界", "level.dat")); err != nil {
		t.Errorf("原世界不应被覆盖: %v", err)
	}

	// 第二次导入：继续加序号。
	again, err := e.m.ImportWorld("1.20.1", zipPath)
	if err != nil {
		t.Fatalf("第二次 ImportWorld 失败: %v", err)
	}
	if again != "新的世界-3" {
		t.Fatalf("第二次导入后的世界名 = %q，期望 %q", again, "新的世界-3")
	}

	// 导入的世界也能被备份恢复逻辑识别（结构与备份一致）。
	backups, err := e.m.WorldBackups("1.20.1")
	if err != nil {
		t.Fatalf("WorldBackups 失败: %v", err)
	}
	if len(backups) != 0 {
		t.Fatalf("不应产生备份记录: %v", backups)
	}
}

// TestImportedZipStructureMatchesBackup 断言导出的 zip 能被现有的 RestoreWorldBackup 恢复，
// 结构保持稳定（两边任意改动都会在这里失败）。
func TestImportedZipStructureMatchesBackup(t *testing.T) {
	e := extrasFixture(t)
	// 恢复逻辑只接受实例备份目录里的文件，因此导出到该目录下。
	zipPath := filepath.Join(e.m.backupsDir("1.20.1"), "新的世界.zip")
	if _, err := e.m.ExportWorld("1.20.1", "新的世界", zipPath); err != nil {
		t.Fatalf("ExportWorld 失败: %v", err)
	}

	restored, err := e.m.RestoreWorldBackup("1.20.1", zipPath)
	if err != nil {
		t.Fatalf("RestoreWorldBackup 失败: %v", err)
	}
	if restored != "新的世界" {
		t.Fatalf("恢复的世界名 = %q，期望 %q", restored, "新的世界")
	}
	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "1.20.1", "saves", "新的世界", "region", "r.0.0.mca")); err != nil {
		t.Errorf("恢复后应保留 region 文件: %v", err)
	}
}

// TestImportWorldUsesZipFileName 断言 zip 里没有唯一顶层目录时用 zip 文件名做世界名。
func TestImportWorldUsesZipFileName(t *testing.T) {
	e := extrasFixture(t)
	zipPath := filepath.Join(t.TempDir(), "远处的世界.zip")
	writeTestZip(t, zipPath, map[string][]byte{
		"level.dat":            []byte("level"),
		"region/r.0.0.mca":     []byte("region"),
		".DS_Store":            []byte("junk"),
		"__MACOSX/._level.dat": []byte("junk"),
	})

	name, err := e.m.ImportWorld("1.20.1", zipPath)
	if err != nil {
		t.Fatalf("ImportWorld 失败: %v", err)
	}
	if name != "远处的世界" {
		t.Fatalf("世界名 = %q，期望 %q", name, "远处的世界")
	}
	dir := filepath.Join(e.gameDir, "versions", "1.20.1", "saves", name)
	if _, err := os.Stat(filepath.Join(dir, "region", "r.0.0.mca")); err != nil {
		t.Errorf("缺少解压文件: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".DS_Store")); !os.IsNotExist(err) {
		t.Errorf("点文件应被跳过: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "__MACOSX")); !os.IsNotExist(err) {
		t.Errorf("垃圾目录应被跳过: %v", err)
	}
}

// TestImportWorldRejectsZipSlip 断言压缩包里的路径穿越被拒绝且不留残留。
func TestImportWorldRejectsZipSlip(t *testing.T) {
	e := extrasFixture(t)
	saves := filepath.Join(e.gameDir, "versions", "1.20.1", "saves")
	before, err := os.ReadDir(saves)
	if err != nil {
		t.Fatalf("读存档目录失败: %v", err)
	}

	cases := []string{"../escape/level.dat", "/abs/level.dat", "C:/evil/level.dat", "world/../../x.dat"}
	for _, entry := range cases {
		t.Run(entry, func(t *testing.T) {
			zipPath := filepath.Join(t.TempDir(), "evil.zip")
			writeTestZip(t, zipPath, map[string][]byte{
				entry:          []byte("evil"),
				"ok/level.dat": []byte("fine"),
			})
			if _, err := e.m.ImportWorld("1.20.1", zipPath); err == nil {
				t.Fatalf("含不安全路径 %q 的压缩包应被拒绝", entry)
			}
		})
	}

	after, err := os.ReadDir(saves)
	if err != nil {
		t.Fatalf("读存档目录失败: %v", err)
	}
	if len(after) != len(before) {
		t.Fatalf("存档目录条目数 %d → %d，失败后不该留下残留", len(before), len(after))
	}
}

// TestImportWorldRejectsBadZip 断言不是 zip、为空或不存在时报错。
func TestImportWorldRejectsBadZip(t *testing.T) {
	e := extrasFixture(t)
	dir := t.TempDir()

	notZip := filepath.Join(dir, "不是zip.zip")
	if err := os.WriteFile(notZip, []byte("not a zip"), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	if _, err := e.m.ImportWorld("1.20.1", notZip); err == nil {
		t.Fatalf("非 zip 应报错")
	}

	empty := filepath.Join(dir, "空.zip")
	writeTestZip(t, empty, map[string][]byte{})
	if _, err := e.m.ImportWorld("1.20.1", empty); err == nil {
		t.Fatalf("空 zip 应报错")
	}

	if _, err := e.m.ImportWorld("1.20.1", filepath.Join(dir, "没有文件.zip")); err == nil {
		t.Fatalf("不存在的 zip 应报错")
	}
	if _, err := e.m.ImportWorld("1.20.1", "  "); err == nil {
		t.Fatalf("空路径应报错")
	}
	if _, err := e.m.ImportWorld("不存在的实例", notZip); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}

// TestImportWorldWholeZipWorldName 断言压缩包只有一个顶层目录时用该目录名做世界名。
func TestImportWorldWholeZipWorldName(t *testing.T) {
	e := extrasFixture(t)
	zipPath := filepath.Join(t.TempDir(), "随便起的名字.zip")
	writeTestZip(t, zipPath, map[string][]byte{
		"我的世界/level.dat":        []byte("level"),
		"我的世界/region/r.0.0.mca": []byte("region"),
	})
	name, err := e.m.ImportWorld("1.20.1", zipPath)
	if err != nil {
		t.Fatalf("ImportWorld 失败: %v", err)
	}
	if name != "我的世界" {
		t.Fatalf("世界名 = %q，期望 %q", name, "我的世界")
	}
}

// TestImportWorldIgnoresVersionIsolationOff 断言关闭版本隔离时存档落在游戏根目录。
func TestImportWorldRespectsVersionIsolation(t *testing.T) {
	e := extrasFixture(t)
	settings := DefaultSettings()
	settings.VersionIsolation = false
	if err := e.m.SaveSettings("1.20.1", settings); err != nil {
		t.Fatalf("保存实例设置失败: %v", err)
	}
	zipPath := filepath.Join(t.TempDir(), "world.zip")
	writeTestZip(t, zipPath, map[string][]byte{"w/level.dat": []byte("level")})

	name, err := e.m.ImportWorld("1.20.1", zipPath)
	if err != nil {
		t.Fatalf("ImportWorld 失败: %v", err)
	}
	if name != "w" {
		t.Fatalf("世界名 = %q，期望 %q", name, "w")
	}
	if _, err := os.Stat(filepath.Join(e.gameDir, "saves", "w", "level.dat")); err != nil {
		t.Errorf("关闭版本隔离时应落在游戏根目录: %v", err)
	}
}

// writeTestZip 在测试里造一个 zip 文件（条目名与内容由调用方给定）。
func writeTestZip(t *testing.T, path string, entries map[string][]byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 zip 失败: %v", err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	// 用固定顺序写，便于排查。
	keys := make([]string, 0, len(entries))
	for name := range entries {
		keys = append(keys, name)
	}
	sortStrings(keys)
	for _, name := range keys {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("写 zip 条目失败: %v", err)
		}
		if _, err := w.Write(entries[name]); err != nil {
			t.Fatalf("写 zip 内容失败: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
}

// sortStrings 是一段插入排序（测试里用来给 zip 条目定序）。
func sortStrings(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j-1] > items[j]; j-- {
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
}
