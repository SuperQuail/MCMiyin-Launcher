package install

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/modloader"
)

// loaderContent 是加载器依赖库的内容（假下载器按 URL 返回它）。
var loaderContent = []byte("fake-loader-library")

// fakeProfile 构造一份 Fabric profile JSON，其中的依赖库指向假下载器里登记的地址。
func fakeProfile(t *testing.T, libs []modloader.ProfileLibrary) string {
	t.Helper()
	doc := map[string]any{
		"id":           "fabric-loader-0.15.11-1.20.1",
		"inheritsFrom": "1.20.1",
		"type":         "release",
		"mainClass":    "net.fabricmc.loader.impl.launch.knot.KnotClient",
		"arguments": map[string]any{
			"game": []string{},
			"jvm":  []string{"-DFabricMcEmu= net.minecraft.client.main.Main "},
		},
		"libraries": libs,
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("序列化 profile 失败: %v", err)
	}
	return string(data)
}

// testLoaderClient 构造一个指向假 meta 服务的加载器客户端。
func testLoaderClient(t *testing.T, profile string) *modloader.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/profile/json") {
			_, _ = w.Write([]byte(profile))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)

	client := modloader.NewClient(server.Client())
	client.CacheTTL = 0
	client.Endpoints = modloader.Endpoints{
		FabricMeta:             server.URL,
		QuiltMeta:              server.URL,
		LegacyFabricMeta:       server.URL,
		ForgePromotions:        server.URL + "/forge/promotions_slim.json",
		ForgeMetadata:          server.URL + "/forge/maven-metadata.xml",
		ForgeMaven:             server.URL + "/forge",
		NeoForgeMetadata:       server.URL + "/neoforge/maven-metadata.xml",
		NeoForgeMaven:          server.URL + "/neoforge",
		NeoForgeLegacyMetadata: server.URL + "/neoforge-legacy/maven-metadata.xml",
		NeoForgeLegacyMaven:    server.URL + "/neoforge-legacy",
	}
	return client
}

// minimalFixture 是一套最小的原版安装数据（没有依赖库与 natives）。
func minimalFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useLibraries(t, nil)
	return f
}

func TestInstallGameVanilla(t *testing.T) {
	f := minimalFixture(t)
	rec := &progressRecorder{}

	ins := f.newInstaller(Options{})
	if err := ins.InstallGame(context.Background(), InstallGameRequest{Version: testVersionID}, rec.add); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}

	if _, err := os.Stat(filepath.Join(f.gameDir, "versions", testVersionID, testVersionID+".json")); err != nil {
		t.Errorf("原版版本描述文件不存在: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.gameDir, "versions", testVersionID, testVersionID+".jar")); err != nil {
		t.Errorf("客户端 jar 不存在: %v", err)
	}
	for _, e := range rec.all() {
		if e.Version != testVersionID {
			t.Errorf("事件里的 version = %q，期望 %q", e.Version, testVersionID)
		}
	}
	events := rec.all()
	if last := events[len(events)-1]; last.Stage != StageDone {
		t.Errorf("最后一条事件的阶段 = %q，期望 done", last.Stage)
	}
	for _, e := range events {
		if e.Stage == StageLoader {
			t.Errorf("原版安装不该出现 loader 阶段")
		}
	}
}

func TestInstallGameFabric(t *testing.T) {
	f := minimalFixture(t)
	fetcher := f.fetcher

	asmURL := "https://maven.fabricmc.net/org/ow2/asm/asm/9.6/asm-9.6.jar"
	loaderURL := "https://maven.fabricmc.net/net/fabricmc/fabric-loader/0.15.11/fabric-loader-0.15.11.jar"
	fetcher.set(asmURL, loaderContent)
	fetcher.set(loaderURL, loaderContent)

	profile := fakeProfile(t, []modloader.ProfileLibrary{
		{Name: "org.ow2.asm:asm:9.6", URL: "https://maven.fabricmc.net/", SHA1: sha1HexOf(loaderContent), Size: int64(len(loaderContent))},
		{Name: "net.fabricmc:fabric-loader:0.15.11", URL: "https://maven.fabricmc.net/", SHA1: sha1HexOf(loaderContent), Size: int64(len(loaderContent))},
	})

	rec := &progressRecorder{}
	ins := f.newInstaller(Options{Loader: testLoaderClient(t, profile)})
	req := InstallGameRequest{
		Version:       testVersionID,
		Loader:        modloader.KindFabric,
		LoaderVersion: "0.15.11",
	}
	if err := ins.InstallGame(context.Background(), req, rec.add); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}

	instanceID := testVersionID + "-fabric"
	jsonPath := filepath.Join(f.gameDir, "versions", instanceID, instanceID+".json")
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("实例版本描述文件不存在: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("实例版本描述文件不是合法 JSON: %v", err)
	}
	if doc["id"] != instanceID {
		t.Errorf("id = %v，期望 %q", doc["id"], instanceID)
	}
	if doc["inheritsFrom"] != testVersionID {
		t.Errorf("inheritsFrom = %v，期望 %q", doc["inheritsFrom"], testVersionID)
	}
	if doc["mainClass"] != "net.fabricmc.loader.impl.launch.knot.KnotClient" {
		t.Errorf("mainClass = %v", doc["mainClass"])
	}
	libs, ok := doc["libraries"].([]any)
	if !ok || len(libs) != 2 {
		t.Errorf("libraries = %v，期望 2 条", doc["libraries"])
	}

	// 依赖库下到共享的 libraries/ 下，并按库条目上的 sha1 校验。
	loaderJar := filepath.Join(f.gameDir, "libraries", "net", "fabricmc", "fabric-loader", "0.15.11", "fabric-loader-0.15.11.jar")
	if body, err := os.ReadFile(loaderJar); err != nil || string(body) != string(loaderContent) {
		t.Errorf("加载器依赖库未下载到 %s: %v", loaderJar, err)
	}
	if calls := fetcher.callsFor(loaderURL); len(calls) != 1 || calls[0].SHA1 != sha1HexOf(loaderContent) {
		t.Errorf("加载器依赖库的下载调用不对: %+v", calls)
	}

	// 阶段：原版各阶段 → loader → done，且事件里的 version 是实例 id。
	stages := rec.stages()
	if stages[len(stages)-1] != StageDone {
		t.Errorf("最后一个阶段 = %q，期望 done", stages[len(stages)-1])
	}
	if stages[len(stages)-2] != StageLoader {
		t.Errorf("done 之前应是 loader 阶段，实际 %v", stages)
	}
	for _, e := range rec.all() {
		if e.Version != instanceID {
			t.Errorf("事件里的 version = %q，期望实例 id %q", e.Version, instanceID)
		}
	}
}

func TestInstallGameCustomInstanceName(t *testing.T) {
	f := minimalFixture(t)
	loaderURL := "https://maven.fabricmc.net/net/fabricmc/fabric-loader/0.15.11/fabric-loader-0.15.11.jar"
	f.fetcher.set(loaderURL, loaderContent)
	profile := fakeProfile(t, []modloader.ProfileLibrary{
		{Name: "net.fabricmc:fabric-loader:0.15.11", URL: "https://maven.fabricmc.net/", SHA1: sha1HexOf(loaderContent)},
	})

	ins := f.newInstaller(Options{Loader: testLoaderClient(t, profile)})
	req := InstallGameRequest{
		Version:       testVersionID,
		Loader:        modloader.KindFabric,
		LoaderVersion: "0.15.11",
		InstanceName:  " 我的生存 ",
	}
	if err := ins.InstallGame(context.Background(), req, nil); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.gameDir, "versions", "我的生存", "我的生存.json")); err != nil {
		t.Errorf("自定义实例名的版本描述文件不存在: %v", err)
	}
}

func TestInstallGameFabricFailureCleansUp(t *testing.T) {
	f := minimalFixture(t)
	loaderURL := "https://maven.fabricmc.net/net/fabricmc/fabric-loader/0.15.11/fabric-loader-0.15.11.jar"
	f.fetcher.set(loaderURL, loaderContent)
	f.fetcher.failPrefix(loaderURL)
	profile := fakeProfile(t, []modloader.ProfileLibrary{
		{Name: "net.fabricmc:fabric-loader:0.15.11", URL: "https://maven.fabricmc.net/", SHA1: sha1HexOf(loaderContent)},
	})

	ins := f.newInstaller(Options{Loader: testLoaderClient(t, profile)})
	req := InstallGameRequest{Version: testVersionID, Loader: modloader.KindFabric, LoaderVersion: "0.15.11"}
	err := ins.InstallGame(context.Background(), req, nil)
	if err == nil {
		t.Fatalf("依赖库下载失败时应报错")
	}
	if !strings.Contains(err.Error(), "Fabric") {
		t.Errorf("错误信息应带加载器名称: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(f.gameDir, "versions", testVersionID+"-fabric")); statErr == nil {
		t.Errorf("失败后不该留下半成品实例目录")
	}
	// 基础版本仍然完好。
	if _, statErr := os.Stat(filepath.Join(f.gameDir, "versions", testVersionID, testVersionID+".json")); statErr != nil {
		t.Errorf("基础版本不该被清理: %v", statErr)
	}
}

func TestCheckInstallGameValidation(t *testing.T) {
	f := minimalFixture(t)
	ins := f.newInstaller(Options{})

	cases := []struct {
		name    string
		req     InstallGameRequest
		wantErr string
		wantID  string
	}{
		{"原版", InstallGameRequest{Version: "1.20.1"}, "", "1.20.1"},
		{"默认实例名", InstallGameRequest{Version: "1.20.1", Loader: "fabric", LoaderVersion: "0.15.11"}, "", "1.20.1-fabric"},
		{"自定义实例名", InstallGameRequest{Version: "1.20.1", Loader: "fabric", LoaderVersion: "0.15.11", InstanceName: "生存"}, "", "生存"},
		{"缺版本", InstallGameRequest{Version: "  "}, "未指定要安装的游戏版本", ""},
		{"非法版本", InstallGameRequest{Version: "1.20/1"}, "含非法字符", ""},
		{"非法实例名", InstallGameRequest{Version: "1.20.1", Loader: "fabric", LoaderVersion: "0.15.11", InstanceName: "a/b"}, "含非法字符", ""},
		{"实例名与版本相同", InstallGameRequest{Version: "1.20.1", Loader: "fabric", LoaderVersion: "0.15.11", InstanceName: "1.20.1"}, "不能与基础版本相同", ""},
		{"缺加载器版本", InstallGameRequest{Version: "1.20.1", Loader: "fabric"}, "未指定加载器版本", ""},
		{"不支持的加载器", InstallGameRequest{Version: "1.20.1", Loader: "optifine", LoaderVersion: "1"}, "不支持的加载器", ""},
	}
	for _, c := range cases {
		id, err := ins.CheckInstallGame(c.req)
		if c.wantErr == "" {
			if err != nil {
				t.Errorf("%s: 不该报错: %v", c.name, err)
				continue
			}
			if id != c.wantID {
				t.Errorf("%s: 实例 id = %q，期望 %q", c.name, id, c.wantID)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: 应报错（%s）", c.name, c.wantErr)
			continue
		}
		if !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: 错误信息 = %q，期望包含 %q", c.name, err.Error(), c.wantErr)
		}
	}

	// 实例目录已存在时拒绝安装。
	if err := os.MkdirAll(filepath.Join(f.gameDir, "versions", "1.20.1-fabric"), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	if _, err := ins.CheckInstallGame(InstallGameRequest{Version: "1.20.1", Loader: "fabric", LoaderVersion: "0.15.11"}); err == nil {
		t.Errorf("实例已存在时应报错")
	} else if !strings.Contains(err.Error(), "实例 1.20.1-fabric 已存在") {
		t.Errorf("错误信息 = %q", err.Error())
	}
}

// forgeInstallerRunner 返回一个假的安装器运行函数：按 generatedID 写出安装器产物。
func forgeInstallerRunner(t *testing.T, generatedID string, createJar bool) InstallerRunner {
	t.Helper()
	return func(ctx context.Context, javaPath, installerJar, gameDir string) (string, error) {
		if javaPath == "" || installerJar == "" {
			return "", fmt.Errorf("参数不完整")
		}
		if _, err := os.Stat(installerJar); err != nil {
			return "", fmt.Errorf("安装器 jar 不存在: %w", err)
		}
		dir := filepath.Join(gameDir, "versions", generatedID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		doc := map[string]any{
			"id":           generatedID,
			"inheritsFrom": testVersionID,
			"mainClass":    "cpw.mods.bootstraplauncher.BootstrapLauncher",
			"libraries": []any{
				map[string]any{"name": "net.minecraftforge:forge:" + testVersionID + "-47.4.32:universal"},
			},
		}
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, generatedID+".json"), data, 0o644); err != nil {
			return "", err
		}
		if createJar {
			if err := os.WriteFile(filepath.Join(dir, generatedID+".jar"), []byte("forge-jar"), 0o644); err != nil {
				return "", err
			}
		}
		return "Successfully installed client profile", nil
	}
}

func TestInstallGameForge(t *testing.T) {
	f := minimalFixture(t)
	client := testLoaderClient(t, "{}")
	installerURL, err := client.InstallerURL(modloader.KindForge, testVersionID, "47.4.32")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	f.fetcher.set(installerURL, []byte("fake installer jar"))

	generatedID := testVersionID + "-forge-47.4.32"
	var gotJava string
	ins := f.newInstaller(Options{
		Loader: client,
		JavaFor: func(required int) (string, error) {
			if required != 17 {
				t.Errorf("1.20.1 应要求 Java 17，实际 %d", required)
			}
			return `C:\jdk17\bin\java.exe`, nil
		},
		RunInstaller: func(ctx context.Context, javaPath, installerJar, gameDir string) (string, error) {
			gotJava = javaPath
			return forgeInstallerRunner(t, generatedID, true)(ctx, javaPath, installerJar, gameDir)
		},
	})

	rec := &progressRecorder{}
	req := InstallGameRequest{
		Version:       testVersionID,
		Loader:        modloader.KindForge,
		LoaderVersion: "47.4.32",
		InstanceName:  "我的Forge",
	}
	if err := ins.InstallGame(context.Background(), req, rec.add); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}
	if gotJava != `C:\jdk17\bin\java.exe` {
		t.Errorf("传给安装器的 Java = %q", gotJava)
	}

	// 生成的版本目录被改名为实例目录，id 与 jar 同步更新。
	if _, err := os.Stat(filepath.Join(f.gameDir, "versions", generatedID)); err == nil {
		t.Errorf("安装器生成的版本目录应已改名")
	}
	jsonPath := filepath.Join(f.gameDir, "versions", "我的Forge", "我的Forge.json")
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("实例版本描述文件不存在: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("实例版本描述文件不是合法 JSON: %v", err)
	}
	if doc["id"] != "我的Forge" {
		t.Errorf("id = %v，期望 我的Forge", doc["id"])
	}
	if doc["inheritsFrom"] != testVersionID {
		t.Errorf("inheritsFrom = %v", doc["inheritsFrom"])
	}
	if _, err := os.Stat(filepath.Join(f.gameDir, "versions", "我的Forge", "我的Forge.jar")); err != nil {
		t.Errorf("实例 jar 应改名: %v", err)
	}

	// 游戏目录里应有 launcher_profiles.json（Forge 安装器的前提）。
	if _, err := os.Stat(filepath.Join(f.gameDir, "launcher_profiles.json")); err != nil {
		t.Errorf("应创建 launcher_profiles.json: %v", err)
	}

	// 事件：loader 阶段在 done 之前，version 是实例 id。
	stages := rec.stages()
	if stages[len(stages)-2] != StageLoader || stages[len(stages)-1] != StageDone {
		t.Errorf("阶段顺序不对: %v", stages)
	}
	for _, e := range rec.all() {
		if e.Version != "我的Forge" {
			t.Errorf("事件里的 version = %q，期望 我的Forge", e.Version)
		}
	}
}

// TestInstallGameForgeSameInstanceName 断言实例名与安装器生成的版本 id 相同时不再改名。
func TestInstallGameForgeSameInstanceName(t *testing.T) {
	f := minimalFixture(t)
	client := testLoaderClient(t, "{}")
	installerURL, _ := client.InstallerURL(modloader.KindForge, testVersionID, "47.4.32")
	f.fetcher.set(installerURL, []byte("fake installer jar"))

	generatedID := testVersionID + "-forge-47.4.32"
	ins := f.newInstaller(Options{
		Loader:       client,
		JavaFor:      func(int) (string, error) { return `C:\jdk17\bin\java.exe`, nil },
		RunInstaller: forgeInstallerRunner(t, generatedID, false),
	})
	req := InstallGameRequest{
		Version:       testVersionID,
		Loader:        modloader.KindForge,
		LoaderVersion: "47.4.32",
		InstanceName:  generatedID,
	}
	if err := ins.InstallGame(context.Background(), req, nil); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.gameDir, "versions", generatedID, generatedID+".json")); err != nil {
		t.Errorf("版本描述文件应留在原地: %v", err)
	}
}

// TestInstallGameForgeInstallerFailure 断言安装器失败时报错带输出、并清理半成品。
func TestInstallGameForgeInstallerFailure(t *testing.T) {
	f := minimalFixture(t)
	client := testLoaderClient(t, "{}")
	installerURL, _ := client.InstallerURL(modloader.KindForge, testVersionID, "47.4.32")
	f.fetcher.set(installerURL, []byte("fake installer jar"))

	generatedID := testVersionID + "-forge-47.4.32"
	ins := f.newInstaller(Options{
		Loader:  client,
		JavaFor: func(int) (string, error) { return `C:\jdk17\bin\java.exe`, nil },
		RunInstaller: func(ctx context.Context, javaPath, installerJar, gameDir string) (string, error) {
			// 先写出一半产物，再失败。
			dir := filepath.Join(gameDir, "versions", generatedID)
			_ = os.MkdirAll(dir, 0o755)
			_ = os.WriteFile(filepath.Join(dir, generatedID+".json"), []byte("{}"), 0o644)
			return "There is no launcher profile", fmt.Errorf("exit status 1")
		},
	})
	req := InstallGameRequest{
		Version:       testVersionID,
		Loader:        modloader.KindForge,
		LoaderVersion: "47.4.32",
		InstanceName:  "我的Forge",
	}
	err := ins.InstallGame(context.Background(), req, nil)
	if err == nil {
		t.Fatalf("安装器失败时应报错")
	}
	if !strings.Contains(err.Error(), "There is no launcher profile") {
		t.Errorf("错误信息应带安装器输出: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(f.gameDir, "versions", generatedID)); statErr == nil {
		t.Errorf("安装器失败后应清理生成的版本目录")
	}
	if _, statErr := os.Stat(filepath.Join(f.gameDir, "versions", "我的Forge")); statErr == nil {
		t.Errorf("安装器失败后不该留下实例目录")
	}
}

// TestInstallGameForgeNoGeneratedVersion 断言安装器什么都没生成时报错。
func TestInstallGameForgeNoGeneratedVersion(t *testing.T) {
	f := minimalFixture(t)
	client := testLoaderClient(t, "{}")
	installerURL, _ := client.InstallerURL(modloader.KindForge, testVersionID, "47.4.32")
	f.fetcher.set(installerURL, []byte("fake installer jar"))

	ins := f.newInstaller(Options{
		Loader:  client,
		JavaFor: func(int) (string, error) { return `C:\jdk17\bin\java.exe`, nil },
		RunInstaller: func(ctx context.Context, javaPath, installerJar, gameDir string) (string, error) {
			return "", nil
		},
	})
	req := InstallGameRequest{
		Version:       testVersionID,
		Loader:        modloader.KindForge,
		LoaderVersion: "47.4.32",
	}
	err := ins.InstallGame(context.Background(), req, nil)
	if err == nil || !strings.Contains(err.Error(), "未能识别安装器生成的版本目录") {
		t.Fatalf("应报错「未能识别安装器生成的版本目录」: %v", err)
	}
}

// TestInstallGameNeoForgeURL 断言 1.20.1 的 NeoForge 用旧仓库的安装器地址，
// 并把安装器生成的版本目录改名为默认实例名。
func TestInstallGameNeoForgeURL(t *testing.T) {
	f := minimalFixture(t)
	client := testLoaderClient(t, "{}")
	installerURL, err := client.InstallerURL(modloader.KindNeoForge, testVersionID, "47.1.106")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	if !strings.HasSuffix(installerURL, "/neoforge-legacy/1.20.1-47.1.106/forge-1.20.1-47.1.106-installer.jar") {
		t.Errorf("1.20.1 的 NeoForge 安装器地址 = %q", installerURL)
	}
	f.fetcher.set(installerURL, []byte("fake installer jar"))

	generatedID := "1.20.1-forge-47.1.106"
	ins := f.newInstaller(Options{
		Loader:       client,
		JavaFor:      func(int) (string, error) { return `C:\jdk17\bin\java.exe`, nil },
		RunInstaller: forgeInstallerRunner(t, generatedID, false),
	})
	req := InstallGameRequest{
		Version:       testVersionID,
		Loader:        modloader.KindNeoForge,
		LoaderVersion: "47.1.106",
	}
	if err := ins.InstallGame(context.Background(), req, nil); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}
	instanceID := testVersionID + "-neoforge"
	if _, err := os.Stat(filepath.Join(f.gameDir, "versions", instanceID, instanceID+".json")); err != nil {
		t.Errorf("实例版本描述文件不存在: %v", err)
	}
	if calls := f.fetcher.callsFor(installerURL); len(calls) != 1 {
		t.Errorf("应下载一次安装器，实际 %d 次", len(calls))
	}
}

// TestInstallerURLNewScheme 断言 1.20.4 的 NeoForge 用新仓库的安装器地址。
func TestInstallerURLNewScheme(t *testing.T) {
	client := testLoaderClient(t, "{}")
	installerURL, err := client.InstallerURL(modloader.KindNeoForge, "1.20.4", "20.4.237")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	if !strings.HasSuffix(installerURL, "/neoforge/20.4.237/neoforge-20.4.237-installer.jar") {
		t.Errorf("1.20.4 的 NeoForge 安装器地址 = %q", installerURL)
	}
}

// TestInstallGameJavaSelection 断言没有注入 JavaFor 时按设置里指定的 Java 选择，
// 主版本不符时报错。
func TestInstallGameJavaSelection(t *testing.T) {
	f := minimalFixture(t)
	client := testLoaderClient(t, "{}")
	installerURL, _ := client.InstallerURL(modloader.KindForge, testVersionID, "47.4.32")
	f.fetcher.set(installerURL, []byte("fake installer jar"))

	// 用一个真实存在但不是 Java 的文件模拟设置里指定的 Java。
	notJava := filepath.Join(t.TempDir(), "not-java.exe")
	if err := os.WriteFile(notJava, []byte("not java"), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	ins := f.newInstaller(Options{Loader: client, JavaPath: notJava})
	req := InstallGameRequest{Version: testVersionID, Loader: modloader.KindForge, LoaderVersion: "47.4.32"}
	err := ins.InstallGame(context.Background(), req, nil)
	if err == nil {
		t.Fatalf("指定的 Java 不可用时应报错")
	}
	if !strings.Contains(err.Error(), "Java") {
		t.Errorf("错误信息应说明 Java 问题: %v", err)
	}
}

// TestLastLines 断言安装器输出的截取只留最后几行非空行。
func TestLastLines(t *testing.T) {
	text := "line1\r\n\r\nline2\nline3\nline4\nline5\nline6\n"
	got := lastLines(text, 3)
	want := "line4 / line5 / line6"
	if got != want {
		t.Errorf("lastLines = %q，期望 %q", got, want)
	}
	if lastLines("", 3) != "" {
		t.Errorf("空文本应返回空串")
	}
}

// TestTailBufferKeepsLastBytes 断言输出缓冲只保留最后 limit 字节。
func TestTailBufferKeepsLastBytes(t *testing.T) {
	buf := &tailBuffer{limit: 8}
	if _, err := buf.Write([]byte("12345")); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if _, err := buf.Write([]byte("67890")); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if got := buf.String(); got != "34567890" {
		t.Errorf("缓冲内容 = %q，期望 34567890", got)
	}
}

// TestLoaderLibraryPlanLegacyNatives 断言旧式 natives 映射的库只下载主机平台分类器包。
func TestLoaderLibraryPlanLegacyNatives(t *testing.T) {
	ins := &Installer{GameDir: t.TempDir()}
	natives := map[string]string{
		"windows": "natives-windows-${arch}",
		"linux":   "natives-linux",
		"osx":     "natives-osx",
	}
	plan, err := ins.loaderLibraryPlan([]modloader.ProfileLibrary{
		{Name: "org.lwjgl.lwjgl:lwjgl-platform:2.9.4+legacyfabric.18", URL: "https://maven.legacyfabric.net/", Natives: natives},
		{Name: "org.lwjgl.lwjgl:lwjgl:2.9.4+legacyfabric.18", URL: "https://maven.legacyfabric.net/"},
	})
	if err != nil {
		t.Fatalf("loaderLibraryPlan 失败: %v", err)
	}
	if len(plan) != 2 {
		t.Fatalf("应生成 2 条下载，实际 %d", len(plan))
	}
	wantCls := nativeClassifierForHost(natives)
	if wantCls == "" {
		t.Fatalf("当前平台没有匹配的分类器")
	}
	found := false
	for _, item := range plan {
		if item.lib.Name != "org.lwjgl.lwjgl:lwjgl-platform:2.9.4+legacyfabric.18" {
			continue
		}
		found = true
		if !strings.HasSuffix(item.url, "lwjgl-platform-2.9.4+legacyfabric.18-"+wantCls+".jar") {
			t.Fatalf("应下载分类器包，实际地址: %s", item.url)
		}
		if !strings.HasSuffix(filepath.ToSlash(item.dest), "lwjgl-platform-2.9.4+legacyfabric.18-"+wantCls+".jar") {
			t.Fatalf("落盘路径应带分类器，实际: %s", item.dest)
		}
	}
	if !found {
		t.Fatal("缺少 lwjgl-platform 下载项")
	}
}

// TestNativeClassifierForHost 断言 ${arch} 按主机位数展开。
func TestNativeClassifierForHost(t *testing.T) {
	natives := map[string]string{"windows": "natives-windows-${arch}", "linux": "natives-linux-${arch}", "osx": "natives-osx"}
	got := nativeClassifierForHost(natives)
	if got == "" || !strings.HasPrefix(got, "natives-") {
		t.Fatalf("分类器不合法: %q", got)
	}
	// osx 的描述符没有 ${arch} 占位符；windows / linux 才展开为 -64。
	if hostOS() == osOSX {
		if got != "natives-osx" {
			t.Fatalf("macOS 分类器 = %q，期望 natives-osx", got)
		}
	} else if !strings.HasSuffix(got, "-64") {
		t.Fatalf("64 位主机应展开为 64，实际: %q", got)
	}
	if nativeClassifierForHost(nil) != "" {
		t.Fatal("空映射应返回空分类器")
	}
}

// forgeLegacyInstallerZip 构造一份旧格式 Forge 安装器（install_profile.json + 通用包）。
func forgeLegacyInstallerZip(t *testing.T, mc, forgeVersion string, extraLibs []map[string]any) []byte {
	t.Helper()
	installPath := "net.minecraftforge:forge:" + mc + "-" + forgeVersion
	libs := []map[string]any{{"name": installPath, "url": "https://maven.minecraftforge.net/"}}
	libs = append(libs, extraLibs...)
	versionInfo, err := json.Marshal(map[string]any{
		"id":                 mc + "-Forge" + forgeVersion,
		"inheritsFrom":       mc,
		"mainClass":          "net.minecraft.launchwrapper.Launch",
		"minecraftArguments": "--username ${auth_player_name} --tweakClass cpw.mods.fml.common.launcher.FMLTweaker",
		"libraries":          libs,
	})
	if err != nil {
		t.Fatalf("序列化 versionInfo 失败: %v", err)
	}
	profile, err := json.Marshal(map[string]any{
		"install": map[string]any{
			"path":      installPath,
			"filePath":  "forge-universal.jar",
			"minecraft": mc,
		},
		"versionInfo": json.RawMessage(versionInfo),
	})
	if err != nil {
		t.Fatalf("序列化 install_profile 失败: %v", err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string][]byte{
		"install_profile.json": profile,
		"forge-universal.jar":  []byte("universal-bytes"),
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("写 zip 失败: %v", err)
		}
		_, _ = w.Write(body)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	return buf.Bytes()
}

// TestInstallGameForgeLegacyInstaller 断言旧格式 Forge 安装器不执行 Java，
// 而是直接解出通用包、写版本描述并下载 versionInfo 里的依赖库。
func TestInstallGameForgeLegacyInstaller(t *testing.T) {
	f := minimalFixture(t)
	client := testLoaderClient(t, "{}")
	installerURL, err := client.InstallerURL(modloader.KindForge, testVersionID, "10.13.4.1614")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	extraURL := forgeLibBase + "org/example/demo/1.0/demo-1.0.jar"
	f.fetcher.set(extraURL, []byte("extra-lib"))
	zipData := forgeLegacyInstallerZip(t, testVersionID, "10.13.4.1614", []map[string]any{
		{"name": "org.example:demo:1.0", "url": forgeLibBase},
	})
	f.fetcher.set(installerURL, zipData)

	ins := f.newInstaller(Options{
		Loader:  client,
		JavaFor: func(int) (string, error) { t.Fatal("旧格式安装器不应选择 Java"); return "", nil },
		RunInstaller: func(context.Context, string, string, string) (string, error) {
			t.Fatal("旧格式安装器不应执行 Java 安装器")
			return "", nil
		},
	})
	rec := &progressRecorder{}
	req := InstallGameRequest{
		Version:       testVersionID,
		Loader:        modloader.KindForge,
		LoaderVersion: "10.13.4.1614",
		InstanceName:  "旧版Forge",
	}
	if err := ins.InstallGame(context.Background(), req, rec.add); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}

	instanceJSON, err := os.ReadFile(filepath.Join(f.gameDir, "versions", "旧版Forge", "旧版Forge.json"))
	if err != nil {
		t.Fatalf("读取实例版本描述失败: %v", err)
	}
	var parsed struct {
		ID           string            `json:"id"`
		InheritsFrom string            `json:"inheritsFrom"`
		MainClass    string            `json:"mainClass"`
		Libraries    []json.RawMessage `json:"libraries"`
	}
	if err := json.Unmarshal(instanceJSON, &parsed); err != nil {
		t.Fatalf("解析实例版本描述失败: %v", err)
	}
	if parsed.ID != "旧版Forge" || parsed.InheritsFrom != testVersionID {
		t.Fatalf("实例版本描述 id/inheritsFrom 不对: %+v", parsed)
	}
	if parsed.MainClass != "net.minecraft.launchwrapper.Launch" {
		t.Fatalf("mainClass 不对: %q", parsed.MainClass)
	}
	universal, err := os.ReadFile(filepath.Join(f.gameDir, "libraries", "net", "minecraftforge", "forge", testVersionID+"-10.13.4.1614", "forge-"+testVersionID+"-10.13.4.1614.jar"))
	if err != nil || string(universal) != "universal-bytes" {
		t.Fatalf("通用包未正确落盘: %v", err)
	}
	extra, err := os.ReadFile(filepath.Join(f.gameDir, "libraries", "org", "example", "demo", "1.0", "demo-1.0.jar"))
	if err != nil || string(extra) != "extra-lib" {
		t.Fatalf("附加依赖库未正确落盘: %v", err)
	}
}

// forgeLibBase 是旧版 Forge versionInfo 的仓库基址（测试里用假地址）。
const forgeLibBase = "https://libs.example/"

// TestReadForgeLegacyProfileRejectsNewFormat 断言带 spec 的新版安装器不走旧格式路径。
func TestReadForgeLegacyProfileRejectsNewFormat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "new-installer.jar")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("install_profile.json")
	_, _ = w.Write([]byte(`{"spec":1,"versionInfo":{"id":"x"},"install":{"path":"a","filePath":"b"}}`))
	_ = zw.Close()
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("写安装器失败: %v", err)
	}
	if _, ok, err := readForgeLegacyProfile(p); err != nil || ok {
		t.Fatalf("新版安装器不应识别为旧格式: ok=%v err=%v", ok, err)
	}
}
