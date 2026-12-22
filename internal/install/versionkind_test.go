package install

import (
	"context"
	"testing"
)

// TestIsAprilFools 固定 HMCL GameVersionNumber.isAprilFools 的口径。
//
// 命中的 id 都来自真实版本清单（Mojang version_manifest_v2.json），
// 也就是历年愚人节版本的全集。
func TestIsAprilFools(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		// —— 愚人节版本 ——
		{id: "15w14a", want: true},               // 传统快照里唯一的愚人节版本
		{id: "1.RV-Pre1", want: true},            // 以 1. 开头，但确实是愚人节版本
		{id: "20w14infinite", want: true},        // 非标准写法
		{id: "22w13oneblockatatime", want: true}, // 非标准写法
		{id: "23w13a_or_b", want: true},          // 非标准写法
		{id: "24w14potato", want: true},          // 非标准写法
		{id: "25w14craftmine", want: true},       // 非标准写法
		{id: "3D Shareware v1.34", want: true},   // 非标准写法
		{id: "26w14a", want: true},               // 年份 >= 26 不再算传统快照（2026 愚人节）

		// —— 不是愚人节 ——
		{id: "13w12~", want: false},               // 非标准写法里的例外
		{id: "20w14a", want: false},               // 普通传统快照
		{id: "24w46a", want: false},               // 普通传统快照
		{id: "25w46a", want: false},               // 普通传统快照
		{id: "1.20.1", want: false},               // 正式版本号
		{id: "26.4.1", want: false},               // 按年份编号的正式版本号
		{id: "1.21.4-rc1", want: false},           // 候选版
		{id: "26.4-snapshot-10", want: false},     // 快照（新编号方案）
		{id: "1.14.2 Pre-Release 4", want: false}, // 预发布版
		{id: "b1.7.3", want: false},               // 远古版本
		{id: "a1.2.6", want: false},               // 远古版本
		{id: "c0.30_01c", want: false},            // 远古版本
		{id: "rd-132211", want: false},            // 远古版本（pre-classic）
		{id: "in-20100124", want: false},          // 远古版本（indev）
		{id: "inf-20100618", want: false},         // 远古版本（infdev）
		{id: "", want: false},
	}
	for _, c := range cases {
		if got := isAprilFools(c.id); got != c.want {
			t.Errorf("isAprilFools(%q) = %v，期望 %v", c.id, got, c.want)
		}
	}
}

// TestVersionIDForm 检查版本 id 的形态判定本身（愚人节规则建立在它之上）。
func TestVersionIDForm(t *testing.T) {
	cases := []struct {
		id   string
		want versionIDForm
	}{
		{id: "1.20.1", want: formRelease},
		{id: "26.4.1", want: formRelease},
		{id: "1.21.4-rc1", want: formRelease},
		{id: "0.0", want: formRelease},
		{id: "24w46a", want: formLegacySnapshot},
		{id: "15w14a", want: formLegacySnapshot},
		{id: "24w46a_unobfuscated", want: formLegacySnapshot},
		{id: "26w14a", want: formSpecial},      // 年份 >= 26 不再算传统快照
		{id: "13w12~", want: formSpecial},      // 结尾不是字母
		{id: "23w13a_or_b", want: formSpecial}, // 长度不是 6
		{id: "b1.7.3", want: formOld},
		{id: "a1.2.6", want: formOld},
		{id: "c0.30_01c", want: formOld},
		{id: "rd-132211", want: formOld},
		{id: "in-20100124", want: formOld},
		{id: "inf-20100618", want: formOld},
		{id: "beta", want: formSpecial}, // b 后面不是数字
		{id: "3D Shareware v1.34", want: formSpecial},
		{id: "1.RV-Pre1", want: formSpecial}, // 次版本号不是数字
		{id: "2.0", want: formSpecial},       // 主版本号既不是 1 又小于 26
		{id: "", want: formSpecial},
	}
	for _, c := range cases {
		if got := versionIDFormOf(c.id); got != c.want {
			t.Errorf("versionIDFormOf(%q) = %v，期望 %v", c.id, got, c.want)
		}
	}
}

// TestClassifyVersion 检查「type + id → kind」的四档分类。
func TestClassifyVersion(t *testing.T) {
	cases := []struct {
		versionType string
		id          string
		want        string
	}{
		{versionType: "release", id: "1.20.1", want: VersionKindRelease},
		{versionType: "release", id: "26.4.1", want: VersionKindRelease},
		// 正式版就是正式版：id 长得再怪也不会被归到愚人节。
		{versionType: "release", id: "24w14potato", want: VersionKindRelease},
		{versionType: "snapshot", id: "24w46a", want: VersionKindSnapshot},
		{versionType: "snapshot", id: "26.4-snapshot-10", want: VersionKindSnapshot},
		{versionType: "snapshot", id: "15w14a", want: VersionKindAprilFools},
		{versionType: "snapshot", id: "1.RV-Pre1", want: VersionKindAprilFools},
		{versionType: "snapshot", id: "20w14infinite", want: VersionKindAprilFools},
		{versionType: "snapshot", id: "22w13oneblockatatime", want: VersionKindAprilFools},
		{versionType: "snapshot", id: "23w13a_or_b", want: VersionKindAprilFools},
		{versionType: "snapshot", id: "24w14potato", want: VersionKindAprilFools},
		{versionType: "snapshot", id: "25w14craftmine", want: VersionKindAprilFools},
		{versionType: "snapshot", id: "13w12~", want: VersionKindSnapshot},
		{versionType: "old_beta", id: "b1.7.3", want: VersionKindOld},
		{versionType: "old_alpha", id: "a1.2.6", want: VersionKindOld},
		// 认不出的 type 一律算旧版，而不是当成正式版。
		{versionType: "", id: "1.20.1", want: VersionKindOld},
		{versionType: "beta", id: "1.20.1", want: VersionKindOld},
	}
	for _, c := range cases {
		got := classifyVersion(c.versionType, c.id)
		if got != c.want {
			t.Errorf("classifyVersion(%q, %q) = %q，期望 %q", c.versionType, c.id, got, c.want)
		}
	}
}

// TestManifestSummaryFillsKind 清单摘要必须带上 Kind，且与 type 对得上。
func TestManifestSummaryFillsKind(t *testing.T) {
	m := manifestFile{
		Latest: LatestVersions{Release: "1.20.1", Snapshot: "24w99a"},
		Versions: []manifestEntry{
			{ID: "1.20.1", Type: "release", URL: "https://example.invalid/a.json"},
			{ID: "24w99a", Type: "snapshot", URL: "https://example.invalid/b.json"},
			{ID: "24w14potato", Type: "snapshot", URL: "https://example.invalid/c.json"},
			{ID: "b1.7.3", Type: "old_beta", URL: "https://example.invalid/d.json"},
			{ID: "a1.2.6", Type: "old_alpha", URL: "https://example.invalid/e.json"},
		},
	}

	want := map[string]string{
		"1.20.1":      VersionKindRelease,
		"24w99a":      VersionKindSnapshot,
		"24w14potato": VersionKindAprilFools,
		"b1.7.3":      VersionKindOld,
		"a1.2.6":      VersionKindOld,
	}
	got := m.summary()
	if len(got.Versions) != len(want) {
		t.Fatalf("版本数量不符: %d", len(got.Versions))
	}
	for _, v := range got.Versions {
		if v.Kind != want[v.ID] {
			t.Errorf("版本 %q 的 Kind = %q，期望 %q", v.ID, v.Kind, want[v.ID])
		}
	}
}

// TestListVersionsKind 走一遍 ListVersions，确认 Kind 会带给调用方（前端按它分档）。
func TestListVersionsKind(t *testing.T) {
	f := newFixture(t)
	// 清单里换成一个愚人节快照，验证它不会被当成普通 snapshot。
	f.fetcher.set(ManifestURL, mustMarshal(t, manifestFile{
		Latest: LatestVersions{Release: testVersionID, Snapshot: "24w14potato"},
		Versions: []manifestEntry{
			{ID: testVersionID, Type: "release", URL: urlVersionJSON, SHA1: sha1HexOf(f.versionJSON)},
			{ID: "24w46a", Type: "snapshot", URL: "https://example.invalid/snap.json"},
			{ID: "24w14potato", Type: "snapshot", URL: "https://example.invalid/af.json"},
			{ID: "b1.7.3", Type: "old_beta", URL: "https://example.invalid/old.json"},
		},
	}))

	m, err := f.newInstaller(Options{}).ListVersions(context.Background())
	if err != nil {
		t.Fatalf("拉取版本清单失败: %v", err)
	}
	kinds := map[string]string{}
	for _, v := range m.Versions {
		kinds[v.ID] = v.Kind
	}
	if kinds[testVersionID] != VersionKindRelease {
		t.Errorf("%s 的 Kind = %q，期望 release", testVersionID, kinds[testVersionID])
	}
	if kinds["24w46a"] != VersionKindSnapshot {
		t.Errorf("24w46a 的 Kind = %q，期望 snapshot", kinds["24w46a"])
	}
	if kinds["24w14potato"] != VersionKindAprilFools {
		t.Errorf("24w14potato 的 Kind = %q，期望 april_fools", kinds["24w14potato"])
	}
	if kinds["b1.7.3"] != VersionKindOld {
		t.Errorf("b1.7.3 的 Kind = %q，期望 old", kinds["b1.7.3"])
	}
}
