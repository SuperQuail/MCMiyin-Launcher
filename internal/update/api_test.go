package update

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestExportedAPIMatchesContract 固定导出 API 的形态：签名变更会在此处编译失败。
func TestExportedAPIMatchesContract(t *testing.T) {
	var (
		_ string                                                                         = Repo
		_ []string                                                                       = DefaultMirrorPrefixes
		_ func() NetworkSettings                                                         = DefaultNetworkSettings
		_ func(NetworkSettings) NetworkSettings                                          = NetworkSettings.Normalized
		_ func(ReleaseInfo) *ReleaseAsset                                                = ReleaseInfo.PlatformAsset
		_ func(string, NetworkSettings, Reporter) UpdateCheck                            = Check
		_ func([]ReleaseInfo, bool) *ReleaseInfo                                         = PickLatest
		_ func(ReleaseAsset, NetworkSettings, string, Reporter) (DownloadOutcome, error) = Download
		_ func(ReleaseAsset, NetworkSettings, string, string, Reporter) (Staged, error)  = Stage
		_ func(Staged, string, string, Reporter) error                                   = Apply
		_ func(string) string                                                            = UpdatesDir
		_ func(ReleaseAsset, NetworkSettings) []string                                   = AssetURLs
		_ func() string                                                                  = UserAgent
		_ func(string) (Version, bool)                                                   = ParseVersion
		_ func(string, string) (int, bool)                                               = CompareVersions
		_ func(string, string) bool                                                      = IsNewer
		_ func(string) string                                                            = Compact
		_ func(string, []string) []string                                                = BuildMirrorURLs
		_ func(string) bool                                                              = IsGitHubURL
	)

	// 结构体字段也要在
	settings := NetworkSettings{
		ProxyMode:                "auto",
		ProxyURL:                 "http://127.0.0.1:7897",
		UseMirrors:               true,
		ReceivePrereleaseUpdates: false,
	}
	_ = settings

	asset := ReleaseAsset{Name: "a.zip", Size: 1, DownloadURL: "https://github.com/x", SHA256: "", APIURL: ""}
	info := ReleaseInfo{
		Version:     "0.2.0",
		Tag:         "v0.2.0",
		PublishedAt: "2026-01-02T03:04:05Z",
		HTMLURL:     "https://github.com/x",
		Notes:       "notes",
		Prerelease:  false,
		Assets:      []ReleaseAsset{asset},
	}
	_ = info

	check := UpdateCheck{Current: "0.1.0", Latest: &info, Available: true, Via: "", Error: ""}
	_ = check

	reporter := Reporter{
		Log:      func(string) {},
		Progress: func(done, total int64) {},
	}
	_ = reporter

	staged := Staged{
		Version:    "0.2.0",
		Archive:    "package.zip",
		Root:       "staging",
		Executable: "MCMiyin-Launcher.exe",
		Extras:     []string{"metadata.md"},
		URL:        "https://github.com/x",
		Bytes:      1,
	}
	_ = staged

	outcome := DownloadOutcome{URL: "https://github.com/x", Bytes: 1}
	_ = outcome

	parsed := Version{Major: 0, Minor: 2, Patch: 0, Pre: "alpha.1"}
	_ = parsed
}

// TestJSONFieldNames 固定提供给界面使用的字段名（前后端依赖这些 key 通信）。
func TestJSONFieldNames(t *testing.T) {
	asset := ReleaseAsset{
		Name:        "MCMiyin-Launcher-0.2.0-win64.zip",
		Size:        2048,
		DownloadURL: "https://github.com/x/a.zip",
		SHA256:      strings.Repeat("a", 64),
		APIURL:      "https://api.github.com/repos/o/r/releases/assets/1",
	}
	info := ReleaseInfo{
		Version:     "0.2.0",
		Tag:         "v0.2.0",
		PublishedAt: "2026-02-01T10:00:00Z",
		HTMLURL:     "https://github.com/x",
		Notes:       "更新说明",
		Prerelease:  true,
		Assets:      []ReleaseAsset{asset},
		Draft:       true,
	}
	check := UpdateCheck{Current: "0.1.0", Latest: &info, Available: true, Via: "环境变量", Error: ""}

	encoded, err := json.Marshal(check)
	if err != nil {
		t.Fatalf("序列化: %v", err)
	}
	text := string(encoded)
	for _, want := range []string{
		`"current":"0.1.0"`,
		`"available":true`,
		`"via":"环境变量"`,
		`"version":"0.2.0"`,
		`"tag":"v0.2.0"`,
		`"published_at":"2026-02-01T10:00:00Z"`,
		`"html_url":"https://github.com/x"`,
		`"notes":"更新说明"`,
		`"prerelease":true`,
		`"download_url":"https://github.com/x/a.zip"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("序列化结果缺少 %s：%s", want, text)
		}
	}
	// 内部字段不外泄：附件 API 地址与草稿标记只给后端用
	for _, unwanted := range []string{"api_url", `"draft"`} {
		if strings.Contains(text, unwanted) {
			t.Errorf("不该把 %s 给界面：%s", unwanted, text)
		}
	}
	// 没有摘要的资产不写 sha256 这个 key
	noDigest, err := json.Marshal(ReleaseAsset{Name: "a.zip", Size: 1, DownloadURL: "https://github.com/x"})
	if err != nil {
		t.Fatalf("序列化: %v", err)
	}
	if strings.Contains(string(noDigest), "sha256") {
		t.Errorf("空摘要不该出现 sha256 字段：%s", noDigest)
	}

	stagedEncoded, err := json.Marshal(Staged{
		Version:    "0.2.0",
		Archive:    "package.zip",
		Root:       "staging",
		Executable: "MCMiyin-Launcher.exe",
		Extras:     []string{"metadata.md"},
		URL:        "https://github.com/x",
		Bytes:      7,
	})
	if err != nil {
		t.Fatalf("序列化: %v", err)
	}
	for _, want := range []string{
		`"version":"0.2.0"`, `"archive":"package.zip"`, `"root":"staging"`,
		`"executable":"MCMiyin-Launcher.exe"`, `"extras":["metadata.md"]`,
		`"url":"https://github.com/x"`, `"bytes":7`,
	} {
		if !strings.Contains(string(stagedEncoded), want) {
			t.Errorf("Staged 序列化结果缺少 %s：%s", want, stagedEncoded)
		}
	}
}
