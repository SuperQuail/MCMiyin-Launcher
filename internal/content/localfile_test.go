package content

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLocalFileSHA1AndUpdateCheck 断言用本地文件的 sha1 反查 Modrinth 版本并判出可更新版本。
func TestLocalFileSHA1AndUpdateCheck(t *testing.T) {
	dir := t.TempDir()
	modPath := filepath.Join(dir, "sodium-1.0.jar")
	if err := os.WriteFile(modPath, []byte("mod-bytes-1"), 0o644); err != nil {
		t.Fatalf("写模组文件失败: %v", err)
	}
	digest, err := LocalFileSHA1(modPath)
	if err != nil {
		t.Fatalf("计算 sha1 失败: %v", err)
	}
	// 禁用中的文件也要能检查（文件名带 .disabled 后缀）。
	disabledPath := filepath.Join(dir, "old-0.1.jar.disabled")
	if err := os.WriteFile(disabledPath, []byte("mod-bytes-2"), 0o644); err != nil {
		t.Fatalf("写禁用模组失败: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/version_file/"+digest, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("algorithm") != "sha1" {
			t.Errorf("algorithm = %q，期望 sha1", r.URL.Query().Get("algorithm"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":             "ver-1",
			"project_id":     "proj-1",
			"name":           "Sodium 1.0",
			"version_number": "1.0",
			"game_versions":  []string{"1.20.1"},
			"loaders":        []string{"fabric"},
			"date_published": "2024-01-01T00:00:00Z",
			"version_type":   "release",
			"files": []map[string]any{{
				"url": "https://example.com/sodium-1.0.jar", "filename": "sodium-1.0.jar",
				"size": 10, "primary": true,
			}},
		})
	})
	mux.HandleFunc("/project/proj-1/version", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"id": "ver-1", "project_id": "proj-1", "name": "Sodium 1.0", "version_number": "1.0",
				"game_versions": []string{"1.20.1"}, "loaders": []string{"fabric"},
				"date_published": "2024-01-01T00:00:00Z", "version_type": "release",
				"files": []map[string]any{{"url": "https://example.com/sodium-1.0.jar", "filename": "sodium-1.0.jar", "primary": true}},
			},
			{
				"id": "ver-2", "project_id": "proj-1", "name": "Sodium 1.1", "version_number": "1.1",
				"game_versions": []string{"1.20.1"}, "loaders": []string{"fabric"},
				"date_published": "2024-06-01T00:00:00Z", "version_type": "release",
				"files": []map[string]any{{"url": "https://example.com/sodium-1.1.jar", "filename": "sodium-1.1.jar", "primary": true}},
			},
			{
				"id": "ver-3", "project_id": "proj-1", "name": "Sodium 1.2 beta", "version_number": "1.2-beta",
				"game_versions": []string{"1.20.1"}, "loaders": []string{"fabric"},
				"date_published": "2024-08-01T00:00:00Z", "version_type": "beta",
				"files": []map[string]any{{"url": "https://example.com/sodium-1.2.jar", "filename": "sodium-1.2.jar", "primary": true}},
			},
		})
	})
	mux.HandleFunc("/version_file/", func(w http.ResponseWriter, r *http.Request) {
		// 其它 sha1（含被禁用文件的）在 Modrinth 上查不到。
		w.WriteHeader(http.StatusNotFound)
	})
	_, client := newModrinthServer(t, mux)

	updates, err := client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceModrinth, Kind: KindMod, Dir: dir,
		GameVersion: "1.20.1", Loader: "fabric", ReleaseOnly: true,
	})
	if err != nil {
		t.Fatalf("检查更新失败: %v", err)
	}
	if len(updates) != 1 {
		t.Fatalf("更新条目数 = %d，期望 1（只有 sodium-1.0.jar 能在 Modrinth 上查到）: %+v", len(updates), updates)
	}
	got := updates[0]
	if got.FileName != "sodium-1.0.jar" || got.BaseName != "sodium-1.0.jar" {
		t.Errorf("文件名 = %q / %q", got.FileName, got.BaseName)
	}
	if got.CurrentVersionID != "ver-1" || got.CurrentSHA1 != digest {
		t.Errorf("当前版本 = %+v", got)
	}
	if got.NewVersionID != "ver-2" || got.NewVersionName != "1.1" {
		t.Errorf("可更新版本 = %+v，期望 ver-2（release，跳过 beta）", got)
	}
	if got.NewVersionFile == nil || got.NewVersionFile.FileName != "sodium-1.1.jar" {
		t.Errorf("可更新文件 = %+v", got.NewVersionFile)
	}

	// 不限制正式版时，最新的 beta 也算可更新。
	updates, err = client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceModrinth, Kind: KindMod, Dir: dir, GameVersion: "1.20.1", Loader: "fabric",
	})
	if err != nil {
		t.Fatalf("检查更新失败: %v", err)
	}
	if len(updates) != 1 || updates[0].NewVersionID != "ver-3" {
		t.Errorf("不限正式版时应当给出 ver-3，实际 %+v", updates)
	}
}

// TestCheckOnlyGivenFileNames 断言 FileNames 只检查指定文件。
func TestCheckOnlyGivenFileNames(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.jar", "b.jar"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatalf("写文件失败: %v", err)
		}
	}
	digest, err := LocalFileSHA1(filepath.Join(dir, "a.jar"))
	if err != nil {
		t.Fatalf("计算 sha1 失败: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/version_file/"+digest, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "ver-a", "project_id": "proj-a", "version_number": "1.0",
			"game_versions": []string{"1.20.1"}, "date_published": "2024-01-01T00:00:00Z",
			"version_type": "release",
			"files":        []map[string]any{{"url": "https://example.com/a.jar", "filename": "a.jar", "primary": true}},
		})
	})
	mux.HandleFunc("/project/proj-a/version", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	mux.HandleFunc("/version_file/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	_, client := newModrinthServer(t, mux)

	updates, err := client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceModrinth, Kind: KindMod, Dir: dir, FileNames: []string{"a.jar"},
	})
	if err != nil {
		t.Fatalf("检查更新失败: %v", err)
	}
	if len(updates) != 1 || updates[0].FileName != "a.jar" {
		t.Errorf("只应检查 a.jar，实际 %+v", updates)
	}
	if updates[0].NewVersionID != "" {
		t.Errorf("没有更新版本时 NewVersionID 应为空，实际 %q", updates[0].NewVersionID)
	}
}

// TestCheckLocalFileUpdatesMissingDir 断言目录不存在时返回空结果（不报错）。
func TestCheckLocalFileUpdatesMissingDir(t *testing.T) {
	mux := http.NewServeMux()
	_, client := newModrinthServer(t, mux)
	updates, err := client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceModrinth, Kind: KindMod, Dir: filepath.Join(t.TempDir(), "nope"),
	})
	if err != nil {
		t.Fatalf("目录不存在不该报错: %v", err)
	}
	if len(updates) != 0 {
		t.Errorf("目录不存在时应返回空结果，实际 %+v", updates)
	}
}

// TestVersionBySHA1Errors 断言只支持 Modrinth 与合法 sha1 形态。
func TestVersionBySHA1Errors(t *testing.T) {
	mux := http.NewServeMux()
	_, client := newModrinthServer(t, mux)

	if _, _, err := client.VersionBySHA1(context.Background(), SourceCurseForge, strings.Repeat("a", 40)); err == nil ||
		!strings.Contains(err.Error(), "不支持") {
		t.Errorf("CurseForge 不支持 sha1 反查，实际: %v", err)
	}
	if _, _, err := client.VersionBySHA1(context.Background(), SourceModrinth, "abc"); err == nil ||
		!strings.Contains(err.Error(), "40") {
		t.Errorf("非法 sha1 应当报错，实际: %v", err)
	}
	// CurseForge 的更新检查现在走文件指纹（镜像/官方接口都没起来时返回网络错误，
	// 但空目录时应当返回空结果且不报错）。
	updates, err := client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceCurseForge, Kind: KindMod, Dir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("空目录的 CurseForge 更新检查不该报错: %v", err)
	}
	if len(updates) != 0 {
		t.Errorf("空目录应当返回空结果，实际 %+v", updates)
	}
}

// TestNewerVersionRules 断言更新判定的细节规则。
func TestNewerVersionRules(t *testing.T) {
	current := Version{ID: "v1", DatePublished: "2024-01-01T00:00:00Z", GameVersions: []string{"1.20.1"}}

	newer := Version{ID: "v2", DatePublished: "2024-06-01T00:00:00Z", VersionType: "release", GameVersions: []string{"1.20.1"}}
	if !newerVersion(current, newer, "1.20.1", false) {
		t.Error("发布时间更晚的版本应当算可更新")
	}
	// 同一个版本不算。
	if newerVersion(current, current, "1.20.1", false) {
		t.Error("同一个版本不该算可更新")
	}
	// 只看正式版时 beta 不算。
	beta := newer
	beta.VersionType = "beta"
	if newerVersion(current, beta, "1.20.1", true) {
		t.Error("ReleaseOnly 时 beta 不该算可更新")
	}
	if !newerVersion(current, beta, "1.20.1", false) {
		t.Error("不限正式版时 beta 应算可更新")
	}
	// 当前版本不支持目标游戏版本时，按跨版本升级处理（取最新）。
	crossGame := Version{ID: "v3", DatePublished: "2023-01-01T00:00:00Z", VersionType: "release", GameVersions: []string{"1.19.4"}}
	if !newerVersion(current, crossGame, "1.21", false) {
		t.Error("当前版本不支持目标游戏版本时应视为跨版本升级")
	}
}
