package install

import (
	"context"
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

// TestExtractNativesKeepsExistingFile 目标已是同样大小的普通文件时跳过重写。
//
// 现代版本 JSON 会把 natives-windows / natives-windows-x86 等变体都列进来，
// 先解出来的那份要留在原地（对齐 HMCL 的 setReplaceExistentFile(false)）；
// 大小不匹配则说明上次未写完，应当重新解压。
func TestExtractNativesKeepsExistingFile(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "natives.jar")
	body := buildZip(t, []zipEntry{
		{"keep.dll", "first-bytes"},
		{"broken.dll", "full-bytes"},
	})
	if err := os.WriteFile(zipPath, body, 0o644); err != nil {
		t.Fatalf("写入压缩包失败: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "natives")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatalf("创建解压目录失败: %v", err)
	}
	// 同名的另一份（大小相同）：应当被保留。
	if err := os.WriteFile(filepath.Join(dest, "keep.dll"), []byte("other-bytes"), 0o644); err != nil {
		t.Fatalf("准备文件失败: %v", err)
	}
	// 上次写了一半的文件（大小不同）：应当被重新解压覆盖。
	if err := os.WriteFile(filepath.Join(dest, "broken.dll"), []byte("hal"), 0o644); err != nil {
		t.Fatalf("准备文件失败: %v", err)
	}

	if err := extractNatives(zipPath, dest, nil); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	assertFile(t, filepath.Join(dest, "keep.dll"), []byte("other-bytes"))
	assertFile(t, filepath.Join(dest, "broken.dll"), []byte("full-bytes"))
}

// TestNativeDescriptors 检查当前平台的 natives 描述符集合。
//
// 键依次是「无架构后缀」「架构及其别名」「位数」，变体是 "" / native / natives。
func TestNativeDescriptors(t *testing.T) {
	got := nativeDescriptors("windows", "x86_64", "64")
	want := []string{
		"windows", "native-windows", "natives-windows",
		"windows-x86_64", "native-windows-x86_64", "natives-windows-x86_64",
		"windows-amd64", "native-windows-amd64", "natives-windows-amd64",
		"windows-x64", "native-windows-x64", "natives-windows-x64",
		"windows-64", "native-windows-64", "natives-windows-64",
	}
	if len(got) != len(want) {
		t.Fatalf("描述符数量不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 个描述符 = %q，期望 %q（全部: %v）", i, got[i], want[i], got)
		}
	}

	// 其它架构的 natives 描述符不在集合里：x86_64 主机不会挑中 arm64 / x86 的包。
	for _, unwanted := range []string{"natives-windows-x86", "natives-windows-arm64"} {
		if acceptedNativeClassifier(unwanted, got) {
			t.Errorf("x86_64 主机不该接受 %q", unwanted)
		}
	}
	if !acceptedNativeClassifier("natives-windows-x86_64", got) {
		t.Errorf("x86_64 主机应当接受 natives-windows-x86_64")
	}

	// macOS 的现代分类器写作 natives-macos，与 rules 里的 osx 不同。
	mac := nativeDescriptors(osOSX, "arm64", "64")
	if !acceptedNativeClassifier("natives-macos", mac) || !acceptedNativeClassifier("natives-macos-arm64", mac) {
		t.Errorf("macOS 描述符集合里应包含 natives-macos 与 natives-macos-arm64: %v", mac)
	}
	if acceptedNativeClassifier("natives-macos-x86_64", mac) {
		t.Errorf("arm64 主机不该接受 natives-macos-x86_64")
	}
}

// TestNativeClassifierEntry 检查 classifiers 键的挑选规则。
func TestNativeClassifierEntry(t *testing.T) {
	descriptors := nativeDescriptors("windows", "x86_64", "64")
	dl := downloadInfo{Path: "a/b.jar"}

	t.Run("natives-windows", func(t *testing.T) {
		classifiers := map[string]downloadInfo{"natives-windows": dl}
		cls, got, ok := nativeClassifierEntry(classifiers, descriptors)
		if !ok || cls != "natives-windows" || got.Path != "a/b.jar" {
			t.Fatalf("应当选中 natives-windows，实际 cls=%q ok=%v", cls, ok)
		}
	})

	t.Run("native-windows 单数写法也认", func(t *testing.T) {
		classifiers := map[string]downloadInfo{"native-windows": dl}
		cls, _, ok := nativeClassifierEntry(classifiers, descriptors)
		if !ok || cls != "native-windows" {
			t.Fatalf("应当选中 native-windows，实际 cls=%q ok=%v", cls, ok)
		}
	})

	t.Run("带位数后缀", func(t *testing.T) {
		classifiers := map[string]downloadInfo{"natives-windows-64": dl}
		cls, _, ok := nativeClassifierEntry(classifiers, descriptors)
		if !ok || cls != "natives-windows-64" {
			t.Fatalf("应当选中 natives-windows-64，实际 cls=%q ok=%v", cls, ok)
		}
	})

	t.Run("异平台的键不选", func(t *testing.T) {
		classifiers := map[string]downloadInfo{"natives-linux": dl, "natives-osx": dl}
		if cls, _, ok := nativeClassifierEntry(classifiers, descriptors); ok {
			t.Fatalf("异平台的键不该被选中，实际 %q", cls)
		}
	})

	t.Run("不以 native 开头的键不算原生库", func(t *testing.T) {
		classifiers := map[string]downloadInfo{"windows": dl, "windows-64": dl}
		if cls, _, ok := nativeClassifierEntry(classifiers, descriptors); ok {
			t.Fatalf("普通描述符键不该算原生库，实际 %q", cls)
		}
	})

	t.Run("没有 classifiers", func(t *testing.T) {
		if _, _, ok := nativeClassifierEntry(nil, descriptors); ok {
			t.Fatal("空 classifiers 不该命中")
		}
	})
}

// TestNativeDescriptorInName 检查从文件名里认原生库。
func TestNativeDescriptorInName(t *testing.T) {
	cases := []struct {
		name   string
		prefix string
		want   string
		ok     bool
	}{
		{name: "lwjgl-3.3.3-natives-windows", prefix: "natives-windows", want: "natives-windows", ok: true},
		{name: "lwjgl-3.3.3-natives-windows-x86", prefix: "natives-windows", want: "natives-windows-x86", ok: true},
		{name: "lwjgl-3.3.3-natives-windows-arm64", prefix: "natives-windows", want: "natives-windows-arm64", ok: true},
		{name: "natives-windows", prefix: "natives-windows", want: "natives-windows", ok: true},
		{name: "lwjgl-3.3.3-natives-linux", prefix: "natives-windows", want: "", ok: false},
		{name: "lwjgl-3.3.3", prefix: "natives-windows", want: "", ok: false},
		// 前面不是 '-'：不算原生库（避免误伤 xnatives-windows 这类写法）。
		{name: "xnatives-windows", prefix: "natives-windows", want: "", ok: false},
		// 后面既不是结尾也不是 '-'。
		{name: "lwjgl-3.3.3-natives-windowsx", prefix: "natives-windows", want: "", ok: false},
	}
	for _, c := range cases {
		got, ok := nativeDescriptorInName(c.name, c.prefix)
		if ok != c.ok || got != c.want {
			t.Errorf("nativeDescriptorInName(%q, %q) = (%q, %v)，期望 (%q, %v)",
				c.name, c.prefix, got, ok, c.want, c.ok)
		}
	}
}

// TestMatchesNativeDescriptor 检查 Maven 分类器的匹配。
func TestMatchesNativeDescriptor(t *testing.T) {
	cases := map[string]bool{
		"natives-windows":       true,
		"natives-windows-x86":   true,
		"natives-windows-arm64": true,
		"natives-linux":         false,
		"natives-macos":         false,
		"natives-windowsx":      false,
		"":                      false,
		"natives":               false,
	}
	for classifier, want := range cases {
		if got := matchesNativeDescriptor(classifier, "natives-windows"); got != want {
			t.Errorf("matchesNativeDescriptor(%q) = %v，期望 %v", classifier, got, want)
		}
	}
}

// TestNativesPlanModern 现代格式（1.19+）的原生库靠 artifact 认出来，异平台的跳过。
func TestNativesPlanModern(t *testing.T) {
	gameDir := filepath.Join(t.TempDir(), ".minecraft")
	inst := NewInstaller(gameDir, newFakeFetcher(), Options{})
	platform := hostOS()
	nativePrefix := nativeArtifactPrefix(platform)

	v := versionJSON{
		ID: "1.20.1",
		Libraries: []library{
			{
				// 现代写法：分类器就是 natives-<平台>。
				Name: "org.lwjgl:lwjgl:3.3.3:" + nativePrefix,
				Rules: []rule{{
					Action: actionAllow,
					OS:     &ruleOS{Name: platform},
				}},
				Downloads: libraryDownloads{Artifact: &downloadInfo{
					Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-" + nativePrefix + ".jar",
					SHA1: "aa",
				}},
			},
			{
				// 现代写法但没写分类器：靠文件名认。
				Name: "org.lwjgl:lwjgl-glfw:3.3.3",
				Downloads: libraryDownloads{Artifact: &downloadInfo{
					Path: "org/lwjgl/lwjgl-glfw/3.3.3/lwjgl-glfw-3.3.3-" + nativePrefix + ".jar",
					SHA1: "bb",
				}},
			},
			{
				// 异平台的原生库：rules 直接排除。
				Name: "org.lwjgl:lwjgl:3.3.3:natives-other",
				Rules: []rule{{
					Action: actionAllow,
					OS:     &ruleOS{Name: "不存在的系统"},
				}},
				Downloads: libraryDownloads{Artifact: &downloadInfo{
					Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-other.jar",
				}},
			},
			{
				// 普通依赖库：不是原生库。
				Name: "com.example:common:1.0",
				Downloads: libraryDownloads{Artifact: &downloadInfo{
					Path: "com/example/common/1.0/common-1.0.jar",
				}},
			},
		},
	}

	tasks, err := inst.nativesPlan(v)
	if err != nil {
		t.Fatalf("计算 natives 计划失败: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("应当有 2 个原生库，实际 %d 个: %+v", len(tasks), tasks)
	}
	if tasks[0].classifier != nativePrefix {
		t.Errorf("第一个分类器 = %q，期望 %s", tasks[0].classifier, nativePrefix)
	}
	if want := filepath.Join(gameDir, "libraries", "org", "lwjgl", "lwjgl", "3.3.3",
		"lwjgl-3.3.3-"+nativePrefix+".jar"); tasks[0].dest != want {
		t.Errorf("第一个解压源 = %q，期望 %q", tasks[0].dest, want)
	}
	if tasks[1].classifier != nativePrefix {
		t.Errorf("第二个分类器 = %q，期望 %s", tasks[1].classifier, nativePrefix)
	}
	// artifact 没有 url 时按 Maven 仓库地址推导。
	if want := DefaultLibraryBase + "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-" + nativePrefix + ".jar"; tasks[0].url != want {
		t.Errorf("第一个下载地址 = %q，期望 %q", tasks[0].url, want)
	}
}

// TestInstallModernNatives 现代格式的原生库要解压到 versions/<id>/natives/，
// 异平台的那条既不下载也不解压，且 libraries 阶段已下载的包在 natives 阶段不重复下载。
func TestInstallModernNatives(t *testing.T) {
	f := newFixture(t)
	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	nativesDir := f.path("versions/1.20.1/natives")
	// 现代写法（artifact 分类器是 natives-<平台>）。
	assertFile(t, filepath.Join(nativesDir, modernNativesEntryName), []byte("modern-native-bytes"))
	// classifiers 键的老式原生库。
	assertFile(t, filepath.Join(nativesDir, "classifier-native.dll"), []byte("classifier-native-bytes"))
	// 老式 natives 映射的那份照旧。
	assertFile(t, filepath.Join(nativesDir, nativesEntryName), []byte("native-bytes"))
	assertNoFile(t, filepath.Join(nativesDir, "META-INF"))

	// 异平台的原生库：不下也不解压。
	if f.fetcher.requested(f.urlModernOther) {
		t.Fatal("被 rules 排除的原生库不应发起下载")
	}
	assertNoFile(t, f.path("libraries/"+f.libPathModernOther))

	// 现代原生库的 jar 在 libraries 阶段已下载一次，natives 阶段不重复请求。
	modernCalls := f.fetcher.callsFor(f.urlModernNatives)
	if len(modernCalls) != 1 {
		t.Fatalf("现代原生库应当只下载 1 次（libraries 阶段），实际 %d 次", len(modernCalls))
	}
	if modernCalls[0].Dest != f.path("libraries/"+f.libPathModernNatives) {
		t.Fatalf("现代原生库的落盘路径不对: %s", modernCalls[0].Dest)
	}

	// classifiers 键原生库：artifact 与分类器包是两个不同的文件，各下一次。
	if calls := f.fetcher.callsFor(f.urlClassifierNativeZip); len(calls) != 1 {
		t.Fatalf("classifiers 键的分类器包应当下载 1 次，实际 %d 次", len(calls))
	}
	if calls := f.fetcher.callsFor(f.urlClassifierNativeArtifact); len(calls) != 1 {
		t.Fatalf("classifiers 键原生库的 artifact 应当下载 1 次，实际 %d 次", len(calls))
	}
}

// TestNativesPackageReady 检查「包已就位」的判定。
func TestNativesPackageReady(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "native.jar")
	body := []byte("native-jar-bytes")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatalf("准备文件失败: %v", err)
	}

	if !nativesPackageReady(path, "") {
		t.Error("文件在且没给 sha1 时应当认为已就位")
	}
	if !nativesPackageReady(path, sha1HexOf(body)) {
		t.Error("sha1 对得上时应当认为已就位")
	}
	if nativesPackageReady(path, sha1HexOf([]byte("别的文件"))) {
		t.Error("sha1 对不上时应当重新下载")
	}
	if nativesPackageReady(filepath.Join(dir, "缺失.jar"), "") {
		t.Error("文件不存在时不该认为已就位")
	}
	if nativesPackageReady(dir, "") {
		t.Error("目录不该被当成已就位的包")
	}
}
