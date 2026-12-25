package java

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// findScanBase 在候选列表里按目录查找一项（Windows 路径不区分大小写）。
func findScanBase(bases []scanBase, dir string) (scanBase, bool) {
	want := strings.ToLower(filepath.Clean(dir))
	for _, b := range bases {
		if strings.ToLower(filepath.Clean(b.dir)) == want {
			return b, true
		}
	}
	return scanBase{}, false
}

// countScanBase 统计候选列表里同一目录出现的次数。
func countScanBase(bases []scanBase, dir string) int {
	want := strings.ToLower(filepath.Clean(dir))
	n := 0
	for _, b := range bases {
		if strings.ToLower(filepath.Clean(b.dir)) == want {
			n++
		}
	}
	return n
}

// writeFakeJava 在 home 下写入一个假的 Java 运行时（bin/java(.exe) 与 release 文件），
// 返回 java 可执行文件的路径。版本与架构由 release 文件提供，不需要真的能执行。
func writeFakeJava(t *testing.T, home, version, arch string) string {
	t.Helper()
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatalf("创建 bin 目录失败: %v", err)
	}
	exe := filepath.Join(bin, javaExeName())
	if err := os.WriteFile(exe, []byte("stub"), 0o755); err != nil {
		t.Fatalf("写入 java 可执行文件失败: %v", err)
	}
	release := "JAVA_VERSION=\"" + version + "\"\nOS_ARCH=\"" + arch + "\"\n"
	if err := os.WriteFile(filepath.Join(home, "release"), []byte(release), 0o644); err != nil {
		t.Fatalf("写入 release 文件失败: %v", err)
	}
	return exe
}

// makeDirLink 创建指向 target 的目录链接：优先符号链接，Windows 上退回目录联接
// （普通用户也能创建联接）；两者都不可用时跳过当前测试。
func makeDirLink(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	} else if runtime.GOOS != "windows" {
		t.Skipf("当前环境无法创建符号链接: %v", err)
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("当前环境无法创建目录联接: %v（%s）", err, strings.TrimSpace(string(out)))
	}
}

// TestWindowsJavaBaseDirs 断言 Windows 候选目录包含各发行商、官方启动器运行时与
// .minecraft\runtime，且扫描深度正确。
func TestWindowsJavaBaseDirs(t *testing.T) {
	root := t.TempDir()
	programFiles := filepath.Join(root, "Program Files")
	programFilesX86 := filepath.Join(root, "Program Files (x86)")
	localAppData := filepath.Join(root, "LocalAppData")
	appData := filepath.Join(root, "AppData", "Roaming")
	userProfile := filepath.Join(root, "User")

	fixedPackage := filepath.Join(localAppData, "Packages", "Microsoft.4297127D64EC6_8wekyb3d8bbwe",
		"LocalCache", "Local", "runtime")
	globPackage := filepath.Join(localAppData, "Packages", "Microsoft.4297127D64EC6_9abc",
		"LocalCache", "Local", "runtime")
	for _, dir := range []string{fixedPackage, globPackage} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("创建包运行时目录失败: %v", err)
		}
	}

	t.Setenv("ProgramFiles", programFiles)
	t.Setenv("ProgramFiles(x86)", programFilesX86)
	t.Setenv("LOCALAPPDATA", localAppData)
	t.Setenv("APPDATA", appData)
	t.Setenv("USERPROFILE", userProfile)

	bases := windowsJavaBaseDirs(os.Getenv)
	cases := []struct {
		dir   string
		depth int
	}{
		{filepath.Join(programFiles, "Java"), vendorScanDepth},
		{filepath.Join(programFiles, "Eclipse Adoptium"), vendorScanDepth},
		{filepath.Join(programFiles, "Eclipse Foundation"), vendorScanDepth},
		{filepath.Join(programFiles, "AdoptOpenJDK"), vendorScanDepth},
		{filepath.Join(programFiles, "Microsoft"), vendorScanDepth},
		{filepath.Join(programFiles, "Zulu"), vendorScanDepth},
		{filepath.Join(programFiles, "Amazon Corretto"), vendorScanDepth},
		{filepath.Join(programFiles, "BellSoft"), vendorScanDepth},
		{filepath.Join(programFiles, "GraalVM"), vendorScanDepth},
		{filepath.Join(programFiles, "Semeru"), vendorScanDepth},
		{filepath.Join(programFilesX86, "AdoptOpenJDK"), vendorScanDepth},
		{filepath.Join(programFilesX86, "Semeru"), vendorScanDepth},
		{filepath.Join(userProfile, ".jdks"), vendorScanDepth},
		{filepath.Join(userProfile, ".gradle", "jdks"), vendorScanDepth},
		{filepath.Join(userProfile, ".sdkman", "candidates", "java"), vendorScanDepth},
		{filepath.Join(userProfile, ".minecraft", "runtime"), runtimeScanDepth},
		{filepath.Join(localAppData, "Programs", "Eclipse Adoptium"), vendorScanDepth},
		{fixedPackage, runtimeScanDepth},
		{globPackage, runtimeScanDepth},
		{filepath.Join(appData, ".minecraft", "runtime"), runtimeScanDepth},
		{filepath.Join(programFilesX86, "Minecraft Launcher", "runtime"), runtimeScanDepth},
		{filepath.Join(programFiles, "Minecraft Launcher", "runtime"), runtimeScanDepth},
	}
	for _, c := range cases {
		got, ok := findScanBase(bases, c.dir)
		if !ok {
			t.Errorf("候选目录缺少 %s", c.dir)
			continue
		}
		if got.depth != c.depth {
			t.Errorf("%s 的扫描深度 = %d，期望 %d", c.dir, got.depth, c.depth)
		}
	}

	// 固定包名与通配包名指向同一目录时只保留一条。
	if n := countScanBase(bases, fixedPackage); n != 1 {
		t.Errorf("固定包名目录出现 %d 次，期望去重后 1 次", n)
	}
}

// TestWindowsJavaBaseDirsFallback 断言环境变量缺失时使用默认的 Program Files 路径。
func TestWindowsJavaBaseDirsFallback(t *testing.T) {
	bases := windowsJavaBaseDirs(func(string) string { return "" })
	if _, ok := findScanBase(bases, filepath.Join(`C:\Program Files (x86)`, "Minecraft Launcher", "runtime")); !ok {
		t.Errorf("ProgramFiles(x86) 缺失时应回退默认路径")
	}
	if _, ok := findScanBase(bases, filepath.Join(`C:\Program Files`, "Minecraft Launcher", "runtime")); !ok {
		t.Errorf("ProgramFiles 缺失时应回退默认路径")
	}
	if _, ok := findScanBase(bases, filepath.Join(`C:\Program Files`, "Semeru")); !ok {
		t.Errorf("ProgramFiles 缺失时应回退默认路径下的发行商目录")
	}
}

// TestUnixJavaBaseDirs 断言类 Unix 平台的候选目录：Linux 看 ~/.minecraft/runtime，
// macOS 看 ~/Library/Application Support/minecraft/runtime。
func TestUnixJavaBaseDirs(t *testing.T) {
	linux := unixJavaBaseDirs("linux", "/home/u")
	if got, ok := findScanBase(linux, "/home/u/.minecraft/runtime"); !ok || got.depth != runtimeScanDepth {
		t.Errorf("Linux 应当扫描 ~/.minecraft/runtime（深度 %d），实际 %+v", runtimeScanDepth, got)
	}
	for _, dir := range []string{"/usr/java", "/usr/lib/jvm", "/usr/lib32/jvm", "/usr/lib64/jvm", "/home/u/.jdks", "/home/u/.sdkman/candidates/java", "/home/u/.gradle/jdks"} {
		if _, ok := findScanBase(linux, dir); !ok {
			t.Errorf("Linux 候选目录缺少 %s", dir)
		}
	}

	mac := unixJavaBaseDirs("darwin", "/Users/u")
	if got, ok := findScanBase(mac, "/Users/u/Library/Application Support/minecraft/runtime"); !ok || got.depth != runtimeScanDepth {
		t.Errorf("macOS 应当扫描 ~/Library/Application Support/minecraft/runtime（深度 %d），实际 %+v", runtimeScanDepth, got)
	}
	for _, dir := range []string{"/Library/Java/JavaVirtualMachines", "/opt/homebrew/opt", "/opt/homebrew/Cellar", "/Users/u/Library/Java/JavaVirtualMachines", "/Users/u/.jdks"} {
		if _, ok := findScanBase(mac, dir); !ok {
			t.Errorf("macOS 候选目录缺少 %s", dir)
		}
	}
	if dirs := unixDirectJavaCandidates("darwin"); len(dirs) != 1 {
		t.Errorf("macOS 直接候选 = %v，期望 1 条", dirs)
	}
	if dirs := unixDirectJavaCandidates("linux"); len(dirs) != 0 {
		t.Errorf("Linux 直接候选 = %v，期望为空", dirs)
	}
}

// TestScanJavaDirFollowsLink 断言符号链接 / 目录联接指向的 JDK 目录也能被扫描到。
func TestScanJavaDirFollowsLink(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "store", "jdk-25")
	writeFakeJava(t, real, "25.0.1", "x86_64")
	links := filepath.Join(root, "links")
	if err := os.MkdirAll(links, 0o755); err != nil {
		t.Fatalf("创建 links 目录失败: %v", err)
	}
	makeDirLink(t, filepath.Join(links, "jdk-25"), real)

	got := scanJavaDir(links, vendorScanDepth)
	if len(got) != 1 {
		t.Fatalf("扫描结果 = %v，期望 1 个", got)
	}
	j, ok := probe(got[0], false)
	if !ok {
		t.Fatalf("链接下的 Java 无法探测: %s", got[0])
	}
	if j.Major != 25 || j.Version != "25.0.1" {
		t.Errorf("链接下的 Java 探测结果 = %+v，期望 Java 25（25.0.1）", j)
	}
}

// TestScanJavaDirHandlesLinkCycle 断言目录链接成环时扫描会结束且结果不重复。
func TestScanJavaDirHandlesLinkCycle(t *testing.T) {
	root := t.TempDir()
	store := filepath.Join(root, "store")
	writeFakeJava(t, filepath.Join(store, "jdk-25"), "25.0.1", "x86_64")
	makeDirLink(t, filepath.Join(store, "loop"), root)

	done := make(chan []string, 1)
	go func() { done <- scanJavaDir(store, vendorScanDepth) }()
	select {
	case got := <-done:
		if len(got) != 1 {
			t.Errorf("扫描结果 = %v，期望只有 1 个（环只进入一次）", got)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("扫描符号链接环超时")
	}
}

// TestFindForInScansExtraDirs 断言额外目录（官方运行时四层结构）能被探测到，
// 重复传入同一目录时结果去重。
func TestFindForInScansExtraDirs(t *testing.T) {
	root := t.TempDir()
	// 官方运行时结构：<runtime>/<component>/<platform>/<component>/bin/java(.exe)。
	component := filepath.Join("runtime", "java-runtime-gamma", "windows-x64", "java-runtime-gamma")
	want := writeFakeJava(t, filepath.Join(root, component), "97.0.1", "x86_64")
	runtimeDir := filepath.Join(root, "runtime")

	j, all, err := FindForIn(97, "", runtimeDir)
	if err != nil {
		t.Fatalf("FindForIn(97) 返回错误: %v", err)
	}
	if j.Major != 97 {
		t.Errorf("选中的 Java 主版本 = %d，期望 97", j.Major)
	}
	if canonicalPath(j.Path) != canonicalPath(want) {
		t.Errorf("选中的路径 = %q，期望 %q", j.Path, want)
	}
	found := false
	for _, item := range all {
		if canonicalPath(item.Path) == canonicalPath(want) {
			found = true
		}
	}
	if !found {
		t.Errorf("探测结果里没有额外目录中的 Java: %v", all)
	}

	// 同一目录重复传入只保留一条。
	count := 0
	for _, item := range DetectAllIn("", runtimeDir, runtimeDir) {
		if canonicalPath(item.Path) == canonicalPath(want) {
			count++
		}
	}
	if count != 1 {
		t.Errorf("重复传入额外目录时该 Java 出现 %d 次，期望 1 次", count)
	}
}

// TestProbeJava25Release 断言 Java 25 的版本号（"25" 与 "25.0.1"）都能从 release
// 文件解析出主版本 25。
func TestProbeJava25Release(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		version string
		dir     string
	}{
		{"25", "jdk-25"},
		{"25.0.1", "jdk-25.0.1"},
		{"25-ea", "jdk-25-ea"},
	}
	for _, c := range cases {
		exe := writeFakeJava(t, filepath.Join(root, c.dir), c.version, "x86_64")
		j, ok := Probe(exe)
		if !ok {
			t.Errorf("Probe(%s) 未能识别 Java %s", exe, c.version)
			continue
		}
		if j.Major != 25 || j.Version != c.version || j.Arch != "x86_64" {
			t.Errorf("Probe(%s) = %+v，期望 Java 25（%s，x86_64）", exe, j, c.version)
		}
	}
}
