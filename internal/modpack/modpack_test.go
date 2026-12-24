package modpack

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/install"
)

// writeTestZip 把「路径 → 内容」写成一个 zip 文件。
func writeTestZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	out, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 zip 失败: %v", err)
	}
	defer out.Close()

	zw := zip.NewWriter(out)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		writer, err := zw.Create(name)
		if err != nil {
			t.Fatalf("写 zip 条目 %s 失败: %v", name, err)
		}
		if _, err := writer.Write([]byte(files[name])); err != nil {
			t.Fatalf("写 zip 条目 %s 失败: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
}

// mrpackFixture 返回一个 Modrinth 整合包的文件表。
func mrpackFixture() map[string]string {
	index := map[string]any{
		"formatVersion": 1,
		"game":          "minecraft",
		"versionId":     "1.2.3",
		"name":          "示例整合包",
		"summary":       "用于测试的整合包",
		"files": []map[string]any{
			{
				"path":      "mods/sodium.jar",
				"hashes":    map[string]string{"sha1": "abc123"},
				"downloads": []string{"https://cdn.example.test/sodium.jar"},
				"fileSize":  10,
			},
			{
				"path":      "mods/server-only.jar",
				"hashes":    map[string]string{"sha1": "def456"},
				"env":       map[string]string{"client": "unsupported"},
				"downloads": []string{"https://cdn.example.test/server-only.jar"},
				"fileSize":  10,
			},
		},
		"dependencies": map[string]string{
			"minecraft":     "1.20.1",
			"fabric-loader": "0.16.10",
		},
	}
	data, _ := json.Marshal(index)
	return map[string]string{
		"modrinth.index.json":              string(data),
		"overrides/config/app.toml":        "a=1\n",
		"overrides/mods/from-override.jar": "x",
		"client-overrides/config/app.toml": "a=2\n",
	}
}

// curseFixture 返回一个 CurseForge 整合包的文件表。
func curseFixture() map[string]string {
	manifest := map[string]any{
		"manifestType":    "minecraftModpack",
		"manifestVersion": 1,
		"name":            "Curse 整合包",
		"version":         "2.0",
		"author":          "tester",
		"overrides":       "overrides",
		"minecraft": map[string]any{
			"version":    "1.20.1",
			"modLoaders": []map[string]any{{"id": "fabric-0.15.11", "primary": true}},
		},
		"files": []map[string]any{
			{"projectID": 111, "fileID": 222, "required": true},
		},
	}
	data, _ := json.Marshal(manifest)
	return map[string]string{
		"manifest.json":               string(data),
		"overrides/options.txt":       "lang:zh_cn\n",
		"overrides/config/curse.toml": "x=1\n",
	}
}

// multimcFixture 返回一个 MultiMC 实例导出的文件表。
func multimcFixture() map[string]string {
	cfg := "InstanceType=OneSix\nname=MultiMC 实例\nIntendedVersion=1.20.1\nnotes=测试实例\n"
	pack := map[string]any{
		"formatVersion": 1,
		"components": []map[string]any{
			{"uid": "net.minecraft", "version": "1.20.1"},
			{"uid": "net.fabricmc.fabric-loader", "version": "0.15.7"},
		},
	}
	data, _ := json.Marshal(pack)
	return map[string]string{
		"instance.cfg":               cfg,
		"mmc-pack.json":              string(data),
		"minecraft/mods/example.jar": "jar",
		"minecraft/options.txt":      "lang:zh_cn\n",
	}
}

// fakeFetcher 是假下载器：按 URL 返回预置内容并记录调用。
type fakeFetcher struct {
	mu     sync.Mutex
	files  map[string]string
	failOn string
	calls  []string
	sha1s  map[string]string
}

func (f *fakeFetcher) Fetch(_ context.Context, url, dest, sha1Hex string, _ func(done, total int64)) error {
	f.mu.Lock()
	f.calls = append(f.calls, url)
	if f.sha1s == nil {
		f.sha1s = map[string]string{}
	}
	f.sha1s[url] = sha1Hex
	failOn := f.failOn
	content, ok := f.files[url]
	f.mu.Unlock()

	if failOn != "" && url == failOn {
		return errors.New("模拟下载失败")
	}
	if !ok {
		return fmt.Errorf("没有为 %s 准备内容", url)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, []byte(content), 0o644)
}

// fakeInstaller 模拟 install.Installer 的安装行为：按请求创建版本目录。
type fakeInstaller struct {
	gameDir string
	mu      sync.Mutex
	calls   []install.InstallGameRequest
	failErr error
}

func (f *fakeInstaller) CheckInstallGame(req install.InstallGameRequest) (string, error) {
	version := strings.TrimSpace(req.Version)
	if version == "" {
		return "", errors.New("未指定要安装的游戏版本")
	}
	loader := strings.ToLower(strings.TrimSpace(req.Loader))
	if loader == "" {
		loader = "vanilla"
	}
	switch loader {
	case "vanilla", "fabric", "quilt", "legacyfabric", "forge", "neoforge":
	default:
		return "", fmt.Errorf("不支持的加载器 %q", req.Loader)
	}
	if loader == "vanilla" {
		return version, nil
	}
	if strings.TrimSpace(req.LoaderVersion) == "" {
		return "", errors.New("未指定加载器版本")
	}
	id := strings.TrimSpace(req.InstanceName)
	if id == "" {
		id = version + "-" + loader
	}
	if _, err := os.Stat(filepath.Join(f.gameDir, "versions", id)); err == nil {
		return "", fmt.Errorf("实例 %s 已存在", id)
	}
	return id, nil
}

func (f *fakeInstaller) InstallGame(ctx context.Context, req install.InstallGameRequest, onProgress func(install.StageProgress)) error {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	failErr := f.failErr
	f.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	if failErr != nil {
		return failErr
	}

	version := strings.TrimSpace(req.Version)
	// 原版：写基础版本目录。
	baseDir := filepath.Join(f.gameDir, "versions", version)
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return err
	}
	base := fmt.Sprintf(`{"id":%q,"type":"release"}`, version)
	if err := os.WriteFile(filepath.Join(baseDir, version+".json"), []byte(base), 0o644); err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(install.StageProgress{Version: version, Stage: install.StageManifest, Message: "版本清单已就绪", Done: 1, Total: 1})
	}

	loader := strings.ToLower(strings.TrimSpace(req.Loader))
	if loader == "" || loader == "vanilla" {
		if onProgress != nil {
			onProgress(install.StageProgress{Version: version, Stage: install.StageDone, Message: "安装完成", Done: 1, Total: 1})
		}
		return nil
	}

	id := strings.TrimSpace(req.InstanceName)
	dir := filepath.Join(f.gameDir, "versions", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	payload := fmt.Sprintf(`{"id":%q,"inheritsFrom":%q,"libraries":[{"name":"net.fabricmc:fabric-loader:%s"}]}`,
		id, version, req.LoaderVersion)
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(payload), 0o644); err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(install.StageProgress{Version: id, Stage: install.StageLoader, Message: "Fabric 加载器已安装", Done: 1, Total: 1})
		onProgress(install.StageProgress{Version: id, Stage: install.StageDone, Message: "安装完成", Done: 1, Total: 1})
	}
	return nil
}

// fakeCurseForge 是假的 CurseForge 文件查询器。
type fakeCurseForge struct {
	files map[string]CurseForgeFile
	err   error
}

func (f *fakeCurseForge) File(_ context.Context, projectID, fileID string) (CurseForgeFile, error) {
	if f.err != nil {
		return CurseForgeFile{}, f.err
	}
	file, ok := f.files[projectID+"/"+fileID]
	if !ok {
		return CurseForgeFile{}, fmt.Errorf("没有为 %s/%s 准备文件信息", projectID, fileID)
	}
	return file, nil
}

// newTestEnv 准备游戏目录与导入选项。
func newTestEnv(t *testing.T) (string, string, *fakeInstaller, *fakeFetcher, Options) {
	t.Helper()
	root := t.TempDir()
	gameDir := filepath.Join(root, "minecraft")
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatalf("创建游戏目录失败: %v", err)
	}
	installer := &fakeInstaller{gameDir: gameDir}
	fetcher := &fakeFetcher{files: map[string]string{}}
	opts := Options{GameDir: gameDir, DataDir: dataDir, Installer: installer, Fetcher: fetcher}
	return gameDir, dataDir, installer, fetcher, opts
}

// TestPreviewMRPack 断言 Modrinth 整合包的预览信息。
func TestPreviewMRPack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writeTestZip(t, path, mrpackFixture())

	preview, err := PreviewFile(path)
	if err != nil {
		t.Fatalf("PreviewFile 失败: %v", err)
	}
	if preview.Format != FormatMRPack {
		t.Errorf("格式 = %q", preview.Format)
	}
	if preview.Name != "示例整合包" || preview.Version != "1.2.3" {
		t.Errorf("名称或版本不符: %+v", preview)
	}
	if preview.MinecraftVersion != "1.20.1" || preview.Loader != "fabric" || preview.LoaderVersion != "0.16.10" {
		t.Errorf("依赖不符: %+v", preview)
	}
	if preview.FileCount != 2 || preview.Description != "用于测试的整合包" {
		t.Errorf("文件数或简介不符: %+v", preview)
	}
}

// TestPreviewCurseForge 断言 CurseForge 整合包的预览信息。
func TestPreviewCurseForge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "curse.zip")
	writeTestZip(t, path, curseFixture())

	preview, err := PreviewFile(path)
	if err != nil {
		t.Fatalf("PreviewFile 失败: %v", err)
	}
	if preview.Format != FormatCurseForge {
		t.Errorf("格式 = %q", preview.Format)
	}
	if preview.MinecraftVersion != "1.20.1" || preview.Loader != "fabric" || preview.LoaderVersion != "0.15.11" {
		t.Errorf("依赖不符: %+v", preview)
	}
	if preview.Name != "Curse 整合包" || preview.Version != "2.0" || preview.FileCount != 1 {
		t.Errorf("名称、版本或文件数不符: %+v", preview)
	}
}

// TestPreviewMultiMC 断言 MultiMC 实例导出的预览信息。
func TestPreviewMultiMC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mmc.zip")
	writeTestZip(t, path, multimcFixture())

	preview, err := PreviewFile(path)
	if err != nil {
		t.Fatalf("PreviewFile 失败: %v", err)
	}
	if preview.Format != FormatMultiMC {
		t.Errorf("格式 = %q", preview.Format)
	}
	if preview.Name != "MultiMC 实例" || preview.MinecraftVersion != "1.20.1" {
		t.Errorf("名称或版本不符: %+v", preview)
	}
	if preview.Loader != "fabric" || preview.LoaderVersion != "0.15.7" {
		t.Errorf("加载器不符: %+v", preview)
	}
	if preview.FileCount != 2 {
		t.Errorf("文件数 = %d，期望 2", preview.FileCount)
	}
}

// TestPreviewUnknownFormat 断言无法识别的压缩包与损坏清单给出中文原因。
func TestPreviewUnknownFormat(t *testing.T) {
	dir := t.TempDir()

	unknown := filepath.Join(dir, "unknown.zip")
	writeTestZip(t, unknown, map[string]string{"readme.txt": "hello"})
	if _, err := PreviewFile(unknown); err == nil || !strings.Contains(err.Error(), "无法识别的整合包格式") {
		t.Errorf("未知格式应报无法识别，实际: %v", err)
	}

	broken := filepath.Join(dir, "broken.mrpack")
	writeTestZip(t, broken, map[string]string{"modrinth.index.json": "{不是 JSON"})
	if _, err := PreviewFile(broken); err == nil || !strings.Contains(err.Error(), "格式错误") {
		t.Errorf("清单损坏应报格式错误，实际: %v", err)
	}

	noVersion := filepath.Join(dir, "noversion.mrpack")
	writeTestZip(t, noVersion, map[string]string{"modrinth.index.json": `{"formatVersion":1,"game":"minecraft"}`})
	if _, err := PreviewFile(noVersion); err == nil || !strings.Contains(err.Error(), "缺少游戏版本") {
		t.Errorf("缺少游戏版本应报错，实际: %v", err)
	}

	if _, err := PreviewFile(filepath.Join(dir, "missing.mrpack")); err == nil ||
		!strings.Contains(err.Error(), "不存在") {
		t.Errorf("文件不存在应报错，实际: %v", err)
	}
}

// TestCheckValidation 断言导入前的同步校验。
func TestCheckValidation(t *testing.T) {
	gameDir, _, _, _, opts := newTestEnv(t)
	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writeTestZip(t, path, mrpackFixture())

	// 非法实例名。
	if _, err := Check(path, "bad/name", opts); err == nil || !strings.Contains(err.Error(), "非法字符") {
		t.Errorf("非法实例名应报错，实际: %v", err)
	}
	// 实例名与游戏版本相同。
	if _, err := Check(path, "1.20.1", opts); err == nil || !strings.Contains(err.Error(), "不能与游戏版本相同") {
		t.Errorf("实例名与版本相同应报错，实际: %v", err)
	}
	// 实例已存在。
	if err := os.MkdirAll(filepath.Join(gameDir, "versions", "已存在"), 0o755); err != nil {
		t.Fatalf("准备实例目录失败: %v", err)
	}
	if _, err := Check(path, "已存在", opts); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Errorf("实例已存在应报错，实际: %v", err)
	}
	// 空实例名时用整合包名。
	target, err := Check(path, "", opts)
	if err != nil {
		t.Fatalf("Check 失败: %v", err)
	}
	if target.InstanceID != "示例整合包" {
		t.Errorf("实例 id = %q，期望整合包名", target.InstanceID)
	}
	if target.Request.Loader != "fabric" || target.Request.LoaderVersion != "0.16.10" {
		t.Errorf("安装请求不符: %+v", target.Request)
	}

	// CurseForge 整合包需要 CurseForge 接口可用。
	curse := filepath.Join(t.TempDir(), "curse.zip")
	writeTestZip(t, curse, curseFixture())
	noCurse := opts
	noCurse.CurseForge = nil
	if _, err := Check(curse, "curse-pack", noCurse); err == nil ||
		!strings.Contains(err.Error(), "CurseForge 接口不可用") {
		t.Errorf("CurseForge 接口缺失应报错，实际: %v", err)
	}
}

// TestCurseForgeClientUsesBuiltinKey 断言 CurseForge 接口客户端始终带内置的公共密钥。
func TestCurseForgeClientUsesBuiltinKey(t *testing.T) {
	if curseForgeAPIKey == "" {
		t.Fatal("内置 CurseForge 密钥不应为空")
	}
	var gotKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id": 1, "fileName": "a.jar", "fileLength": 3, "downloadUrl": "https://cdn.example.test/a.jar",
		}})
	}))
	defer server.Close()

	client := &CurseForgeClient{HTTP: server.Client(), Base: server.URL}
	file, err := client.File(context.Background(), "1", "2")
	if err != nil {
		t.Fatalf("File 失败: %v", err)
	}
	if gotKey != curseForgeAPIKey {
		t.Errorf("x-api-key = %q，期望内置密钥", gotKey)
	}
	if file.URL != "https://cdn.example.test/a.jar" || file.FileName != "a.jar" {
		t.Errorf("文件信息 = %+v", file)
	}
}

// TestImportMRPack 断言 Modrinth 整合包导入：覆盖文件与清单文件都落到实例目录。
func TestImportMRPack(t *testing.T) {
	gameDir, _, installer, fetcher, opts := newTestEnv(t)
	fetcher.files["https://cdn.example.test/sodium.jar"] = "sodium-bytes"

	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writeTestZip(t, path, mrpackFixture())

	var progress []install.StageProgress
	if err := Import(context.Background(), path, "我的整合包", opts, func(p install.StageProgress) {
		progress = append(progress, p)
	}); err != nil {
		t.Fatalf("Import 失败: %v", err)
	}

	// 安装器收到正确的请求。
	if len(installer.calls) != 1 {
		t.Fatalf("应安装 1 次，实际 %d 次", len(installer.calls))
	}
	if installer.calls[0].Version != "1.20.1" || installer.calls[0].Loader != "fabric" {
		t.Errorf("安装请求不符: %+v", installer.calls[0])
	}

	instanceDir := filepath.Join(gameDir, "versions", "我的整合包")
	if data, err := os.ReadFile(filepath.Join(instanceDir, "mods", "sodium.jar")); err != nil || string(data) != "sodium-bytes" {
		t.Errorf("模组文件未落盘: %v %q", err, data)
	}
	// client 端不支持的文件不装。
	if _, err := os.Stat(filepath.Join(instanceDir, "mods", "server-only.jar")); err == nil {
		t.Error("client 不支持的文件不应安装")
	}
	// client-overrides 覆盖 overrides。
	if data, err := os.ReadFile(filepath.Join(instanceDir, "config", "app.toml")); err != nil || string(data) != "a=2\n" {
		t.Errorf("client-overrides 应覆盖 overrides: %v %q", err, data)
	}
	if _, err := os.Stat(filepath.Join(instanceDir, "mods", "from-override.jar")); err != nil {
		t.Errorf("overrides 里的模组应解压到实例目录: %v", err)
	}
	// sha1 传给下载器。
	if got := fetcher.sha1s["https://cdn.example.test/sodium.jar"]; got != "abc123" {
		t.Errorf("下载器收到的 sha1 = %q", got)
	}

	// 进度事件的 version 字段是实例 id，最后一条是 done。
	for _, p := range progress {
		if p.Version != "我的整合包" {
			t.Errorf("进度事件的 version = %q，期望实例 id", p.Version)
		}
	}
	if len(progress) == 0 || progress[len(progress)-1].Stage != install.StageDone {
		t.Errorf("最后一条进度应是 done: %+v", progress)
	}
}

// TestImportCurseForge 断言 CurseForge 整合包导入：文件下载到 mods 目录。
func TestImportCurseForge(t *testing.T) {
	gameDir, _, _, fetcher, opts := newTestEnv(t)
	fetcher.files["https://cdn.example.test/curse-mod.jar"] = "curse-bytes"
	opts.CurseForge = &fakeCurseForge{files: map[string]CurseForgeFile{
		"111/222": {URL: "https://cdn.example.test/curse-mod.jar", FileName: "curse-mod.jar", SHA1: "sha-1"},
	}}

	path := filepath.Join(t.TempDir(), "curse.zip")
	writeTestZip(t, path, curseFixture())

	if err := Import(context.Background(), path, "curse-pack", opts, nil); err != nil {
		t.Fatalf("Import 失败: %v", err)
	}

	instanceDir := filepath.Join(gameDir, "versions", "curse-pack")
	if data, err := os.ReadFile(filepath.Join(instanceDir, "mods", "curse-mod.jar")); err != nil || string(data) != "curse-bytes" {
		t.Errorf("模组文件未落盘: %v %q", err, data)
	}
	if data, err := os.ReadFile(filepath.Join(instanceDir, "options.txt")); err != nil || string(data) != "lang:zh_cn\n" {
		t.Errorf("overrides 未解压: %v %q", err, data)
	}
	if got := fetcher.sha1s["https://cdn.example.test/curse-mod.jar"]; got != "sha-1" {
		t.Errorf("下载器收到的 sha1 = %q", got)
	}
}

// TestImportMultiMC 断言 MultiMC 导出的 minecraft/ 内容复制到实例目录。
func TestImportMultiMC(t *testing.T) {
	gameDir, _, _, _, opts := newTestEnv(t)
	path := filepath.Join(t.TempDir(), "mmc.zip")
	writeTestZip(t, path, multimcFixture())

	if err := Import(context.Background(), path, "mmc-pack", opts, nil); err != nil {
		t.Fatalf("Import 失败: %v", err)
	}

	instanceDir := filepath.Join(gameDir, "versions", "mmc-pack")
	if _, err := os.Stat(filepath.Join(instanceDir, "mods", "example.jar")); err != nil {
		t.Errorf("minecraft/mods 未复制: %v", err)
	}
	if _, err := os.Stat(filepath.Join(instanceDir, "options.txt")); err != nil {
		t.Errorf("minecraft/options.txt 未复制: %v", err)
	}
}

// TestImportVanillaCreatesInheritedVersion 断言没有加载器的整合包会写一份只含
// inheritsFrom 的版本描述文件。
func TestImportVanillaCreatesInheritedVersion(t *testing.T) {
	gameDir, _, installer, _, opts := newTestEnv(t)

	index := map[string]any{
		"formatVersion": 1,
		"game":          "minecraft",
		"versionId":     "1.0",
		"name":          "原版整合包",
		"files":         []any{},
		"dependencies":  map[string]string{"minecraft": "1.20.1"},
	}
	data, _ := json.Marshal(index)
	path := filepath.Join(t.TempDir(), "vanilla.mrpack")
	writeTestZip(t, path, map[string]string{
		"modrinth.index.json":   string(data),
		"overrides/options.txt": "lang:zh_cn\n",
	})

	if err := Import(context.Background(), path, "vanilla-pack", opts, nil); err != nil {
		t.Fatalf("Import 失败: %v", err)
	}
	if len(installer.calls) != 1 || installer.calls[0].Loader != "vanilla" {
		t.Fatalf("应以 vanilla 安装: %+v", installer.calls)
	}

	instanceDir := filepath.Join(gameDir, "versions", "vanilla-pack")
	raw, err := os.ReadFile(filepath.Join(instanceDir, "vanilla-pack.json"))
	if err != nil {
		t.Fatalf("缺少实例版本描述文件: %v", err)
	}
	var parsed struct {
		ID           string `json:"id"`
		InheritsFrom string `json:"inheritsFrom"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("解析实例版本描述文件失败: %v", err)
	}
	if parsed.ID != "vanilla-pack" || parsed.InheritsFrom != "1.20.1" {
		t.Errorf("实例版本描述文件不符: %+v", parsed)
	}
	if _, err := os.Stat(filepath.Join(instanceDir, "options.txt")); err != nil {
		t.Errorf("覆盖文件未解压: %v", err)
	}
}

// TestImportFailureCleansUp 断言整合包文件下载失败时删除半成品实例目录。
func TestImportFailureCleansUp(t *testing.T) {
	gameDir, _, _, fetcher, opts := newTestEnv(t)
	fetcher.files["https://cdn.example.test/sodium.jar"] = "sodium-bytes"
	fetcher.failOn = "https://cdn.example.test/sodium.jar"

	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writeTestZip(t, path, mrpackFixture())

	err := Import(context.Background(), path, "失败实例", opts, nil)
	if err == nil || !strings.Contains(err.Error(), "模拟下载失败") {
		t.Fatalf("下载失败应报错，实际: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(gameDir, "versions", "失败实例")); statErr == nil {
		t.Error("失败后应清理半成品实例目录")
	}
	// 基础版本保持完好。
	if _, statErr := os.Stat(filepath.Join(gameDir, "versions", "1.20.1", "1.20.1.json")); statErr != nil {
		t.Errorf("基础版本不应被清理: %v", statErr)
	}
}

// TestImportCanceled 断言取消后导入停止并清理实例目录。
func TestImportCanceled(t *testing.T) {
	gameDir, _, _, fetcher, opts := newTestEnv(t)
	fetcher.files["https://cdn.example.test/sodium.jar"] = "sodium-bytes"

	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writeTestZip(t, path, mrpackFixture())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Import(ctx, path, "取消实例", opts, nil); err == nil {
		t.Fatal("取消后应返回错误")
	}
	if _, statErr := os.Stat(filepath.Join(gameDir, "versions", "取消实例")); statErr == nil {
		t.Error("取消后不应留下实例目录")
	}
}

// TestImportInstallerFailure 断言安装器失败时把错误抛出来且不创建实例目录。
func TestImportInstallerFailure(t *testing.T) {
	gameDir, _, installer, _, opts := newTestEnv(t)
	installer.failErr = errors.New("加载器安装失败")

	path := filepath.Join(t.TempDir(), "pack.mrpack")
	writeTestZip(t, path, mrpackFixture())

	if err := Import(context.Background(), path, "安装失败", opts, nil); err == nil ||
		!strings.Contains(err.Error(), "加载器安装失败") {
		t.Fatalf("安装失败应报错，实际: %v", err)
	}
	if _, err := os.Stat(filepath.Join(gameDir, "versions", "安装失败")); err == nil {
		t.Error("安装失败后不应留下实例目录")
	}
}

// TestExportRoundTrip 断言导出的 .mrpack 能被重新解析，且不含本机数据。
func TestExportRoundTrip(t *testing.T) {
	gameDir, dataDir, _, _, _ := newTestEnv(t)

	// 基础版本。
	baseDir := filepath.Join(gameDir, "versions", "1.20.1")
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		t.Fatalf("准备基础版本失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "1.20.1.json"), []byte(`{"id":"1.20.1","type":"release"}`), 0o644); err != nil {
		t.Fatalf("写基础版本失败: %v", err)
	}

	// 实例：Fabric 加载器 + 模组、配置、存档与日志。
	instanceDir := filepath.Join(gameDir, "versions", "导出实例")
	files := map[string]string{
		"导出实例.json":                      `{"id":"导出实例","inheritsFrom":"1.20.1","libraries":[{"name":"net.fabricmc:fabric-loader:0.16.10"}]}`,
		"mods/sodium.jar":                "jar-bytes",
		"config/app.toml":                "a=1\n",
		"options.txt":                    "lang:zh_cn\n",
		"saves/world/level.dat":          "level",
		"logs/latest.log":                "log",
		"crash-reports/crash.txt":        "crash",
		".fabric/remappedJars/cache.jar": "cache",
	}
	for rel, content := range files {
		full := filepath.Join(instanceDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("准备实例文件失败: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("准备实例文件失败: %v", err)
		}
	}

	target := filepath.Join(t.TempDir(), "export.mrpack")
	if err := Export(context.Background(), ExportOptions{
		InstanceID: "导出实例",
		GameDir:    gameDir,
		DataDir:    dataDir,
		Target:     target,
	}); err != nil {
		t.Fatalf("Export 失败: %v", err)
	}

	preview, err := PreviewFile(target)
	if err != nil {
		t.Fatalf("导出的整合包无法解析: %v", err)
	}
	if preview.Format != FormatMRPack || preview.Name != "导出实例" {
		t.Errorf("导出预览不符: %+v", preview)
	}
	if preview.MinecraftVersion != "1.20.1" {
		t.Errorf("游戏版本 = %q", preview.MinecraftVersion)
	}
	if preview.Loader != "fabric" || preview.LoaderVersion != "0.16.10" {
		t.Errorf("加载器不符: %+v", preview)
	}

	// 检查压缩包内容：包含 overrides 里的模组与配置，不含存档 / 日志 / 崩溃报告。
	zr, err := zip.OpenReader(target)
	if err != nil {
		t.Fatalf("打开导出的整合包失败: %v", err)
	}
	defer zr.Close()
	names := map[string]bool{}
	for _, file := range zr.File {
		names[file.Name] = true
	}
	for _, want := range []string{"modrinth.index.json", "overrides/mods/sodium.jar", "overrides/config/app.toml", "overrides/options.txt"} {
		if !names[want] {
			t.Errorf("导出的整合包里缺少 %s（实际：%v）", want, names)
		}
	}
	for _, unwanted := range []string{"overrides/saves/world/level.dat", "overrides/logs/latest.log", "overrides/crash-reports/crash.txt", "overrides/.fabric/remappedJars/cache.jar", "overrides/导出实例.json"} {
		if names[unwanted] {
			t.Errorf("导出的整合包不应包含 %s", unwanted)
		}
	}
}

// TestExportRequiresInstance 断言导出不存在的实例时报错。
func TestExportRequiresInstance(t *testing.T) {
	gameDir, dataDir, _, _, _ := newTestEnv(t)
	err := Export(context.Background(), ExportOptions{
		InstanceID: "不存在的实例",
		GameDir:    gameDir,
		DataDir:    dataDir,
		Target:     filepath.Join(t.TempDir(), "out.mrpack"),
	})
	if err == nil {
		t.Fatal("导出不存在的实例应报错")
	}
}
