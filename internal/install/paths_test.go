package install

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestResolveUnder 检查相对路径拼接与越界拒绝。
func TestResolveUnder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "libraries")

	got, err := resolveUnder(root, "com/example/lib/1.0/lib-1.0.jar")
	if err != nil {
		t.Fatalf("正常路径不该报错: %v", err)
	}
	want := filepath.Join(root, "com", "example", "lib", "1.0", "lib-1.0.jar")
	if got != want {
		t.Fatalf("解析结果不符：期望 %q，实际 %q", want, got)
	}

	bad := []string{
		"",
		".",
		"../evil.jar",
		"a/../../evil.jar",
		"/etc/passwd",
		"C:/evil.jar",
		`C:\evil.jar`,
	}
	for _, rel := range bad {
		if _, err := resolveUnder(root, rel); err == nil {
			t.Fatalf("非法路径 %q 应当被拒绝", rel)
		}
	}
}

// TestMavenPath 检查 Maven 坐标 → 仓库相对路径。
func TestMavenPath(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"com.example:lib:1.0", "com/example/lib/1.0/lib-1.0.jar"},
		{"org.lwjgl:lwjgl:3.3.1", "org/lwjgl/lwjgl/3.3.1/lwjgl-3.3.1.jar"},
		{"com.example:lib:1.0:natives-windows", "com/example/lib/1.0/lib-1.0-natives-windows.jar"},
		{"com.example:lib:1.0@zip", "com/example/lib/1.0/lib-1.0.zip"},
		{"com.example:lib:1.0:natives-windows@zip", "com/example/lib/1.0/lib-1.0-natives-windows.zip"},
		{"com.example:lib:1.0@", "com/example/lib/1.0/lib-1.0.jar"},
		{"", ""},
		{"com.example:lib", ""},
		{"a::1.0", ""},
		{"com.example:lib:1.0:extra:more", "com/example/lib/1.0/lib-1.0-extra.jar"},
	}
	for _, c := range cases {
		if got := mavenPath(c.name); got != c.want {
			t.Fatalf("mavenPath(%q) = %q，期望 %q", c.name, got, c.want)
		}
	}
}

// TestMavenPathWithClassifier 检查追加分类器后的路径推导。
func TestMavenPathWithClassifier(t *testing.T) {
	got := mavenPathWithClassifier("com.example:native:1.0", "natives-windows")
	want := "com/example/native/1.0/native-1.0-natives-windows.jar"
	if got != want {
		t.Fatalf("解析结果不符：期望 %q，实际 %q", want, got)
	}
	// 坐标里已经带分类器时，用新分类器替换而不是叠加。
	got = mavenPathWithClassifier("com.example:native:1.0:old", "natives-linux")
	want = "com/example/native/1.0/native-1.0-natives-linux.jar"
	if got != want {
		t.Fatalf("替换分类器后的结果不符：期望 %q，实际 %q", want, got)
	}
	if got := mavenPathWithClassifier("com.example:native:1.0", ""); got != "" {
		t.Fatalf("空分类器应当返回空串，实际 %q", got)
	}
	if got := mavenPathWithClassifier("", "natives-windows"); got != "" {
		t.Fatalf("空坐标应当返回空串，实际 %q", got)
	}
}

// TestMavenClassifier 检查 Maven 坐标第 4 段（分类器）的解析。
func TestMavenClassifier(t *testing.T) {
	cases := map[string]string{
		"org.lwjgl:lwjgl:3.3.3:natives-windows":     "natives-windows",
		"org.lwjgl:lwjgl:3.3.3:natives-windows-x86": "natives-windows-x86",
		"org.lwjgl:lwjgl:3.3.3:natives-windows@zip": "natives-windows",
		"org.lwjgl:lwjgl:3.3.3":                     "",
		"org.lwjgl:lwjgl":                           "",
		"":                                          "",
		"  org.lwjgl:lwjgl:3.3.3:natives-linux  ":   "natives-linux",
		"org.lwjgl:lwjgl:3.3.3::extra":              "",
	}
	for name, want := range cases {
		if got := mavenClassifier(name); got != want {
			t.Errorf("mavenClassifier(%q) = %q，期望 %q", name, got, want)
		}
	}
}

// TestValidVersionID 检查版本 id 的合法性判定。
func TestValidVersionID(t *testing.T) {
	valid := []string{"1.20.1", "1.20.1-forge-47.2.0", "24w99a", "1.7.10", "b1.7.3"}
	for _, id := range valid {
		if !validVersionID(id) {
			t.Fatalf("合法 id %q 被误判为非法", id)
		}
	}
	invalid := []string{"", ".", "..", "a/b", `a\b`, "C:evil", "1..2", "a\x00b"}
	for _, id := range invalid {
		if validVersionID(id) {
			t.Fatalf("非法 id %q 被误判为合法", id)
		}
	}
}

// TestValidAssetHash 检查资源对象 hash 的合法性判定。
func TestValidAssetHash(t *testing.T) {
	good := sha1HexOf([]byte("asset"))
	if !validAssetHash(good) {
		t.Fatalf("合法 hash %q 被误判为非法", good)
	}
	for _, bad := range []string{"", "a", "zz", "AB", "abc/def", "../abc"} {
		if bad == "AB" {
			// 大写十六进制同样合法。
			if !validAssetHash(bad) {
				t.Fatalf("大写 hex %q 应当合法", bad)
			}
			continue
		}
		if validAssetHash(bad) {
			t.Fatalf("非法 hash %q 被误判为合法", bad)
		}
	}
}

// TestLibraryPlanFallsBackToMaven 检查 artifact.url / path 缺失时用 name 推导。
func TestLibraryPlanFallsBackToMaven(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	v := versionJSON{Libraries: []library{
		{Name: "com.example:no-url:1.0", Downloads: libraryDownloads{Artifact: &downloadInfo{
			Path: "com/example/no-url/1.0/no-url-1.0.jar",
		}}},
		{Name: "com.example:only-name:2.0"},
		{Name: "com.example:no-path:3.0", Downloads: libraryDownloads{Artifact: &downloadInfo{
			URL: "https://example.invalid/no-path.jar",
		}}},
		{Name: "不是坐标"},
	}}
	plan, err := inst.libraryPlan(v)
	if err != nil {
		t.Fatalf("计算依赖库清单失败: %v", err)
	}
	if len(plan) != 3 {
		t.Fatalf("应当有 3 个可下载的库，实际 %d 个", len(plan))
	}
	if plan[0].url != DefaultLibraryBase+"com/example/no-url/1.0/no-url-1.0.jar" {
		t.Fatalf("artifact.url 为空时应当走 libraries.minecraft.net，实际 %q", plan[0].url)
	}
	if plan[1].url != DefaultLibraryBase+"com/example/only-name/2.0/only-name-2.0.jar" {
		t.Fatalf("只有 name 时应当用 Maven 坐标推导，实际 %q", plan[1].url)
	}
	if plan[1].dest != filepath.Join(f.gameDir, "libraries", "com", "example", "only-name", "2.0", "only-name-2.0.jar") {
		t.Fatalf("推导出的本地路径不对: %q", plan[1].dest)
	}
	if plan[2].url != "https://example.invalid/no-path.jar" {
		t.Fatalf("artifact.url 存在时应当直接用，实际 %q", plan[2].url)
	}
	if plan[2].dest != filepath.Join(f.gameDir, "libraries", "com", "example", "no-path", "3.0", "no-path-3.0.jar") {
		t.Fatalf("artifact.path 为空时应当用 name 推导本地路径，实际 %q", plan[2].dest)
	}
}

// TestLibraryPlanRejectsTraversal 依赖库路径里有 .. 时应当报错。
func TestLibraryPlanRejectsTraversal(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	v := versionJSON{Libraries: []library{{
		Name: "evil:evil:1.0",
		Downloads: libraryDownloads{Artifact: &downloadInfo{
			Path: "../../escape.jar",
			URL:  "https://example.invalid/escape.jar",
		}},
	}}}
	_, err := inst.libraryPlan(v)
	if err == nil {
		t.Fatal("越界的依赖库路径应当报错")
	}
	if !strings.Contains(err.Error(), "非法") {
		t.Fatalf("错误信息应当说明路径非法，实际: %v", err)
	}
}
