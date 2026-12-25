package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeJavaRuntime 在 root 下造一个只靠 release 文件就能识别的 Java 运行时
// （<root>/<名称>/bin/java.exe + release），不需要真的能执行。
func fakeJavaRuntime(t *testing.T, root, name, version string) string {
	t.Helper()
	home := filepath.Join(root, name)
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	exeName := "java"
	if runtime.GOOS == "windows" {
		exeName = "java.exe"
	}
	javaPath := filepath.Join(bin, exeName)
	if err := os.WriteFile(javaPath, []byte("fake java"), 0o755); err != nil {
		t.Fatalf("写 java 失败: %v", err)
	}
	release := "JAVA_VERSION=\"" + version + "\"\nOS_ARCH=\"x86_64\"\n"
	if err := os.WriteFile(filepath.Join(home, "release"), []byte(release), 0o644); err != nil {
		t.Fatalf("写 release 失败: %v", err)
	}
	return javaPath
}

// TestChooseInstallerJavaScansExtraDirs 断言自动探测会把 JavaDirs（启动器托管的 Java
// 目录与游戏目录下的 runtime）交给探测。
//
// 用一个本机不会存在的版本号（42）来验证：只有额外目录里的 Java 满足要求时能被选中。
func TestChooseInstallerJavaScansExtraDirs(t *testing.T) {
	managed := t.TempDir()
	want := fakeJavaRuntime(t, managed, "42", "42.0.1")

	inst := &Installer{GameDir: t.TempDir(), Options: Options{JavaDirs: []string{managed}}}
	got, err := inst.chooseInstallerJava(42)
	if err != nil {
		t.Fatalf("chooseInstallerJava 失败: %v", err)
	}
	if !strings.EqualFold(got, want) {
		t.Errorf("选中的 Java = %q，期望额外目录里的 %q", got, want)
	}

	// 需要的主版本高于额外目录里的 Java 时不选它。
	got, err = inst.chooseInstallerJava(43)
	if err == nil {
		t.Fatalf("需要 Java 43 时不该选中 Java 42，实际 %q", got)
	}
	if !strings.Contains(err.Error(), "未找到合适的 Java") {
		t.Errorf("错误文案 = %q，期望说明未找到合适的 Java", err.Error())
	}
}

// TestChooseInstallerJavaAcceptsNewerJava 断言要求的版本不在本机时用更高版本的 Java
// 运行安装器（对齐 HMCL 用启动器自身的 JVM 运行安装器），而不是直接失败。
func TestChooseInstallerJavaAcceptsNewerJava(t *testing.T) {
	managed := t.TempDir()
	fakeJavaRuntime(t, managed, "42", "42.0.1")

	inst := &Installer{GameDir: t.TempDir(), Options: Options{JavaDirs: []string{managed}}}
	got, err := inst.chooseInstallerJava(17)
	if err != nil {
		t.Fatalf("需要 Java 17 时应当接受更高版本的 Java: %v", err)
	}
	if strings.TrimSpace(got) == "" {
		t.Error("选中的 Java 路径为空")
	}
}
