package launch

import (
	"errors"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// TestChooseJavaPassesExtraDirs 断言未指定 Java 路径时把额外目录交给探测。
func TestChooseJavaPassesExtraDirs(t *testing.T) {
	old := javaFindSuitable
	var gotWant java.Constraints
	var gotDirs []string
	javaFindSuitable = func(want java.Constraints, customPath string, extraDirs ...string) (java.Java, []java.Java, error) {
		gotWant = want
		gotDirs = append([]string(nil), extraDirs...)
		j := java.Java{Path: "/x/bin/java", Version: "25.0.1", Major: 25}
		return j, []java.Java{j}, nil
	}
	t.Cleanup(func() { javaFindSuitable = old })

	dirs := []string{"/data/java", "/game/runtime"}
	got, err := chooseJava(&Options{ExtraJavaDirs: dirs}, java.Constraints{Minimum: 25, HostArch: "x86_64"})
	if err != nil {
		t.Fatalf("chooseJava 失败: %v", err)
	}
	if got.Major != 25 {
		t.Errorf("选中的 Java 主版本 = %d，期望 25", got.Major)
	}
	if gotWant.Minimum != 25 || gotWant.HostArch != "x86_64" {
		t.Errorf("探测的约束 = %+v，期望最低主版本 25 与主机架构 x86_64", gotWant)
	}
	if len(gotDirs) != len(dirs) {
		t.Fatalf("额外目录 = %v，期望 %v", gotDirs, dirs)
	}
	for i, want := range dirs {
		if gotDirs[i] != want {
			t.Errorf("额外目录[%d] = %q，期望 %q", i, gotDirs[i], want)
		}
	}
}

// TestChooseJavaCustomPathSkipsDetection 断言设置里指定了 Java 路径时不走探测，
// 额外目录不参与。
func TestChooseJavaCustomPathSkipsDetection(t *testing.T) {
	oldFind, oldVerify := javaFindSuitable, javaVerify
	javaFindSuitable = func(want java.Constraints, customPath string, extraDirs ...string) (java.Java, []java.Java, error) {
		t.Fatal("指定了 Java 路径时不应调用自动探测")
		return java.Java{}, nil, nil
	}
	javaVerify = func(path string) (java.Java, error) {
		return java.Java{Path: path, Version: "25.0.1", Major: 25}, nil
	}
	t.Cleanup(func() { javaFindSuitable, javaVerify = oldFind, oldVerify })

	got, err := chooseJava(&Options{JavaPath: "/custom/bin/java", ExtraJavaDirs: []string{"/game/runtime"}}, java.Constraints{Minimum: 25})
	if err != nil {
		t.Fatalf("chooseJava 失败: %v", err)
	}
	if got.Path != "/custom/bin/java" {
		t.Errorf("选中的路径 = %q，期望自定义路径", got.Path)
	}
}

// TestChooseJavaExtraDirsDetectionError 断言探测失败时把多行错误原样传出去。
func TestChooseJavaExtraDirsDetectionError(t *testing.T) {
	old := javaFindSuitable
	wantMsg := "未找到合适的 Java：需要 Java 25\n本机未找到任何 Java\n请在设置中指定 Java 路径"
	javaFindSuitable = func(java.Constraints, string, ...string) (java.Java, []java.Java, error) {
		return java.Java{}, nil, errors.New(wantMsg)
	}
	t.Cleanup(func() { javaFindSuitable = old })

	_, err := chooseJava(&Options{ExtraJavaDirs: []string{"/game/runtime"}}, java.Constraints{Minimum: 25})
	if err == nil {
		t.Fatal("探测失败时应当返回错误")
	}
	if err.Error() != wantMsg {
		t.Errorf("错误文案 = %q，期望 %q", err.Error(), wantMsg)
	}
	if lines := strings.Split(err.Error(), "\n"); len(lines) != 3 {
		t.Errorf("错误文案应当有 3 行，实际 %d 行", len(lines))
	}
}
