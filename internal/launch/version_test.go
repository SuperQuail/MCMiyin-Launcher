package launch

import (
	"strings"
	"testing"
)

func TestMergeChainInheritsFrom(t *testing.T) {
	parent := map[string]any{
		"id":        "1.20.1",
		"type":      "release",
		"mainClass": "net.minecraft.client.main.Main",
		"assets":    "5",
		"assetIndex": map[string]any{
			"id": "5",
		},
		"javaVersion": map[string]any{"majorVersion": 17},
		"arguments": map[string]any{
			"game": []any{"--parent-game", "${auth_player_name}"},
			"jvm":  []any{"-Dparent=true"},
		},
		"libraries": []any{
			map[string]any{"name": "com.example:shared:1.0", "downloads": map[string]any{"artifact": map[string]any{"path": "com/example/shared/1.0/shared-1.0.jar"}}},
			map[string]any{"name": "com.example:parent-only:1.0", "downloads": map[string]any{"artifact": map[string]any{"path": "com/example/parent-only/1.0/parent-only-1.0.jar"}}},
		},
	}
	child := map[string]any{
		"id":           "1.20.1-forge-47.2.0",
		"inheritsFrom": "1.20.1",
		"mainClass":    "cpw.mods.bootstraplauncher.BootstrapLauncher",
		"arguments": map[string]any{
			"game": []any{"--child-game"},
			"jvm":  []any{"-Dchild=true"},
		},
		"libraries": []any{
			// 同名库：子版本的下载信息优先，父版本那条要被去掉。
			map[string]any{"name": "com.example:shared:1.1", "downloads": map[string]any{"artifact": map[string]any{"path": "com/example/shared/1.1/shared-1.1.jar"}}},
			map[string]any{"name": "com.example:child-only:2.0", "downloads": map[string]any{"artifact": map[string]any{"path": "com/example/child-only/2.0/child-only-2.0.jar"}}},
		},
	}

	g := newFakeGameDir(t)
	g.writeVersion("1.20.1", parent)
	g.writeVersion("1.20.1-forge-47.2.0", child)

	chain, err := loadVersionChain(g.root, "1.20.1-forge-47.2.0")
	if err != nil {
		t.Fatalf("loadVersionChain 失败: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("继承链长度 = %d，期望 2", len(chain))
	}
	if chain[0].ID != "1.20.1-forge-47.2.0" || chain[1].ID != "1.20.1" {
		t.Errorf("继承链顺序不对（应子在前根在后）: %s, %s", chain[0].ID, chain[1].ID)
	}

	merged := mergeChain(chain)

	// 子版本覆盖 mainClass。
	if merged.MainClass != "cpw.mods.bootstraplauncher.BootstrapLauncher" {
		t.Errorf("mainClass = %q，应被子版本覆盖", merged.MainClass)
	}
	// 子版本没写的字段从父版本继承。
	if merged.Assets != "5" {
		t.Errorf("assets = %q，应从父版本继承 5", merged.Assets)
	}
	if merged.AssetIndex == nil || merged.AssetIndex.ID != "5" {
		t.Errorf("assetIndex 应从父版本继承")
	}
	if merged.JavaVersion == nil || merged.JavaVersion.MajorVersion != 17 {
		t.Errorf("javaVersion 应从父版本继承")
	}
	if merged.Type != "release" {
		t.Errorf("type = %q，应从父版本继承 release", merged.Type)
	}

	// libraries：子在前、父在后，按 group:artifact 去重（子优先）。
	wantLibs := []string{
		"com/example/shared/1.1/shared-1.1.jar",
		"com/example/child-only/2.0/child-only-2.0.jar",
		"com/example/parent-only/1.0/parent-only-1.0.jar",
	}
	if len(merged.Libraries) != len(wantLibs) {
		t.Fatalf("合并后库数量 = %d，期望 %d（去重后）", len(merged.Libraries), len(wantLibs))
	}
	for i, want := range wantLibs {
		got := merged.Libraries[i].Downloads.Artifact.Path
		if got != want {
			t.Errorf("libraries[%d] = %s，期望 %s", i, got, want)
		}
	}

	// arguments：父在前、子在后（HMCL Arguments.merge(parent, child)）。
	if merged.Arguments == nil {
		t.Fatal("合并后 arguments 为空")
	}
	if len(merged.Arguments.Game) != 3 ||
		merged.Arguments.Game[0].Values[0] != "--parent-game" ||
		merged.Arguments.Game[1].Values[0] != "${auth_player_name}" ||
		merged.Arguments.Game[2].Values[0] != "--child-game" {
		t.Errorf("arguments.game 顺序不对: %+v", merged.Arguments.Game)
	}
	if len(merged.Arguments.JVM) != 2 || merged.Arguments.JVM[0].Values[0] != "-Dparent=true" || merged.Arguments.JVM[1].Values[0] != "-Dchild=true" {
		t.Errorf("arguments.jvm 顺序不对: %+v", merged.Arguments.JVM)
	}
}

func TestLoadVersionChainMissingParent(t *testing.T) {
	g := newFakeGameDir(t)
	g.writeVersion("1.20.1-forge", map[string]any{"id": "1.20.1-forge", "inheritsFrom": "1.20.1"})

	_, err := loadVersionChain(g.root, "1.20.1-forge")
	if err == nil {
		t.Fatal("缺失父版本应当报错")
	}
	if !strings.Contains(err.Error(), "1.20.1") || !strings.Contains(err.Error(), "重新安装") {
		t.Errorf("错误信息不够明确: %v", err)
	}
}

func TestLoadVersionChainCycle(t *testing.T) {
	g := newFakeGameDir(t)
	g.writeVersion("a", map[string]any{"id": "a", "inheritsFrom": "b"})
	g.writeVersion("b", map[string]any{"id": "b", "inheritsFrom": "a"})

	_, err := loadVersionChain(g.root, "a")
	if err == nil {
		t.Fatal("环形继承应当报错")
	}
	if !strings.Contains(err.Error(), "环形继承") {
		t.Errorf("错误信息应说明环形继承: %v", err)
	}
}

func TestLoadVersionChainDepthLimit(t *testing.T) {
	g := newFakeGameDir(t)
	// 造一条比 maxChainDepth 更长的链。
	for i := 0; i < maxChainDepth+2; i++ {
		id := "v" + string(rune('a'+i))
		parent := ""
		if i > 0 {
			parent = "v" + string(rune('a'+i-1))
		}
		g.writeVersion(id, map[string]any{"id": id, "inheritsFrom": parent})
	}
	_, err := loadVersionChain(g.root, "v"+string(rune('a'+maxChainDepth+1)))
	if err == nil {
		t.Fatal("超过深度上限应当报错")
	}
	if !strings.Contains(err.Error(), "继承链") {
		t.Errorf("错误信息应提到继承链: %v", err)
	}
}

func TestRuleAllows(t *testing.T) {
	win := environment{OS: osWindows, Arch: "x86_64", Bits: "64", Features: map[string]bool{}}
	linux := environment{OS: osLinux, Arch: "x86_64", Bits: "64", Features: map[string]bool{}}
	arm := environment{OS: osWindows, Arch: "arm64", Bits: "64", Features: map[string]bool{}}

	cases := []struct {
		name  string
		rules []rule
		e     environment
		want  bool
	}{
		{"无 rules 默认允许", nil, win, true},
		{"allow windows", []rule{{Action: "allow", OS: &ruleOS{Name: "windows"}}}, win, true},
		{"allow windows 在 linux 上不成立", []rule{{Action: "allow", OS: &ruleOS{Name: "windows"}}}, linux, false},
		{
			"allow windows + disallow osx",
			[]rule{{Action: "allow", OS: &ruleOS{Name: "windows"}}, {Action: "disallow", OS: &ruleOS{Name: "osx"}}},
			win, true,
		},
		{
			"只有 disallow 且不命中：按官方语义不允许",
			[]rule{{Action: "disallow", OS: &ruleOS{Name: "osx"}}},
			win, false,
		},
		{"os.arch x86 不匹配 x86_64", []rule{{Action: "allow", OS: &ruleOS{Arch: "x86"}}}, win, false},
		{"os.arch amd64 匹配 x86_64", []rule{{Action: "allow", OS: &ruleOS{Arch: "amd64"}}}, win, true},
		{"os.arch arm64 匹配 arm64", []rule{{Action: "allow", OS: &ruleOS{Arch: "arm64"}}}, arm, true},
		{"os.arch x86_64 不匹配 arm64", []rule{{Action: "allow", OS: &ruleOS{Arch: "x86_64"}}}, arm, false},
		{
			"os.name 合并写法 windows-x86_64",
			[]rule{{Action: "allow", OS: &ruleOS{Name: "windows-x86_64"}}},
			win, true,
		},
		{
			"os.name 合并写法 windows-x86_64 不匹配 arm64",
			[]rule{{Action: "allow", OS: &ruleOS{Name: "windows-x86_64"}}},
			arm, false,
		},
		{
			"os.version 未知时忽略该条件",
			[]rule{{Action: "allow", OS: &ruleOS{Name: "windows", Version: "^10\\."}}},
			win, true,
		},
		{"缺少 action 的规则按 allow 处理", []rule{{OS: &ruleOS{Name: "windows"}}}, win, true},
		{"缺少 action 的规则不命中时不生效", []rule{{OS: &ruleOS{Name: "osx"}}}, win, false},
		{"未知 action 按 allow 处理", []rule{{Action: "whatever", OS: &ruleOS{Name: "windows"}}}, win, true},
	}

	for _, c := range cases {
		if got := ruleAllows(c.rules, c.e); got != c.want {
			t.Errorf("%s: ruleAllows = %v，期望 %v", c.name, got, c.want)
		}
	}
}

func TestRuleAllowsFeatures(t *testing.T) {
	base := environment{OS: osWindows, Arch: "x86_64", Bits: "64"}

	// 没有提供特性时按 false 处理。
	base.Features = map[string]bool{}
	rules := []rule{{Action: "allow", Features: map[string]bool{"has_custom_resolution": true}}}
	if ruleAllows(rules, base) {
		t.Errorf("has_custom_resolution=false 时不该命中")
	}

	base.Features = map[string]bool{"has_custom_resolution": true}
	if !ruleAllows(rules, base) {
		t.Errorf("has_custom_resolution=true 时应当命中")
	}

	// is_demo 只在测试模式下为 true。
	demoRules := []rule{{Action: "allow", Features: map[string]bool{"is_demo": true}}}
	if ruleAllows(demoRules, environment{OS: osWindows, Arch: "x86_64", Features: map[string]bool{"is_demo": false}}) {
		t.Errorf("非测试模式不该命中 is_demo 规则")
	}
	if !ruleAllows(demoRules, environment{OS: osWindows, Arch: "x86_64", Features: map[string]bool{"is_demo": true}}) {
		t.Errorf("测试模式应命中 is_demo 规则")
	}
}

func TestNativeDescriptorsArchFilter(t *testing.T) {
	x64 := nativeDescriptors(osWindows, "x86_64", "64")
	mustHave := []string{"windows", "natives-windows", "natives-windows-x86_64", "natives-windows-amd64", "natives-windows-64", "native-windows"}
	mustNotHave := []string{"natives-windows-x86", "natives-windows-arm64", "natives-windows-aarch64", "natives-linux", "natives-osx"}

	set := make(map[string]bool, len(x64))
	for _, d := range x64 {
		set[d] = true
	}
	for _, want := range mustHave {
		if !set[want] {
			t.Errorf("x86_64 主机的描述符里应有 %s，实际: %v", want, x64)
		}
	}
	for _, bad := range mustNotHave {
		if set[bad] {
			t.Errorf("x86_64 主机的描述符里不该有 %s", bad)
		}
	}

	arm := nativeDescriptors(osWindows, "arm64", "64")
	armSet := make(map[string]bool, len(arm))
	for _, d := range arm {
		armSet[d] = true
	}
	if !armSet["natives-windows-arm64"] {
		t.Errorf("arm64 主机应接受 natives-windows-arm64")
	}
	if armSet["natives-windows-x86_64"] {
		t.Errorf("arm64 主机不该接受 natives-windows-x86_64")
	}

	// macOS 的现代原生库分类器写作 natives-macos，与 rules 里的 osx 不同。
	mac := nativeDescriptors(osOSX, "arm64", "64")
	macSet := make(map[string]bool, len(mac))
	for _, d := range mac {
		macSet[d] = true
	}
	if !macSet["natives-macos"] || !macSet["natives-macos-arm64"] {
		t.Errorf("macOS 描述符里应有 natives-macos 与 natives-macos-arm64，实际: %v", mac)
	}
	if macSet["natives-macos-x86_64"] {
		t.Errorf("arm64 主机不该接受 natives-macos-x86_64")
	}
}

func TestNativeTasksLegacyAndModern(t *testing.T) {
	g := newFakeGameDir(t)
	win64 := environment{OS: osWindows, Arch: "x86_64", Bits: "64"}

	// 旧式：natives 映射 + classifiers。
	legacy := []library{
		{
			Name:    "org.lwjgl.lwjgl:lwjgl-platform:2.9.1",
			Natives: map[string]string{"windows": "natives-windows", "linux": "natives-linux"},
			Downloads: &libraryDownloads{Classifiers: map[string]downloadInfo{
				"natives-windows": {Path: "org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-natives-windows.jar"},
				"natives-linux":   {Path: "org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-natives-linux.jar"},
			}},
		},
		{
			// ${arch} 展开成 64。
			Name:    "tv.twitch:twitch-platform:5.16",
			Natives: map[string]string{"windows": "natives-windows-${arch}"},
			Downloads: &libraryDownloads{Classifiers: map[string]downloadInfo{
				"natives-windows-64": {Path: "tv/twitch/twitch-platform/5.16/twitch-platform-5.16-natives-windows-64.jar"},
				"natives-windows-32": {Path: "tv/twitch/twitch-platform/5.16/twitch-platform-5.16-natives-windows-32.jar"},
			}},
		},
	}

	// 现代：分类器写在库名里，按架构过滤。
	modern := []library{
		{Name: "org.lwjgl:lwjgl:3.3.3:natives-windows", Downloads: &libraryDownloads{Artifact: &downloadInfo{Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar"}}},
		{Name: "org.lwjgl:lwjgl:3.3.3:natives-windows-x86_64", Downloads: &libraryDownloads{Artifact: &downloadInfo{Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows-x86_64.jar"}}},
		{Name: "org.lwjgl:lwjgl:3.3.3:natives-windows-amd64", Downloads: &libraryDownloads{Artifact: &downloadInfo{Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows-amd64.jar"}}},
		{Name: "org.lwjgl:lwjgl:3.3.3:natives-windows-arm64", Downloads: &libraryDownloads{Artifact: &downloadInfo{Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows-arm64.jar"}}},
		{Name: "org.lwjgl:lwjgl:3.3.3:natives-windows-x86", Downloads: &libraryDownloads{Artifact: &downloadInfo{Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows-x86.jar"}}},
		{Name: "org.lwjgl:lwjgl:3.3.3:natives-linux", Downloads: &libraryDownloads{Artifact: &downloadInfo{Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-linux.jar"}}},
		{Name: "org.lwjgl:lwjgl:3.3.3", Downloads: &libraryDownloads{Artifact: &downloadInfo{Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar"}}},
	}

	entries := resolveLibraries(append(legacy, modern...), g.path("libraries"), win64)
	tasks := nativeTasks(entries, g.path("libraries"), win64)

	// classpath 只收本地存在的 jar：造出普通库与两个跨架构 natives 的文件，
	// 验证只有普通库进了 classpath。
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows-arm64.jar")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows-x86.jar")

	got := make([]string, 0, len(tasks))
	for _, task := range tasks {
		got = append(got, task.classifier)
	}
	want := []string{
		"natives-windows",
		"natives-windows-64",
		"natives-windows",
		"natives-windows-x86_64",
		"natives-windows-amd64",
	}
	if len(got) != len(want) {
		t.Fatalf("natives 任务 = %v，期望 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("natives[%d] = %s，期望 %s", i, got[i], want[i])
		}
	}

	// 纯 natives 库不进 classpath，普通库进。
	//
	// 注意：现代版本的 natives 库本身是普通库条目（rules 允许就进 classpath，与 HMCL
	// 一致）；真正按架构过滤的是上面的解压清单，只有匹配主机架构的包会被解压。
	classpath, _ := classpathEntries(entries)
	for _, p := range classpath {
		if strings.Contains(p, "lwjgl-platform") {
			t.Errorf("纯 natives 库不该进 classpath: %s", p)
		}
	}
	foundLwjgl := false
	for _, p := range classpath {
		if strings.HasSuffix(p, "lwjgl-3.3.3.jar") {
			foundLwjgl = true
		}
	}
	if !foundLwjgl {
		t.Errorf("普通库应进 classpath，实际: %v", classpath)
	}
}

// TestUniquePaths 检查保序去重：重复项只保留第一次出现的位置。
func TestUniquePaths(t *testing.T) {
	got := uniquePaths([]string{"a", "b", "a", "c", "b"})
	want := []string{"a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("uniquePaths = %v，期望 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("uniquePaths = %v，期望 %v", got, want)
		}
	}
}
