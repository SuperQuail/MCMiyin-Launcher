package install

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
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/modloader"
)

// optiFineListJSON 是假 BMCLAPI 返回的 1.20.1 OptiFine 列表。
const optiFineListJSON = `[
  {"mcversion":"1.20.1","patch":"I5","type":"HD_U","forge":"Forge 47.0.35"},
  {"mcversion":"1.20.1","patch":"I6","type":"HD_U","forge":"Forge 47.2.18"},
  {"mcversion":"1.20.1","patch":"C5","type":"HD_U","forge":"Forge N/A"}
]`

// optiFineLoaderClient 构造指向假服务的加载器客户端：提供 Fabric profile 与
// OptiFine 版本列表（安装器 jar 走下载器，由 setOptiFineInstaller 登记）。
func optiFineLoaderClient(t *testing.T, profile string) *modloader.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/profile/json"):
			_, _ = w.Write([]byte(profile))
		case strings.HasPrefix(r.URL.Path, "/optifine/") && strings.Count(r.URL.Path, "/") == 2:
			_, _ = w.Write([]byte(optiFineListJSON))
		default:
			http.NotFound(w, r)
		}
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
		OptiFineBMCL:           server.URL,
	}
	return client
}

// setOptiFineInstaller 把 OptiFine 安装器 jar 登记到假下载器（安装器走下载器下载）。
func setOptiFineInstaller(t *testing.T, f *fixture, client *modloader.Client, version string, body []byte) {
	t.Helper()
	url, err := client.OptiFineInstallerURL(testVersionID, version)
	if err != nil {
		t.Fatalf("OptiFineInstallerURL 失败: %v", err)
	}
	f.fetcher.set(url, body)
}

// oldOptiFineInstaller 造一个旧版 OptiFine 安装器（带 optifine/Patcher.class 与
// launchwrapper-of-2.2.jar）。
func oldOptiFineInstaller(t *testing.T) []byte {
	t.Helper()
	return buildZip(t, []zipEntry{
		{"optifine/Patcher.class", "patcher"},
		{"launchwrapper-of.txt", "2.2\n"},
		{"launchwrapper-of-2.2.jar", "launchwrapper-of-2.2-bytes"},
		{"Config.class", "config"},
	})
}

// newOptiFineInstaller 造一个新版 OptiFine 安装器（没有 Patcher，自带 launchwrapper-2.0
// 与 META-INF/mods.toml）。
func newOptiFineInstaller(t *testing.T) []byte {
	t.Helper()
	return buildZip(t, []zipEntry{
		{"META-INF/mods.toml", "modLoader = \"javafml\""},
		{"launchwrapper-2.0.jar", "launchwrapper-2.0-bytes"},
		{"optifine/OptiFineTweaker.class", "tweaker"},
		{"srg/net/optifine/Config.class", "config"},
	})
}

// bareOptiFineInstaller 造一个既没有 Patcher 也没有 launchwrapper 的安装器。
func bareOptiFineInstaller(t *testing.T) []byte {
	t.Helper()
	return buildZip(t, []zipEntry{
		{"META-INF/MANIFEST.MF", "Manifest-Version: 1.0"},
		{"optifine/OptiFineTweaker.class", "tweaker"},
	})
}

// readZipNames 返回 zip 里的条目名。
func readZipNames(t *testing.T, path string) []string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("打开 zip %s 失败: %v", path, err)
	}
	defer zr.Close()
	names := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	return names
}

// readInstanceJSON 读实例的版本描述文件并解析成 map。
func readInstanceJSON(t *testing.T, gameDir, instanceID string) map[string]any {
	t.Helper()
	path := filepath.Join(gameDir, "versions", instanceID, instanceID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取实例版本描述文件失败: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("实例版本描述文件不是合法 JSON: %v", err)
	}
	return doc
}

// libraryNames 取出版本描述文件里 libraries 的 name 列表。
func libraryNames(t *testing.T, doc map[string]any) []string {
	t.Helper()
	raw, _ := doc["libraries"].([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		lib, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := lib["name"].(string); ok {
			out = append(out, name)
		}
	}
	return out
}

// gameArguments 取出版本描述文件里 arguments.game 的字符串参数。
func gameArguments(t *testing.T, doc map[string]any) []string {
	t.Helper()
	args, _ := doc["arguments"].(map[string]any)
	if args == nil {
		return nil
	}
	game, _ := args["game"].([]any)
	out := make([]string, 0, len(game))
	for _, item := range game {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// countArg 统计参数里某个取值出现的次数。
func countArg(args []string, want string) int {
	n := 0
	for _, a := range args {
		if a == want {
			n++
		}
	}
	return n
}

// hasLibrary 判断库列表里是否有某个坐标。
func hasLibrary(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

// TestCheckInstallGameOptiFine 断言 OptiFine 的组合校验与默认实例名。
func TestCheckInstallGameOptiFine(t *testing.T) {
	f := minimalFixture(t)
	client := optiFineLoaderClient(t, "{}")
	ins := f.newInstaller(Options{Loader: client})

	cases := []struct {
		name    string
		req     InstallGameRequest
		wantErr string
		wantID  string
	}{
		{
			name:   "原版加 OptiFine",
			req:    InstallGameRequest{Version: "1.20.1", OptifineVersion: "HD_U_I6"},
			wantID: "1.20.1-optifine",
		},
		{
			name:   "Forge 加 OptiFine",
			req:    InstallGameRequest{Version: "1.20.1", Loader: "forge", LoaderVersion: "47.4.32", OptifineVersion: "HD_U_I6"},
			wantID: "1.20.1-forge-optifine",
		},
		{
			name:   "NeoForge 加 OptiFine",
			req:    InstallGameRequest{Version: "1.20.1", Loader: "neoforge", LoaderVersion: "47.1.106", OptifineVersion: "HD_U_I6"},
			wantID: "1.20.1-neoforge-optifine",
		},
		{
			name:   "自定义实例名",
			req:    InstallGameRequest{Version: "1.20.1", OptifineVersion: "HD_U_I6", InstanceName: "光影"},
			wantID: "光影",
		},
		{
			name:    "OptiFine 作为主加载器",
			req:     InstallGameRequest{Version: "1.20.1", Loader: "optifine", LoaderVersion: "HD_U_I6"},
			wantErr: "optifine_version",
		},
		{
			name:    "Fabric 加 OptiFine",
			req:     InstallGameRequest{Version: "1.20.1", Loader: "fabric", LoaderVersion: "0.15.11", OptifineVersion: "HD_U_I6"},
			wantErr: "OptiFine 只能与原版、Forge 或 NeoForge 组合安装",
		},
		{
			name:    "Quilt 加 OptiFine",
			req:     InstallGameRequest{Version: "1.20.1", Loader: "quilt", LoaderVersion: "0.20.0", OptifineVersion: "HD_U_I6"},
			wantErr: "OptiFine 只能与原版、Forge 或 NeoForge 组合安装",
		},
		{
			name:    "LegacyFabric 加 OptiFine",
			req:     InstallGameRequest{Version: "1.20.1", Loader: "legacyfabric", LoaderVersion: "0.15.11", OptifineVersion: "HD_U_I6"},
			wantErr: "OptiFine 只能与原版、Forge 或 NeoForge 组合安装",
		},
		{
			name:    "不存在的 OptiFine 版本",
			req:     InstallGameRequest{Version: "1.20.1", OptifineVersion: "HD_U_Z9"},
			wantErr: "没有可用的 OptiFine 版本",
		},
		{
			name:    "标注不支持 Forge 的 OptiFine 版本",
			req:     InstallGameRequest{Version: "1.20.1", Loader: "forge", LoaderVersion: "47.4.32", OptifineVersion: "HD_U_C5"},
			wantErr: "不支持与 Forge 组合安装",
		},
		{
			name:    "OptiFine 实例名与基础版本相同",
			req:     InstallGameRequest{Version: "1.20.1", OptifineVersion: "HD_U_I6", InstanceName: "1.20.1"},
			wantErr: "不能与基础版本相同",
		},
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
	if err := os.MkdirAll(filepath.Join(f.gameDir, "versions", "1.20.1-optifine"), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	if _, err := ins.CheckInstallGame(InstallGameRequest{Version: "1.20.1", OptifineVersion: "HD_U_I6"}); err == nil ||
		!strings.Contains(err.Error(), "实例 1.20.1-optifine 已存在") {
		t.Errorf("实例已存在时应报错，实际: %v", err)
	}
}

// TestInstallGameOptiFineOldInstaller 断言旧版安装器走 Patcher：命令参数、库落盘、
// 去掉 mods.toml、launchwrapper-of 复制与实例 JSON 字段。
func TestInstallGameOptiFineOldInstaller(t *testing.T) {
	f := minimalFixture(t)
	client := optiFineLoaderClient(t, "{}")
	setOptiFineInstaller(t, f, client, "HD_U_I6", oldOptiFineInstaller(t))

	var gotJava, gotInstaller, gotBase, gotDest string
	ins := f.newInstaller(Options{
		Loader:  client,
		JavaFor: func(int) (string, error) { return `C:\jre8\bin\java.exe`, nil },
		RunPatcher: func(ctx context.Context, javaPath, installerJar, baseJar, destJar string) (string, error) {
			gotJava, gotInstaller, gotBase, gotDest = javaPath, installerJar, baseJar, destJar
			// 假 Patcher：把打补丁后的客户端写进输出 jar（故意带上 mods.toml 验证会被去掉）。
			patched := buildZip(t, []zipEntry{
				{"META-INF/mods.toml", "should-be-removed"},
				{"optifine/OptiFineClassTransformer.class", "transformer"},
			})
			if err := os.MkdirAll(filepath.Dir(destJar), 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(destJar, patched, 0o644); err != nil {
				return "", err
			}
			return "Patched OK", nil
		},
	})

	rec := &progressRecorder{}
	req := InstallGameRequest{Version: testVersionID, OptifineVersion: "HD_U_I6"}
	if err := ins.InstallGame(context.Background(), req, rec.add); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}

	instanceID := testVersionID + "-optifine"
	maven := testVersionID + "_HD_U_I6"
	libPath := filepath.Join(f.gameDir, "libraries", "optifine", "OptiFine", maven, "OptiFine-"+maven+".jar")

	// Patcher 的参数：Java、安装器、基础版本客户端 jar、目标库路径。
	if gotJava != `C:\jre8\bin\java.exe` {
		t.Errorf("传给 Patcher 的 Java = %q", gotJava)
	}
	if gotBase != filepath.Join(f.gameDir, "versions", testVersionID, testVersionID+".jar") {
		t.Errorf("Patcher 的基础版本 jar = %q", gotBase)
	}
	if gotDest != libPath {
		t.Errorf("Patcher 的输出 jar = %q，期望 %q", gotDest, libPath)
	}
	if gotInstaller == "" {
		t.Errorf("Patcher 的安装器路径为空")
	} else if _, err := os.Stat(gotInstaller); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("临时安装器 jar 应在安装结束后删除: %v", err)
	}

	// 目标库：存在且去掉了 META-INF/mods.toml。
	names := readZipNames(t, libPath)
	if len(names) != 1 || names[0] != "optifine/OptiFineClassTransformer.class" {
		t.Errorf("OptiFine 库条目 = %v", names)
	}

	// launchwrapper-of 从安装器复制到共享 libraries。
	lwPath := filepath.Join(f.gameDir, "libraries", "optifine", "launchwrapper-of", "2.2", "launchwrapper-of-2.2.jar")
	data, err := os.ReadFile(lwPath)
	if err != nil {
		t.Fatalf("launchwrapper-of 库不存在: %v", err)
	}
	if string(data) != "launchwrapper-of-2.2-bytes" {
		t.Errorf("launchwrapper-of 内容 = %q", data)
	}

	// 实例版本描述文件：继承原版，带 OptiFine 库、launchwrapper 库、主类与 tweakClass。
	doc := readInstanceJSON(t, f.gameDir, instanceID)
	if doc["id"] != instanceID {
		t.Errorf("id = %v，期望 %s", doc["id"], instanceID)
	}
	if doc["inheritsFrom"] != testVersionID {
		t.Errorf("inheritsFrom = %v，期望 %s", doc["inheritsFrom"], testVersionID)
	}
	if doc["mainClass"] != launchWrapperMain {
		t.Errorf("mainClass = %v，期望 %s", doc["mainClass"], launchWrapperMain)
	}
	libs := libraryNames(t, doc)
	for _, want := range []string{"optifine:OptiFine:" + maven, "optifine:launchwrapper-of:2.2"} {
		if !hasLibrary(libs, want) {
			t.Errorf("libraries 缺少 %s: %v", want, libs)
		}
	}
	if hasLibrary(libs, launchWrapperLibrary) {
		t.Errorf("自带 launchwrapper-of 时不应再记录 %s", launchWrapperLibrary)
	}
	gameArgs := gameArguments(t, doc)
	if countArg(gameArgs, optiFineTweaker) != 1 || countArg(gameArgs, "--tweakClass") != 1 {
		t.Errorf("arguments.game = %v，期望恰好一条 OptiFine tweakClass", gameArgs)
	}

	// 事件：version 是实例 id，loader 阶段含 OptiFine 消息，最后一条是 done。
	for _, e := range rec.all() {
		if e.Version != instanceID {
			t.Errorf("事件里的 version = %q，期望 %q", e.Version, instanceID)
		}
	}
	loaderMsgs := make([]string, 0, 4)
	for _, e := range rec.ofStage(StageLoader) {
		loaderMsgs = append(loaderMsgs, e.Message)
	}
	joined := strings.Join(loaderMsgs, "|")
	for _, want := range []string{"下载 OptiFine 安装器", "安装 OptiFine", "OptiFine 已安装"} {
		if !strings.Contains(joined, want) {
			t.Errorf("loader 阶段消息里缺少 %q: %s", want, joined)
		}
	}
	stages := rec.stages()
	if stages[len(stages)-1] != StageDone {
		t.Errorf("最后一条事件应是 done，实际: %v", stages)
	}
}

// TestInstallGameOptiFineNewInstaller 断言新版安装器（没有 Patcher）直接复制安装器作为
// OptiFine 库，并复制安装器自带的 launchwrapper-2.0。
func TestInstallGameOptiFineNewInstaller(t *testing.T) {
	f := minimalFixture(t)
	client := optiFineLoaderClient(t, "{}")
	setOptiFineInstaller(t, f, client, "HD_U_I6", newOptiFineInstaller(t))
	ins := f.newInstaller(Options{
		Loader: client,
		// 新版安装器不需要 Patcher；注入一个会失败的 runner 以确认没有被调用。
		RunPatcher: func(context.Context, string, string, string, string) (string, error) {
			return "", errors.New("不应调用 Patcher")
		},
	})

	req := InstallGameRequest{Version: testVersionID, OptifineVersion: "HD_U_I6"}
	if err := ins.InstallGame(context.Background(), req, nil); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}

	instanceID := testVersionID + "-optifine"
	maven := testVersionID + "_HD_U_I6"
	libPath := filepath.Join(f.gameDir, "libraries", "optifine", "OptiFine", maven, "OptiFine-"+maven+".jar")
	names := readZipNames(t, libPath)
	if len(names) == 0 {
		t.Fatalf("OptiFine 库为空")
	}
	for _, name := range names {
		if name == "META-INF/mods.toml" {
			t.Errorf("OptiFine 库里应去掉 META-INF/mods.toml: %v", names)
		}
	}
	if len(names) != 3 {
		t.Errorf("OptiFine 库条目 = %v，期望保留 3 个条目", names)
	}

	lwPath := filepath.Join(f.gameDir, "libraries", "optifine", "launchwrapper", "2.0", "launchwrapper-2.0.jar")
	data, err := os.ReadFile(lwPath)
	if err != nil {
		t.Fatalf("launchwrapper-2.0 库不存在: %v", err)
	}
	if string(data) != "launchwrapper-2.0-bytes" {
		t.Errorf("launchwrapper-2.0 内容 = %q", data)
	}

	doc := readInstanceJSON(t, f.gameDir, instanceID)
	libs := libraryNames(t, doc)
	for _, want := range []string{"optifine:OptiFine:" + maven, "optifine:launchwrapper:2.0"} {
		if !hasLibrary(libs, want) {
			t.Errorf("libraries 缺少 %s: %v", want, libs)
		}
	}
}

// TestInstallGameOptiFineFallbackLaunchWrapper 断言安装器既没有 launchwrapper-2.0 也没有
// launchwrapper-of 时退回 net.minecraft:launchwrapper:1.12 并下载它。
func TestInstallGameOptiFineFallbackLaunchWrapper(t *testing.T) {
	f := minimalFixture(t)
	client := optiFineLoaderClient(t, "{}")
	setOptiFineInstaller(t, f, client, "HD_U_I6", bareOptiFineInstaller(t))
	lwContent := []byte("launchwrapper-1.12-bytes")
	f.fetcher.set(DefaultLibraryBase+launchWrapperPath, lwContent)

	ins := f.newInstaller(Options{Loader: client})
	req := InstallGameRequest{Version: testVersionID, OptifineVersion: "HD_U_I6"}
	if err := ins.InstallGame(context.Background(), req, nil); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}

	dest := filepath.Join(f.gameDir, "libraries", filepath.FromSlash(launchWrapperPath))
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("launchwrapper 1.12 未下载: %v", err)
	}
	if string(data) != string(lwContent) {
		t.Errorf("launchwrapper 1.12 内容 = %q", data)
	}
	if !f.fetcher.requested(DefaultLibraryBase + launchWrapperPath) {
		t.Errorf("应请求官方 Maven 的 launchwrapper 1.12")
	}
	doc := readInstanceJSON(t, f.gameDir, testVersionID+"-optifine")
	if !hasLibrary(libraryNames(t, doc), launchWrapperLibrary) {
		t.Errorf("libraries 缺少 %s: %v", launchWrapperLibrary, libraryNames(t, doc))
	}
}

// TestInstallGameOptiFineFallbackSkipsExisting 断言 launchwrapper 1.12 已存在时不重复下载。
func TestInstallGameOptiFineFallbackSkipsExisting(t *testing.T) {
	f := minimalFixture(t)
	client := optiFineLoaderClient(t, "{}")
	setOptiFineInstaller(t, f, client, "HD_U_I6", bareOptiFineInstaller(t))
	dest := filepath.Join(f.gameDir, "libraries", filepath.FromSlash(launchWrapperPath))
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	if err := os.WriteFile(dest, []byte("existing"), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}

	ins := f.newInstaller(Options{Loader: client})
	if err := ins.InstallGame(context.Background(), InstallGameRequest{Version: testVersionID, OptifineVersion: "HD_U_I6"}, nil); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}
	if f.fetcher.requested(DefaultLibraryBase + launchWrapperPath) {
		t.Errorf("launchwrapper 已存在时不应重新下载")
	}
	data, _ := os.ReadFile(dest)
	if string(data) != "existing" {
		t.Errorf("已有 launchwrapper 被覆盖: %q", data)
	}
}

// TestInstallGameOptiFineInstallerFailureCleansUp 断言 OptiFine 安装失败时清理半成品实例目录。
func TestInstallGameOptiFineInstallerFailureCleansUp(t *testing.T) {
	f := minimalFixture(t)
	client := optiFineLoaderClient(t, "{}")
	setOptiFineInstaller(t, f, client, "HD_U_I6", oldOptiFineInstaller(t))
	ins := f.newInstaller(Options{
		Loader:  client,
		JavaFor: func(int) (string, error) { return `C:\jre8\bin\java.exe`, nil },
		RunPatcher: func(context.Context, string, string, string, string) (string, error) {
			return "Exception in thread main\nPatcher: patch failed", errors.New("exit status 1")
		},
	})

	err := ins.InstallGame(context.Background(), InstallGameRequest{Version: testVersionID, OptifineVersion: "HD_U_I6"}, nil)
	if err == nil {
		t.Fatal("Patcher 失败时应报错")
	}
	if !strings.Contains(err.Error(), "Patcher") || !strings.Contains(err.Error(), "patch failed") {
		t.Errorf("错误信息应包含 Patcher 失败与输出: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(f.gameDir, "versions", testVersionID+"-optifine")); statErr == nil {
		t.Errorf("失败后不应留下实例目录")
	}
	// 基础版本保持完好。
	if _, statErr := os.Stat(filepath.Join(f.gameDir, "versions", testVersionID, testVersionID+".jar")); statErr != nil {
		t.Errorf("基础版本客户端 jar 应保留: %v", statErr)
	}
}

// TestInstallGameOptiFineBrokenInstaller 断言下载到的安装器不是 zip 时报错。
func TestInstallGameOptiFineBrokenInstaller(t *testing.T) {
	f := minimalFixture(t)
	client := optiFineLoaderClient(t, "{}")
	setOptiFineInstaller(t, f, client, "HD_U_I6", []byte("this is not a jar"))
	ins := f.newInstaller(Options{Loader: client})

	err := ins.InstallGame(context.Background(), InstallGameRequest{Version: testVersionID, OptifineVersion: "HD_U_I6"}, nil)
	if err == nil || !strings.Contains(err.Error(), "OptiFine 安装器下载失败") {
		t.Fatalf("安装器损坏时应报错，实际: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(f.gameDir, "versions", testVersionID+"-optifine")); statErr == nil {
		t.Errorf("失败后不应留下实例目录")
	}
}

// TestInstallGameForgeWithOptiFine 断言 Forge + OptiFine：Forge 的版本 JSON 字段全部保留，
// 只补上 OptiFine 的库、主类与 tweakClass。
func TestInstallGameForgeWithOptiFine(t *testing.T) {
	f := minimalFixture(t)
	client := optiFineLoaderClient(t, "{}")
	setOptiFineInstaller(t, f, client, "HD_U_I6", newOptiFineInstaller(t))
	installerURL, err := client.InstallerURL(modloader.KindForge, testVersionID, "47.4.32")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	f.fetcher.set(installerURL, []byte("fake installer jar"))

	generatedID := testVersionID + "-forge-47.4.32"
	runForge := func(ctx context.Context, javaPath, installerJar, gameDir string) (string, error) {
		dir := filepath.Join(gameDir, "versions", generatedID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		doc := map[string]any{
			"id":                 generatedID,
			"inheritsFrom":       testVersionID,
			"mainClass":          "cpw.mods.bootstraplauncher.BootstrapLauncher",
			"minecraftArguments": "--username ${auth_player_name} --tweakClass net.minecraftforge.fml.common.launcher.FMLTweaker",
			"libraries": []any{
				map[string]any{"name": "net.minecraftforge:forge:" + testVersionID + "-47.4.32:universal"},
				map[string]any{"name": "cpw.mods:bootstraplauncher:2.0.2"},
			},
			"arguments": map[string]any{
				"game": []any{"--launchTarget", "forgeclient"},
			},
		}
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, generatedID+".json"), data, 0o644); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, generatedID+".jar"), []byte("forge-jar"), 0o644); err != nil {
			return "", err
		}
		return "Successfully installed client profile", nil
	}

	ins := f.newInstaller(Options{
		Loader:       client,
		JavaFor:      func(int) (string, error) { return `C:\jdk17\bin\java.exe`, nil },
		RunInstaller: runForge,
	})

	req := InstallGameRequest{
		Version:         testVersionID,
		Loader:          modloader.KindForge,
		LoaderVersion:   "47.4.32",
		OptifineVersion: "HD_U_I6",
	}
	if err := ins.InstallGame(context.Background(), req, nil); err != nil {
		t.Fatalf("InstallGame 失败: %v", err)
	}

	instanceID := testVersionID + "-forge-optifine"
	doc := readInstanceJSON(t, f.gameDir, instanceID)
	if doc["id"] != instanceID || doc["inheritsFrom"] != testVersionID {
		t.Errorf("id / inheritsFrom = %v / %v", doc["id"], doc["inheritsFrom"])
	}
	if doc["mainClass"] != launchWrapperMain {
		t.Errorf("mainClass = %v，期望 %s", doc["mainClass"], launchWrapperMain)
	}
	// Forge 的字段保留：minecraftArguments 与原有 arguments.game、库都在。
	if args, _ := doc["minecraftArguments"].(string); !strings.Contains(args, "FMLTweaker") {
		t.Errorf("minecraftArguments 丢失: %v", doc["minecraftArguments"])
	}
	gameArgs := gameArguments(t, doc)
	if countArg(gameArgs, "forgeclient") != 1 {
		t.Errorf("Forge 的 arguments.game 丢失: %v", gameArgs)
	}
	if countArg(gameArgs, optiFineTweaker) != 1 {
		t.Errorf("应恰好追加一条 OptiFine tweakClass: %v", gameArgs)
	}
	libs := libraryNames(t, doc)
	for _, want := range []string{
		"net.minecraftforge:forge:" + testVersionID + "-47.4.32:universal",
		"cpw.mods:bootstraplauncher:2.0.2",
		"optifine:OptiFine:" + testVersionID + "_HD_U_I6",
		"optifine:launchwrapper:2.0",
	} {
		if !hasLibrary(libs, want) {
			t.Errorf("libraries 缺少 %s: %v", want, libs)
		}
	}
	// 安装器生成的版本目录已改名为实例目录。
	if _, err := os.Stat(filepath.Join(f.gameDir, "versions", generatedID)); err == nil {
		t.Errorf("安装器生成的版本目录应已改名")
	}
}

// TestWriteOptiFinePatchDeduplicates 断言继承链里已有 OptiFine tweaker 时不重复追加。
func TestWriteOptiFinePatchDeduplicates(t *testing.T) {
	f := minimalFixture(t)
	ins := f.newInstaller(Options{})

	instanceID := "1.12.2-optifine"
	dir := filepath.Join(f.gameDir, "versions", instanceID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	doc := map[string]any{
		"id":                 instanceID,
		"inheritsFrom":       testVersionID,
		"minecraftArguments": "--username ${auth_player_name} --tweakClass optifine.OptiFineForgeTweaker",
		"libraries":          []any{},
	}
	data, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, instanceID+".json"), data, 0o644); err != nil {
		t.Fatalf("写实例 JSON 失败: %v", err)
	}

	if err := ins.writeOptiFinePatch(instanceID, testVersionID, []string{"optifine:OptiFine:" + testVersionID + "_HD_U_I6"}); err != nil {
		t.Fatalf("writeOptiFinePatch 失败: %v", err)
	}
	got := readInstanceJSON(t, f.gameDir, instanceID)
	if args := gameArguments(t, got); len(args) != 0 {
		t.Errorf("已有 OptiFine tweaker 时不应再追加 arguments.game: %v", args)
	}
	if !hasLibrary(libraryNames(t, got), "optifine:OptiFine:"+testVersionID+"_HD_U_I6") {
		t.Errorf("libraries 应补上 OptiFine 库: %v", libraryNames(t, got))
	}
}

// TestWriteOptiFinePatchKeepsExistingLibraries 断言已有同名库时不重复添加。
func TestWriteOptiFinePatchKeepsExistingLibraries(t *testing.T) {
	f := minimalFixture(t)
	ins := f.newInstaller(Options{})

	instanceID := "1.20.1-optifine"
	dir := filepath.Join(f.gameDir, "versions", instanceID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	lib := "optifine:OptiFine:" + testVersionID + "_HD_U_I6"
	doc := map[string]any{
		"id":           instanceID,
		"inheritsFrom": testVersionID,
		"libraries":    []any{map[string]any{"name": lib}},
	}
	data, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, instanceID+".json"), data, 0o644); err != nil {
		t.Fatalf("写实例 JSON 失败: %v", err)
	}
	if err := ins.writeOptiFinePatch(instanceID, testVersionID, []string{lib}); err != nil {
		t.Fatalf("writeOptiFinePatch 失败: %v", err)
	}
	libs := libraryNames(t, readInstanceJSON(t, f.gameDir, instanceID))
	if len(libs) != 1 {
		t.Errorf("同名库不应重复添加: %v", libs)
	}
}

// TestWriteOptiFinePatchOnPatchesManifest 断言 HMCL 3.17 风格的 patches 实例上打 OptiFine
// 补丁时，先把 patches 重建为标准版本描述再写补丁（根清单只认 patches 里的字段，
// 直接写顶层字段会被忽略），补丁写入后保留原 Forge 的库与主类。
func TestWriteOptiFinePatchOnPatchesManifest(t *testing.T) {
	f := minimalFixture(t)
	ins := f.newInstaller(Options{})

	instanceID := "1.20.1-forge"
	dir := filepath.Join(f.gameDir, "versions", instanceID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	doc := map[string]any{
		"id":   instanceID,
		"root": true,
		"patches": []any{
			map[string]any{
				"id":       "game",
				"version":  testVersionID,
				"priority": 0,
				"libraries": []any{
					map[string]any{"name": "com.example:common:1.0"},
				},
			},
			map[string]any{
				"id":        "forge",
				"version":   "47.2.0",
				"priority":  30000,
				"mainClass": "cpw.mods.bootstraplauncher.BootstrapLauncher",
				"libraries": []any{
					map[string]any{"name": "net.minecraftforge:forge:" + testVersionID + "-47.2.0"},
				},
			},
		},
	}
	data, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, instanceID+".json"), data, 0o644); err != nil {
		t.Fatalf("写实例 JSON 失败: %v", err)
	}

	lib := "optifine:OptiFine:" + testVersionID + "_HD_U_I6"
	if err := ins.writeOptiFinePatch(instanceID, testVersionID, []string{lib}); err != nil {
		t.Fatalf("writeOptiFinePatch 失败: %v", err)
	}
	got := readInstanceJSON(t, f.gameDir, instanceID)
	if _, ok := got["patches"]; ok {
		t.Error("重建后不应保留 patches 数组")
	}
	if got["mainClass"] != launchWrapperMain {
		t.Errorf("mainClass = %v，期望换成 LaunchWrapper", got["mainClass"])
	}
	libs := libraryNames(t, got)
	for _, want := range []string{"net.minecraftforge:forge:" + testVersionID + "-47.2.0", "com.example:common:1.0", lib} {
		if !hasLibrary(libs, want) {
			t.Errorf("libraries 缺少 %s: %v", want, libs)
		}
	}
	if args := gameArguments(t, got); len(args) != 2 || args[0] != "--tweakClass" || args[1] != optiFineTweaker {
		t.Errorf("arguments.game = %v，期望追加 OptiFine 的 tweakClass", args)
	}
}

// TestRemoveZipEntryMissing 断言条目不存在时不改动 zip。
func TestRemoveZipEntryMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jar")
	body := buildZip(t, []zipEntry{{"a.txt", "a"}, {"b.txt", "b"}})
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatalf("写 zip 失败: %v", err)
	}
	if err := removeZipEntry(path, "META-INF/mods.toml"); err != nil {
		t.Fatalf("removeZipEntry 失败: %v", err)
	}
	names := readZipNames(t, path)
	if len(names) != 2 {
		t.Errorf("条目 = %v", names)
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Errorf("不应留下临时文件")
	}
}

// TestCheckOptiFineInstaller 断言安装器校验：空文件与非 zip 都报「下载失败」。
func TestCheckOptiFineInstaller(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.jar")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	if err := checkOptiFineInstaller(empty); err == nil || !strings.Contains(err.Error(), "OptiFine 安装器下载失败") {
		t.Errorf("空文件错误 = %v", err)
	}
	broken := filepath.Join(dir, "broken.jar")
	if err := os.WriteFile(broken, []byte("not a zip"), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	if err := checkOptiFineInstaller(broken); err == nil || !strings.Contains(err.Error(), "OptiFine 安装器下载失败") {
		t.Errorf("非 zip 错误 = %v", err)
	}
	ok := filepath.Join(dir, "ok.jar")
	if err := os.WriteFile(ok, buildZip(t, []zipEntry{{"a", "b"}}), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	if err := checkOptiFineInstaller(ok); err != nil {
		t.Errorf("合法 jar 不该报错: %v", err)
	}
}

// TestIsOptiFineGroup 断言 OptiFine 库组的判定。
func TestIsOptiFineGroup(t *testing.T) {
	cases := map[string]bool{
		"optifine:OptiFine:1.12.2_HD_U_G5": true,
		"optifine:launchwrapper-of:2.2":    true,
		"net.optifine:optifine:1.0":        true,
		"net.minecraft:launchwrapper:1.12": false,
		"net.minecraftforge:forge:1.0":     false,
		"":                                 false,
	}
	for name, want := range cases {
		if got := isOptiFineGroup(name); got != want {
			t.Errorf("isOptiFineGroup(%q) = %v，期望 %v", name, got, want)
		}
	}
}

// TestLibraryPlanSkipsOptiFineGroup 断言补全/安装的库计划跳过没有下载来源的 OptiFine 库。
func TestLibraryPlanSkipsOptiFineGroup(t *testing.T) {
	f := minimalFixture(t)
	ins := f.newInstaller(Options{})

	plan, err := ins.libraryPlan(versionJSON{Libraries: []library{
		{Name: "optifine:OptiFine:" + testVersionID + "_HD_U_I6"},
		{Name: "optifine:launchwrapper-of:2.3"},
		{Name: launchWrapperLibrary},
	}})
	if err != nil {
		t.Fatalf("libraryPlan 失败: %v", err)
	}
	if len(plan) != 1 {
		t.Fatalf("计划 = %+v，期望只保留 net.minecraft:launchwrapper:1.12", plan)
	}
	if plan[0].lib.Name != launchWrapperLibrary {
		t.Errorf("计划里的库 = %q，期望 %q", plan[0].lib.Name, launchWrapperLibrary)
	}
	if !strings.HasPrefix(plan[0].url, DefaultLibraryBase) {
		t.Errorf("launchwrapper 的下载地址 = %q", plan[0].url)
	}
}

// TestGameArgumentsForLegacyMinecraftArguments 断言 legacy 版本的 minecraftArguments
// 里已经有 tweaker 时不重复追加（写补丁的判定依据）。
func TestVersionArgumentStrings(t *testing.T) {
	data := []byte(`{
	  "minecraftArguments": "--username ${auth_player_name} --tweakClass net.minecraftforge.fml.common.launcher.FMLTweaker",
	  "arguments": {"game": ["--tweakClass", "optifine.OptiFineTweaker", {"rules": [{"action":"allow"}], "value": "--extra"}]}
	}`)
	args := versionArgumentStrings(data)
	joined := strings.Join(args, "|")
	for _, want := range []string{"FMLTweaker", "optifine.OptiFineTweaker", "--extra"} {
		if !strings.Contains(joined, want) {
			t.Errorf("参数里缺少 %q: %s", want, joined)
		}
	}
	if fmt.Sprint(countArg(args, "optifine.OptiFineTweaker")) != "1" {
		t.Errorf("OptiFine tweaker 应只出现一次: %v", args)
	}
}

// TestRepairVersionOptiFineInstance 断言 OptiFine 实例的补全：库都在时不下载；缺失的
// OptiFine 库没有下载来源，不会去官方仓库找一个不存在的文件（由启动前的校验报出来）。
func TestRepairVersionOptiFineInstance(t *testing.T) {
	f, inst := repairFixture(t)
	instanceID := testVersionID + "-optifine"
	maven := testVersionID + "_HD_U_I6"
	libRel := "optifine/OptiFine/" + maven + "/OptiFine-" + maven + ".jar"
	lwRel := "optifine/launchwrapper-of/2.3/launchwrapper-of-2.3.jar"

	doc := map[string]any{
		"id":           instanceID,
		"inheritsFrom": testVersionID,
		"mainClass":    launchWrapperMain,
		"libraries": []any{
			map[string]any{"name": "optifine:OptiFine:" + maven},
			map[string]any{"name": "optifine:launchwrapper-of:2.3"},
		},
		"arguments": map[string]any{"game": []any{"--tweakClass", optiFineTweaker}},
	}
	data := mustMarshal(t, doc)
	if err := os.MkdirAll(f.path("versions/"+instanceID), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	if err := os.WriteFile(f.path("versions/"+instanceID+"/"+instanceID+".json"), data, 0o644); err != nil {
		t.Fatalf("写实例 JSON 失败: %v", err)
	}
	for _, rel := range []string{libRel, lwRel} {
		path := f.path("libraries/" + rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("建目录失败: %v", err)
		}
		if err := os.WriteFile(path, []byte("optifine-lib"), 0o644); err != nil {
			t.Fatalf("写库文件失败: %v", err)
		}
	}

	before := f.fetcher.startedCount()
	if err := inst.RepairVersion(context.Background(), instanceID, true, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	if got := f.fetcher.startedCount(); got != before {
		t.Errorf("库都在时不应下载，实际新增 %d 次: %v", got-before, f.fetcher.urls())
	}

	// 删掉 OptiFine 库：不尝试下载，也不报错。
	removeFile(t, f.path("libraries/"+libRel))
	if err := inst.RepairVersion(context.Background(), instanceID, false, nil); err != nil {
		t.Fatalf("缺少 OptiFine 库时补全不该报错: %v", err)
	}
	if got := f.fetcher.startedCount(); got != before {
		t.Errorf("OptiFine 库不应尝试下载，实际新增 %d 次: %v", got-before, f.fetcher.urls())
	}
}
