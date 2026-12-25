package content

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// modrinthVersionJSON 造一个 Modrinth 版本响应（含依赖数组）。
func modrinthVersionJSON(id, projectID, versionNumber, date, versionType string,
	gameVersions, loaders []string, fileURL, fileName, sha1 string,
	deps []map[string]any) map[string]any {
	return map[string]any{
		"id":             id,
		"project_id":     projectID,
		"name":           versionNumber,
		"version_number": versionNumber,
		"game_versions":  gameVersions,
		"loaders":        loaders,
		"date_published": date,
		"version_type":   versionType,
		"dependencies":   deps,
		"files": []map[string]any{{
			"url":      fileURL,
			"filename": fileName,
			"size":     10,
			"primary":  true,
			"hashes":   map[string]string{"sha1": sha1},
		}},
	}
}

// TestInstallAutoInstallsModrinthRequiredDependency 断言安装模组时会自动装上必需的依赖，
// 并忽略非必需（optional）依赖。
func TestInstallAutoInstallsModrinthRequiredDependency(t *testing.T) {
	mux := http.NewServeMux()
	// 主版本：声明一个必需依赖（按 project_id）和一个可选依赖。
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "",
			[]map[string]any{
				{"project_id": "proj-lib", "dependency_type": "required"},
				{"project_id": "proj-extra", "dependency_type": "optional"},
			}))
	})
	// 依赖项目的版本列表：只有 1.20.1 的版本兼容。
	mux.HandleFunc("/project/proj-lib/version", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("game_versions") != `["1.20.1"]` {
			t.Errorf("依赖版本列表应带 game_versions 过滤，实际 %q", r.URL.Query().Get("game_versions"))
		}
		if r.URL.Query().Get("loaders") != `["fabric"]` {
			t.Errorf("依赖版本列表应带 loaders 过滤，实际 %q", r.URL.Query().Get("loaders"))
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			modrinthVersionJSON("lib-v1", "proj-lib", "1.0", "2024-01-01T00:00:00Z", "release",
				[]string{"1.20.1"}, []string{"fabric"},
				"https://cdn.example.test/lib-1.0.jar", "lib-1.0.jar", "", nil),
		})
	})
	// 依赖版本自己的详情（查它声明的依赖，这里没有）。
	mux.HandleFunc("/version/lib-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("lib-v1", "proj-lib", "1.0", "2024-01-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/lib-1.0.jar", "lib-1.0.jar", "", nil))
	})
	// 可选依赖不该被查询。
	mux.HandleFunc("/project/proj-extra/version", func(w http.ResponseWriter, r *http.Request) {
		t.Error("可选依赖不该被查询")
	})

	_, client := newModrinthServer(t, mux)
	fetcher := &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main.jar":    []byte("main"),
		"https://cdn.example.test/lib-1.0.jar": []byte("lib"),
	}}
	client.Fetcher = fetcher

	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if result.FileName != "main.jar" {
		t.Errorf("主文件名 = %q", result.FileName)
	}
	if len(result.Dependencies) != 1 {
		t.Fatalf("应当解析出 1 个依赖，实际 %+v", result.Dependencies)
	}
	dep := result.Dependencies[0]
	if dep.Dependency.ProjectID != "proj-lib" || dep.Version.ID != "lib-v1" || dep.Skipped {
		t.Errorf("依赖解析结果 = %+v", dep)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib-1.0.jar")); err != nil {
		t.Fatalf("依赖文件未落盘: %v", err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("不该有警告，实际 %v", result.Warnings)
	}
}

// TestInstallModrinthDependencyByVersionID 断言依赖带 version_id 时直接取那个版本。
func TestInstallModrinthDependencyByVersionID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "",
			[]map[string]any{{"version_id": "lib-v2", "project_id": "proj-lib", "dependency_type": "required"}}))
	})
	mux.HandleFunc("/version/lib-v2", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("lib-v2", "proj-lib", "2.0", "2024-03-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/lib-2.0.jar", "lib-2.0.jar", "", nil))
	})
	// 指定了 version_id 时不该再去查项目版本列表。
	mux.HandleFunc("/project/proj-lib/version", func(w http.ResponseWriter, r *http.Request) {
		t.Error("给了 version_id 就不该再查版本列表")
	})

	_, client := newModrinthServer(t, mux)
	client.Fetcher = &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main.jar":    []byte("main"),
		"https://cdn.example.test/lib-2.0.jar": []byte("lib"),
	}}

	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if len(result.Dependencies) != 1 || result.Dependencies[0].Version.ID != "lib-v2" {
		t.Errorf("应当装 lib-v2，实际 %+v", result.Dependencies)
	}
}

// TestInstallRecursiveDependencies 断言依赖会递归展开（A→B→C），并且依赖环会停下。
func TestInstallRecursiveDependencies(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "",
			[]map[string]any{{"version_id": "b-v1", "dependency_type": "required"}}))
	})
	mux.HandleFunc("/version/b-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("b-v1", "proj-b", "1.0", "2024-05-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/b.jar", "b.jar", "",
			[]map[string]any{{"version_id": "c-v1", "dependency_type": "required"}}))
	})
	// C 指回 B（环），也指回主内容（环）。
	mux.HandleFunc("/version/c-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("c-v1", "proj-c", "1.0", "2024-04-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/c.jar", "c.jar", "",
			[]map[string]any{
				{"version_id": "b-v1", "dependency_type": "required"},
				{"version_id": "main-v1", "project_id": "proj-main", "dependency_type": "required"},
			}))
	})
	_, client := newModrinthServer(t, mux)
	fetcher := &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main.jar": []byte("main"),
		"https://cdn.example.test/b.jar":    []byte("b"),
		"https://cdn.example.test/c.jar":    []byte("c"),
	}}
	client.Fetcher = fetcher

	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if len(result.Dependencies) != 2 {
		t.Fatalf("应当解析出 2 个依赖（b 与 c），实际 %d: %+v", len(result.Dependencies), result.Dependencies)
	}
	if result.Dependencies[0].Version.ID != "b-v1" || result.Dependencies[1].Version.ID != "c-v1" {
		t.Errorf("依赖顺序 = %v", []string{result.Dependencies[0].Version.ID, result.Dependencies[1].Version.ID})
	}
	// 环里的 b-v1 与 main-v1 都不该被重复下载。
	if len(fetcher.calls) != 3 {
		t.Errorf("应当只下载 3 个文件（main/b/c），实际 %d: %v", len(fetcher.calls), fetcher.calls)
	}
}

// TestInstallSkipsMissingDependency 断言必需依赖找不到兼容版本时记警告但不中断安装。
func TestInstallSkipsMissingDependency(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "",
			[]map[string]any{{"project_id": "proj-missing", "dependency_type": "required"}}))
	})
	mux.HandleFunc("/project/proj-missing/version", func(w http.ResponseWriter, r *http.Request) {
		// 接口返回空列表：找不到可用版本。
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	_, client := newModrinthServer(t, mux)
	client.Fetcher = &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main.jar": []byte("main"),
	}}

	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir)
	if err != nil {
		t.Fatalf("主内容安装不该因依赖缺失失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "main.jar")); err != nil {
		t.Fatalf("主文件应当已落盘: %v", err)
	}
	if len(result.Dependencies) != 1 || !result.Dependencies[0].Skipped {
		t.Errorf("应当记下一条跳过的依赖，实际 %+v", result.Dependencies)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "proj-missing") {
		t.Errorf("应当有一条提到 proj-missing 的警告，实际 %v", result.Warnings)
	}
	if len(result.FailedDependencies()) != 1 {
		t.Errorf("FailedDependencies 应当返回 1 条，实际 %d", len(result.FailedDependencies()))
	}
}

// TestInstallDependencyFiltersByLoaderAndGameVersion 断言依赖版本按游戏版本与加载器筛选。
func TestInstallDependencyFiltersByLoaderAndGameVersion(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "",
			[]map[string]any{{"project_id": "proj-lib", "dependency_type": "required"}}))
	})
	mux.HandleFunc("/project/proj-lib/version", func(w http.ResponseWriter, r *http.Request) {
		// 接口没有按查询参数过滤时，本地也要再筛一遍（这里故意混入不兼容的版本）。
		_ = json.NewEncoder(w).Encode([]map[string]any{
			modrinthVersionJSON("lib-newest-wrongmc", "proj-lib", "9.0", "2024-09-01T00:00:00Z", "release",
				[]string{"1.19.4"}, []string{"fabric"},
				"https://cdn.example.test/lib-9.jar", "lib-9.jar", "", nil),
			modrinthVersionJSON("lib-wrongloader", "proj-lib", "8.0", "2024-08-01T00:00:00Z", "release",
				[]string{"1.20.1"}, []string{"forge"},
				"https://cdn.example.test/lib-8.jar", "lib-8.jar", "", nil),
			modrinthVersionJSON("lib-ok-old", "proj-lib", "1.0", "2024-01-01T00:00:00Z", "release",
				[]string{"1.20.1"}, []string{"fabric"},
				"https://cdn.example.test/lib-1.jar", "lib-1.jar", "", nil),
			modrinthVersionJSON("lib-ok-new", "proj-lib", "1.1", "2024-02-01T00:00:00Z", "release",
				[]string{"1.20.1"}, []string{"fabric"},
				"https://cdn.example.test/lib-11.jar", "lib-1.1.jar", "", nil),
		})
	})
	mux.HandleFunc("/version/lib-ok-new", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("lib-ok-new", "proj-lib", "1.1", "2024-02-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/lib-11.jar", "lib-1.1.jar", "", nil))
	})
	_, client := newModrinthServer(t, mux)
	client.Fetcher = &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main.jar":   []byte("main"),
		"https://cdn.example.test/lib-11.jar": []byte("lib"),
	}}

	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if len(result.Dependencies) != 1 {
		t.Fatalf("依赖数量 = %d，期望 1: %+v", len(result.Dependencies), result.Dependencies)
	}
	// lib-ok-old 与 lib-ok-new 都兼容，取发布时间更晚的 lib-ok-new。
	if got := result.Dependencies[0].Version.ID; got != "lib-ok-new" {
		t.Errorf("应当选最新的兼容版本 lib-ok-new，实际 %q", got)
	}
}

// TestInstallDeduplicatesInstalledDependencies 断言已经装过的项目不会被重复下载。
func TestInstallDeduplicatesInstalledDependencies(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "",
			[]map[string]any{{"project_id": "proj-lib", "dependency_type": "required"}}))
	})
	mux.HandleFunc("/version/main-v2", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v2", "proj-main", "2.0", "2024-07-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main-2.jar", "main-2.jar", "",
			[]map[string]any{{"project_id": "proj-lib", "dependency_type": "required"}}))
	})
	mux.HandleFunc("/project/proj-lib/version", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			modrinthVersionJSON("lib-v1", "proj-lib", "1.0", "2024-01-01T00:00:00Z", "release",
				[]string{"1.20.1"}, []string{"fabric"},
				"https://cdn.example.test/lib.jar", "lib.jar", "", nil),
		})
	})
	mux.HandleFunc("/version/lib-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("lib-v1", "proj-lib", "1.0", "2024-01-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/lib.jar", "lib.jar", "", nil))
	})
	_, client := newModrinthServer(t, mux)
	fetcher := &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main.jar":   []byte("main"),
		"https://cdn.example.test/main-2.jar": []byte("main-2"),
		"https://cdn.example.test/lib.jar":    []byte("lib"),
	}}
	client.Fetcher = fetcher

	dir := t.TempDir()
	// 第一次安装：装上 lib.jar 并留下安装记录。
	if _, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir); err != nil {
		t.Fatalf("第一次安装失败: %v", err)
	}
	if len(fetcher.calls) != 2 {
		t.Fatalf("第一次应当下载 2 个文件，实际 %d: %v", len(fetcher.calls), fetcher.calls)
	}

	// 第二次装同一个项目的另一个版本：依赖已经装过，只该再下主文件。
	fetcher.calls = nil
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v2",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir)
	if err != nil {
		t.Fatalf("第二次安装失败: %v", err)
	}
	if len(fetcher.calls) != 1 || fetcher.calls[0] != "https://cdn.example.test/main-2.jar" {
		t.Errorf("第二次只该下载主文件，实际 %v", fetcher.calls)
	}
	if len(result.Dependencies) != 0 {
		t.Errorf("依赖已装过，不该再出现在结果里，实际 %+v", result.Dependencies)
	}
}

// TestInstallSkipDependenciesFlag 断言 SkipDependencies 让安装只装主内容。
func TestInstallSkipDependenciesFlag(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "",
			[]map[string]any{{"project_id": "proj-lib", "dependency_type": "required"}}))
	})
	mux.HandleFunc("/project/proj-lib/version", func(w http.ResponseWriter, r *http.Request) {
		t.Error("SkipDependencies 时不该查依赖")
	})
	_, client := newModrinthServer(t, mux)
	client.Fetcher = &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main.jar": []byte("main"),
	}}
	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
		SkipDependencies: true,
	}, dir)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if len(result.Dependencies) != 0 {
		t.Errorf("SkipDependencies 时不该解析依赖，实际 %+v", result.Dependencies)
	}
}

// TestInstallCurseForgeRequiredDependency 断言 CurseForge 的 relationType==3 会被装，
// 而 relationType 非 3（可选 / 工具）会被忽略。
func TestInstallCurseForgeRequiredDependency(t *testing.T) {
	var mu sync.Mutex
	var requested []string
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/100/files/1000", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id": 1000, "modId": 100, "displayName": "Main 1.0", "fileName": "main-1.0.jar",
			"fileDate": "2024-06-01T00:00:00Z", "fileLength": 10, "releaseType": 1,
			"downloadUrl":  "https://cdn.example.test/main-1.0.jar",
			"gameVersions": []string{"1.20.1", "Fabric"},
			"hashes":       []map[string]any{{"value": "abc", "algo": 1}},
			"dependencies": []map[string]any{
				{"modId": 200, "relationType": 3}, // 必需
				{"modId": 300, "relationType": 2}, // 可选
				{"modId": 400, "relationType": 4}, // 工具（当可选）
			},
		}})
	})
	mux.HandleFunc("/mods/200/files", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requested = append(requested, r.URL.Query().Get("gameVersion"))
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"id": 2001, "modId": 200, "displayName": "Lib 1.0", "fileName": "lib-1.0.jar",
				"fileDate": "2024-01-01T00:00:00Z", "fileLength": 10, "releaseType": 1,
				"downloadUrl":  "https://cdn.example.test/lib-1.0.jar",
				"gameVersions": []string{"1.20.1", "Fabric"}},
		}})
	})
	mux.HandleFunc("/mods/300/files", func(w http.ResponseWriter, r *http.Request) {
		t.Error("可选依赖（relationType 2）不该被查询")
	})
	mux.HandleFunc("/mods/400/files", func(w http.ResponseWriter, r *http.Request) {
		t.Error("工具依赖（relationType 4）不该被查询")
	})

	_, client := newModrinthServer(t, mux)
	fetcher := &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main-1.0.jar": []byte("main-1.0.jar"),
		"https://cdn.example.test/lib-1.0.jar":  []byte("lib-1.0.jar"),
	}}
	client.Fetcher = fetcher

	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceCurseForge, Kind: KindMod, ProjectID: "100", VersionID: "1000",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if len(result.Dependencies) != 1 {
		t.Fatalf("应当只装 1 个必需依赖，实际 %+v", result.Dependencies)
	}
	if result.Dependencies[0].Dependency.ProjectID != "200" {
		t.Errorf("依赖项目 id = %q，期望 200", result.Dependencies[0].Dependency.ProjectID)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib-1.0.jar")); err != nil {
		t.Fatalf("依赖文件未落盘: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requested) != 1 || requested[0] != "1.20.1" {
		t.Errorf("依赖文件列表应带 gameVersion 过滤，实际 %v", requested)
	}
}

// TestCurseForgeDependencyRelationTypes 断言 relationType 到依赖类型的映射与 HMCL 一致。
func TestCurseForgeDependencyRelationTypes(t *testing.T) {
	cases := []struct {
		relationType int
		want         string
	}{
		{3, "required"},
		{2, "optional"},
		{4, "optional"},
		{5, "incompatible"},
		{1, "embedded"},
		{6, "embedded"},
		{99, ""},
	}
	for _, tc := range cases {
		if got := curseForgeDependencyType(tc.relationType); got != tc.want {
			t.Errorf("relationType %d → %q，期望 %q", tc.relationType, got, tc.want)
		}
	}
}

// TestCompatibleVersionRules 断言依赖版本兼容性判断的细节。
func TestCompatibleVersionRules(t *testing.T) {
	fabric120 := Version{GameVersions: []string{"1.20.1"}, Loaders: []string{"fabric"}}
	if !compatibleVersion(fabric120, "1.20.1", "fabric") {
		t.Error("1.20.1/fabric 应当兼容")
	}
	if compatibleVersion(fabric120, "1.21", "fabric") {
		t.Error("1.21 不该兼容")
	}
	if compatibleVersion(fabric120, "1.20.1", "forge") {
		t.Error("forge 不该兼容")
	}
	// 目标为空时该维度不过滤。
	if !compatibleVersion(fabric120, "", "") {
		t.Error("目标为空时应当兼容")
	}
	if !compatibleVersion(fabric120, "1.20.1", "") {
		t.Error("未指定加载器时不该按加载器过滤")
	}
	// 版本没有声明加载器时不过滤。
	noLoader := Version{GameVersions: []string{"1.20.1"}}
	if !compatibleVersion(noLoader, "1.20.1", "fabric") {
		t.Error("版本没声明加载器时不该过滤掉")
	}
	// 加载器名忽略大小写。
	if !compatibleVersion(Version{GameVersions: []string{"1.20.1"}, Loaders: []string{"Fabric"}}, "1.20.1", "fabric") {
		t.Error("加载器名应当忽略大小写")
	}
}

// TestPickNewestCompatible 断言兼容版本里取发布时间最晚的一个。
func TestPickNewestCompatible(t *testing.T) {
	versions := []Version{
		{ID: "old", DatePublished: "2024-01-01T00:00:00Z", GameVersions: []string{"1.20.1"}, Loaders: []string{"fabric"},
			Files: []VersionFile{{URL: "https://example.com/old.jar", FileName: "old.jar", Primary: true}}},
		{ID: "newer", DatePublished: "2024-03-01T00:00:00Z", GameVersions: []string{"1.20.1"}, Loaders: []string{"fabric"},
			Files: []VersionFile{{URL: "https://example.com/newer.jar", FileName: "newer.jar", Primary: true}}},
		{ID: "newest-incompatible", DatePublished: "2024-09-01T00:00:00Z", GameVersions: []string{"1.19.4"}, Loaders: []string{"fabric"},
			Files: []VersionFile{{URL: "https://example.com/x.jar", FileName: "x.jar", Primary: true}}},
	}
	picked, file, ok := pickNewestCompatible(versions, "1.20.1", "fabric")
	if !ok {
		t.Fatal("应当能挑出兼容版本")
	}
	if picked.ID != "newer" || file.FileName != "newer.jar" {
		t.Errorf("挑出的版本 = %q / %q，期望 newer / newer.jar", picked.ID, file.FileName)
	}
}

// TestInstallCorruptsNothingOnDependencyFailure 断言依赖下载失败时不留下半成品且不中断主内容。
func TestInstallCorruptsNothingOnDependencyFailure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "",
			[]map[string]any{{"version_id": "lib-v1", "dependency_type": "required"}}))
	})
	mux.HandleFunc("/version/lib-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("lib-v1", "proj-lib", "1.0", "2024-01-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/missing-lib.jar", "lib.jar", "", nil))
	})
	_, client := newModrinthServer(t, mux)
	// 依赖的 URL 不在假下载器的表里：Fetch 返回 os.ErrNotExist。
	client.Fetcher = &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main.jar": []byte("main"),
	}}

	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir)
	if err != nil {
		t.Fatalf("主内容安装不该因依赖下载失败而失败: %v", err)
	}
	if len(result.Dependencies) != 1 || !result.Dependencies[0].Skipped {
		t.Errorf("失败的依赖应当记为 Skipped，实际 %+v", result.Dependencies)
	}
	if len(result.Warnings) == 0 {
		t.Error("依赖下载失败应当有警告")
	}
	if _, err := os.Stat(filepath.Join(dir, "lib.jar")); err == nil {
		t.Error("依赖下载失败时不该留下目标文件")
	}
}

// TestInstallDependencyLimit 断言依赖数量有上限（防止异常的依赖链无休止展开）。
func TestInstallDependencyLimit(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		// 一次声明 20 个必需依赖（超过上限 16）。
		deps := make([]map[string]any, 0, 20)
		for i := 0; i < 20; i++ {
			deps = append(deps, map[string]any{
				"version_id":      "lib-" + string(rune('a'+i)),
				"dependency_type": "required",
			})
		}
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "", deps))
	})
	mux.HandleFunc("/version/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/version/")
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON(id, "proj-lib-"+id, "1.0", "2024-01-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/"+id+".jar", id+".jar", "", nil))
	})
	_, client := newModrinthServer(t, mux)
	files := map[string][]byte{"https://cdn.example.test/main.jar": []byte("main")}
	for i := 0; i < 20; i++ {
		id := "lib-" + string(rune('a'+i))
		files["https://cdn.example.test/"+id+".jar"] = []byte(id)
	}
	client.Fetcher = &fakeFetcher{files: files}

	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
		GameVersion: "1.20.1", Loader: "fabric",
	}, dir)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	installed := 0
	for _, dep := range result.Dependencies {
		if !dep.Skipped {
			installed++
		}
	}
	if installed != maxResolvedDependencies {
		t.Errorf("已装依赖数 = %d，期望上限 %d", installed, maxResolvedDependencies)
	}
	if len(result.Warnings) == 0 {
		t.Error("达到上限时应当有警告")
	}
}

// TestInstallNoDependenciesLeavesNoProvenanceNoise 断言没有依赖时也会写下安装记录（供后续去重）。
func TestInstallNoDependenciesLeavesNoProvenanceNoise(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/version/main-v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(modrinthVersionJSON("main-v1", "proj-main", "1.0", "2024-06-01T00:00:00Z", "release",
			[]string{"1.20.1"}, []string{"fabric"},
			"https://cdn.example.test/main.jar", "main.jar", "abc123", nil))
	})
	_, client := newModrinthServer(t, mux)
	client.Fetcher = &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/main.jar": []byte("main"),
	}}

	dir := t.TempDir()
	result, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceModrinth, Kind: KindMod, ProjectID: "proj-main", VersionID: "main-v1",
	}, dir)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if len(result.Dependencies) != 0 || len(result.Warnings) != 0 {
		t.Errorf("无依赖时不该有依赖或警告，实际 %+v", result)
	}
	records := loadProvenance(dir)
	entry, ok := records.Entries[provenanceKey(SourceModrinth, "proj-main")]
	if !ok {
		t.Fatalf("应当写下安装记录，实际 %+v", records.Entries)
	}
	if entry.FileName != "main.jar" || entry.VersionID != "main-v1" {
		t.Errorf("安装记录 = %+v", entry)
	}
}

// TestInstallResultHelpers 断言 InstallResult 的辅助方法。
func TestInstallResultHelpers(t *testing.T) {
	result := InstallResult{Dependencies: []ResolvedDependency{
		{Version: Version{ID: "a"}},
		{Skipped: true, Reason: "找不到兼容版本"},
	}}
	if result.DependencyCount() != 2 {
		t.Errorf("DependencyCount = %d，期望 2", result.DependencyCount())
	}
	failed := result.FailedDependencies()
	if len(failed) != 1 || failed[0].Reason != "找不到兼容版本" {
		t.Errorf("FailedDependencies = %+v", failed)
	}
}

// TestInstallWorldDoesNotTouchProvenance 断言世界安装不会去解析依赖（不走依赖流程）。
func TestInstallWorldDoesNotTouchProvenance(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/1/files/2", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id": 2, "modId": 1, "displayName": "World", "fileName": "world.zip",
			"fileDate": "2024-06-01T00:00:00Z", "fileLength": 10, "releaseType": 1,
			"downloadUrl":  "https://cdn.example.test/world.zip",
			"gameVersions": []string{"1.20.1"},
			"dependencies": []map[string]any{{"modId": 9, "relationType": 3}},
		}})
	})
	_, client := newModrinthServer(t, mux)
	client.Fetcher = &fakeFetcher{files: map[string][]byte{
		"https://cdn.example.test/world.zip": []byte("not-a-zip"),
	}}
	dir := t.TempDir()
	if _, err := client.InstallDetailed(context.Background(), InstallRequest{
		Source: SourceCurseForge, Kind: KindWorld, ProjectID: "1", VersionID: "2",
	}, dir); err == nil {
		t.Error("不是 zip 的世界包应当解压失败")
	}
	if _, err := os.Stat(filepath.Join(dir, provenanceFile)); err == nil {
		t.Error("世界安装不该写安装记录")
	}
}
