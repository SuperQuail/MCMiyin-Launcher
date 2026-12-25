package java

import (
	"strings"
	"testing"
)

// TestSelectPrefersLowestSatisfyingMajor 断言约束选 Java 的偏好：满足要求的候选里取
// 主版本最低的一个（最接近版本推荐的 Java），同主版本取版本号最高的。
func TestSelectPrefersLowestSatisfyingMajor(t *testing.T) {
	all := []Java{
		{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"},
		{Path: `C:\jdk17a\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"},
		{Path: `C:\jdk17b\bin\java.exe`, Version: "17.0.11", Major: 17, Arch: "x86_64"},
		{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.3", Major: 21, Arch: "x86_64"},
	}

	// 1.20.1 需要 Java 17 或更高：17 与 21 都满足，取更接近的 17，并取同主版本里版本号最高的。
	got, ok := Select(all, Constraints{Minimum: 17, HostArch: "x86_64"})
	if !ok {
		t.Fatal("应当选出 Java 17")
	}
	if got.Path != `C:\jdk17b\bin\java.exe` {
		t.Errorf("选中的是 %s，期望 17.0.11", got.Path)
	}

	// 机器上只有 Java 21 时，要求 Java 17 的版本仍然可以用它启动（HMCL 的行为）。
	only21 := []Java{{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.3", Major: 21, Arch: "x86_64"}}
	got, ok = Select(only21, Constraints{Minimum: 17, HostArch: "x86_64"})
	if !ok || got.Major != 21 {
		t.Errorf("只有 Java 21 时应当选它，实际 %+v ok=%v", got, ok)
	}

	// 上限：LaunchWrapper 版本只能用 Java 8。
	got, ok = Select(all, Constraints{Minimum: 8, Maximum: 8, HostArch: "x86_64"})
	if !ok || got.Major != 8 {
		t.Errorf("上下限都是 8 时应当选 Java 8，实际 %+v ok=%v", got, ok)
	}

	// 只有 Java 21、但上限是 8：没有满足要求的 Java。
	if _, ok := Select(only21, Constraints{Minimum: 8, Maximum: 8, HostArch: "x86_64"}); ok {
		t.Error("上限为 8 时不该选中 Java 21")
	}

	// 最低要求 25，机器上最高只有 21：没有满足要求的 Java。
	if _, ok := Select(all, Constraints{Minimum: 25, HostArch: "x86_64"}); ok {
		t.Error("需要 Java 25 时不该选中 Java 21")
	}
}

// TestSelectArchPreference 断言同架构优先，其次才接受其它架构。
func TestSelectArchPreference(t *testing.T) {
	all := []Java{
		{Path: `C:\jdk8-x86\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86"},
		{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"},
	}
	// 64 位主机：同为 x86_64 的 17 优先于 32 位的 8（虽然 8 的主版本更低）。
	got, ok := Select(all, Constraints{Minimum: 8, HostArch: "x86_64"})
	if !ok || got.Major != 17 {
		t.Errorf("应当优先选同架构的 Java 17，实际 %+v ok=%v", got, ok)
	}

	// 64 位主机上只装了 32 位 Java 8：仍然可用（退回不限架构）。
	only32 := []Java{{Path: `C:\jdk8-x86\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86"}}
	got, ok = Select(only32, Constraints{Minimum: 8, Maximum: 8, HostArch: "x86_64"})
	if !ok || got.Major != 8 {
		t.Errorf("只有 32 位 Java 8 时应当仍可选中，实际 %+v ok=%v", got, ok)
	}

	// Apple Silicon / Windows on ARM 上的 x86_64 运行时视为同架构。
	rosetta := []Java{
		{Path: `/x64/bin/java`, Version: "17.0.9", Major: 17, Arch: "x86_64"},
		{Path: `/arm/bin/java`, Version: "21.0.3", Major: 21, Arch: "arm64"},
	}
	got, ok = Select(rosetta, Constraints{Minimum: 17, HostArch: "arm64"})
	if !ok || got.Major != 17 {
		t.Errorf("arm64 主机应当把 x86_64 运行时视为同架构，实际 %+v ok=%v", got, ok)
	}
}

// TestSelectEmptyConstraints 断言没有版本要求时取版本号最高的一个。
func TestSelectEmptyConstraints(t *testing.T) {
	all := []Java{
		{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8},
		{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.3", Major: 21},
	}
	got, ok := Select(all, Constraints{})
	if !ok || got.Major != 21 {
		t.Errorf("没有要求时应取最高的 21，实际 %+v ok=%v", got, ok)
	}
	if _, ok := Select(nil, Constraints{Minimum: 17}); ok {
		t.Error("空候选列表不该选出 Java")
	}
}

// TestConstraintsLabel 断言约束的中文描述。
func TestConstraintsLabel(t *testing.T) {
	cases := []struct {
		constraint Constraints
		want       string
	}{
		{Constraints{Minimum: 17}, "Java 17 或更高版本"},
		{Constraints{Minimum: 8, Maximum: 8}, "Java 8"},
		{Constraints{Minimum: 16, Maximum: 21}, "Java 16–21"},
		{Constraints{Maximum: 8}, "Java 8 或更低版本"},
		{Constraints{}, ""},
	}
	for _, tc := range cases {
		if got := tc.constraint.Label(); got != tc.want {
			t.Errorf("Label(%+v) = %q，期望 %q", tc.constraint, got, tc.want)
		}
	}
	if !(Constraints{}).Empty() {
		t.Error("零值约束应当是空约束")
	}
	if (Constraints{Minimum: 17}).Empty() {
		t.Error("有最低要求的约束不该是空约束")
	}
}

// TestConstraintsAllows 断言主版本范围判定。
func TestConstraintsAllows(t *testing.T) {
	c := Constraints{Minimum: 17}
	if c.Allows(Java{Major: 8}) {
		t.Error("Java 8 不该满足「Java 17 或更高」")
	}
	if !c.Allows(Java{Major: 17}) || !c.Allows(Java{Major: 21}) {
		t.Error("Java 17 / 21 都应当满足「Java 17 或更高」")
	}
	legacy := Constraints{Minimum: 8, Maximum: 8}
	if legacy.Allows(Java{Major: 17}) {
		t.Error("Java 17 不该满足「Java 8」")
	}
}

// TestFindSuitableInErrorListsFoundJava 断言按约束找不到 Java 时的多行文案。
func TestFindSuitableInErrorListsFoundJava(t *testing.T) {
	all := []Java{
		{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"},
		{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.3", Major: 21, Arch: "x86_64"},
	}
	err := javaConstraintError(Constraints{Minimum: 25, HostArch: "x86_64"}, all)
	wantLines := []string{
		"未找到合适的 Java：需要 Java 25 或更高版本",
		"已找到：",
		`- Java 8（1.8.0_392）：C:\jdk8\bin\java.exe`,
		`- Java 21（21.0.3）：C:\jdk21\bin\java.exe`,
		"请在设置中指定 Java 路径",
	}
	if err.Error() != strings.Join(wantLines, "\n") {
		t.Errorf("多行错误文案 = %q，期望 %q", err.Error(), strings.Join(wantLines, "\n"))
	}

	// 没有任何约束时首行不带「需要 …」。
	if got := javaConstraintError(Constraints{}, nil).Error(); !strings.HasPrefix(got, "未找到合适的 Java\n本机未找到任何 Java\n") {
		t.Errorf("空约束的错误文案 = %q", got)
	}

	// 上限约束的文案。
	if got := javaConstraintError(Constraints{Minimum: 8, Maximum: 8}, nil).Error(); !strings.HasPrefix(got, "未找到合适的 Java：需要 Java 8\n") {
		t.Errorf("上下限相同的错误文案 = %q", got)
	}
}
