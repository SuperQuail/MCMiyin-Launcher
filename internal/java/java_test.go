package java

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseMajor(t *testing.T) {
	cases := []struct {
		version string
		want    int
	}{
		{"1.8.0_392", 8},
		{"1.7.0_80", 7},
		{"1.8", 8},
		{"9.0.4", 9},
		{"11.0.20", 11},
		{"17.0.9", 17},
		{"17", 17},
		{"21", 21},
		{"21.0.3", 21},
		{"25", 25},
		{"25.0.1", 25},
		{"25-ea", 25},
		{"26.0.1", 26},
		{"21-ea", 21},
		{"17.0.2+8", 17},
		{"  17.0.9  ", 17},
	}
	for _, c := range cases {
		got, err := ParseMajor(c.version)
		if err != nil {
			t.Errorf("ParseMajor(%q) 返回错误: %v", c.version, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseMajor(%q) = %d, 期望 %d", c.version, got, c.want)
		}
	}

	for _, bad := range []string{"", "   ", "unknown", "version"} {
		if _, err := ParseMajor(bad); err == nil {
			t.Errorf("ParseMajor(%q) 应当返回错误", bad)
		}
	}
}

func TestParseVersionLine(t *testing.T) {
	cases := []struct {
		name   string
		output string
		want   string
	}{
		{
			name:   "openjdk 17",
			output: "openjdk version \"17.0.2\" 2022-01-18\nOpenJDK Runtime Environment (build 17.0.2+8-86)\n",
			want:   "17.0.2",
		},
		{
			name:   "oracle 8",
			output: "java version \"1.8.0_392\"\nJava(TM) SE Runtime Environment (build 1.8.0_392-b08)\n",
			want:   "1.8.0_392",
		},
		{
			name:   "java 21",
			output: "java version \"21\" 2023-09-19 LTS\n",
			want:   "21",
		},
		{
			name:   "没有版本号",
			output: "Error: could not open `C:\\jre\\lib\\amd64\\jvm.cfg'\n",
			want:   "",
		},
	}
	for _, c := range cases {
		if got := ParseVersionLine(c.output); got != c.want {
			t.Errorf("%s: ParseVersionLine = %q, 期望 %q", c.name, got, c.want)
		}
	}
}

func TestParsePropertiesOutput(t *testing.T) {
	output := `Property settings:
    file.encoding = UTF-8
    java.class.version = 70.0
    java.home = C:\Program Files\Java\jdk-26.0.1
    java.version = 26.0.1
    java.vendor = Eclipse Adoptium
    os.arch = amd64
    os.name = Windows 11
`
	version, arch, vendor := ParsePropertiesOutput(output)
	if version != "26.0.1" {
		t.Errorf("version = %q, 期望 26.0.1", version)
	}
	if arch != "amd64" {
		t.Errorf("arch = %q, 期望 amd64", arch)
	}
	if vendor != "Eclipse Adoptium" {
		t.Errorf("vendor = %q, 期望 Eclipse Adoptium", vendor)
	}
	if got := NormalizeArch(arch); got != "x86_64" {
		t.Errorf("NormalizeArch(%q) = %q, 期望 x86_64", arch, got)
	}
}

func TestParseReleaseFile(t *testing.T) {
	content := "IMPLEMENTOR=\"Eclipse Adoptium\"\nJAVA_VERSION=\"17.0.11\"\nJAVA_VERSION_DATE=\"2024-04-16\"\nOS_ARCH=\"x86_64\"\nOS_NAME=\"Windows\"\n"
	version, arch, implementor := ParseReleaseFile(content)
	if version != "17.0.11" {
		t.Errorf("version = %q, 期望 17.0.11", version)
	}
	if arch != "x86_64" {
		t.Errorf("arch = %q, 期望 x86_64", arch)
	}
	if implementor != "Eclipse Adoptium" {
		t.Errorf("implementor = %q, 期望 Eclipse Adoptium", implementor)
	}

	// Java 8 的 release 文件里 OS_ARCH 写的是 amd64，且可能没有 IMPLEMENTOR。
	version, arch, implementor = ParseReleaseFile("JAVA_VERSION=\"1.8.0_391\"\nOS_NAME=\"Windows\"\nOS_ARCH=\"amd64\"\n")
	if version != "1.8.0_391" || NormalizeArch(arch) != "x86_64" {
		t.Errorf("Java 8 release 解析结果 = %q / %q", version, arch)
	}
	if implementor != "" {
		t.Errorf("缺少 IMPLEMENTOR 时应为空，得到 %q", implementor)
	}
}

func TestNormalizeArch(t *testing.T) {
	cases := map[string]string{
		"amd64":   "x86_64",
		"x86_64":  "x86_64",
		"x86-64":  "x86_64",
		"X64":     "x86_64",
		"x86":     "x86",
		"i386":    "x86",
		"i686":    "x86",
		"aarch64": "arm64",
		"arm64":   "arm64",
		"":        "",
	}
	for raw, want := range cases {
		if got := NormalizeArch(raw); got != want {
			t.Errorf("NormalizeArch(%q) = %q, 期望 %q", raw, got, want)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.8.0_392", "1.8.0_301", 1},
		{"1.8.0_301", "1.8.0_392", -1},
		{"1.8.0_392", "1.8.0_392", 0},
		{"17.0.11", "17.0.9", 1},
		{"17.0.9", "17.0.11", -1},
		{"21.0.3", "17.0.9", 1},
		{"17", "17.0.0", 0},
		{"26.0.1", "21.0.3", 1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, 期望 %d", c.a, c.b, got, c.want)
		}
	}
}

func TestSelectJavaExactMatch(t *testing.T) {
	all := []Java{
		{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8},
		{Path: `C:\jdk17a\bin\java.exe`, Version: "17.0.9", Major: 17},
		{Path: `C:\jdk17b\bin\java.exe`, Version: "17.0.11", Major: 17},
		{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.3", Major: 21},
	}

	got, err := selectJava(all, 17)
	if err != nil {
		t.Fatalf("selectJava(17) 返回错误: %v", err)
	}
	if got.Path != `C:\jdk17b\bin\java.exe` {
		t.Errorf("选中的是 %s，期望版本号最高的 17.0.11", got.Path)
	}

	// 没有匹配的主版本：错误信息是多行文本，带需要的版本与找到的列表。
	_, err = selectJava(all, 11)
	if err == nil {
		t.Fatal("selectJava(11) 应当返回错误")
	}
	msg := err.Error()
	if !strings.Contains(msg, "需要 Java 11") {
		t.Errorf("错误信息里没有需要的版本: %s", msg)
	}
	if !strings.Contains(msg, "Java 8") || !strings.Contains(msg, "Java 21") {
		t.Errorf("错误信息里没有列出找到的 Java: %s", msg)
	}
	if !strings.Contains(msg, "请在设置中指定 Java 路径") {
		t.Errorf("错误信息里没有可操作提示: %s", msg)
	}
	wantLines := []string{
		"未找到合适的 Java：需要 Java 11",
		"已找到：",
		`- Java 8（1.8.0_392）：C:\jdk8\bin\java.exe`,
		`- Java 17（17.0.9）：C:\jdk17a\bin\java.exe`,
		`- Java 17（17.0.11）：C:\jdk17b\bin\java.exe`,
		`- Java 21（21.0.3）：C:\jdk21\bin\java.exe`,
		"请在设置中指定 Java 路径",
	}
	if msg != strings.Join(wantLines, "\n") {
		t.Errorf("多行错误文案 = %q，期望 %q", msg, strings.Join(wantLines, "\n"))
	}

	// 一个都没有。
	_, err = selectJava(nil, 17)
	if err == nil {
		t.Fatal("selectJava(nil, 17) 应当返回错误")
	}
	wantEmpty := strings.Join([]string{
		"未找到合适的 Java：需要 Java 17",
		"本机未找到任何 Java",
		"请在设置中指定 Java 路径",
	}, "\n")
	if err.Error() != wantEmpty {
		t.Errorf("空列表的错误文案 = %q，期望 %q", err.Error(), wantEmpty)
	}
}

// TestSelectJavaErrorListsAtMostFive 断言找到的 Java 最多列 5 个，超出时说明总数。
func TestSelectJavaErrorListsAtMostFive(t *testing.T) {
	all := make([]Java, 0, 7)
	for i := 0; i < 7; i++ {
		all = append(all, Java{
			Path:    `C:\jdk\bin\java.exe`,
			Version: "21.0.3",
			Major:   21,
		})
	}
	_, err := selectJava(all, 25)
	if err == nil {
		t.Fatal("selectJava(25) 应当返回错误")
	}
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != 9 {
		t.Fatalf("错误文案应有 9 行（标题 + 已找到 + 5 条 + 总数 + 提示），实际 %d 行: %q", len(lines), err.Error())
	}
	if lines[0] != "未找到合适的 Java：需要 Java 25" {
		t.Errorf("首行 = %q", lines[0])
	}
	if lines[1] != "已找到：" {
		t.Errorf("第二行 = %q", lines[1])
	}
	for i := 2; i < 7; i++ {
		if !strings.HasPrefix(lines[i], "- Java 21（21.0.3）：") {
			t.Errorf("第 %d 行 = %q，期望列出 Java 21", i+1, lines[i])
		}
	}
	if lines[7] != "（共 7 个，仅列出前 5 个）" {
		t.Errorf("总数行 = %q", lines[7])
	}
	if lines[8] != "请在设置中指定 Java 路径" {
		t.Errorf("末行 = %q", lines[8])
	}
}

func TestSelectJavaWithoutRequirement(t *testing.T) {
	all := []Java{
		{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8},
		{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.3", Major: 21},
	}
	got, err := selectJava(all, 0)
	if err != nil {
		t.Fatalf("selectJava(0) 返回错误: %v", err)
	}
	if got.Major != 21 {
		t.Errorf("requiredMajor=0 应取版本号最高的 21，实际 %d", got.Major)
	}
}

// TestFindForCustomPathPreferred 验证 requiredMajor=0 时用户指定的 Java 优先。
// 用当前测试进程的可执行文件假装「能跑的 java」不现实（它不接受 -version），
// 所以这里只验证「指定路径不可用时不崩、退回自动选择」。
func TestFindForBadCustomPathFallsBack(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope", "java.exe")
	_, all, err := FindFor(0, missing)
	if err != nil && len(all) == 0 {
		// 机器上真的没有 Java 时允许报错，但不能 panic。
		return
	}
	for _, j := range all {
		if j.Path == missing {
			t.Fatalf("不存在的自定义路径不该出现在结果里")
		}
	}
}

// TestProbeRejectsNonJava 验证 Probe 对「存在但不是 Java」的文件返回 false。
func TestProbeRejectsNonJava(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "bin", "java.exe")
	if err := os.MkdirAll(filepath.Dir(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, []byte("not a java binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := Probe(fake); ok {
		t.Errorf("文本文件不该被认成 Java")
	}
	if _, ok := Probe(filepath.Join(dir, "missing.exe")); ok {
		t.Errorf("不存在的文件不该被认成 Java")
	}
	if _, ok := Probe(dir); ok {
		t.Errorf("目录不该被认成 Java")
	}
}

// TestProbeUsesReleaseFile 验证 release 文件能提供版本与架构（不执行 java）。
func TestProbeUsesReleaseFile(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "jdk-17")
	if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	javaPath := filepath.Join(home, "bin", "java.exe")
	if err := os.WriteFile(javaPath, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	release := "JAVA_VERSION=\"17.0.11\"\nOS_ARCH=\"x86_64\"\nIMPLEMENTOR=\"Eclipse Adoptium\"\n"
	if err := os.WriteFile(filepath.Join(home, "release"), []byte(release), 0o644); err != nil {
		t.Fatal(err)
	}

	j, ok := Probe(javaPath)
	if !ok {
		t.Fatal("Probe 应当认出这个 Java")
	}
	if j.Major != 17 || j.Version != "17.0.11" || j.Arch != "x86_64" || j.Vendor != "Eclipse Adoptium" {
		t.Errorf("Probe 结果 = %+v", j)
	}

	// Verify 会实际执行 java：这个 stub 无法执行，必须报错而非静默通过。
	if _, err := Verify(javaPath); err == nil {
		t.Errorf("Verify 应当因为 stub 无法执行而报错")
	}
}

// TestProbeUsesJavaVendorProperty 验证 release 缺少 IMPLEMENTOR（或不存在 release）时，
// probe 会执行 java 并从 java.vendor 取得发行商。用 shell 脚本模拟 Java，Windows 跳过。
func TestProbeUsesJavaVendorProperty(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("用 shell 脚本模拟 java，Windows 不适用")
	}
	cases := []struct {
		name    string
		release string
	}{
		{"release 缺少 IMPLEMENTOR", "JAVA_VERSION=\"21.0.13.1\"\nOS_ARCH=\"x86_64\"\n"},
		{"release 不存在", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "jdk-21")
			if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
				t.Fatal(err)
			}
			javaPath := filepath.Join(home, "bin", "java")
			script := "#!/bin/sh\ncat <<'EOF'\nProperty settings:\n    java.version = 21.0.13.1\n    os.arch = amd64\n    java.vendor = Arch Linux\nEOF\n"
			if err := os.WriteFile(javaPath, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.release != "" {
				if err := os.WriteFile(filepath.Join(home, "release"), []byte(tc.release), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			j, ok := Probe(javaPath)
			if !ok {
				t.Fatal("Probe 应当认出这个 Java")
			}
			if j.Version != "21.0.13.1" || j.Arch != "x86_64" || j.Vendor != "Arch Linux" {
				t.Errorf("Probe 结果 = %+v", j)
			}
		})
	}
}

// TestDetectAllIncludesCustomPathFirst 验证 DetectAll 把可用的自定义路径排在最前。
// 仅在机器上存在可执行的 java 时才断言（没有 Java 的环境跳过）。
func TestDetectAllIncludesCustomPathFirst(t *testing.T) {
	all := DetectAll("")
	if len(all) == 0 {
		t.Skip("本机没有可用的 Java，跳过")
	}
	for _, j := range all {
		if j.Major <= 0 || j.Path == "" {
			t.Errorf("探测结果不完整: %+v", j)
		}
	}
	custom := all[0].Path
	again := DetectAll(custom)
	if len(again) == 0 || again[0].Path != custom {
		t.Fatalf("自定义路径应当排在第一位: %v", again)
	}
	// 去重：同一真实路径只出现一次。
	seen := map[string]bool{}
	for _, j := range again {
		if seen[j.Path] {
			t.Errorf("路径重复: %s", j.Path)
		}
		seen[j.Path] = true
	}
}
