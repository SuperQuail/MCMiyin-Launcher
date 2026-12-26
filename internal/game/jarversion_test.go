package game

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// writeTestJar 写一个带指定条目的 jar 文件。
func writeTestJar(t *testing.T, path string, entries map[string][]byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建 jar 目录失败: %v", err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 jar 失败: %v", err)
	}
	writer := zip.NewWriter(file)
	for name, data := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatalf("创建 jar 条目 %q 失败: %v", name, err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatalf("写入 jar 条目 %q 失败: %v", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("关闭 jar 失败: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("关闭 jar 文件失败: %v", err)
	}
}

// testClassStrings 造一个只含给定 Utf8 常量的最小 class 文件。
func testClassStrings(t *testing.T, values ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.BigEndian, uint32(javaClassMagic)); err != nil {
		t.Fatalf("写 class 魔数失败: %v", err)
	}
	for _, value := range []uint16{0, 52} {
		if err := binary.Write(&buf, binary.BigEndian, value); err != nil {
			t.Fatalf("写 class 版本失败: %v", err)
		}
	}
	if err := binary.Write(&buf, binary.BigEndian, uint16(len(values)+1)); err != nil {
		t.Fatalf("写常量池计数失败: %v", err)
	}
	for _, value := range values {
		buf.WriteByte(1)
		if err := binary.Write(&buf, binary.BigEndian, uint16(len(value))); err != nil {
			t.Fatalf("写常量长度失败: %v", err)
		}
		buf.WriteString(value)
	}
	return buf.Bytes()
}

func TestDetectJarGameVersionFromVersionJSON(t *testing.T) {
	tests := []struct {
		name string
		id   string
		want string
	}{
		{name: "正式版", id: "1.20.5", want: "1.20.5"},
		{name: "带后缀", id: "1.20.4 / 1.20.4", want: "1.20.4"},
		{name: "空 id", id: "", want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			jar := filepath.Join(t.TempDir(), "client.jar")
			writeTestJar(t, jar, map[string][]byte{
				jarVersionJSONEntry: []byte(`{"id":"` + tc.id + `"}`),
			})
			if got := detectJarGameVersion(jar); got != tc.want {
				t.Errorf("detectJarGameVersion = %q，期望 %q", got, tc.want)
			}
		})
	}
}

func TestDetectJarGameVersionFromMinecraftClass(t *testing.T) {
	tests := []struct {
		name   string
		marker string
		want   string
	}{
		{name: "正式版", marker: "Minecraft Minecraft 1.7.10", want: "1.7.10"},
		{name: "Beta", marker: "Minecraft Minecraft Beta 1.7.3", want: "b1.7.3"},
		{name: "Alpha", marker: "Minecraft Minecraft Alpha v1.0.16", want: "a1.0.16"},
		{name: "RC 无法区分", marker: "Minecraft Minecraft RC1", want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			jar := filepath.Join(t.TempDir(), "client.jar")
			writeTestJar(t, jar, map[string][]byte{
				minecraftClassEntry: testClassStrings(t, tc.marker),
			})
			if got := detectJarGameVersion(jar); got != tc.want {
				t.Errorf("detectJarGameVersion = %q，期望 %q", got, tc.want)
			}
		})
	}
}

func TestDetectJarGameVersionFallsBackToServerClass(t *testing.T) {
	jar := filepath.Join(t.TempDir(), "client.jar")
	writeTestJar(t, jar, map[string][]byte{
		minecraftClassEntry: testClassStrings(t, "Minecraft Minecraft RC1"),
		minecraftServerEntry: testClassStrings(
			t,
			"other",
			"1.12.2",
			"Can't keep up! Is the server overloaded?",
		),
	})
	if got := detectJarGameVersion(jar); got != "1.12.2" {
		t.Errorf("detectJarGameVersion = %q，期望退回服务端常量 1.12.2", got)
	}
}

func TestDetectJarGameVersionIgnoresMalformedJar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.jar")
	if err := os.WriteFile(path, []byte("not a zip"), 0o644); err != nil {
		t.Fatalf("写坏 jar 失败: %v", err)
	}
	if got := detectJarGameVersion(path); got != "" {
		t.Errorf("坏 jar 应识别失败，得到 %q", got)
	}
}

// TestScanRenamedVanillaKeepsGameVersion 断言重命名原版实例后副标题仍显示
// 客户端 jar 里的真实游戏版本，而不是实例名。
func TestScanRenamedVanillaKeepsGameVersion(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "wwww", "", `{"id": "wwww"}`)
	writeTestJar(t, filepath.Join(root, "wwww", "wwww.jar"), map[string][]byte{
		jarVersionJSONEntry: []byte(`{"id":"1.20.5"}`),
	})

	inst := scanOne(t, root, "wwww")
	if inst.Name != "wwww" {
		t.Errorf("Name = %q，期望实例名 wwww", inst.Name)
	}
	if inst.Version != "1.20.5" {
		t.Errorf("Version = %q，期望 jar 内的 1.20.5", inst.Version)
	}
}

// TestScanDetectedVersionStripsLoaderPrefix 断言加载器版本号去掉的是客户端 jar
// 识别出的游戏版本前缀；实例名被改掉时也不会把前缀留在版本号里。
func TestScanDetectedVersionStripsLoaderPrefix(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "wwww", "", `{
		"id": "wwww",
		"libraries": [
			{"name": "net.minecraftforge:forge:1.20.5-47.2.0"},
			{"name": "optifine:OptiFine:1.20.5_HD_U_I6"}
		]
	}`)
	writeTestJar(t, filepath.Join(root, "wwww", "wwww.jar"), map[string][]byte{
		jarVersionJSONEntry: []byte(`{"id":"1.20.5"}`),
	})

	inst := scanOne(t, root, "wwww")
	if inst.Version != "1.20.5" {
		t.Errorf("Version = %q，期望 1.20.5", inst.Version)
	}
	if inst.Loader != loaderForge {
		t.Errorf("Loader = %q，期望 forge", inst.Loader)
	}
	if inst.LoaderVersion != "47.2.0" {
		t.Errorf("LoaderVersion = %q，期望去掉游戏版本前缀的 47.2.0", inst.LoaderVersion)
	}
	if inst.OptiFine != "HD_U_I6" {
		t.Errorf("OptiFine = %q，期望 HD_U_I6", inst.OptiFine)
	}
}

// TestScanUsesJarFieldForGameVersion 断言版本 JSON 的 jar 指向另一版本时，
// 游戏版本从它指向的客户端 jar 识别（与启动时的客户端 jar 选择一致）。
func TestScanUsesJarFieldForGameVersion(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "base", "", `{"id": "base"}`)
	writeTestJar(t, filepath.Join(root, "base", "base.jar"), map[string][]byte{
		jarVersionJSONEntry: []byte(`{"id":"1.20.5"}`),
	})
	writeInstanceJSON(t, root, "custom", "", `{"id": "custom", "jar": "base"}`)

	inst := scanOne(t, root, "custom")
	if inst.Version != "1.20.5" {
		t.Errorf("Version = %q，期望 jar 字段指向的 1.20.5", inst.Version)
	}
}
