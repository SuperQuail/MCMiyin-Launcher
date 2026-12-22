package update

import "testing"

func TestDefaultMirrorPrefixesMatchHSCL(t *testing.T) {
	// 与 HSCL 的 DEFAULT_MIRROR_PREFIXES 一字不差（第一个是空串直连）
	want := []string{
		"",
		"https://gh.ddlc.top",
		"https://gh-proxy.com",
		"https://ghfast.top",
		"https://cors.isteed.cc",
		"https://ghproxy.cc",
		"https://github.akams.cn",
	}
	if len(DefaultMirrorPrefixes) != len(want) {
		t.Fatalf("前缀数量 = %d，期望 %d", len(DefaultMirrorPrefixes), len(want))
	}
	for index, prefix := range want {
		if DefaultMirrorPrefixes[index] != prefix {
			t.Errorf("第 %d 个前缀 = %q，期望 %q", index, DefaultMirrorPrefixes[index], prefix)
		}
	}
}

// 对应 mirror.rs 的 expands_to_direct_plus_mirrors。
func TestBuildMirrorURLsExpandsDirectPlusMirrors(t *testing.T) {
	original := "https://github.com/o/r/releases/download/v1/a.zip"
	urls := BuildMirrorURLs(original, nil)
	if len(urls) != len(DefaultMirrorPrefixes) {
		t.Fatalf("候选数量 = %d，期望 %d", len(urls), len(DefaultMirrorPrefixes))
	}
	if urls[0] != original {
		t.Errorf("第一个候选应当是直连，得到 %q", urls[0])
	}
	if urls[1] != "https://gh.ddlc.top/"+original {
		t.Errorf("第二个候选 = %q", urls[1])
	}
}

// 对应 mirror.rs 的 strips_trailing_slash_on_prefixes。
func TestBuildMirrorURLsStripsTrailingSlash(t *testing.T) {
	urls := BuildMirrorURLs("https://github.com/x.zip", []string{"", "https://m.com/", "https://n.com"})
	want := []string{
		"https://github.com/x.zip",
		"https://m.com/https://github.com/x.zip",
		"https://n.com/https://github.com/x.zip",
	}
	if len(urls) != len(want) {
		t.Fatalf("候选数量 = %d，期望 %d", len(urls), len(want))
	}
	for index, expected := range want {
		if urls[index] != expected {
			t.Errorf("第 %d 个候选 = %q，期望 %q", index, urls[index], expected)
		}
	}
}

// 对应 mirror.rs 的 recognises_github_urls。
func TestIsGitHubURL(t *testing.T) {
	cases := map[string]bool{
		"https://github.com/o/r/x.zip":                        true,
		"https://objects.githubusercontent.com/x":             true,
		"https://raw.githubusercontent.com/o/r/main/x":        true,
		"https://GHITHUB.example/https://github.com/o/r/x":    false,
		"https://example.com/x":                               false,
		"http://github.com/o/r/x.zip":                         false,
		"https://gh.ddlc.top/https://github.com/o/r/x.zip":    false,
		"https://api.github.com/repos/o/r/releases/assets/32": false,
	}
	for rawURL, want := range cases {
		if got := IsGitHubURL(rawURL); got != want {
			t.Errorf("IsGitHubURL(%q) = %v，期望 %v", rawURL, got, want)
		}
	}
}
