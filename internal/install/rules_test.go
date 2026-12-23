package install

import "testing"

// TestCurrentOS 检查 GOOS → 版本 JSON 系统名的映射。
func TestCurrentOS(t *testing.T) {
	cases := map[string]string{
		"windows": osWindows,
		"darwin":  osOSX,
		"linux":   osLinux,
		"freebsd": osLinux,
	}
	for goos, want := range cases {
		if got := currentOS(goos); got != want {
			t.Fatalf("currentOS(%q) = %q，期望 %q", goos, got, want)
		}
	}
}

// TestCurrentArch 检查 GOARCH → 版本 JSON 架构名的映射。
func TestCurrentArch(t *testing.T) {
	cases := map[string]string{
		"amd64": "x86_64",
		"386":   "x86",
		"arm64": "arm64",
	}
	for goarch, want := range cases {
		if got := currentArch(goarch); got != want {
			t.Fatalf("currentArch(%q) = %q，期望 %q", goarch, got, want)
		}
	}
}

// otherOSName 返回一个非当前平台的系统名。
func otherOSName() string {
	if hostOS() == osWindows {
		return osOSX
	}
	return osWindows
}

// archAliasForTest 返回本机架构的一个别名写法（用于验证别名归一化）。
func archAliasForTest(arch string) string {
	switch arch {
	case "x86_64":
		return "amd64"
	case "x86":
		return "i386"
	case "arm64":
		return "aarch64"
	default:
		return arch
	}
}

// TestRulesAllow 覆盖 allow / disallow 语义与未知条件。
func TestRulesAllow(t *testing.T) {
	host := hostOS()
	other := otherOSName()

	cases := []struct {
		name  string
		rules []rule
		want  bool
	}{
		{
			name:  "没有规则时默认允许",
			rules: nil,
			want:  true,
		},
		{
			name:  "只允许本平台",
			rules: []rule{{Action: actionAllow, OS: &ruleOS{Name: host}}},
			want:  true,
		},
		{
			name:  "只允许别的平台",
			rules: []rule{{Action: actionAllow, OS: &ruleOS{Name: other}}},
			want:  false,
		},
		{
			name:  "只有 disallow 规则且命中本平台",
			rules: []rule{{Action: actionDisallow, OS: &ruleOS{Name: host}}},
			want:  false,
		},
		{
			name:  "只有 disallow 规则且没命中",
			rules: []rule{{Action: actionDisallow, OS: &ruleOS{Name: other}}},
			want:  false,
		},
		{
			name:  "缺少 action 的规则按 allow 处理",
			rules: []rule{{OS: &ruleOS{Name: host}}},
			want:  true,
		},
		{
			name: "先 allow 全部再按平台 disallow",
			rules: []rule{
				{Action: actionAllow},
				{Action: actionDisallow, OS: &ruleOS{Name: host}},
			},
			want: false,
		},
		{
			name: "先 allow 全部再按别的平台 disallow",
			rules: []rule{
				{Action: actionAllow},
				{Action: actionDisallow, OS: &ruleOS{Name: other}},
			},
			want: true,
		},
		{
			name:  "os.arch 命中本机架构",
			rules: []rule{{Action: actionAllow, OS: &ruleOS{Name: host, Arch: hostArch()}}},
			want:  true,
		},
		{
			name:  "os.arch 不命中本机架构",
			rules: []rule{{Action: actionAllow, OS: &ruleOS{Name: host, Arch: "不存在的架构"}}},
			want:  false,
		},
		{
			name:  "os.version 视为忽略该条件",
			rules: []rule{{Action: actionAllow, OS: &ruleOS{Name: host, Version: "^10\\."}}},
			want:  true,
		},
		{
			name:  "未知 action 按 allow 处理",
			rules: []rule{{Action: "whatever", OS: &ruleOS{Name: host}}},
			want:  true,
		},
		{
			name:  "os.arch 别名归一化后命中",
			rules: []rule{{Action: actionAllow, OS: &ruleOS{Arch: archAliasForTest(hostArch())}}},
			want:  true,
		},
		{
			name:  "os.arch 正则匹配",
			rules: []rule{{Action: actionAllow, OS: &ruleOS{Arch: hostArch() + ".*"}}},
			want:  true,
		},
		{
			name:  "features 条件在安装阶段一律不满足",
			rules: []rule{{Action: actionAllow, Features: map[string]bool{"has_custom_resolution": true}}},
			want:  false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rulesAllow(c.rules); got != c.want {
				t.Fatalf("rulesAllow = %v，期望 %v", got, c.want)
			}
		})
	}
}

// TestNativesClassifier 检查分类器挑选与 ${arch} 展开。
func TestNativesClassifier(t *testing.T) {
	cases := []struct {
		name     string
		natives  map[string]string
		platform string
		archBits string
		want     string
		ok       bool
	}{
		{
			name:     "windows 普通分类器",
			natives:  map[string]string{"windows": "natives-windows"},
			platform: osWindows,
			want:     "natives-windows",
			ok:       true,
		},
		{
			name:     "windows 64 位展开",
			natives:  map[string]string{"windows": "natives-windows-${arch}"},
			platform: osWindows,
			archBits: "64",
			want:     "natives-windows-64",
			ok:       true,
		},
		{
			name:     "windows 32 位展开",
			natives:  map[string]string{"windows": "natives-windows-${arch}"},
			platform: osWindows,
			archBits: "32",
			want:     "natives-windows-32",
			ok:       true,
		},
		{
			name:     "osx 用 osx 键",
			natives:  map[string]string{"osx": "natives-osx"},
			platform: osOSX,
			want:     "natives-osx",
			ok:       true,
		},
		{
			name:     "osx 也认 macos 键",
			natives:  map[string]string{"macos": "natives-macos"},
			platform: osOSX,
			want:     "natives-macos",
			ok:       true,
		},
		{
			name:     "osx 同时存在时优先 osx",
			natives:  map[string]string{"osx": "natives-osx", "macos": "natives-macos"},
			platform: osOSX,
			want:     "natives-osx",
			ok:       true,
		},
		{
			name:     "linux",
			natives:  map[string]string{"linux": "natives-linux"},
			platform: osLinux,
			want:     "natives-linux",
			ok:       true,
		},
		{
			name:     "当前平台没有映射",
			natives:  map[string]string{"linux": "natives-linux"},
			platform: osWindows,
			ok:       false,
		},
		{
			name:     "映射为空",
			natives:  nil,
			platform: osWindows,
			ok:       false,
		},
		{
			name:     "分类器名为空白",
			natives:  map[string]string{"windows": "  "},
			platform: osWindows,
			ok:       false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := nativesClassifier(c.natives, c.platform, c.archBits)
			if ok != c.ok || got != c.want {
				t.Fatalf("nativesClassifier = (%q, %v)，期望 (%q, %v)", got, ok, c.want, c.ok)
			}
		})
	}
}

// TestHostHelpers 检查主机相关的辅助函数不会返回空值。
func TestHostHelpers(t *testing.T) {
	if got := hostOS(); got != osWindows && got != osOSX && got != osLinux {
		t.Fatalf("hostOS 返回了非法值: %q", got)
	}
	if got := hostArch(); got == "" {
		t.Fatal("hostArch 不应为空")
	}
	if got := hostArchBits(); got != "32" && got != "64" {
		t.Fatalf("hostArchBits 只能是 32 或 64，实际 %q", got)
	}
}
