package launch

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// prepareLegacyGame 搭一个完整的 1.7.10 假游戏目录。
func prepareLegacyGame(t *testing.T) *fakeGameDir {
	t.Helper()
	g := newFakeGameDir(t)
	g.writeVersion("1.7.10", legacyVersion1710())
	g.writeClientJar("1.7.10")
	g.writeAssetIndex("1.7.10")
	g.writeLibrary("com/mojang/netty/1.8.8/netty-1.8.8.jar")
	g.writeLibrary("org/lwjgl/lwjgl/lwjgl/2.9.1/lwjgl-2.9.1.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-natives-windows.jar", map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0",
		"lwjgl64.dll":          "fake dll",
		"lwjgl.dll":            "fake dll",
		"jinput-dx8.dll":       "fake dll",
	})
	return g
}

func TestPrepareLegacy1710(t *testing.T) {
	g := prepareLegacyGame(t)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.7.10",
		Account:         Account{Name: "Steve"},
		MaxMemoryMB:     2048,
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}

	if plan.RequiredJavaMajor != 8 {
		t.Errorf("RequiredJavaMajor = %d，期望 8", plan.RequiredJavaMajor)
	}
	if plan.Java.Major != 8 {
		t.Errorf("选中的 Java 主版本 = %d，期望 8", plan.Java.Major)
	}
	if plan.MainClass != "net.minecraft.client.main.Main" {
		t.Errorf("MainClass = %q", plan.MainClass)
	}
	if plan.AssetsIndex != "1.7.10" {
		t.Errorf("AssetsIndex = %q，期望 1.7.10", plan.AssetsIndex)
	}

	nativesDir := filepath.Join(g.root, "versions", "1.7.10", "natives")
	if plan.NativesDir != nativesDir {
		t.Errorf("NativesDir = %q，期望 %q", plan.NativesDir, nativesDir)
	}

	// natives 解压：dll 到位，META-INF 被排除。
	for _, name := range []string{"lwjgl64.dll", "lwjgl.dll", "jinput-dx8.dll"} {
		if !isRegularFile(filepath.Join(nativesDir, name)) {
			t.Errorf("natives 目录缺少 %s", name)
		}
	}
	if _, err := os.Stat(filepath.Join(nativesDir, "META-INF")); err == nil {
		t.Errorf("natives 目录不该解压出 META-INF")
	}

	// classpath：netty、lwjgl、客户端 jar；纯 natives 库（lwjgl-platform）不在里面。
	clientJar := filepath.Join(g.root, "versions", "1.7.10", "1.7.10.jar")
	wantClasspath := []string{
		filepath.Join(g.root, "libraries", "com", "mojang", "netty", "1.8.8", "netty-1.8.8.jar"),
		filepath.Join(g.root, "libraries", "org", "lwjgl", "lwjgl", "lwjgl", "2.9.1", "lwjgl-2.9.1.jar"),
		clientJar,
	}
	if len(plan.Classpath) != len(wantClasspath) {
		t.Fatalf("classpath = %v，期望 %v", plan.Classpath, wantClasspath)
	}
	for i, want := range wantClasspath {
		if plan.Classpath[i] != want {
			t.Errorf("classpath[%d] = %s，期望 %s", i, plan.Classpath[i], want)
		}
	}
	for _, p := range plan.Classpath {
		if strings.Contains(p, "lwjgl-platform") {
			t.Errorf("纯 natives 库不该进 classpath: %s", p)
		}
	}

	// 参数装配。
	args := plan.Arguments
	joined := strings.Join(args, "\n")

	mustContain := []string{
		"-Xmx2048m",
		"-Djava.library.path=" + nativesDir,
		"-Dminecraft.launcher.brand=MCMiyin-Launcher",
		"-Dminecraft.launcher.version=0.1.0",
		"-cp",
		strings.Join(plan.Classpath, ";"),
		"net.minecraft.client.main.Main",
		"--username\nSteve",
		"--version\n1.7.10",
		"--gameDir\n" + g.root,
		"--assetsDir\n" + filepath.Join(g.root, "assets"),
		"--assetIndex\n1.7.10",
		"--uuid\n" + auth.OfflineUUID("Steve"),
		"--accessToken\n0",
		"--userProperties\n{}",
		"--userType\nlegacy",
	}
	for _, want := range mustContain {
		if !strings.Contains(joined, want) {
			t.Errorf("参数里缺少 %q\n实际参数: %v", want, args)
		}
	}

	// -cp <classpath> 之后紧接主类（legacy 版本没有 arguments 段，由启动器补充 -cp）。
	cpIdx := indexOfArg(args, "-cp")
	if cpIdx < 0 || cpIdx+2 >= len(args) {
		t.Fatalf("找不到 -cp 参数: %v", args)
	}
	if args[cpIdx+2] != "net.minecraft.client.main.Main" {
		t.Errorf("-cp 之后应当是主类，实际: %s", args[cpIdx+2])
	}
	if got := strings.Count(joined, "-cp\n"); got != 1 {
		t.Errorf("-cp 出现了 %d 次，期望 1 次", got)
	}
	if containsArg(args, "--demo") {
		t.Errorf("非测试模式不该有 --demo")
	}
}

func TestPrepareModern1201(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("该夹具使用 Windows 专用 rules（--win-only-flag / os.name=Windows 10）")
	}
	g := newFakeGameDir(t)
	g.writeVersion("1.20.1", modernVersion1201())
	g.writeClientJar("1.20.1")
	g.writeAssetIndex("5")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{
		"META-INF/MANIFEST.MF":            "Manifest-Version: 1.0",
		"windows/x64/org/lwjgl/lwjgl.dll": "fake dll",
	})
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex", UUID: "11111111-2222-3333-4444-555555555555"},
		MaxMemoryMB:     4096,
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}

	if plan.RequiredJavaMajor != 17 {
		t.Errorf("RequiredJavaMajor = %d，期望 17", plan.RequiredJavaMajor)
	}

	// 现代版本的 natives 库也被解压到 natives 目录（按主机架构过滤后只剩 natives-windows）。
	nativesDir := plan.NativesDir
	if !isRegularFile(filepath.Join(nativesDir, "windows", "x64", "org", "lwjgl", "lwjgl.dll")) {
		entries, _ := os.ReadDir(nativesDir)
		t.Errorf("natives 目录里缺少解压出来的 dll，实际条目: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(nativesDir, "META-INF")); err == nil {
		t.Errorf("natives 目录不该解压出 META-INF")
	}

	args := plan.Arguments
	joined := strings.Join(args, "\n")

	mustContain := []string{
		"-Xmx4096m",
		"-Djava.library.path=" + nativesDir,
		"-Dminecraft.launcher.brand=MCMiyin-Launcher",
		"-Dminecraft.launcher.version=0.1.0",
		"-Dos.name=Windows 10",
		"-Dos.version=10.0",
		"--username\nAlex",
		"--uuid\n11111111-2222-3333-4444-555555555555",
		"--version\n1.20.1",
		"--versionType\nrelease",
		"--win-only-flag",
		"--clientId\n${clientid}",
		"net.minecraft.client.main.Main",
	}
	for _, want := range mustContain {
		if !strings.Contains(joined, want) {
			t.Errorf("参数里缺少 %q\n实际参数: %v", want, args)
		}
	}

	// 现代版本的 arguments.jvm 里已有 "-cp ${classpath}"，不能再补一个。
	if got := strings.Count(joined, "-cp\n"); got != 1 {
		t.Errorf("-cp 出现了 %d 次，期望 1 次（现代版本自带）", got)
	}
	// has_custom_resolution=false：--width / --height 不出现。
	if containsArg(args, "--width") || containsArg(args, "--height") {
		t.Errorf("没开自定义分辨率时不该出现 --width / --height")
	}
	// os.arch=x86 的规则在 x86_64 主机上不命中。
	if containsArg(args, "-Xss1M") {
		t.Errorf("x86 专属参数不该出现在 x86_64 主机上")
	}
	// 非测试模式：is_demo 特性为 false，--demo-world 不出现。
	if containsArg(args, "--demo-world") || containsArg(args, "--demo") {
		t.Errorf("非测试模式不该出现 demo 相关参数")
	}
	// 未识别的占位符保留原样（对齐 HMCL StringArgument）。
	if !containsArg(args, "${clientid}") {
		t.Errorf("未提供的占位符应保持原样")
	}
	// classpath 顺序：库在前，客户端 jar 在最后。
	if len(plan.Classpath) != 3 {
		t.Fatalf("classpath = %v，期望 3 项（lwjgl + natives-windows + 客户端 jar）", plan.Classpath)
	}
	if plan.Classpath[len(plan.Classpath)-1] != filepath.Join(g.root, "versions", "1.20.1", "1.20.1.jar") {
		t.Errorf("classpath 最后一项应是客户端 jar，实际: %v", plan.Classpath)
	}
}

func TestPrepareUserJVMArgsSuppressDefaults(t *testing.T) {
	g := prepareLegacyGame(t)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.7.10",
		Account:         Account{Name: "Steve"},
		MaxMemoryMB:     1024,
		JVMArgs:         []string{"-Dminecraft.launcher.brand=Custom", "-XX:+UseG1GC"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	args := plan.Arguments
	if args[0] != "-Xmx1024m" {
		t.Errorf("第一个参数应是 -Xmx1024m，实际 %q", args[0])
	}
	if args[1] != "-Dminecraft.launcher.brand=Custom" || args[2] != "-XX:+UseG1GC" {
		t.Errorf("用户 JVM 参数应紧随 -Xmx 之后，实际 %v", args[:4])
	}
	// 用户自己写了 launcher.brand：默认值不重复加（对齐 HMCL addDefault）。
	joined := strings.Join(args, "\n")
	if got := strings.Count(joined, "-Dminecraft.launcher.brand="); got != 1 {
		t.Errorf("-Dminecraft.launcher.brand 出现了 %d 次，期望 1 次", got)
	}
	// 没被覆盖的默认值照常加上。
	if !containsArg(args, "-Dminecraft.launcher.version=0.1.0") {
		t.Errorf("launcher.version 应补上默认值: %v", args)
	}
}

func TestPrepareTestModeAppendsDemo(t *testing.T) {
	g := prepareLegacyGame(t)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8})

	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.7.10",
		Account:    Account{Name: "Steve"},
		TestMode:   true,
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if !containsArg(plan.Arguments, "--demo") {
		t.Errorf("测试模式应追加 --demo: %v", plan.Arguments)
	}
	if !plan.TestMode {
		t.Errorf("Plan.TestMode 应为 true")
	}
}

func TestPrepareModernTestModeDemoFeature(t *testing.T) {
	g := newFakeGameDir(t)
	g.writeVersion("1.20.1", modernVersion1201())
	g.writeClientJar("1.20.1")
	g.writeAssetIndex("5")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{"a.dll": "x"})
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17})

	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1",
		Account:    Account{Name: "Alex"},
		TestMode:   true,
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	// is_demo=true 时带 {"features":{"is_demo":true}} 规则的参数生效。
	if !containsArg(plan.Arguments, "--demo-world") {
		t.Errorf("测试模式应命中 is_demo 规则: %v", plan.Arguments)
	}
	if !containsArg(plan.Arguments, "--demo") {
		t.Errorf("测试模式应追加 --demo")
	}
}

func TestPrepareMissingFiles(t *testing.T) {
	g := newFakeGameDir(t)
	g.writeVersion("1.7.10", legacyVersion1710())
	// 故意不写客户端 jar、库与资源索引。
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8})

	_, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.7.10",
		Account:    Account{Name: "Steve"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err == nil {
		t.Fatal("缺文件时 Prepare 应当报错")
	}
	var missing *MissingFilesError
	if !errors.As(err, &missing) {
		t.Fatalf("错误类型应为 *MissingFilesError，实际: %T %v", err, err)
	}
	// 客户端 jar + 两个库 jar + 资源索引 = 4 个（natives 包也缺，一并算上）。
	if len(missing.Items) < 4 {
		t.Errorf("缺失文件清单太短: %v", missing.Items)
	}
	msg := err.Error()
	if !strings.Contains(msg, "缺少") || !strings.Contains(msg, "重新安装该版本") {
		t.Errorf("错误文案应提示缺失数量与重新安装: %s", msg)
	}
}

func TestPrepareJavaMismatchWithCustomPath(t *testing.T) {
	g := newFakeGameDir(t)
	g.writeVersion("1.20.1", modernVersion1201())
	g.writeClientJar("1.20.1")
	g.writeAssetIndex("5")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{"a.dll": "x"})
	// 设置里指定了 Java 8，但 1.20.1 需要 Java 17：直接报错，不静默替换。
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8})

	_, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1",
		JavaPath:   `C:\jdk8\bin\java.exe`,
		Account:    Account{Name: "Alex"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err == nil {
		t.Fatal("自定义 Java 版本不匹配时应当报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "不兼容") || !strings.Contains(msg, "需要 Java 17") || !strings.Contains(msg, "设置中修改 Java 路径") {
		t.Errorf("错误文案不完整: %s", msg)
	}
}

func TestPrepareJavaNotFound(t *testing.T) {
	g := prepareLegacyGame(t)
	old := javaFindSuitable
	javaFindSuitable = func(want java.Constraints, customPath string, extraDirs ...string) (java.Java, []java.Java, error) {
		return java.Java{}, nil, errors.New("未找到合适的 Java：需要 Java 8\n本机未找到任何 Java\n请在设置中指定 Java 路径")
	}
	t.Cleanup(func() { javaFindSuitable = old })

	_, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.7.10",
		Account:    Account{Name: "Steve"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err == nil || !strings.Contains(err.Error(), "未找到合适的 Java") {
		t.Errorf("应把 Java 探测失败的错误传出去: %v", err)
	}
}

func TestRequiredJavaMajorHeuristic(t *testing.T) {
	cases := []struct {
		id   string
		want int
	}{
		{"1.7.10", 8},
		{"1.12.2", 8},
		{"1.16.5", 8},
		{"1.17", 16},
		{"1.17.1", 16},
		{"1.18.2", 17},
		{"1.20.4", 17},
		{"1.20.5", 21},
		{"1.21", 21},
		{"1.21.9", 21},
		{"23w14a", 8},  // 快照：解析不出，退回 8
		{"unknown", 8}, // 解析不出
		{"1.20.4-forge", 17},
	}
	for _, c := range cases {
		if got := javaConstraints(versionJSON{ID: c.id}, c.id, "x86_64").Minimum; got != c.want {
			t.Errorf("javaConstraints(%q).Minimum = %d，期望 %d", c.id, got, c.want)
		}
	}

	// 版本 JSON 里写了 javaVersion 就以它为准。
	v := versionJSON{ID: "1.20.1", JavaVersion: &javaVersion{MajorVersion: 21}}
	if got := javaConstraints(v, "1.20.1", "x86_64").Minimum; got != 21 {
		t.Errorf("有 javaVersion 时应以它为准，实际 %d", got)
	}
}

func TestPrepareRejectsBadInstanceID(t *testing.T) {
	g := prepareLegacyGame(t)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8})

	for _, bad := range []string{"", "..", "../evil", "a/b", `a\b`, "c:evil"} {
		if _, err := Prepare(&Options{GameDir: g.root, InstanceID: bad, Account: Account{Name: "Steve"}}); err == nil {
			t.Errorf("非法实例 id %q 应当报错", bad)
		}
	}
}

func TestPrepareMissingVersionJSON(t *testing.T) {
	g := newFakeGameDir(t)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8})

	_, err := Prepare(&Options{GameDir: g.root, InstanceID: "nope", Account: Account{Name: "Steve"}})
	if err == nil {
		t.Fatal("版本 JSON 不存在时应当报错")
	}
	if !strings.Contains(err.Error(), "nope") {
		t.Errorf("错误信息里应带上实例 id: %v", err)
	}
}

func TestPrepareJavaVersionTypeDefault(t *testing.T) {
	// 版本 JSON 没写 type 时，${version_type} 用 release。
	g := prepareLegacyGame(t)
	v := legacyVersion1710()
	delete(v, "type")
	g.writeVersion("1.7.10", v)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8})

	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.7.10",
		Account:    Account{Name: "Steve"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.VersionType != "" && plan.VersionType != "release" {
		t.Errorf("VersionType = %q", plan.VersionType)
	}
}

// indexOfArg 返回参数里第一次出现 want 的下标。
func indexOfArg(args []string, want string) int {
	for i, a := range args {
		if a == want {
			return i
		}
	}
	return -1
}
