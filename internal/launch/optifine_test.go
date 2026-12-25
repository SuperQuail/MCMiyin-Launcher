package launch

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// optiFineInstance 造一个 OptiFine 补丁版本 JSON：继承基础版本，主类是 LaunchWrapper，
// 带 OptiFine 与 launchwrapper 库，游戏参数里有一条 OptiFine tweakClass。
func optiFineInstance(id, baseVersion, mavenVersion, wrapperLib string) map[string]any {
	return map[string]any{
		"id":           id,
		"inheritsFrom": baseVersion,
		"mainClass":    "net.minecraft.launchwrapper.Launch",
		"libraries": []any{
			map[string]any{"name": "optifine:OptiFine:" + mavenVersion},
			map[string]any{"name": wrapperLib},
		},
		"arguments": map[string]any{
			"game": []any{"--tweakClass", "optifine.OptiFineTweaker"},
		},
	}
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

// argPairs 返回参数里某组「开关 + 取值」出现的取值列表。
func argPairs(args []string, flag string) []string {
	out := make([]string, 0, 2)
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			out = append(out, args[i+1])
		}
	}
	return out
}

// TestPrepareOptiFineLegacy 断言旧版（1.7.10 风格 minecraftArguments）OptiFine 实例：
// 主类换成 LaunchWrapper，旧版参数保留，tweakClass 恰好一次且排在旧版参数之后。
func TestPrepareOptiFineLegacy(t *testing.T) {
	g := prepareLegacyGame(t)
	instanceID := "1.7.10-optifine"
	g.writeVersion(instanceID, optiFineInstance(instanceID, "1.7.10", "1.7.10_HD_U_E7", "optifine:launchwrapper-of:2.2"))
	g.writeLibrary("optifine/OptiFine/1.7.10_HD_U_E7/OptiFine-1.7.10_HD_U_E7.jar")
	g.writeLibrary("optifine/launchwrapper-of/2.2/launchwrapper-of-2.2.jar")
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      instanceID,
		Account:         Account{Name: "Steve"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}

	if plan.MainClass != "net.minecraft.launchwrapper.Launch" {
		t.Errorf("MainClass = %q", plan.MainClass)
	}
	// 旧版参数来自继承的基础版本，必须保留。
	for _, want := range []string{"--username", "--version", "--gameDir", "--assetsDir", "--userType"} {
		if indexOfArg(plan.Arguments, want) < 0 {
			t.Errorf("缺少旧版参数 %s: %v", want, plan.Arguments)
		}
	}
	tweaks := argPairs(plan.Arguments, "--tweakClass")
	if len(tweaks) != 1 || tweaks[0] != "optifine.OptiFineTweaker" {
		t.Fatalf("--tweakClass = %v，期望恰好一条 optifine.OptiFineTweaker", tweaks)
	}
	if indexOfArg(plan.Arguments, "--username") > indexOfArg(plan.Arguments, "--tweakClass") {
		t.Errorf("tweakClass 应排在旧版参数之后: %v", plan.Arguments)
	}
	// classpath 含 OptiFine 库与 launchwrapper-of，客户端 jar 仍是基础版本的。
	joined := strings.Join(plan.Classpath, "\n")
	for _, want := range []string{
		filepath.Join(g.root, "libraries", "optifine", "OptiFine", "1.7.10_HD_U_E7", "OptiFine-1.7.10_HD_U_E7.jar"),
		filepath.Join(g.root, "libraries", "optifine", "launchwrapper-of", "2.2", "launchwrapper-of-2.2.jar"),
		filepath.Join(g.root, "versions", "1.7.10", "1.7.10.jar"),
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("classpath 缺少 %s: %v", want, plan.Classpath)
		}
	}
}

// TestPrepareOptiFineModern 断言现代（1.20.1 风格 arguments）OptiFine 实例。
func TestPrepareOptiFineModern(t *testing.T) {
	g := newFakeGameDir(t)
	g.writeVersion("1.20.1", modernVersion1201())
	g.writeClientJar("1.20.1")
	g.writeAssetIndex("5")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0",
		"lwjgl.dll":            "fake dll",
	})

	instanceID := "1.20.1-optifine"
	g.writeVersion(instanceID, optiFineInstance(instanceID, "1.20.1", "1.20.1_HD_U_I6", "optifine:launchwrapper-of:2.3"))
	g.writeLibrary("optifine/OptiFine/1.20.1_HD_U_I6/OptiFine-1.20.1_HD_U_I6.jar")
	g.writeLibrary("optifine/launchwrapper-of/2.3/launchwrapper-of-2.3.jar")
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      instanceID,
		Account:         Account{Name: "Steve"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.MainClass != "net.minecraft.launchwrapper.Launch" {
		t.Errorf("MainClass = %q", plan.MainClass)
	}
	tweaks := argPairs(plan.Arguments, "--tweakClass")
	if len(tweaks) != 1 || tweaks[0] != "optifine.OptiFineTweaker" {
		t.Fatalf("--tweakClass = %v，期望恰好一条 optifine.OptiFineTweaker", tweaks)
	}
	// 现代版本的参数（--username / --version 等）都在。
	for _, want := range []string{"--username", "--version", "--gameDir", "--assetIndex"} {
		if indexOfArg(plan.Arguments, want) < 0 {
			t.Errorf("缺少参数 %s", want)
		}
	}
	joined := strings.Join(plan.Classpath, "\n")
	for _, want := range []string{
		filepath.Join(g.root, "libraries", "optifine", "OptiFine", "1.20.1_HD_U_I6", "OptiFine-1.20.1_HD_U_I6.jar"),
		filepath.Join(g.root, "libraries", "optifine", "launchwrapper-of", "2.3", "launchwrapper-of-2.3.jar"),
		filepath.Join(g.root, "versions", "1.20.1", "1.20.1.jar"),
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("classpath 缺少 %s: %v", want, plan.Classpath)
		}
	}
}

// TestPrepareForgeOptiFineLegacy 断言 Forge + OptiFine 组合实例（1.7.10 风格）：
// Forge 的主类、参数与库都保留，OptiFine 的 tweakClass 改用 Forge 版并排在 Forge
// 参数之后（独立版的 tweaker 会把 --version 等参数再追加一遍，与 Forge 冲突）。
func TestPrepareForgeOptiFineLegacy(t *testing.T) {
	g := prepareLegacyGame(t)
	instanceID := "1.7.10-forge-optifine"
	g.writeVersion(instanceID, map[string]any{
		"id":           instanceID,
		"inheritsFrom": "1.7.10",
		"mainClass":    "net.minecraft.launchwrapper.Launch",
		"minecraftArguments": "--username ${auth_player_name} --version ${version_name} " +
			"--gameDir ${game_directory} --assetsDir ${assets_root} --assetIndex ${assets_index_name} " +
			"--uuid ${auth_uuid} --accessToken ${auth_access_token} --userProperties ${user_properties} " +
			"--userType ${user_type} --tweakClass cpw.mods.fml.common.launcher.FMLTweaker",
		"libraries": []any{
			map[string]any{"name": "net.minecraftforge:forge:1.7.10-10.13.4.1614-1.7.10"},
			map[string]any{"name": "optifine:OptiFine:1.7.10_HD_U_E7"},
			map[string]any{"name": "optifine:launchwrapper-of:2.2"},
		},
		"arguments": map[string]any{
			"game": []any{"--tweakClass", "optifine.OptiFineTweaker"},
		},
	})
	g.writeLibrary("net/minecraftforge/forge/1.7.10-10.13.4.1614-1.7.10/forge-1.7.10-10.13.4.1614-1.7.10.jar")
	g.writeLibrary("optifine/OptiFine/1.7.10_HD_U_E7/OptiFine-1.7.10_HD_U_E7.jar")
	g.writeLibrary("optifine/launchwrapper-of/2.2/launchwrapper-of-2.2.jar")
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      instanceID,
		Account:         Account{Name: "Steve"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.MainClass != "net.minecraft.launchwrapper.Launch" {
		t.Errorf("MainClass = %q", plan.MainClass)
	}
	tweaks := argPairs(plan.Arguments, "--tweakClass")
	if len(tweaks) != 2 {
		t.Fatalf("--tweakClass = %v，期望 Forge 与 OptiFine 各一条", tweaks)
	}
	if tweaks[0] != "cpw.mods.fml.common.launcher.FMLTweaker" || tweaks[1] != "optifine.OptiFineForgeTweaker" {
		t.Errorf("--tweakClass 顺序 = %v，期望 Forge 在前、OptiFine 的 Forge 版在后", tweaks)
	}
	// Forge 的旧版参数保留。
	for _, want := range []string{"--username", "--version", "--gameDir", "--userProperties"} {
		if indexOfArg(plan.Arguments, want) < 0 {
			t.Errorf("缺少 Forge 的旧版参数 %s", want)
		}
	}
	joined := strings.Join(plan.Classpath, "\n")
	for _, want := range []string{
		filepath.Join(g.root, "libraries", "net", "minecraftforge", "forge", "1.7.10-10.13.4.1614-1.7.10", "forge-1.7.10-10.13.4.1614-1.7.10.jar"),
		filepath.Join(g.root, "libraries", "optifine", "OptiFine", "1.7.10_HD_U_E7", "OptiFine-1.7.10_HD_U_E7.jar"),
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("classpath 缺少 %s: %v", want, plan.Classpath)
		}
	}
	// 与 Forge 组合时丢弃 OptiFine 私有的 launchwrapper-of（Forge 自带 launchwrapper）。
	if unwanted := filepath.Join(g.root, "libraries", "optifine", "launchwrapper-of", "2.2", "launchwrapper-of-2.2.jar"); strings.Contains(joined, unwanted) {
		t.Errorf("Forge + OptiFine 组合不应把 %s 放进 classpath: %v", unwanted, plan.Classpath)
	}
}

// TestPrepareForgeOptiFineInstallerJar 断言 Forge + OptiFine 组合下，本地存在同版本的
// installer 分类器 jar 时改用它（OptiFine 打过补丁的类在 installer jar 里），并排在
// classpath 末尾、客户端 jar 之前；主类是 ModLauncher 时不追加（对齐 HMCL
// DefaultLauncher.getClasspath）。
func TestPrepareForgeOptiFineInstallerJar(t *testing.T) {
	g := prepareLegacyGame(t)
	instanceID := "1.7.10-forge-optifine"
	g.writeVersion(instanceID, map[string]any{
		"id":           instanceID,
		"inheritsFrom": "1.7.10",
		"mainClass":    "net.minecraft.launchwrapper.Launch",
		"libraries": []any{
			map[string]any{"name": "net.minecraftforge:forge:1.7.10-10.13.4.1614-1.7.10"},
			map[string]any{"name": "optifine:OptiFine:1.7.10_HD_U_E7"},
			map[string]any{"name": "optifine:launchwrapper-of:2.2"},
		},
		"arguments": map[string]any{
			"game": []any{"--tweakClass", "optifine.OptiFineTweaker"},
		},
	})
	g.writeLibrary("net/minecraftforge/forge/1.7.10-10.13.4.1614-1.7.10/forge-1.7.10-10.13.4.1614-1.7.10.jar")
	g.writeLibrary("optifine/OptiFine/1.7.10_HD_U_E7/OptiFine-1.7.10_HD_U_E7.jar")
	g.writeLibrary("optifine/OptiFine/1.7.10_HD_U_E7/OptiFine-1.7.10_HD_U_E7-installer.jar")
	g.writeLibrary("optifine/launchwrapper-of/2.2/launchwrapper-of-2.2.jar")
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      instanceID,
		Account:         Account{Name: "Steve"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	installer := filepath.Join(g.root, "libraries", "optifine", "OptiFine", "1.7.10_HD_U_E7", "OptiFine-1.7.10_HD_U_E7-installer.jar")
	patch := filepath.Join(g.root, "libraries", "optifine", "OptiFine", "1.7.10_HD_U_E7", "OptiFine-1.7.10_HD_U_E7.jar")
	if indexOfArg(plan.Classpath, installer) < 0 {
		t.Fatalf("classpath 应包含 OptiFine installer jar %s: %v", installer, plan.Classpath)
	}
	if indexOfArg(plan.Classpath, patch) >= 0 {
		t.Errorf("存在 installer jar 时不应再放补丁 jar: %v", plan.Classpath)
	}
	// installer jar 排在客户端 jar 之前。
	clientJar := filepath.Join(g.root, "versions", "1.7.10", "1.7.10.jar")
	if indexOfArg(plan.Classpath, installer) > indexOfArg(plan.Classpath, clientJar) {
		t.Errorf("installer jar 应排在客户端 jar 之前: %v", plan.Classpath)
	}

	// 主类是 ModLauncher 时不追加 installer jar（ModLauncher 通过自己的发现机制加载 OptiFine）。
	g.writeVersion("1.20.1-forge-optifine", map[string]any{
		"id":           "1.20.1-forge-optifine",
		"inheritsFrom": "1.20.1",
		"mainClass":    modLauncherMain,
		"libraries": []any{
			map[string]any{"name": "net.minecraftforge:forge:1.20.1-47.2.0"},
			map[string]any{"name": "optifine:OptiFine:1.20.1_HD_U_I6"},
		},
	})
	g.writeLibrary("net/minecraftforge/forge/1.20.1-47.2.0/forge-1.20.1-47.2.0.jar")
	g.writeLibrary("optifine/OptiFine/1.20.1_HD_U_I6/OptiFine-1.20.1_HD_U_I6.jar")
	g.writeLibrary("optifine/OptiFine/1.20.1_HD_U_I6/OptiFine-1.20.1_HD_U_I6-installer.jar")
	g.writeVersion("1.20.1", modernVersion1201())
	g.writeClientJar("1.20.1")
	g.writeAssetIndex("5")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0",
		"lwjgl.dll":            "fake dll",
	})
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err = Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1-forge-optifine",
		Account:         Account{Name: "Steve"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	modernInstaller := filepath.Join(g.root, "libraries", "optifine", "OptiFine", "1.20.1_HD_U_I6", "OptiFine-1.20.1_HD_U_I6-installer.jar")
	if indexOfArg(plan.Classpath, modernInstaller) >= 0 {
		t.Errorf("ModLauncher 主类不应追加 OptiFine installer jar: %v", plan.Classpath)
	}
	if indexOfArg(plan.Classpath, filepath.Join(g.root, "libraries", "optifine", "OptiFine", "1.20.1_HD_U_I6", "OptiFine-1.20.1_HD_U_I6.jar")) >= 0 {
		t.Errorf("存在 installer jar 时不应再放补丁 jar: %v", plan.Classpath)
	}
}

// TestMergeChainLegacyChildArguments 断言旧版（minecraftArguments）根版本与带
// arguments.game 的子版本合并后，两者都保留。
func TestMergeChainLegacyChildArguments(t *testing.T) {
	parent := versionJSON{
		ID:                 "1.7.10",
		MainClass:          "net.minecraft.client.main.Main",
		MinecraftArguments: "--username ${auth_player_name} --gameDir ${game_directory}",
	}
	child := versionJSON{
		ID:           "1.7.10-optifine",
		InheritsFrom: "1.7.10",
		MainClass:    "net.minecraft.launchwrapper.Launch",
		Arguments: &arguments{
			Game: []argument{{Values: []string{"--tweakClass", "optifine.OptiFineTweaker"}}},
		},
	}
	merged := mergeChain([]versionJSON{child, parent})
	if merged.MainClass != "net.minecraft.launchwrapper.Launch" {
		t.Errorf("MainClass = %q", merged.MainClass)
	}
	if !strings.Contains(merged.MinecraftArguments, "--username") {
		t.Errorf("minecraftArguments = %q，应保留父版本的参数", merged.MinecraftArguments)
	}
	if merged.Arguments == nil || len(merged.Arguments.Game) != 1 || len(merged.Arguments.Game[0].Values) != 2 {
		t.Fatalf("arguments.game = %+v，期望一条含两个取值的参数", merged.Arguments)
	}

	// 参数装配：旧版参数在前，子版本的 arguments.game 追加在后。
	args := buildArguments(&argsContext{
		mainClass:          merged.MainClass,
		minecraftArguments: merged.MinecraftArguments,
		arguments:          merged.Arguments,
		env:                environment{OS: osWindows, Arch: "x86_64", Bits: "64"},
		classpath:          []string{"/lib/a.jar"},
		accountName:        "Steve",
	})
	if tweaks := argPairs(args, "--tweakClass"); len(tweaks) != 1 || tweaks[0] != "optifine.OptiFineTweaker" {
		t.Errorf("--tweakClass = %v", tweaks)
	}
	if indexOfArg(args, "--username") < 0 || indexOfArg(args, "--gameDir") < 0 {
		t.Errorf("旧版参数丢失: %v", args)
	}
	if indexOfArg(args, "--username") > indexOfArg(args, "--tweakClass") {
		t.Errorf("tweakClass 应排在旧版参数之后: %v", args)
	}
}

// TestPrepareFMLDefaults 断言 FML 的两个校验开关作为默认参数出现在 JVM 参数里，
// 且版本 JSON 或用户已经写了同名参数时不重复追加（对齐 HMCL DefaultLauncher）。
func TestPrepareFMLDefaults(t *testing.T) {
	g := prepareLegacyGame(t)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.7.10",
		Account:         Account{Name: "Steve"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	for _, want := range []string{
		"-Dfml.ignoreInvalidMinecraftCertificates=true",
		"-Dfml.ignorePatchDiscrepancies=true",
	} {
		if countArg(plan.Arguments, want) != 1 {
			t.Errorf("参数里应恰好有一条 %s: %v", want, plan.Arguments)
		}
	}

	// 用户参数里已经写了时不重复追加。
	plan, err = Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.7.10",
		Account:         Account{Name: "Steve"},
		JVMArgs:         []string{"-Dfml.ignorePatchDiscrepancies=false"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if n := countArg(plan.Arguments, "-Dfml.ignorePatchDiscrepancies=false"); n != 1 {
		t.Errorf("用户写的开关应只出现一次: %v", plan.Arguments)
	}
	for _, arg := range plan.Arguments {
		if arg == "-Dfml.ignorePatchDiscrepancies=true" {
			t.Errorf("用户已写同名参数时不应再追加默认值: %v", plan.Arguments)
		}
	}
}

// TestRepairOptiFineTweaker 断言 OptiFine 的 tweakClass 修正：没有 OptiFine 时原样
// 返回；与 Forge 组合时改用 Forge 版；重复的 tweakClass 只保留一条。
func TestRepairOptiFineTweaker(t *testing.T) {
	base := []string{"--username", "Steve", "--tweakClass", "optifine.OptiFineTweaker", "--version", "1.12.2"}

	// 没有 OptiFine：原样返回。
	if got := repairOptiFineTweaker(base, false, false); len(got) != len(base) || got[3] != optiFineTweaker {
		t.Errorf("没有 OptiFine 时应原样返回: %v", got)
	}
	// 只有 OptiFine：保持独立版 tweaker。
	if got := repairOptiFineTweaker(base, true, false); countArg(got, optiFineTweaker) != 1 || countArg(got, optiFineForgeTweaker) != 0 {
		t.Errorf("独立 OptiFine 应保持 OptiFineTweaker: %v", got)
	}
	// 与 Forge 组合：改成 Forge 版。
	if got := repairOptiFineTweaker(base, true, true); countArg(got, optiFineForgeTweaker) != 1 || countArg(got, optiFineTweaker) != 0 {
		t.Errorf("与 Forge 组合应改用 OptiFineForgeTweaker: %v", got)
	}
	// 参数里有 FML 的 tweaker 时同样改用 Forge 版（即使库里没标出 Forge）。
	withFML := []string{"--tweakClass", "net.minecraftforge.fml.common.launcher.FMLTweaker", "--tweakClass", optiFineTweaker}
	got := repairOptiFineTweaker(withFML, true, false)
	if countArg(got, optiFineForgeTweaker) != 1 || countArg(got, optiFineTweaker) != 0 {
		t.Errorf("参数里有 FML tweaker 时应改用 OptiFineForgeTweaker: %v", got)
	}
	if countArg(got, "net.minecraftforge.fml.common.launcher.FMLTweaker") != 1 {
		t.Errorf("FML 的 tweaker 应保留: %v", got)
	}
	// 重复的 OptiFine tweakClass 只保留一条。
	dup := []string{"--tweakClass", optiFineTweaker, "--tweakClass", optiFineTweaker}
	if got := repairOptiFineTweaker(dup, true, false); countArg(got, optiFineTweaker) != 1 {
		t.Errorf("重复的 tweakClass 应只保留一条: %v", got)
	}
	// 参数里没有 OptiFine tweakClass 时补在末尾。
	if got := repairOptiFineTweaker([]string{"--username", "Steve"}, true, false); countArg(got, optiFineTweaker) != 1 {
		t.Errorf("缺少 tweakClass 时应补上: %v", got)
	}
}

// TestHasOptiFineAndForgeLibrary 断言库判定的口径。
func TestHasOptiFineAndForgeLibrary(t *testing.T) {
	cases := []struct {
		name     string
		libs     []string
		optiFine bool
		forge    bool
	}{
		{"空", nil, false, false},
		{"OptiFine", []string{"optifine:OptiFine:1.12.2_HD_U_G5", "optifine:launchwrapper-of:2.2"}, true, false},
		{"只有 launchwrapper", []string{"optifine:launchwrapper-of:2.2"}, false, false},
		{"Forge", []string{"net.minecraftforge:forge:1.12.2-14.23.5.2860:universal"}, false, true},
		{"NeoForge", []string{"net.neoforged:neoforge:21.1.72:universal"}, false, true},
		{"ModLauncher", []string{"cpw.mods:modlauncher:9.0.7"}, false, true},
		{"LiteLoader", []string{"com.mumfrey:liteloader:1.12.2-SNAPSHOT"}, false, true},
	}
	for _, c := range cases {
		libs := make([]library, 0, len(c.libs))
		for _, name := range c.libs {
			libs = append(libs, library{Name: name})
		}
		if got := hasOptiFineLibrary(libs); got != c.optiFine {
			t.Errorf("%s: hasOptiFineLibrary = %v，期望 %v", c.name, got, c.optiFine)
		}
		if got := hasForgeLibrary(libs); got != c.forge {
			t.Errorf("%s: hasForgeLibrary = %v，期望 %v", c.name, got, c.forge)
		}
	}
}
