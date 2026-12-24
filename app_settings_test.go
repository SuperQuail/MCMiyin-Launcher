package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/config"
)

// TestGetSettingsShowsDefaultGameDirAsRelative 断言默认游戏目录在界面上展示为
// ".minecraft"，而内部逻辑仍用绝对路径。
func TestGetSettingsShowsDefaultGameDirAsRelative(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	defaultDir := filepath.Join(root, ".minecraft")

	if got := app.GetSettings().GameDir; got != ".minecraft" {
		t.Fatalf("GetSettings().GameDir = %q，期望 \".minecraft\"", got)
	}
	if got := app.settingsRaw().GameDir; got != defaultDir {
		t.Fatalf("内部使用的游戏目录 = %q，期望 %q", got, defaultDir)
	}

	// 内部逻辑按绝对路径工作：示例实例能扫描到。
	writeTestVersion(t, defaultDir, "1.20.1")
	instances, err := app.ListInstances()
	if err != nil {
		t.Fatalf("ListInstances 失败: %v", err)
	}
	if len(instances) != 1 || instances[0].ID != "1.20.1" {
		t.Fatalf("实例扫描结果 = %+v，期望扫描到 1.20.1", instances)
	}
}

// TestGetSettingsCustomGameDir 断言自定义游戏目录返回绝对路径。
func TestGetSettingsCustomGameDir(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	custom := filepath.Join(root, "my-minecraft")

	if err := app.SaveSettings(config.Settings{GameDir: custom}); err != nil {
		t.Fatalf("SaveSettings 失败: %v", err)
	}
	if got := app.GetSettings().GameDir; got != custom {
		t.Errorf("GetSettings().GameDir = %q，期望 %q", got, custom)
	}
	if got := app.settingsRaw().GameDir; got != custom {
		t.Errorf("内部使用的游戏目录 = %q，期望 %q", got, custom)
	}
}

// TestSaveSettingsDefaultGameDirRestoresDefault 断言保存 ".minecraft" 与空串都会
// 回到默认游戏目录，并且写盘时仍然是相对值。
func TestSaveSettingsDefaultGameDirRestoresDefault(t *testing.T) {
	cases := []struct {
		name string
		dir  string
	}{
		{name: "相对值", dir: ".minecraft"},
		{name: "空串", dir: ""},
		{name: "默认目录的绝对路径", dir: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			app := newInstanceTestApp(t, root)
			defaultDir := filepath.Join(root, ".minecraft")

			// 先改成自定义目录，再恢复默认。
			if err := app.SaveSettings(config.Settings{GameDir: filepath.Join(root, "other")}); err != nil {
				t.Fatalf("SaveSettings 失败: %v", err)
			}
			dir := tc.dir
			if tc.name == "默认目录的绝对路径" {
				dir = defaultDir
			}
			if err := app.SaveSettings(config.Settings{GameDir: dir}); err != nil {
				t.Fatalf("SaveSettings 失败: %v", err)
			}
			if got := app.settingsRaw().GameDir; got != defaultDir {
				t.Errorf("内部游戏目录 = %q，期望 %q", got, defaultDir)
			}
			if got := app.GetSettings().GameDir; got != ".minecraft" {
				t.Errorf("GetSettings().GameDir = %q，期望 \".minecraft\"", got)
			}

			// 盘上的设置文件里写的是相对值。
			data, err := os.ReadFile(config.SettingsPath(app.dataDir))
			if err != nil {
				t.Fatalf("读取设置文件失败: %v", err)
			}
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(data, &raw); err != nil {
				t.Fatalf("解析设置文件失败: %v", err)
			}
			if got := strings.Trim(string(raw["game_dir"]), `"`); got != ".minecraft" {
				t.Errorf("设置文件里的 game_dir = %q，期望 \".minecraft\"", got)
			}
		})
	}
}

// TestGetSettingsReturnsCopy 断言界面拿到的是副本，改动它不影响内部设置。
func TestGetSettingsReturnsCopy(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	s := app.GetSettings()
	s.GameDir = filepath.Join(root, "changed")
	s.MaxMemoryMB = 1
	if got := app.settingsRaw(); got.MaxMemoryMB == 1 || got.GameDir == s.GameDir {
		t.Errorf("修改返回值不应影响内部设置: %+v", got)
	}
}
