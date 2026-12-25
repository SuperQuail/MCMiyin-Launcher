package game

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
)

// 测试里用到的固定时间戳（整秒，避免 RFC3339 秒级精度带来的歧义）。
const (
	tsNewest   = "2024-06-01T12:00:00Z"
	tsMiddle   = "2024-05-01T12:00:00Z"
	tsOldest   = "2024-04-01T12:00:00Z"
	tsAlphabet = "2024-01-01T12:00:00Z"
)

// newVersionsDir 造一个空的 versions/ 目录。
func newVersionsDir(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "versions")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("创建 versions 目录失败: %v", err)
	}
	return root
}

// writeInstanceFile 在 <versions>/<dirName>/<fileName> 写入内容并返回实例目录路径。
// fileName 可以带子目录（如 mods/foo.jar），中间目录会自动创建。
func writeInstanceFile(t *testing.T, versionsDir, dirName, fileName, content string) string {
	t.Helper()
	dir := filepath.Join(versionsDir, dirName)
	target := filepath.Join(dir, fileName)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatalf("写入 %s 失败: %v", fileName, err)
	}
	return dir
}

// writeInstanceJSON 在实例目录里写版本 JSON。
func writeInstanceJSON(t *testing.T, versionsDir, dirName, jsonName, content string) string {
	t.Helper()
	if jsonName == "" {
		jsonName = dirName + ".json"
	}
	return writeInstanceFile(t, versionsDir, dirName, jsonName, content)
}

// setModTime 把目录 mtime 固定下来，让「按最后游玩时间排序」的断言可复现。
func setModTime(t *testing.T, path, rfc3339 string) {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		t.Fatalf("解析时间 %q 失败: %v", rfc3339, err)
	}
	if err := os.Chtimes(path, tm, tm); err != nil {
		t.Fatalf("设置 %q 的 mtime 失败: %v", path, err)
	}
}

// buildFixture 造一套覆盖各种情况的 versions/ 目录：
//
//	1.20.1                        原版，有 jar，javaVersion=17
//	1.20.1-forge-47.2.0           forge，inheritsFrom 1.20.1（链上有父版本），无 jar
//	fabric-loader-0.15.11-1.20.1  fabric，mods/ 3 个 jar（含一个同名目录）、有 icon.png
//	1.12.2-OptiFine_HD_U_G5       optifine，目录里额外有个同目录的杂 json（应忽略）
//	1.20.4-neoforge-20.4.237     neoforge，父版本 1.20.4 不在本地
//	renamed-dir                   目录名与 json 文件名/id 都不同，唯一的 json 应被采用
//	broken                        坏 json —— 跳过
//	no-json                       没有 json —— 跳过
//	junk-only                     只有 txt —— 跳过
//	multi-json                    两个都不叫 multi-json.json 的 json —— 跳过
//	empty-json                    json 内容为 {} —— 仍算实例，名字退回目录名
func buildFixture(t *testing.T) string {
	t.Helper()
	root := newVersionsDir(t)

	// 1. 原版。
	writeInstanceJSON(t, root, "1.20.1", "", `{
		"id": "1.20.1",
		"type": "release",
		"javaVersion": {"component": "java-runtime-gamma", "majorVersion": 17},
		"libraries": [
			{"name": "net.minecraft:client:1.20.1"},
			{"name": "org.ow2.asm:asm:9.5"}
		]
	}`)
	writeInstanceFile(t, root, "1.20.1", "1.20.1.jar", "fake-jar")

	// 2. Forge：自己的 json 没写 javaVersion，要从父版本 1.20.1 继承。
	writeInstanceJSON(t, root, "1.20.1-forge-47.2.0", "", `{
		"id": "1.20.1-forge-47.2.0",
		"inheritsFrom": "1.20.1",
		"libraries": [
			{"name": "net.minecraftforge:forge:1.20.1-47.2.0"}
		]
	}`)

	// 3. Fabric：带 icon.png 和 mods/。
	writeInstanceJSON(t, root, "fabric-loader-0.15.11-1.20.1", "", `{
		"id": "fabric-loader-0.15.11-1.20.1",
		"inheritsFrom": "1.20.1",
		"libraries": [
			{"name": "net.fabricmc:fabric-loader:0.15.11"},
			{"name": "net.fabricmc:intermediary:1.20.1"}
		]
	}`)
	writeInstanceFile(t, root, "fabric-loader-0.15.11-1.20.1", "icon.png", "png")
	writeInstanceFile(t, root, "fabric-loader-0.15.11-1.20.1", filepath.Join("mods", "sodium.jar"), "mod")
	writeInstanceFile(t, root, "fabric-loader-0.15.11-1.20.1", filepath.Join("mods", "lithium.jar"), "mod")
	writeInstanceFile(t, root, "fabric-loader-0.15.11-1.20.1", filepath.Join("mods", "iris.jar.disabled"), "disabled-mod")
	writeInstanceFile(t, root, "fabric-loader-0.15.11-1.20.1", filepath.Join("mods", "readme.txt"), "readme")
	if err := os.MkdirAll(filepath.Join(root, "fabric-loader-0.15.11-1.20.1", "mods", "不是mod.jar"), 0o755); err != nil {
		t.Fatalf("创建 mods 子目录失败: %v", err)
	}

	// 4. OptiFine：目录里有第二个 json，因为 <目录名>.json 存在，应优先用它。
	writeInstanceJSON(t, root, "1.12.2-OptiFine_HD_U_G5", "", `{
		"id": "1.12.2-OptiFine_HD_U_G5",
		"inheritsFrom": "1.12.2",
		"javaVersion": {"majorVersion": 8},
		"libraries": [
			{"name": "optifine:OptiFine:1.12.2_HD_U_G5"}
		]
	}`)
	writeInstanceFile(t, root, "1.12.2-OptiFine_HD_U_G5", "profiles.json", `{"这不是版本 JSON": true}`)

	// 5. NeoForge：inheritsFrom 指向的 1.20.4 不在本地磁盘上。
	writeInstanceJSON(t, root, "1.20.4-neoforge-20.4.237", "", `{
		"id": "1.20.4-neoforge-20.4.237",
		"inheritsFrom": "1.20.4",
		"libraries": [
			{"name": "net.neoforged:neoforge:20.4.237"},
			{"name": "net.neoforged.fancymodloader:loader:3.0.4"}
		]
	}`)

	// 6. 目录名与 json 对不上：目录里唯一的 json 应该被采用。
	writeInstanceJSON(t, root, "renamed-dir", "weird.json", `{
		"id": "1.19.4-quilt-0.20.0",
		"inheritsFrom": "1.19.4",
		"libraries": [
			{"name": "org.quiltmc:quilt-loader:0.20.0"}
		]
	}`)
	writeInstanceFile(t, root, "renamed-dir", "renamed-dir.jar", "fake-jar")

	// 7. 坏 json —— 整个 Scan 不能因此失败。
	writeInstanceJSON(t, root, "broken", "", `{"id": "broken", `)

	// 8. 完全没有 json。
	if err := os.MkdirAll(filepath.Join(root, "no-json"), 0o755); err != nil {
		t.Fatalf("创建 no-json 目录失败: %v", err)
	}

	// 9. 只有 txt。
	writeInstanceFile(t, root, "junk-only", "notes.txt", "hello")

	// 10. 两个 json 且都不叫 multi-json.json —— 无法判断，跳过。
	writeInstanceFile(t, root, "multi-json", "a.json", `{"id":"a"}`)
	writeInstanceFile(t, root, "multi-json", "b.json", `{"id":"b"}`)

	// 11. 空对象 json —— 解析得动，名字退回目录名。
	writeInstanceJSON(t, root, "empty-json", "", `{}`)

	// 12. versions/ 根目录下的散落文件应被忽略。
	if err := os.WriteFile(filepath.Join(root, "1.20.1.zip"), []byte("zip"), 0o644); err != nil {
		t.Fatalf("写入散落文件失败: %v", err)
	}

	// 统一固定 mtime（必须在所有文件都创建完之后，因为写入会刷新目录 mtime）。
	setModTime(t, filepath.Join(root, "1.20.1-forge-47.2.0"), tsNewest)
	setModTime(t, filepath.Join(root, "1.20.1"), tsMiddle)
	setModTime(t, filepath.Join(root, "fabric-loader-0.15.11-1.20.1"), tsOldest)
	for _, name := range []string{
		"1.12.2-OptiFine_HD_U_G5",
		"1.20.4-neoforge-20.4.237",
		"renamed-dir",
		"broken",
		"no-json",
		"junk-only",
		"multi-json",
		"empty-json",
	} {
		setModTime(t, filepath.Join(root, name), tsAlphabet)
	}

	return root
}

func TestScanFindsExpectedInstances(t *testing.T) {
	root := buildFixture(t)

	got, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan 出错: %v", err)
	}

	// 有 last_played 的按时间倒序排在前，其余按 ID 字母序。
	wantOrder := []string{
		"1.20.1-forge-47.2.0",          // tsNewest
		"1.20.1",                       // tsMiddle
		"fabric-loader-0.15.11-1.20.1", // tsOldest
		"1.12.2-OptiFine_HD_U_G5",      // 同 mtime，按 ID 字母序
		"1.20.4-neoforge-20.4.237",
		"empty-json",
		"renamed-dir",
	}

	gotIDs := make([]string, 0, len(got))
	for _, inst := range got {
		gotIDs = append(gotIDs, inst.ID)
	}
	if !reflect.DeepEqual(gotIDs, wantOrder) {
		t.Fatalf("实例顺序 = %v\n期望 = %v", gotIDs, wantOrder)
	}

	for _, skipped := range []string{"broken", "no-json", "junk-only", "multi-json"} {
		for _, id := range gotIDs {
			if id == skipped {
				t.Errorf("%q 应该被跳过，但出现在结果里", skipped)
			}
		}
	}
}

func TestScanInstanceFields(t *testing.T) {
	root := buildFixture(t)
	absRoot, err := filepath.Abs(root)
	if err != nil {
		t.Fatalf("filepath.Abs 出错: %v", err)
	}

	got, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan 出错: %v", err)
	}
	byID := make(map[string]Instance, len(got))
	for _, inst := range got {
		byID[inst.ID] = inst
	}

	tests := []struct {
		id string
		// 期望值
		name     string
		version  string
		loader   string
		icon     string
		java     int
		hasJar   bool
		modCount int
	}{
		{"1.20.1", "1.20.1", "1.20.1", "vanilla", "", 17, true, 0},
		{"1.20.1-forge-47.2.0", "1.20.1-forge-47.2.0", "1.20.1", "forge", "", 17, false, 0},
		{"fabric-loader-0.15.11-1.20.1", "fabric-loader-0.15.11-1.20.1", "1.20.1", "fabric", "icon.png", 17, false, 2},
		{"1.12.2-OptiFine_HD_U_G5", "1.12.2-OptiFine_HD_U_G5", "1.12.2", "optifine", "", 8, false, 0},
		{"1.20.4-neoforge-20.4.237", "1.20.4-neoforge-20.4.237", "1.20.4", "neoforge", "", 0, false, 0},
		{"renamed-dir", "1.19.4-quilt-0.20.0", "1.19.4", "quilt", "", 0, true, 0},
		{"empty-json", "empty-json", "empty-json", "vanilla", "", 0, false, 0},
	}

	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			inst, ok := byID[tc.id]
			if !ok {
				t.Fatalf("结果里找不到实例 %q", tc.id)
			}
			if inst.Name != tc.name {
				t.Errorf("Name = %q，期望 %q", inst.Name, tc.name)
			}
			if inst.Version != tc.version {
				t.Errorf("Version = %q，期望 %q", inst.Version, tc.version)
			}
			if inst.Loader != tc.loader {
				t.Errorf("Loader = %q，期望 %q", inst.Loader, tc.loader)
			}
			if inst.Icon != tc.icon {
				t.Errorf("Icon = %q，期望 %q", inst.Icon, tc.icon)
			}
			if inst.JavaMajor != tc.java {
				t.Errorf("JavaMajor = %d，期望 %d", inst.JavaMajor, tc.java)
			}
			if inst.HasJar != tc.hasJar {
				t.Errorf("HasJar = %v，期望 %v", inst.HasJar, tc.hasJar)
			}
			if inst.ModCount != tc.modCount {
				t.Errorf("ModCount = %d，期望 %d", inst.ModCount, tc.modCount)
			}
			wantPath := filepath.Join(absRoot, tc.id)
			if inst.Path != wantPath {
				t.Errorf("Path = %q，期望 %q（绝对路径）", inst.Path, wantPath)
			}
		})
	}
}

func TestScanLastPlayedFromDirModTime(t *testing.T) {
	root := buildFixture(t)

	got, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan 出错: %v", err)
	}

	want := map[string]string{
		"1.20.1-forge-47.2.0":          tsNewest,
		"1.20.1":                       tsMiddle,
		"fabric-loader-0.15.11-1.20.1": tsOldest,
	}
	seen := 0
	for _, inst := range got {
		if exp, ok := want[inst.ID]; ok {
			seen++
			if inst.LastPlayed != exp {
				t.Errorf("%s 的 LastPlayed = %q，期望 %q", inst.ID, inst.LastPlayed, exp)
			}
			if _, err := time.Parse(time.RFC3339, inst.LastPlayed); err != nil {
				t.Errorf("%s 的 LastPlayed 不是合法 RFC3339: %v", inst.ID, err)
			}
		}
	}
	if seen != len(want) {
		t.Errorf("只校验到 %d/%d 个实例的 LastPlayed", seen, len(want))
	}
}

func TestScanEmptyVersionsDir(t *testing.T) {
	root := newVersionsDir(t)

	got, err := Scan(root)
	if err != nil {
		t.Fatalf("空 versions 目录不该报错: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("期望空列表，得到 %d 项", len(got))
	}
	if got == nil {
		t.Error("期望空切片而不是 nil（方便前端直接序列化成 []）")
	}
}

func TestScanMissingVersionsDir(t *testing.T) {
	root := filepath.Join(t.TempDir(), "还没有 versions")

	got, err := Scan(root)
	if err == nil {
		t.Fatal("目录不存在时应返回错误")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("错误应可用 errors.Is(err, fs.ErrNotExist) 判断，得到: %v", err)
	}
	if got != nil {
		t.Errorf("出错时应返回 nil 列表，得到 %#v", got)
	}
}

// 环形 inheritsFrom 必须被截断，不应导致扫描挂起。
func TestScanHandlesInheritsCycle(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "cycle-a", "", `{"id":"cycle-a","inheritsFrom":"cycle-b"}`)
	writeInstanceJSON(t, root, "cycle-b", "", `{"id":"cycle-b","inheritsFrom":"cycle-a"}`)

	got, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan 出错: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("期望 2 个实例，得到 %d 个", len(got))
	}
	for _, inst := range got {
		if inst.Loader != "vanilla" {
			t.Errorf("%s Loader = %q，期望 vanilla", inst.ID, inst.Loader)
		}
		if inst.Version == "" {
			t.Errorf("%s 的 Version 不该为空", inst.ID)
		}
	}
}

func TestScanLongInheritsChain(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "v1", "", `{"id":"v1"}`)
	writeInstanceJSON(t, root, "v2", "", `{"id":"v2","inheritsFrom":"v1"}`)
	writeInstanceJSON(t, root, "v3", "", `{"id":"v3","inheritsFrom":"v2"}`)

	got, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan 出错: %v", err)
	}
	for _, inst := range got {
		if inst.Version != "v1" {
			t.Errorf("%s 的 Version = %q，期望沿链找到 v1", inst.ID, inst.Version)
		}
	}
}

func TestDetectLoader(t *testing.T) {
	lib := func(names ...string) []library {
		libs := make([]library, 0, len(names))
		for _, n := range names {
			libs = append(libs, library{Name: n})
		}
		return libs
	}

	tests := []struct {
		name string
		ids  []string
		libs []library
		want string
	}{
		{
			name: "纯原版：只有 mojang 库",
			ids:  []string{"1.20.1"},
			libs: lib("net.minecraft:client:1.20.1", "com.mojang:brigadier:1.1.8"),
			want: "vanilla",
		},
		{
			name: "什么线索都没有",
			ids:  nil,
			libs: nil,
			want: "vanilla",
		},
		{
			name: "Forge：net.minecraftforge 库",
			ids:  []string{"1.20.1-forge-47.2.0", "1.20.1"},
			libs: lib("net.minecraftforge:forge:1.20.1-47.2.0"),
			want: "forge",
		},
		{
			name: "Forge：只有 id 里有 forge",
			ids:  []string{"1.12.2-forge1.12.2-14.23.5.2859"},
			libs: nil,
			want: "forge",
		},
		{
			name: "NeoForge：net.neoforged 库优先于 forge",
			ids:  []string{"1.20.4-neoforge-20.4.237"},
			libs: lib("net.neoforged:neoforge:20.4.237", "net.minecraftforge:forge:1.20.4-47.2.0"),
			want: "neoforge",
		},
		{
			name: "NeoForge：只有 id 里有 neoforge（不因含 forge 误判成 forge）",
			ids:  []string{"1.20.2-neoforge-20.2.88"},
			libs: nil,
			want: "neoforge",
		},
		{
			name: "NeoForge：老式 net.neoforged:forge 也算 neoforge",
			ids:  []string{"1.20.1-neoforge"},
			libs: lib("net.neoforged:forge:1.20.1-47.1.76"),
			want: "neoforge",
		},
		{
			name: "Fabric：net.fabricmc:fabric-loader",
			ids:  []string{"fabric-loader-0.15.11-1.20.1", "1.20.1"},
			libs: lib("net.fabricmc:fabric-loader:0.15.11"),
			want: "fabric",
		},
		{
			name: "Quilt：org.quiltmc 库",
			ids:  []string{"1.19.4-quilt-0.20.0"},
			libs: lib("org.quiltmc:quilt-loader:0.20.0"),
			want: "quilt",
		},
		{
			name: "OptiFine：id 里带 optifine",
			ids:  []string{"1.12.2-OptiFine_HD_U_G5", "1.12.2"},
			libs: nil,
			want: "optifine",
		},
		{
			name: "OptiFine：只有库名里带 optifine",
			ids:  []string{"1.12.2-custom"},
			libs: lib("optifine:OptiFine:1.12.2_HD_U_G5"),
			want: "optifine",
		},
		{
			name: "Cleanroom：id 里带 cleanroom",
			ids:  []string{"1.12.2-cleanroom-0.2.5"},
			libs: lib("com.cleanroommc:cleanroom-loader:0.2.5"),
			want: "cleanroom",
		},
		{
			name: "LegacyFabric：id 里带 legacyfabric",
			ids:  []string{"1.8.9-legacyfabric-1.3.19"},
			libs: lib("net.fabricmc:fabric-loader:0.14.9"),
			want: "legacyfabric",
		},
		{
			name: "LegacyFabric：只能从 maven 地址认出来",
			ids:  []string{"1.8.9-fabric"},
			libs: []library{{
				Name: "net.fabricmc:fabric-loader:0.14.9",
				URL:  "https://maven.legacyfabric.net/",
			}},
			want: "legacyfabric",
		},
		{
			name: "大小写不敏感",
			ids:  []string{"1.20.1-NeoForge-21.0.0"},
			libs: nil,
			want: "neoforge",
		},
		{
			name: "含 neo 但不含 forge 时不误判成 forge",
			ids:  []string{"1.20.1-neo"},
			libs: nil,
			want: "vanilla",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectLoader(tc.ids, tc.libs); got != tc.want {
				t.Errorf("detectLoader(%v, %v) = %q，期望 %q", tc.ids, tc.libs, got, tc.want)
			}
		})
	}
}

func TestSortInstances(t *testing.T) {
	newInst := func(id, lastPlayed string) Instance {
		return Instance{ID: id, LastPlayed: lastPlayed}
	}

	list := []Instance{
		newInst("zulu", ""),
		newInst("alpha", ""),
		newInst("old", "2024-01-01T00:00:00Z"),
		newInst("newer", "2024-06-01T00:00:00Z"),
		newInst("tie-b", "2024-03-01T00:00:00Z"),
		newInst("tie-a", "2024-03-01T00:00:00Z"),
		newInst("Alpha2", "2024-01-01T00:00:00Z"),
	}

	sortInstances(list)

	want := []string{
		"newer",  // 2024-06-01
		"tie-a",  // 2024-03-01，与 tie-b 同时间，按 ID 字母序
		"tie-b",  // 2024-03-01
		"Alpha2", // 2024-01-01，与 old 同时间，忽略大小写按字母序
		"old",    // 2024-01-01
		"alpha",  // 无 last_played，按 ID 字母序
		"zulu",   // 无 last_played
	}
	got := make([]string, 0, len(list))
	for _, inst := range list {
		got = append(got, inst.ID)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("排序结果 = %v\n期望 = %v", got, want)
	}
}

// 非法格式的 LastPlayed 视为「没有时间」，不应扰乱排序。
func TestSortInstancesIgnoresBadTimestamp(t *testing.T) {
	list := []Instance{
		{ID: "bad", LastPlayed: "昨天"},
		{ID: "good", LastPlayed: "2024-01-01T00:00:00Z"},
	}
	sortInstances(list)

	if list[0].ID != "good" {
		t.Errorf("首项 = %q，期望 good", list[0].ID)
	}
}

func TestCountJars(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mods")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	for _, name := range []string{"a.jar", "b.JAR", "c.jar.disabled", "readme.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("写入 %s 失败: %v", name, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "看起来像mod.jar"), 0o755); err != nil {
		t.Fatalf("创建子目录失败: %v", err)
	}

	if got := countJars(dir); got != 2 {
		t.Errorf("countJars = %d，期望 2（a.jar 与 b.JAR）", got)
	}
	if got := countJars(filepath.Join(t.TempDir(), "不存在")); got != 0 {
		t.Errorf("目录不存在时 countJars = %d，期望 0", got)
	}
}

func TestListDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mods")
	if err := os.MkdirAll(filepath.Join(dir, "子目录"), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	for _, name := range []string{"b.jar", "a.jar", "c.JAR", "readme.txt", "d.jar.disabled"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("写入 %s 失败: %v", name, err)
		}
	}

	tests := []struct {
		name string
		exts []string
		want []string
	}{
		{
			name: "不过滤：列出全部文件并跳过子目录",
			exts: nil,
			want: []string{"a.jar", "b.jar", "c.JAR", "d.jar.disabled", "readme.txt"},
		},
		{
			name: "带点的扩展名",
			exts: []string{".jar"},
			want: []string{"a.jar", "b.jar", "c.JAR"},
		},
		{
			name: "不带点的扩展名",
			exts: []string{"jar"},
			want: []string{"a.jar", "b.jar", "c.JAR"},
		},
		{
			name: "多个扩展名",
			exts: []string{".txt", "jar"},
			want: []string{"a.jar", "b.jar", "c.JAR", "readme.txt"},
		},
		{
			name: "没有匹配项时返回空切片",
			exts: []string{".zip"},
			want: []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ListDir(dir, tc.exts...)
			if err != nil {
				t.Fatalf("ListDir 出错: %v", err)
			}
			if got == nil {
				t.Fatal("期望空切片而不是 nil")
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ListDir = %v，期望 %v", got, tc.want)
			}
		})
	}
}

func TestListDirMissing(t *testing.T) {
	got, err := ListDir(filepath.Join(t.TempDir(), "没有这个目录"), ".jar")
	if err == nil {
		t.Fatal("目录不存在时应返回错误")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("错误应可用 errors.Is(err, fs.ErrNotExist) 判断，得到: %v", err)
	}
	if got != nil {
		t.Errorf("出错时应返回 nil，得到 %#v", got)
	}
}

// Instance 的 JSON 字段名是对前端的契约，改动需谨慎。
func TestInstanceJSONTags(t *testing.T) {
	want := map[string]string{
		"ID":            "id",
		"Name":          "name",
		"Path":          "path",
		"Version":       "version",
		"Loader":        "loader",
		"LoaderVersion": "loader_version,omitempty",
		"OptiFine":      "optifine,omitempty",
		"Modpack":       "modpack,omitempty",
		"Icon":          "icon",
		"LastPlayed":    "last_played",
		"JavaMajor":     "java_major",
		"HasJar":        "has_jar",
		"ModCount":      "mod_count",
	}
	assertJSONTags(t, reflect.TypeOf(Instance{}), want)
}

// assertJSONTags 校验结构体的 json 标签与期望一致，避免前端契约被意外修改。
func assertJSONTags(t *testing.T, typ reflect.Type, want map[string]string) {
	t.Helper()
	if typ.NumField() != len(want) {
		t.Fatalf("%s 有 %d 个字段，期望 %d 个", typ.Name(), typ.NumField(), len(want))
	}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		tag := f.Tag.Get("json")
		if tag != want[f.Name] {
			t.Errorf("%s.%s 的 json 标签 = %q，期望 %q", typ.Name(), f.Name, tag, want[f.Name])
		}
	}
}

// TestScanLastPlayedFromMarker 断言实例目录里的 .lastplayed 标记优先于目录修改时间。
func TestScanLastPlayedFromMarker(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "1.20.1", "1.20.1.json", `{"id":"1.20.1"}`)

	// 标记写的是 2024-05-06T07:08:09Z。
	stamp := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC).UnixMilli()
	writeInstanceFile(t, root, "1.20.1", lastPlayedFileName, strconv.FormatInt(stamp, 10))

	got, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan 出错: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("实例数 = %d，期望 1", len(got))
	}
	want := time.UnixMilli(stamp).UTC().Format(time.RFC3339)
	if got[0].LastPlayed != want {
		t.Errorf("LastPlayed = %q，期望 %q（优先读 .lastplayed）", got[0].LastPlayed, want)
	}
}

// TestScanLastPlayedIgnoresBadMarker 断言标记内容不可解析时退回目录修改时间。
func TestScanLastPlayedIgnoresBadMarker(t *testing.T) {
	root := newVersionsDir(t)
	writeInstanceJSON(t, root, "1.20.1", "1.20.1.json", `{"id":"1.20.1"}`)
	writeInstanceFile(t, root, "1.20.1", lastPlayedFileName, "不是时间戳")

	got, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan 出错: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("实例数 = %d，期望 1", len(got))
	}
	if got[0].LastPlayed == "" {
		t.Error("标记不可解析时应退回目录修改时间")
	}
	if _, err := time.Parse(time.RFC3339, got[0].LastPlayed); err != nil {
		t.Errorf("LastPlayed 不是合法 RFC3339: %q", got[0].LastPlayed)
	}
}
