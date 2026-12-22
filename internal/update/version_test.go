package update

import "testing"

// 对应 version.rs 的 parses_common_shapes。
func TestParseVersionCommonShapes(t *testing.T) {
	cases := []struct {
		raw  string
		want Version
	}{
		{"v0.2.0", Version{Major: 0, Minor: 2, Patch: 0}},
		{"1.2.3-alpha.1", Version{Major: 1, Minor: 2, Patch: 3, Pre: "alpha.1"}},
		{"0.1.0-alpha.2", Version{Major: 0, Minor: 1, Patch: 0, Pre: "alpha.2"}},
		{"V0.2.0", Version{Major: 0, Minor: 2, Patch: 0}},
		{"  1.2.3  ", Version{Major: 1, Minor: 2, Patch: 3}},
	}
	for _, testCase := range cases {
		got, ok := ParseVersion(testCase.raw)
		if !ok {
			t.Fatalf("ParseVersion(%q) 应当认得出来", testCase.raw)
		}
		if got != testCase.want {
			t.Errorf("ParseVersion(%q) = %+v，期望 %+v", testCase.raw, got, testCase.want)
		}
	}

	// 构建元数据忽略
	if got, ok := ParseVersion("1.2.3+build.5"); !ok || got.Patch != 3 {
		t.Errorf("构建元数据应当被忽略，得到 %+v ok=%v", got, ok)
	}
	// 缺段补 0
	if got, ok := ParseVersion("1.2"); !ok || got.Patch != 0 {
		t.Errorf("1.2 的 patch 应当补 0，得到 %+v ok=%v", got, ok)
	}
	if got, ok := ParseVersion("1"); !ok || got.Minor != 0 {
		t.Errorf("1 的 minor 应当补 0，得到 %+v ok=%v", got, ok)
	}
}

// 对应 version.rs 的 rejects_garbage。
func TestParseVersionRejectsGarbage(t *testing.T) {
	for _, raw := range []string{"", "abc", "v", "1.2.3-", "nightly"} {
		if got, ok := ParseVersion(raw); ok {
			t.Errorf("ParseVersion(%q) 不该认得出来，得到 %+v", raw, got)
		}
	}
	if order, ok := CompareVersions("abc", "1.0.0"); ok {
		t.Errorf("认不出来的版本不该给出比较结果，得到 %d", order)
	}
	// 认不出来就不认为是更新
	if IsNewer("abc", "1.0.0") {
		t.Error("认不出来的 candidate 不算更新")
	}
	if IsNewer("2.0.0", "abc") {
		t.Error("认不出来的 current 不算更新")
	}
}

// 对应 version.rs 的 compact_form_equals_the_semver_form。
func TestCompactFormEqualsSemverForm(t *testing.T) {
	pairs := [][2]string{
		{"0.1.0a2", "0.1.0-alpha.2"},
		{"0.1.0b1", "0.1.0-beta.1"},
		{"0.1.0rc1", "0.1.0-rc.1"},
		{"0.1.0-a.2", "0.1.0-alpha.2"},
	}
	for _, pair := range pairs {
		left, okLeft := ParseVersion(pair[0])
		right, okRight := ParseVersion(pair[1])
		if !okLeft || !okRight {
			t.Fatalf("%q / %q 都应当认得出来", pair[0], pair[1])
		}
		if left != right {
			t.Errorf("%q 与 %q 应当等价：%+v vs %+v", pair[0], pair[1], left, right)
		}
	}

	got, ok := ParseVersion("0.1.0a2")
	want := Version{Major: 0, Minor: 1, Patch: 0, Pre: "alpha.2"}
	if !ok || got != want {
		t.Errorf("ParseVersion(0.1.0a2) = %+v ok=%v，期望 %+v", got, ok, want)
	}
}

// 对应 version.rs 的 compact_prereleases_compare_numerically。
func TestCompactPrereleasesCompareNumerically(t *testing.T) {
	// 这条如果不成立，a1 和 a2 会被当成同一版，永远检测不到更新
	newer := [][2]string{
		{"0.1.0a2", "0.1.0a1"},
		{"0.1.0a10", "0.1.0a9"},
		{"0.1.0b1", "0.1.0a9"},
		{"0.1.0", "0.1.0a2"},
	}
	for _, pair := range newer {
		if !IsNewer(pair[0], pair[1]) {
			t.Errorf("%q 应当比 %q 新", pair[0], pair[1])
		}
	}
	if IsNewer("0.1.0a1", "0.1.0a2") {
		t.Error("0.1.0a1 不该比 0.1.0a2 新")
	}
}

// 对应 version.rs 的 renders_the_compact_display_form。
func TestCompactRendersDisplayForm(t *testing.T) {
	cases := map[string]string{
		"0.1.0-alpha.2": "0.1.0a2",
		"0.1.0-beta.1":  "0.1.0b1",
		"0.1.0-rc.3":    "0.1.0rc3",
		"0.1.0":         "0.1.0",
		"v0.1.0a2":      "0.1.0a2",
		"0.1.0a2":       "0.1.0a2",
	}
	for raw, want := range cases {
		if got := Compact(raw); got != want {
			t.Errorf("Compact(%q) = %q，期望 %q", raw, got, want)
		}
	}
}

// 对应 version.rs 的 prerequisite_orders_before_release。
func TestPrereleaseOrdersBeforeRelease(t *testing.T) {
	newer := [][2]string{
		{"0.2.0", "0.2.0-alpha.1"},
		{"0.2.0-alpha.2", "0.2.0-alpha.1"},
		{"0.2.0-beta.1", "0.2.0-alpha.9"},
		{"0.3.0-alpha.1", "0.2.9"},
	}
	for _, pair := range newer {
		if !IsNewer(pair[0], pair[1]) {
			t.Errorf("%q 应当比 %q 新", pair[0], pair[1])
		}
	}
	notNewer := [][2]string{
		{"0.2.0-alpha.1", "0.2.0"},
		{"0.1.9", "0.2.0-alpha.1"},
	}
	for _, pair := range notNewer {
		if IsNewer(pair[0], pair[1]) {
			t.Errorf("%q 不该比 %q 新", pair[0], pair[1])
		}
	}
}

// 对应 version.rs 的 compares_numerically_not_lexically。
func TestComparesNumericallyNotLexically(t *testing.T) {
	// 字符串比较会把 10 排在 9 前面
	if !IsNewer("0.10.0", "0.9.0") {
		t.Error("0.10.0 应当比 0.9.0 新")
	}
	if !IsNewer("1.0.0", "0.99.99") {
		t.Error("1.0.0 应当比 0.99.99 新")
	}
	order, ok := CompareVersions("v1.2.3", "1.2.3")
	if !ok || order != 0 {
		t.Errorf("v1.2.3 与 1.2.3 应当相等，得到 %d ok=%v", order, ok)
	}
}

// 对应 version.rs 的 prerelease_identifiers_follow_semver。
func TestPrereleaseIdentifiersFollowSemver(t *testing.T) {
	// 前缀相同，短的更小
	if !IsNewer("1.0.0-alpha.1", "1.0.0-alpha") {
		t.Error("1.0.0-alpha.1 应当比 1.0.0-alpha 新")
	}
	// 数字段小于字母段
	if !IsNewer("1.0.0-alpha.beta", "1.0.0-alpha.1") {
		t.Error("1.0.0-alpha.beta 应当比 1.0.0-alpha.1 新")
	}
}

func TestCompareVersionsSign(t *testing.T) {
	cases := []struct {
		left, right string
		want        int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0", "1.0.1", -1},
		{"2.0.0", "1.99.99", 1},
		{"0.2.0", "0.2.0-rc.1", 1},
	}
	for _, testCase := range cases {
		got, ok := CompareVersions(testCase.left, testCase.right)
		if !ok {
			t.Fatalf("CompareVersions(%q, %q) 应当认得出来", testCase.left, testCase.right)
		}
		if got != testCase.want {
			t.Errorf("CompareVersions(%q, %q) = %d，期望 %d", testCase.left, testCase.right, got, testCase.want)
		}
	}
}
