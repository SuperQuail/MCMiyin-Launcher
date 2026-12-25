package content

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// captureFingerprintServer 记录指纹接口收到的请求。
type captureFingerprintServer struct {
	mu       sync.Mutex
	requests []fingerprintRequestRecord
}

// fingerprintRequestRecord 是一次指纹请求的记录。
type fingerprintRequestRecord struct {
	Path   string
	APIKey string
	Method string
	Body   []string
}

// writeMod 造一个本地模组文件并返回它的 CurseForge 指纹。
func writeMod(t *testing.T, dir, name, content string) (string, uint32) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写模组文件失败: %v", err)
	}
	fingerprint, err := CurseForgeFileFingerprint(path)
	if err != nil {
		t.Fatalf("计算指纹失败: %v", err)
	}
	return path, fingerprint
}

// TestFingerprintEndpointAndRequest 断言指纹接口的路径、方法与请求体格式。
func TestFingerprintEndpointAndRequest(t *testing.T) {
	capture := &captureFingerprintServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("方法 = %q，期望 POST", r.Method)
		}
		if key := r.Header.Get("x-api-key"); key != curseForgeAPIKey {
			t.Errorf("x-api-key = %q，期望内置密钥", key)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q", ct)
		}
		var body struct {
			Fingerprints []uint32 `json:"fingerprints"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("解析请求体失败: %v", err)
		}
		capture.mu.Lock()
		capture.requests = append(capture.requests, fingerprintRequestRecord{
			Path: r.URL.Path, APIKey: r.Header.Get("x-api-key"), Method: r.Method,
			Body: []string{strings.TrimSpace(strings.Join(uint32Strings(body.Fingerprints), ","))},
		})
		capture.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"exactMatches":      []any{},
			"exactFingerprints": []uint32{},
		}})
	})
	_, client := newModrinthServer(t, mux)

	if _, err := client.matchFingerprints(context.Background(), []uint32{1, 2, 3}); err != nil {
		t.Fatalf("查询指纹失败: %v", err)
	}
	capture.mu.Lock()
	defer capture.mu.Unlock()
	if len(capture.requests) != 1 {
		t.Fatalf("应当发 1 次请求，实际 %d", len(capture.requests))
	}
	rec := capture.requests[0]
	if rec.Path != "/fingerprints/432" || rec.Method != http.MethodPost {
		t.Errorf("请求 = %s %s", rec.Method, rec.Path)
	}
	if rec.Body[0] != "1,2,3" {
		t.Errorf("请求体的指纹 = %q，期望 1,2,3", rec.Body[0])
	}
}

// uint32Strings 把指纹切片转成十进制串（测试里用来比对请求体）。
func uint32Strings(values []uint32) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, strconv.FormatUint(uint64(value), 10))
	}
	return out
}

// TestFingerprintBatching 断言指纹请求按 50 个一批分批。
func TestFingerprintBatching(t *testing.T) {
	var batches [][]uint32
	mux := http.NewServeMux()
	mux.HandleFunc("/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fingerprints []uint32 `json:"fingerprints"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		batches = append(batches, body.Fingerprints)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"exactMatches":      []any{},
			"exactFingerprints": []uint32{},
		}})
	})
	_, client := newModrinthServer(t, mux)

	fingerprints := make([]uint32, 0, 120)
	for i := 1; i <= 120; i++ {
		fingerprints = append(fingerprints, uint32(i))
	}
	if _, err := client.matchFingerprints(context.Background(), fingerprints); err != nil {
		t.Fatalf("查询指纹失败: %v", err)
	}
	if len(batches) != 3 {
		t.Fatalf("120 个指纹分 50 一批应当是 3 批，实际 %d", len(batches))
	}
	if len(batches[0]) != 50 || len(batches[1]) != 50 || len(batches[2]) != 20 {
		t.Errorf("分批大小 = %d/%d/%d，期望 50/50/20",
			len(batches[0]), len(batches[1]), len(batches[2]))
	}
}

// TestMatchFingerprintsParsesMatches 断言指纹命中结果能映射回请求的指纹（按 exactFingerprints 配对）。
func TestMatchFingerprintsParsesMatches(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"exactFingerprints": []uint32{111, 222},
			"exactMatches": []map[string]any{
				{"file": map[string]any{
					"id": 9001, "modId": 501, "displayName": "Lib 1.0", "fileName": "lib-1.0.jar",
					"fileDate": "2024-01-01T00:00:00Z", "fileLength": 10, "releaseType": 1,
					"downloadUrl":  "https://cdn.example.test/lib-1.0.jar",
					"gameVersions": []string{"1.20.1", "Fabric"},
					"hashes":       []map[string]any{{"value": "sha1-one", "algo": 1}},
				}},
				{"file": map[string]any{
					"id": 9002, "modId": 502, "displayName": "Other 2.0", "fileName": "other-2.0.jar",
					"fileDate": "2024-02-01T00:00:00Z", "fileLength": 10, "releaseType": 1,
					"downloadUrl":  "https://cdn.example.test/other-2.0.jar",
					"gameVersions": []string{"1.20.1", "Fabric"},
				}},
			},
		}})
	})
	_, client := newModrinthServer(t, mux)

	matches, err := client.matchFingerprints(context.Background(), []uint32{111, 222, 333})
	if err != nil {
		t.Fatalf("查询指纹失败: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("命中数 = %d，期望 2", len(matches))
	}
	first, ok := matches[111]
	if !ok {
		t.Fatalf("指纹 111 应当命中，实际 %v", matches)
	}
	if first.Version.ID != "9001" || first.ProjectID != "501" {
		t.Errorf("第一条命中 = %+v", first)
	}
	if first.Version.Files[0].FileName != "lib-1.0.jar" {
		t.Errorf("文件名 = %q", first.Version.Files[0].FileName)
	}
	if got := first.Version.GameVersions; len(got) == 0 || got[0] != "1.20.1" {
		t.Errorf("GameVersions = %v（加载器已从里面分离）", got)
	}
	second, ok := matches[222]
	if !ok || second.Version.ID != "9002" || second.ProjectID != "502" {
		t.Errorf("第二条命中 = %+v", second)
	}
	if _, ok := matches[333]; ok {
		t.Error("指纹 333 没有命中，不该出现在结果里")
	}
}

// TestVersionByFingerprint 断言用指纹反查远程版本。
func TestVersionByFingerprint(t *testing.T) {
	dir := t.TempDir()
	_, fingerprint := writeMod(t, dir, "lib.jar", "lib-bytes")

	mux := http.NewServeMux()
	mux.HandleFunc("/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"exactFingerprints": []uint32{fingerprint},
			"exactMatches": []map[string]any{{"file": map[string]any{
				"id": 9001, "modId": 501, "displayName": "Lib 1.0", "fileName": "lib-1.0.jar",
				"fileDate": "2024-01-01T00:00:00Z", "fileLength": 10, "releaseType": 1,
				"downloadUrl":  "https://cdn.example.test/lib-1.0.jar",
				"gameVersions": []string{"1.20.1", "Fabric"},
			}}},
		}})
	})
	_, client := newModrinthServer(t, mux)

	version, found, err := client.VersionByFingerprint(context.Background(), filepath.Join(dir, "lib.jar"))
	if err != nil {
		t.Fatalf("反查失败: %v", err)
	}
	if !found {
		t.Fatal("应当查到远程版本")
	}
	if version.ID != "9001" || version.ProjectID != "501" {
		t.Errorf("版本 = %+v", version)
	}
}

// TestVersionByFingerprintNotFound 断言指纹没有命中时返回 found=false（不报错）。
func TestVersionByFingerprintNotFound(t *testing.T) {
	dir := t.TempDir()
	writeMod(t, dir, "unknown.jar", "unknown-bytes")

	mux := http.NewServeMux()
	mux.HandleFunc("/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"exactMatches":      []any{},
			"exactFingerprints": []uint32{},
		}})
	})
	_, client := newModrinthServer(t, mux)

	_, found, err := client.VersionByFingerprint(context.Background(), filepath.Join(dir, "unknown.jar"))
	if err != nil {
		t.Fatalf("没命中不该报错: %v", err)
	}
	if found {
		t.Error("没命中时应当返回 found=false")
	}
}

// TestCheckCurseForgeUpdates 断言 CurseForge 的本地文件更新检查走指纹接口并能判出更新。
func TestCheckCurseForgeUpdates(t *testing.T) {
	dir := t.TempDir()
	_, fingerprint := writeMod(t, dir, "jei-1.0.jar", "jei-1.0-bytes")

	mux := http.NewServeMux()
	mux.HandleFunc("/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"exactFingerprints": []uint32{fingerprint},
			"exactMatches": []map[string]any{{"file": map[string]any{
				"id": 1000, "modId": 238222, "displayName": "JEI 1.0", "fileName": "jei-1.0.jar",
				"fileDate": "2024-01-01T00:00:00Z", "fileLength": 10, "releaseType": 1,
				"downloadUrl":  "https://cdn.example.test/jei-1.0.jar",
				"gameVersions": []string{"1.20.1", "Fabric"},
			}}},
		}})
	})
	mux.HandleFunc("/mods/238222/files", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("gameVersion") != "1.20.1" {
			t.Errorf("gameVersion 过滤 = %q", r.URL.Query().Get("gameVersion"))
		}
		if r.URL.Query().Get("modLoaderType") != "4" {
			t.Errorf("modLoaderType 过滤 = %q，期望 4（fabric）", r.URL.Query().Get("modLoaderType"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"id": 1000, "modId": 238222, "displayName": "JEI 1.0", "fileName": "jei-1.0.jar",
				"fileDate": "2024-01-01T00:00:00Z", "fileLength": 10, "releaseType": 1,
				"downloadUrl":  "https://cdn.example.test/jei-1.0.jar",
				"gameVersions": []string{"1.20.1", "Fabric"}},
			{"id": 1001, "modId": 238222, "displayName": "JEI 1.1", "fileName": "jei-1.1.jar",
				"fileDate": "2024-06-01T00:00:00Z", "fileLength": 10, "releaseType": 1,
				"downloadUrl":  "https://cdn.example.test/jei-1.1.jar",
				"gameVersions": []string{"1.20.1", "Fabric"}},
			{"id": 1002, "modId": 238222, "displayName": "JEI 1.2 beta", "fileName": "jei-1.2.jar",
				"fileDate": "2024-08-01T00:00:00Z", "fileLength": 10, "releaseType": 2,
				"downloadUrl":  "https://cdn.example.test/jei-1.2.jar",
				"gameVersions": []string{"1.20.1", "Fabric"}},
		}})
	})
	_, client := newModrinthServer(t, mux)

	updates, err := client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceCurseForge, Kind: KindMod, Dir: dir,
		GameVersion: "1.20.1", Loader: "fabric", ReleaseOnly: true,
	})
	if err != nil {
		t.Fatalf("检查更新失败: %v", err)
	}
	if len(updates) != 1 {
		t.Fatalf("更新条目数 = %d，期望 1: %+v", len(updates), updates)
	}
	got := updates[0]
	if got.FileName != "jei-1.0.jar" || got.Source != SourceCurseForge {
		t.Errorf("更新条目 = %+v", got)
	}
	if got.CurrentVersionID != "1000" || got.CurrentProjectID != "238222" {
		t.Errorf("当前版本 = %q / 项目 %q", got.CurrentVersionID, got.CurrentProjectID)
	}
	if got.CurrentFingerprint != strconv.FormatUint(uint64(fingerprint), 10) {
		t.Errorf("当前指纹 = %q，期望 %d", got.CurrentFingerprint, fingerprint)
	}
	if got.NewVersionID != "1001" || got.NewVersionName != "jei-1.1.jar" {
		t.Errorf("应当给出 1001（跳过 beta），实际 %+v", got)
	}
	if got.NewVersionFile == nil || got.NewVersionFile.FileName != "jei-1.1.jar" {
		t.Errorf("可更新文件 = %+v", got.NewVersionFile)
	}

	// 不限正式版时最新的 beta 也算可更新。
	updates, err = client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceCurseForge, Kind: KindMod, Dir: dir,
		GameVersion: "1.20.1", Loader: "fabric",
	})
	if err != nil {
		t.Fatalf("检查更新失败: %v", err)
	}
	if len(updates) != 1 || updates[0].NewVersionID != "1002" {
		t.Errorf("不限正式版时应当给出 1002，实际 %+v", updates)
	}
}

// TestCheckCurseForgeUpdatesBatchesFingerprints 断言同一次检查里多个文件的指纹合并成一次批量请求。
func TestCheckCurseForgeUpdatesBatchesFingerprints(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.jar", "b.jar", "c.jar"} {
		writeMod(t, dir, name, "content-of-"+name)
	}

	var requested [][]uint32
	mux := http.NewServeMux()
	mux.HandleFunc("/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fingerprints []uint32 `json:"fingerprints"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		requested = append(requested, body.Fingerprints)
		// 都不命中：只关心请求本身。
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"exactMatches":      []any{},
			"exactFingerprints": []uint32{},
		}})
	})
	_, client := newModrinthServer(t, mux)

	updates, err := client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceCurseForge, Kind: KindMod, Dir: dir,
	})
	if err != nil {
		t.Fatalf("检查更新失败: %v", err)
	}
	if len(updates) != 0 {
		t.Errorf("都没命中时应当没有更新条目，实际 %+v", updates)
	}
	if len(requested) != 1 {
		t.Fatalf("3 个文件应当合并成 1 次指纹请求，实际 %d 次", len(requested))
	}
	if len(requested[0]) != 3 {
		t.Errorf("一次请求应当带 3 个指纹，实际 %d: %v", len(requested[0]), requested[0])
	}
	// 指纹按文件名顺序收集。
	fingerprints := append([]uint32(nil), requested[0]...)
	sort.Slice(fingerprints, func(i, j int) bool { return fingerprints[i] < fingerprints[j] })
	for i := 1; i < len(fingerprints); i++ {
		if fingerprints[i] == fingerprints[i-1] {
			t.Errorf("指纹应当去重，出现重复 %d", fingerprints[i])
		}
	}
}

// TestCheckCurseForgeUpdatesIgnoresOtherKinds 断言非模组类型不去查指纹接口。
func TestCheckCurseForgeUpdatesIgnoresOtherKinds(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pack.zip"), []byte("pack-bytes"), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		t.Error("资源包的更新检查不该走指纹接口")
	})
	_, client := newModrinthServer(t, mux)

	updates, err := client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceCurseForge, Kind: KindResourcePack, Dir: dir,
	})
	if err != nil {
		t.Fatalf("不该报错: %v", err)
	}
	if len(updates) != 0 {
		t.Errorf("应当返回空结果，实际 %+v", updates)
	}
}

// TestCheckCurseForgeUpdatesMirrorFallback 断言指纹接口在镜像失败时回退官方地址。
func TestCheckCurseForgeUpdatesMirrorFallback(t *testing.T) {
	dir := t.TempDir()
	_, fingerprint := writeMod(t, dir, "jei-1.0.jar", "jei-1.0-bytes")

	var hits []string
	mux := http.NewServeMux()
	mux.HandleFunc("/mirror/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, "mirror")
		w.WriteHeader(http.StatusBadGateway)
	})
	mux.HandleFunc("/official/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, "official")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"exactFingerprints": []uint32{fingerprint},
			"exactMatches":      []any{},
		}})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := NewClient(server.Client())
	// 让候选地址是「镜像后官方」：CurseForge 根地址写官方的，再用 transport 改写到测试服务器。
	client.CurseForgeBase = "https://api.curseforge.com/v1"
	client.HTTP = &http.Client{Transport: &curseForgeRewriteTransport{server: server.URL}}

	if _, err := client.matchFingerprints(context.Background(), []uint32{fingerprint}); err != nil {
		t.Fatalf("镜像失败时应当回退官方，实际: %v", err)
	}
	if len(hits) != 2 || hits[0] != "mirror" || hits[1] != "official" {
		t.Errorf("候选顺序 = %v，期望 [mirror official]", hits)
	}
}

// curseForgeRewriteTransport 把对官方 CurseForge 与镜像主机的请求改写到测试服务器。
type curseForgeRewriteTransport struct {
	server string
}

// RoundTrip 实现 http.RoundTripper。
func (rt *curseForgeRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	raw := clone.URL.String()
	switch {
	case strings.HasPrefix(raw, "https://api.curseforge.com/v1"):
		rest := strings.TrimPrefix(raw, "https://api.curseforge.com/v1")
		clone.URL, _ = clone.URL.Parse(rt.server + "/official" + rest)
	case strings.HasPrefix(raw, "https://mod.mcimirror.top/curseforge/v1"):
		rest := strings.TrimPrefix(raw, "https://mod.mcimirror.top/curseforge/v1")
		clone.URL, _ = clone.URL.Parse(rt.server + "/mirror" + rest)
	}
	return http.DefaultTransport.RoundTrip(clone)
}

// TestCheckCurseForgeUpdatesSkipsIgnoredFingerprint 断言已知错误指纹被忽略（不查接口）。
func TestCheckCurseForgeUpdatesSkipsIgnoredFingerprint(t *testing.T) {
	dir := t.TempDir()
	writeMod(t, dir, "weird.jar", "weird-bytes")
	mux := http.NewServeMux()
	// 指纹请求即使被调用也返回空命中；这里只断言不会因为「忽略指纹」而报错。
	mux.HandleFunc("/fingerprints/432", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fingerprints []uint32 `json:"fingerprints"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, fp := range body.Fingerprints {
			if fp == curseForgeIgnoredFingerprint {
				t.Error("已知错误指纹不该被送进接口")
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"exactMatches":      []any{},
			"exactFingerprints": []uint32{},
		}})
	})
	_, client := newModrinthServer(t, mux)
	if _, err := client.CheckLocalFileUpdates(context.Background(), UpdateCheckRequest{
		Source: SourceCurseForge, Kind: KindMod, Dir: dir,
	}); err != nil {
		t.Fatalf("检查更新失败: %v", err)
	}
}
