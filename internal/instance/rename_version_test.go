package instance

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

// writeVersionedClientJar 写一个内置 version.json 的客户端 jar。
func writeVersionedClientJar(t *testing.T, path, version string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建客户端 jar 失败: %v", err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create("version.json")
	if err != nil {
		t.Fatalf("创建 version.json 条目失败: %v", err)
	}
	if _, err := entry.Write([]byte(`{"id":"` + version + `"}`)); err != nil {
		t.Fatalf("写入 version.json 失败: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("关闭 jar 失败: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("关闭客户端 jar 失败: %v", err)
	}
}

// TestRenameVanillaKeepsGameVersion 断言重命名原版实例后，详情里的实例名是
// 新名称，而游戏版本仍取自客户端 jar 内的真实版本号。
func TestRenameVanillaKeepsGameVersion(t *testing.T) {
	e := newTestEnv(t)
	e.writeVersion("1.20.5", vanillaVersion("1.20.5"))
	writeVersionedClientJar(
		t,
		filepath.Join(e.gameDir, "versions", "1.20.5", "1.20.5.jar"),
		"1.20.5",
	)

	if err := e.m.Rename("1.20.5", "wwww"); err != nil {
		t.Fatalf("Rename 失败: %v", err)
	}

	detail, err := e.m.Detail("wwww")
	if err != nil {
		t.Fatalf("Detail 失败: %v", err)
	}
	if detail.Instance.Name != "wwww" {
		t.Errorf("Instance.Name = %q，期望新实例名 wwww", detail.Instance.Name)
	}
	if detail.Instance.Version != "1.20.5" {
		t.Errorf("Instance.Version = %q，期望客户端 jar 内的 1.20.5", detail.Instance.Version)
	}
}
