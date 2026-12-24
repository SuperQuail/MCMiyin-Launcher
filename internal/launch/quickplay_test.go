package launch

import (
	"path/filepath"
	"strings"
	"testing"
)

// quickPlayVersion1201 是 1.20.1 风格的版本 JSON，带官方清单里的快速进入参数。
func quickPlayVersion1201() map[string]any {
	v := modernVersion1201()
	args := v["arguments"].(map[string]any)
	game, _ := args["game"].([]any)
	game = append(game,
		map[string]any{
			"rules": []any{map[string]any{"action": "allow", "features": map[string]any{"is_quick_play_singleplayer": true}}},
			"value": []any{"--quickPlaySingleplayer", "${quickPlaySingleplayer}"},
		},
		map[string]any{
			"rules": []any{map[string]any{"action": "allow", "features": map[string]any{"is_quick_play_multiplayer": true}}},
			"value": []any{"--quickPlayMultiplayer", "${quickPlayMultiplayer}"},
		},
		map[string]any{
			"rules": []any{map[string]any{"action": "allow", "features": map[string]any{"has_quick_plays_support": true}}},
			"value": []any{"--quickPlayPath", "${quickPlayPath}"},
		},
	)
	args["game"] = game
	return v
}

// TestPrepareQuickPlaySingleplayer 断言快速进入存档：特性开启后版本 JSON 的
// --quickPlaySingleplayer 生效且只出现一次，日志路径落在工作目录下。
func TestPrepareQuickPlaySingleplayer(t *testing.T) {
	g := prepareModernGame(t, quickPlayVersion1201())
	stubJava(t, java17())
	stubHost(t, "10.0.22631", 8<<30)

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex"},
		OS:              "windows",
		Arch:            "x86_64",
		QuickPlayType:   "singleplayer",
		QuickPlayTarget: "新的世界",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if got := argPairs(plan.Arguments, "--quickPlaySingleplayer"); len(got) != 1 || got[0] != "新的世界" {
		t.Errorf("--quickPlaySingleplayer 应恰好出现一次且取值正确，实际 %v", got)
	}
	if got := argPairs(plan.Arguments, "--quickPlayMultiplayer"); len(got) != 0 {
		t.Errorf("快速进入存档时不该出现 --quickPlayMultiplayer，实际 %v", got)
	}
	wantPath := filepath.Join(g.root, "logs", "quickplay.log")
	if got := argPairs(plan.Arguments, "--quickPlayPath"); len(got) != 1 || got[0] != wantPath {
		t.Errorf("--quickPlayPath = %v，期望 %q", got, wantPath)
	}
	if len(plan.Warnings) != 0 {
		t.Errorf("1.20.1 支持快速进入，不该有提示: %v", plan.Warnings)
	}
}

// TestPrepareQuickPlayMultiplayer 断言快速进入服务器。
func TestPrepareQuickPlayMultiplayer(t *testing.T) {
	g := prepareModernGame(t, quickPlayVersion1201())
	stubJava(t, java17())
	stubHost(t, "10.0.22631", 8<<30)

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex"},
		OS:              "windows",
		Arch:            "x86_64",
		QuickPlayType:   "multiplayer",
		QuickPlayTarget: "play.example.com:25565",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if got := argPairs(plan.Arguments, "--quickPlayMultiplayer"); len(got) != 1 || got[0] != "play.example.com:25565" {
		t.Errorf("--quickPlayMultiplayer 应恰好出现一次且取值正确，实际 %v", got)
	}
	if got := argPairs(plan.Arguments, "--quickPlaySingleplayer"); len(got) != 0 {
		t.Errorf("快速进入服务器时不该出现 --quickPlaySingleplayer，实际 %v", got)
	}
}

// TestPrepareQuickPlayAppendedWithoutVersionArgs 断言版本 JSON 没有快速进入参数时
// 由启动器补上（仍然各自只出现一次）。
func TestPrepareQuickPlayAppendedWithoutVersionArgs(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java17())
	stubHost(t, "10.0.22631", 8<<30)

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex"},
		OS:              "windows",
		Arch:            "x86_64",
		QuickPlayType:   "singleplayer",
		QuickPlayTarget: "world1",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if got := argPairs(plan.Arguments, "--quickPlaySingleplayer"); len(got) != 1 || got[0] != "world1" {
		t.Errorf("版本 JSON 没有快速进入参数时应由启动器补上，实际 %v", got)
	}
}

// TestPrepareQuickPlayLegacyIgnored 断言老版本不支持快速进入：不追加参数并给出提示。
func TestPrepareQuickPlayLegacyIgnored(t *testing.T) {
	g := prepareLegacyGame(t)
	stubJava(t, java17())
	stubHost(t, "10.0.22631", 8<<30)

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.7.10",
		Account:         Account{Name: "Steve"},
		OS:              "windows",
		Arch:            "x86_64",
		QuickPlayType:   "singleplayer",
		QuickPlayTarget: "world1",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if containsArg(plan.Arguments, "--quickPlaySingleplayer") {
		t.Errorf("1.7.10 不支持快速进入，不该追加参数: %v", plan.Arguments)
	}
	found := false
	for _, w := range plan.Warnings {
		if strings.Contains(w, "快速进入") {
			found = true
		}
	}
	if !found {
		t.Errorf("1.7.10 启用快速进入时应给出提示，实际: %v", plan.Warnings)
	}
}

// TestPrepareQuickPlayPathIsolated 断言版本隔离时快速进入日志路径也落在实例目录下。
func TestPrepareQuickPlayPathIsolated(t *testing.T) {
	g := prepareModernGame(t, quickPlayVersion1201())
	stubJava(t, java17())
	stubHost(t, "10.0.22631", 8<<30)

	plan, err := Prepare(&Options{
		GameDir:          g.root,
		InstanceID:       "1.20.1",
		Account:          Account{Name: "Alex"},
		OS:               "windows",
		Arch:             "x86_64",
		VersionIsolation: true,
		QuickPlayType:    "singleplayer",
		QuickPlayTarget:  "world1",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	want := filepath.Join(g.root, "versions", "1.20.1", "logs", "quickplay.log")
	if got := argPairs(plan.Arguments, "--quickPlayPath"); len(got) != 1 || got[0] != want {
		t.Errorf("隔离时 --quickPlayPath = %v，期望 %q", got, want)
	}
}

// TestQuickPlaySupported 断言快速进入的版本判定（1.20 / 23w14a 起）。
func TestQuickPlaySupported(t *testing.T) {
	cases := []struct {
		version string
		want    bool
	}{
		{"1.20", true},
		{"1.20.1", true},
		{"1.21.4", true},
		{"1.19.4", false},
		{"1.7.10", false},
		{"23w14a", true},
		{"23w13a", false},
		{"24w01a", true},
		{"22w50a", false},
		{"", false},
		{"unknown", false},
	}
	for _, c := range cases {
		if got := quickPlaySupported(c.version); got != c.want {
			t.Errorf("quickPlaySupported(%q) = %v，期望 %v", c.version, got, c.want)
		}
	}
}
