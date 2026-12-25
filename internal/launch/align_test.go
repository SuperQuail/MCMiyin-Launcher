package launch

import (
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// forgeLaunchWrapperVersion 造一个 1.12.2 风格的 Forge 版本 JSON：主类是 LaunchWrapper，
// 依赖里带 launchwrapper 1.12（只能用 Java 8 及以下）。
func forgeLaunchWrapperVersion(id, base string, javaMajor int) map[string]any {
	return map[string]any{
		"id":           id,
		"inheritsFrom": base,
		"mainClass":    "net.minecraft.launchwrapper.Launch",
		"javaVersion":  map[string]any{"majorVersion": javaMajor},
		"libraries": []any{
			map[string]any{"name": "net.minecraftforge:forge:" + base + "-14.23.5.2860"},
			map[string]any{"name": "net.minecraftforge:launchwrapper:1.12"},
		},
		"arguments": map[string]any{
			"game": []any{"--tweakClass", "net.minecraftforge.fml.common.launcher.FMLTweaker"},
		},
	}
}

// TestJavaConstraintsLaunchWrapperMax 断言 1.12 及更早的 LaunchWrapper 版本被限制在
// Java 8 及以下，而版本 JSON 自己要求更高的 Java 时不受限制。
func TestJavaConstraintsLaunchWrapperMax(t *testing.T) {
	v := versionJSON{
		ID:        "1.12.2-forge",
		MainClass: launchWrapperMain,
		JavaVersion: &javaVersion{
			MajorVersion: 8,
		},
		Libraries: []library{
			{Name: "net.minecraftforge:forge:1.12.2-14.23.5.2860"},
			{Name: "net.minecraftforge:launchwrapper:1.12"},
		},
	}
	got := javaConstraints(v, "1.12.2", "x86_64")
	if got.Minimum != 8 || got.Maximum != 8 {
		t.Errorf("1.12.2 Forge 的约束 = %+v，期望上下限都是 8", got)
	}
	if got.Label() != "Java 8" {
		t.Errorf("约束描述 = %q，期望 Java 8", got.Label())
	}

	// 版本 JSON 要求 Java 17 时不再套用 Java 8 上限。
	v.JavaVersion = &javaVersion{MajorVersion: 17}
	if got := javaConstraints(v, "1.12.2", "x86_64"); got.Maximum != 0 || got.Minimum != 17 {
		t.Errorf("版本 JSON 要求 Java 17 时的约束 = %+v，期望只有下限 17", got)
	}

	// 1.13 及以上没有 LaunchWrapper 上限。
	v13 := versionJSON{ID: "1.20.1", MainClass: launchWrapperMain, Libraries: []library{{Name: "net.minecraftforge:launchwrapper:1.12"}}}
	if got := javaConstraints(v13, "1.20.1", "x86_64"); got.Maximum != 0 {
		t.Errorf("1.13 及以上不该有 Java 上限，实际 %+v", got)
	}

	// 没有 LaunchWrapper 主类（原版 1.20.1）只有下限。
	modern := versionJSON{ID: "1.20.1", MainClass: "net.minecraft.client.main.Main", JavaVersion: &javaVersion{MajorVersion: 17}}
	if got := javaConstraints(modern, "1.20.1", "x86_64"); got.Minimum != 17 || got.Maximum != 0 {
		t.Errorf("1.20.1 的约束 = %+v，期望只有下限 17", got)
	}
}

// TestChooseJavaAcceptsHigherJavaForOlderRequirement 断言机器上只有比版本要求更高的 Java
// 时仍可用它启动（对齐 HMCL），只有低于要求时才报错。
func TestChooseJavaAcceptsHigherJavaForOlderRequirement(t *testing.T) {
	oldVerify := javaVerify
	t.Cleanup(func() { javaVerify = oldVerify })

	java21 := java.Java{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.3", Major: 21, Arch: "x86_64"}
	javaVerify = func(path string) (java.Java, error) { return java21, nil }

	got, err := chooseJava(&Options{JavaPath: java21.Path}, java.Constraints{Minimum: 17, HostArch: "x86_64"})
	if err != nil {
		t.Fatalf("Java 21 应当满足「Java 17 或更高」: %v", err)
	}
	if got.Major != 21 {
		t.Errorf("选中的 Java 主版本 = %d，期望 21", got.Major)
	}

	// 上限为 8（1.12.2 LaunchWrapper 版本）时 Java 21 不可用。
	_, err = chooseJava(&Options{JavaPath: java21.Path}, java.Constraints{Minimum: 8, Maximum: 8, HostArch: "x86_64"})
	if err == nil {
		t.Fatal("上限为 Java 8 时不该接受 Java 21")
	}
	if msg := err.Error(); !strings.Contains(msg, "需要 Java 8") || !strings.Contains(msg, "当前为 Java 21") {
		t.Errorf("错误文案 = %q，期望说明需要 Java 8 且当前为 Java 21", msg)
	}
}

// TestPrepareRemovesXincgcOnModernJava 断言 Java 9 及以上会去掉 -Xincgc（JVM 不认识它会
// 直接退出），Java 8 上保留（对齐 HMCL 的 forbiddens 表）。
func TestPrepareRemovesXincgcOnModernJava(t *testing.T) {
	withXincgc := func() map[string]any {
		v := modernVersion1201()
		args := v["arguments"].(map[string]any)
		jvm, _ := args["jvm"].([]any)
		args["jvm"] = append([]any{"-Xincgc"}, jvm...)
		return v
	}

	g := prepareModernGame(t, withXincgc())
	stubJava(t, java17())
	stubHost(t, "10.0.22631", 16<<30)
	plan, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1",
		Account:    Account{Name: "Alex"},
		OS:         "windows",
		Arch:       "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if containsArg(plan.Arguments, "-Xincgc") {
		t.Errorf("Java 17 上不该保留 -Xincgc: %v", plan.Arguments)
	}

	// Java 8 上保留（1.7.10 版本 JSON 里的 -Xincgc 由用户参数传入）。
	legacy := prepareLegacyGame(t)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})
	plan, err = Prepare(&Options{
		GameDir:    legacy.root,
		InstanceID: "1.7.10",
		Account:    Account{Name: "Steve"},
		OS:         "windows",
		Arch:       "x86_64",
		JVMArgs:    []string{"-Xincgc"},
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if !containsArg(plan.Arguments, "-Xincgc") {
		t.Errorf("Java 8 上应当保留 -Xincgc: %v", plan.Arguments)
	}
}

// TestSplitServerAddress 断言服务器地址拆分（旧版本快速进入服务器用 --server / --port）。
func TestSplitServerAddress(t *testing.T) {
	cases := []struct {
		raw  string
		host string
		port string
		ok   bool
	}{
		{"play.example.com", "play.example.com", "25565", true},
		{"play.example.com:25566", "play.example.com", "25566", true},
		{"  mc.example.com:1  ", "mc.example.com", "1", true},
		{"[::1]:25565", "::1", "25565", true},
		{"[2001:db8::1]", "2001:db8::1", "25565", true},
		{"play.example.com?x=1", "play.example.com", "25565", true},
		{"play.example.com:25565#frag", "play.example.com", "25565", true},
		{"play.example.com:0", "", "", false},
		{"play.example.com:70000", "", "", false},
		{"play.example.com:abc", "", "", false},
		{"", "", "", false},
		{"[::1", "", "", false},
		{":25565", "", "", false},
	}
	for _, c := range cases {
		host, port, ok := splitServerAddress(c.raw)
		if ok != c.ok || host != c.host || port != c.port {
			t.Errorf("splitServerAddress(%q) = (%q, %q, %v)，期望 (%q, %q, %v)",
				c.raw, host, port, ok, c.host, c.port, c.ok)
		}
	}
}

// TestPrepareQuickPlayLegacyMultiplayer 断言 1.20 之前的版本快速进入服务器退回
// --server / --port（对齐 HMCL），不给出「不支持快速进入」的提示。
func TestPrepareQuickPlayLegacyMultiplayer(t *testing.T) {
	g := prepareLegacyGame(t)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})
	stubHost(t, "10.0.22631", 8<<30)

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.7.10",
		Account:         Account{Name: "Steve"},
		OS:              "windows",
		Arch:            "x86_64",
		QuickPlayType:   "multiplayer",
		QuickPlayTarget: "play.example.com:25566",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if got := argPairs(plan.Arguments, "--server"); len(got) != 1 || got[0] != "play.example.com" {
		t.Errorf("--server = %v，期望 play.example.com", got)
	}
	if got := argPairs(plan.Arguments, "--port"); len(got) != 1 || got[0] != "25566" {
		t.Errorf("--port = %v，期望 25566", got)
	}
	if containsArg(plan.Arguments, "--quickPlayMultiplayer") {
		t.Errorf("旧版本不该追加 --quickPlayMultiplayer: %v", plan.Arguments)
	}
	if len(plan.Warnings) != 0 {
		t.Errorf("地址有效时不该有提示: %v", plan.Warnings)
	}

	// 地址解析不了时只给出提示，不追加任何参数。
	plan, err = Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.7.10",
		Account:         Account{Name: "Steve"},
		OS:              "windows",
		Arch:            "x86_64",
		QuickPlayType:   "multiplayer",
		QuickPlayTarget: "play.example.com:notaport",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if containsArg(plan.Arguments, "--server") || containsArg(plan.Arguments, "--port") {
		t.Errorf("地址无效时不该追加服务器参数: %v", plan.Arguments)
	}
	found := false
	for _, w := range plan.Warnings {
		if strings.Contains(w, "无法解析") {
			found = true
		}
	}
	if !found {
		t.Errorf("地址无效时应给出提示，实际: %v", plan.Warnings)
	}
}

// TestAnalyzeCrashLoaderAndOptiFineRules 断言新增的加载器与 OptiFine 崩溃规则。
func TestAnalyzeCrashLoaderAndOptiFineRules(t *testing.T) {
	cases := []struct {
		name   string
		report string
		want   string
	}{
		{
			name:   "OptiFine 与 Forge 不兼容",
			report: "java.lang.NoSuchMethodError: 'java.lang.String com.mojang.blaze3d.systems.RenderSystem.getBackendDescription()'",
			want:   "OptiFine 与当前 Forge 版本不兼容",
		},
		{
			name:   "OptiFine 重复安装",
			report: "java.lang.module.ResolutionException: Module optifine reads another module named optifine",
			want:   "OptiFine 重复安装",
		},
		{
			name:   "NeoForge 与 OptiFine 不兼容",
			report: "cpw.mods.modlauncher.InvalidLauncherSetupException: Invalid Services found OptiFine",
			want:   "NeoForge 与 OptiFine 不兼容",
		},
		{
			name:   "Forge 重复安装",
			report: "joptsimple.MultipleArgumentsForOptionException: Found multiple arguments for option ignoreList",
			want:   "Forge 重复安装",
		},
		{
			name:   "Forge 安装不完整",
			report: "java.lang.IllegalStateException: Cannot find launch target fmlclient, unable to launch",
			want:   "Forge 安装不完整",
		},
		{
			name:   "Mixin 引导类缺失",
			report: "java.lang.NoClassDefFoundError: org/spongepowered/asm/launch/MixinTweaker",
			want:   "缺少 Mixin 引导类",
		},
		{
			name:   "Forge 模组加载崩溃",
			report: "java.lang.RuntimeException: LoaderExceptionModCrash: Caught exception from Just Enough Items (jei)",
			want:   "模组 jei 在加载阶段崩溃",
		},
		{
			name:   "Fabric 模组加载崩溃",
			report: "Could not execute entrypoint stage 'main' due to errors, provided by 'sodium'!",
			want:   "模组 sodium 在加载阶段崩溃",
		},
		{
			name:   "模组文件名无法作为模块名",
			report: "java.lang.module.FindException: Invalid module name: '' is not a Java identifier",
			want:   "无法作为模块名的模组",
		},
		{
			name:   "模组过多",
			report: "java.lang.IllegalStateException: maximum id range exceeded",
			want:   "模组数量过多",
		},
		{
			name:   "Forge 与 Java 8u321 不兼容",
			report: "java.lang.NoSuchMethodError: 'void sun.security.util.ManifestEntryVerifier.<init>(java.util.jar.Manifest)'",
			want:   "Forge 与该版本 Java 不兼容",
		},
		{
			name:   "OpenJ9 虚拟机",
			report: "java.lang.IllegalStateException: OpenJ9 is incompatible",
			want:   "OpenJ9",
		},
		{
			name:   "需要 Java 11",
			report: "The requested compatibility level JAVA_11 could not be set. Level is not supported by the active JRE or ASM version",
			want:   "需要 Java 11 及以上",
		},
		{
			name:   "文件已存在",
			report: "java.nio.file.FileAlreadyExistsException: mods\\foo.jar",
			want:   "有文件已存在",
		},
		{
			name:   "Shaders Mod",
			report: "java.lang.RuntimeException: Shaders Mod detected. Please remove it, OptiFine has built-in support for shaders.",
			want:   "请移除 Shaders Mod",
		},
	}
	for _, c := range cases {
		got := AnalyzeCrash(c.report, "", 1)
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: reason = %q，期望包含 %q", c.name, got, c.want)
		}
	}
}

// TestCustomResolutionUnsupportedVersion 断言 1.6 之前的版本忽略自定义分辨率：
// 不追加 --width / --height（老版本不认识它们，传进去会直接退出），并给出提示。
func TestCustomResolutionUnsupportedVersion(t *testing.T) {
	cases := []struct {
		version string
		want    bool
	}{
		{"1.5.2", false},
		{"1.6", true},
		{"1.7.10", true},
		{"1.20.1", true},
		{"13w24a", false},
		{"13w25a", true},
		{"14w02a", true},
		{"unknown", false},
	}
	for _, c := range cases {
		if got := customResolutionSupported(c.version); got != c.want {
			t.Errorf("customResolutionSupported(%q) = %v，期望 %v", c.version, got, c.want)
		}
	}

	// 用 1.5.2 的版本号搭一个老版本实例：没有 --width / --height，并给出提示。
	g := newFakeGameDir(t)
	v := legacyVersion1710()
	v["id"] = "1.5.2"
	g.writeVersion("1.5.2", v)
	g.writeClientJar("1.5.2")
	g.writeAssetIndex("1.7.10")
	g.writeLibrary("com/mojang/netty/1.8.8/netty-1.8.8.jar")
	g.writeLibrary("org/lwjgl/lwjgl/lwjgl/2.9.1/lwjgl-2.9.1.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-natives-windows.jar", map[string]string{"lwjgl64.dll": "x"})
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:      g.root,
		InstanceID:   "1.5.2",
		Account:      Account{Name: "Steve"},
		WindowWidth:  1280,
		WindowHeight: 720,
		OS:           "windows",
		Arch:         "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if containsArg(plan.Arguments, "--width") || containsArg(plan.Arguments, "--height") {
		t.Errorf("1.5.2 不该追加分辨率参数: %v", plan.Arguments)
	}
	if plan.WindowWidth != 0 || plan.WindowHeight != 0 {
		t.Errorf("Plan 分辨率应为 0，实际 %dx%d", plan.WindowWidth, plan.WindowHeight)
	}
	found := false
	for _, w := range plan.Warnings {
		if strings.Contains(w, "不支持自定义分辨率") {
			found = true
		}
	}
	if !found {
		t.Errorf("应给出不支持自定义分辨率的提示，实际: %v", plan.Warnings)
	}
}
