package main

import (
	"path/filepath"
	"testing"
)

// TestJavaSearchDirs 断言启动时额外参与 Java 探测的目录包含启动器托管的 Java 目录
// 与游戏目录下的 runtime，缺失的目录不加入。
func TestJavaSearchDirs(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	gameDir := filepath.Join(root, ".minecraft")

	got := javaSearchDirs(dataDir, gameDir)
	want := []string{
		filepath.Join(dataDir, "java"),
		filepath.Join(gameDir, "runtime"),
	}
	if len(got) != len(want) {
		t.Fatalf("额外探测目录 = %v，期望 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("额外探测目录[%d] = %q，期望 %q", i, got[i], want[i])
		}
	}

	// 没有数据目录时只有游戏目录下的 runtime。
	got = javaSearchDirs("", gameDir)
	if len(got) != 1 || got[0] != filepath.Join(gameDir, "runtime") {
		t.Errorf("空数据目录时 = %v，期望只有游戏目录下的 runtime", got)
	}

	// 没有游戏目录时只有托管目录。
	got = javaSearchDirs(dataDir, "   ")
	if len(got) != 1 || got[0] != filepath.Join(dataDir, "java") {
		t.Errorf("空游戏目录时 = %v，期望只有托管的 Java 目录", got)
	}

	// 两者都没有时返回空切片。
	if got := javaSearchDirs("", ""); len(got) != 0 {
		t.Errorf("两者都为空时 = %v，期望空", got)
	}
}
