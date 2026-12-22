package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExtractNatives 检查解压时跳过的条目与保留的条目。
func TestExtractNatives(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "natives.jar")
	body := buildZip(t, []zipEntry{
		{"META-INF/MANIFEST.MF", "manifest"},
		{"META-INF/versions/9/A.class", "class"},
		{"excluded/secret.txt", "secret"},
		{"excluded/nested/deep.txt", "deep"},
		{"test-native.dll", "native"},
		{"sub/dir/helper.dll", "helper"},
	})
	if err := os.WriteFile(zipPath, body, 0o644); err != nil {
		t.Fatalf("写入压缩包失败: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "natives")

	if err := extractNatives(zipPath, dest, []string{"excluded/", "META-INF/"}); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	assertFile(t, filepath.Join(dest, "test-native.dll"), []byte("native"))
	assertFile(t, filepath.Join(dest, "sub", "dir", "helper.dll"), []byte("helper"))
	assertNoFile(t, filepath.Join(dest, "META-INF"))
	assertNoFile(t, filepath.Join(dest, "excluded"))
}

// TestExtractNativesExcludeByPrefix 检查 extract.exclude 的前缀匹配与分隔符归一化。
func TestExtractNativesExcludeByPrefix(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "natives.jar")
	body := buildZip(t, []zipEntry{
		{"A/B/keep.txt", "keep"},
		{"A/B/skip.txt", "skip"},
		{"other.txt", "other"},
	})
	if err := os.WriteFile(zipPath, body, 0o644); err != nil {
		t.Fatalf("写入压缩包失败: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "natives")
	// 用反斜杠写法验证分隔符会被统一。
	if err := extractNatives(zipPath, dest, []string{`A\B\skip.txt`}); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	assertFile(t, filepath.Join(dest, "A", "B", "keep.txt"), []byte("keep"))
	assertFile(t, filepath.Join(dest, "other.txt"), []byte("other"))
	assertNoFile(t, filepath.Join(dest, "A", "B", "skip.txt"))
}

// TestExtractNativesEmptyExcludes 没有排除规则时只跳过 META-INF 与目录条目。
func TestExtractNativesEmptyExcludes(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "natives.jar")
	body := buildZip(t, []zipEntry{
		{"dir/", ""},
		{"dir/file.dll", "dll"},
		{"META-INF/MANIFEST.MF", "manifest"},
	})
	if err := os.WriteFile(zipPath, body, 0o644); err != nil {
		t.Fatalf("写入压缩包失败: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "natives")
	if err := extractNatives(zipPath, dest, nil); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	assertFile(t, filepath.Join(dest, "dir", "file.dll"), []byte("dll"))
	assertNoFile(t, filepath.Join(dest, "META-INF"))
}

// TestExtractNativesRejectsZipSlip 拒绝绝对路径与「..」条目，且不会写到目标目录外。
func TestExtractNativesRejectsZipSlip(t *testing.T) {
	cases := []struct {
		name  string
		entry string
	}{
		{name: "父目录穿越", entry: "../evil.txt"},
		{name: "深层穿越", entry: "sub/../../evil.txt"},
		{name: "绝对路径", entry: "/evil.txt"},
		{name: "盘符路径", entry: "C:/evil.txt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			zipPath := filepath.Join(root, "evil.jar")
			body := buildZip(t, []zipEntry{{c.entry, "evil"}})
			if err := os.WriteFile(zipPath, body, 0o644); err != nil {
				t.Fatalf("写入压缩包失败: %v", err)
			}
			dest := filepath.Join(root, "natives")
			err := extractNatives(zipPath, dest, nil)
			if err == nil {
				t.Fatal("非法条目应当被拒绝")
			}
			if !strings.Contains(err.Error(), "非法") {
				t.Fatalf("错误信息应当说明条目非法，实际: %v", err)
			}
			assertNoFile(t, filepath.Join(root, "evil.txt"))
			assertNoFile(t, filepath.Join(dest, "evil.txt"))
		})
	}
}

// TestExtractNativesBrokenZip 不是 zip 的文件应当报错。
func TestExtractNativesBrokenZip(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "natives.jar")
	if err := os.WriteFile(zipPath, []byte("not a zip"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	if err := extractNatives(zipPath, t.TempDir(), nil); err == nil {
		t.Fatal("损坏的压缩包应当报错")
	}
}

// TestSafeZipEntry 检查条目安全判定本身。
func TestSafeZipEntry(t *testing.T) {
	cases := map[string]bool{
		"a/b.dll":        true,
		"a.dll":          true,
		"../a.dll":       false,
		"a/../b.dll":     false,
		"/a.dll":         false,
		"C:/a.dll":       false,
		"":               false,
		"a/b/../c/d.dll": false,
	}
	for name, want := range cases {
		if got := safeZipEntry(name); got != want {
			t.Fatalf("safeZipEntry(%q) = %v，期望 %v", name, got, want)
		}
	}
}

// TestMatchesAnyPrefix 检查排除前缀匹配。
func TestMatchesAnyPrefix(t *testing.T) {
	prefixes := []string{"META-INF/", `excluded\`, "", "  "}
	if !matchesAnyPrefix("META-INF/x.txt", prefixes) {
		t.Fatal("应当命中 META-INF/ 前缀")
	}
	if !matchesAnyPrefix("excluded/a.txt", prefixes) {
		t.Fatal("反斜杠前缀应当被归一化后命中")
	}
	if matchesAnyPrefix("normal/a.txt", prefixes) {
		t.Fatal("不该命中的条目被命中了")
	}
}
