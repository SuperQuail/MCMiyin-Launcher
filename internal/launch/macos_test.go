package launch

import (
	"runtime"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// dockIconHash 是测试用的 icons/minecraft.icns 对象摘要。
const dockIconHash = "0123456789abcdef0123456789abcdef01234567"

// writeDockIconAsset 在资源索引里写入 icons/minecraft.icns 对象，并生成对应的对象文件。
func writeDockIconAsset(g *fakeGameDir) {
	g.writeFile("assets/indexes/5.json", []byte(`{"objects":{"icons/minecraft.icns":{"hash":"`+dockIconHash+`","size":4},"icons/icon_16x16.png":{"hash":"ffff","size":1}}}`))
	g.writeFile("assets/objects/01/"+dockIconHash, []byte("icns"))
}

// TestPrepareMacOSDockIcon 断言 macOS 下按资源索引里的 icons/minecraft.icns 追加
// -Xdock:icon，并保留 -Xdock:name（对齐 HMCL DefaultLauncher）。
func TestPrepareMacOSDockIcon(t *testing.T) {
	g := newFakeGameDir(t)
	g.writeVersion("1.20.1", modernVersion1201())
	g.writeClientJar("1.20.1")
	writeDockIconAsset(g)
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	// 测试夹具里的 natives-windows 条目没有 rules，任何平台都会被要求存在。
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0",
		"lwjgl.dll":            "fake dll",
	})
	stubJava(t, java.Java{Path: "/Library/Java/bin/java", Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Steve"},
		LauncherVersion: "0.1.0",
		OS:              "osx",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	icon := g.path("assets/objects/01/" + dockIconHash)
	if countArg(plan.Arguments, "-Xdock:icon="+icon) != 1 {
		t.Errorf("缺少 -Xdock:icon=%s: %v", icon, plan.Arguments)
	}
	if countArg(plan.Arguments, "-Xdock:name=Minecraft 1.20.1") != 1 {
		t.Errorf("缺少 -Xdock:name: %v", plan.Arguments)
	}
	for _, w := range plan.Warnings {
		if w == "未找到 Minecraft 图标（icons/minecraft.icns），本次启动不追加 -Xdock:icon 参数" {
			t.Errorf("图标存在时不应给出警告: %v", plan.Warnings)
		}
	}
}

// TestPrepareMacOSDockIconMissing 断言资源索引里没有 dock 图标时不追加参数并记一条提示。
func TestPrepareMacOSDockIconMissing(t *testing.T) {
	g := newFakeGameDir(t)
	g.writeVersion("1.20.1", modernVersion1201())
	g.writeClientJar("1.20.1")
	g.writeAssetIndex("5")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	// 测试夹具里的 natives-windows 条目没有 rules，任何平台都会被要求存在。
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0",
		"lwjgl.dll":            "fake dll",
	})
	stubJava(t, java.Java{Path: "/Library/Java/bin/java", Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Steve"},
		LauncherVersion: "0.1.0",
		OS:              "osx",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	for _, arg := range plan.Arguments {
		if len(arg) >= len("-Xdock:icon=") && arg[:len("-Xdock:icon=")] == "-Xdock:icon=" {
			t.Errorf("没有图标时不应追加 -Xdock:icon: %v", plan.Arguments)
		}
	}
	found := false
	for _, w := range plan.Warnings {
		if w == "未找到 Minecraft 图标（icons/minecraft.icns），本次启动不追加 -Xdock:icon 参数" {
			found = true
		}
	}
	if !found {
		t.Errorf("应记一条未找到图标的提示: %v", plan.Warnings)
	}
}

// TestDockIconPath 断言资源索引解析：缺失索引、缺失对象、对象文件不存在都返回空串。
func TestDockIconPath(t *testing.T) {
	g := newFakeGameDir(t)
	if got := dockIconPath(g.path("assets"), "5"); got != "" {
		t.Errorf("索引不存在时 dockIconPath = %q，期望空", got)
	}
	g.writeAssetIndex("5")
	if got := dockIconPath(g.path("assets"), "5"); got != "" {
		t.Errorf("索引里没有 icons/minecraft.icns 时 dockIconPath = %q，期望空", got)
	}
	writeDockIconAsset(g)
	if got, want := dockIconPath(g.path("assets"), "5"), g.path("assets/objects/01/"+dockIconHash); got != want {
		t.Errorf("dockIconPath = %q，期望 %q", got, want)
	}
	if got := dockIconPath(g.path("assets"), ""); got != "" {
		t.Errorf("没有资源索引 id 时 dockIconPath = %q，期望空", got)
	}
}

// TestNeedsASCIINativesAlias 断言 natives 目录 ASCII 别名的判定条件（对齐 HMCL：
// Linux / macOS + 非 ASCII 路径 + 游戏版本低于 1.19）。
func TestNeedsASCIINativesAlias(t *testing.T) {
	cases := []struct {
		name        string
		osName      string
		nativesDir  string
		gameVersion string
		want        bool
	}{
		{"Linux 旧版非 ASCII", osLinux, "/home/用户/.minecraft/versions/1.12.2/natives", "1.12.2", true},
		{"macOS 旧版非 ASCII", osOSX, "/Users/用户/natives", "1.16.5", true},
		{"Linux 新版非 ASCII", osLinux, "/home/用户/natives", "1.19", false},
		{"Linux 更晚版本非 ASCII", osLinux, "/home/用户/natives", "1.20.1", false},
		{"Linux ASCII 路径", osLinux, "/home/user/natives", "1.12.2", false},
		{"Windows 非 ASCII", osWindows, `C:\用户\natives`, "1.12.2", false},
		{"空路径", osLinux, "", "1.12.2", false},
	}
	for _, c := range cases {
		if got := needsASCIINativesAlias(c.osName, c.nativesDir, c.gameVersion); got != c.want {
			t.Errorf("%s: needsASCIINativesAlias = %v，期望 %v", c.name, got, c.want)
		}
	}
}

// TestIsASCII 断言 ASCII 判定。
func TestIsASCII(t *testing.T) {
	if !isASCII("/home/user/.minecraft") {
		t.Error("纯 ASCII 路径应判定为 ASCII")
	}
	if isASCII("/home/用户/.minecraft") {
		t.Error("含中文的路径不应判定为 ASCII")
	}
}

// TestCreateNativesAliasOnlyForHostPlatform 断言目标平台与本机不同时不创建符号链接
// （避免单测里把 OS 覆盖成 osx / linux 时去动本机文件系统）。
func TestCreateNativesAliasOnlyForHostPlatform(t *testing.T) {
	dir := t.TempDir()
	other := osWindows
	if runtime.GOOS == "windows" {
		other = osOSX
	}
	alias, err := createNativesAlias(other, dir)
	if err != nil {
		t.Fatalf("createNativesAlias 出错: %v", err)
	}
	if alias != "" {
		t.Errorf("目标平台与本机不同时不应创建符号链接: %q", alias)
	}
}

// TestRemoveNativesAliasNoop 断言没有别名时删除操作是空操作（nil 方案也安全）。
func TestRemoveNativesAliasNoop(t *testing.T) {
	removeNativesAlias(nil)
	removeNativesAlias(&Plan{})
}
