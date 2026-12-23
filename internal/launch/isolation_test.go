package launch

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// TestPrepareVersionIsolation 断言版本隔离时游戏工作目录指向实例目录，
// 资源、依赖库与 natives 仍在游戏根目录下。
func TestPrepareVersionIsolation(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17})

	plan, err := Prepare(&Options{
		GameDir:          g.root,
		InstanceID:       "1.20.1",
		Account:          Account{Name: "Alex"},
		MaxMemoryMB:      2048,
		VersionIsolation: true,
		LauncherVersion:  "0.1.0",
		OS:               "windows",
		Arch:             "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}

	versionDir := filepath.Join(g.root, "versions", "1.20.1")
	if plan.GameDir != versionDir {
		t.Errorf("Plan.GameDir = %q，期望 %q", plan.GameDir, versionDir)
	}
	if plan.RootDir != g.root {
		t.Errorf("Plan.RootDir = %q，期望 %q", plan.RootDir, g.root)
	}
	if !plan.VersionIsolation {
		t.Errorf("Plan.VersionIsolation 应为 true")
	}
	if plan.NativesDir != filepath.Join(versionDir, "natives") {
		t.Errorf("NativesDir = %q", plan.NativesDir)
	}
	if plan.Classpath[len(plan.Classpath)-1] != filepath.Join(versionDir, "1.20.1.jar") {
		t.Errorf("客户端 jar 应仍在实例目录: %v", plan.Classpath)
	}

	joined := strings.Join(plan.Arguments, "\n")
	if !strings.Contains(joined, "--gameDir\n"+versionDir) {
		t.Errorf("隔离时 --gameDir 应指向实例目录\n实际参数: %v", plan.Arguments)
	}
	if !strings.Contains(joined, "--assetsDir\n"+filepath.Join(g.root, "assets")) {
		t.Errorf("隔离时 --assetsDir 仍应指向游戏根目录\n实际参数: %v", plan.Arguments)
	}
}

// TestPrepareVersionIsolationOff 断言关闭隔离时工作目录就是游戏根目录。
func TestPrepareVersionIsolationOff(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.GameDir != g.root {
		t.Errorf("Plan.GameDir = %q，期望 %q", plan.GameDir, g.root)
	}
	if !strings.Contains(strings.Join(plan.Arguments, "\n"), "--gameDir\n"+g.root) {
		t.Errorf("未隔离时 --gameDir 应指向游戏根目录\n实际参数: %v", plan.Arguments)
	}
}

// TestPrepareCustomResolution 断言自定义分辨率启用 has_custom_resolution 特性并追加
// --width / --height，占位符取设置的尺寸。
func TestPrepareCustomResolution(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex"},
		WindowWidth:     1280,
		WindowHeight:    720,
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.WindowWidth != 1280 || plan.WindowHeight != 720 {
		t.Errorf("Plan 分辨率 = %dx%d", plan.WindowWidth, plan.WindowHeight)
	}
	if got := strings.Count(strings.Join(plan.Arguments, "\n"), "--width\n1280"); got != 1 {
		t.Errorf("--width 1280 出现 %d 次，期望 1 次\n实际参数: %v", got, plan.Arguments)
	}
	if !strings.Contains(strings.Join(plan.Arguments, "\n"), "--height\n720") {
		t.Errorf("参数里缺少 --height 720\n实际参数: %v", plan.Arguments)
	}
}

// TestPrepareCustomResolutionLegacy 断言老版本（没有 has_custom_resolution 参数）也会
// 补上 --width / --height。
func TestPrepareCustomResolutionLegacy(t *testing.T) {
	g := prepareLegacyGame(t)
	stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.7.10",
		Account:         Account{Name: "Steve"},
		WindowWidth:     1024,
		WindowHeight:    768,
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	args := plan.Arguments
	idx := indexOfArg(args, "--width")
	if idx < 0 || idx+3 >= len(args) {
		t.Fatalf("参数里缺少 --width / --height: %v", args)
	}
	if args[idx+1] != "1024" || args[idx+2] != "--height" || args[idx+3] != "768" {
		t.Errorf("自定义分辨率参数不对: %v", args[idx:idx+4])
	}
}

// TestPrepareJavaAgents 断言 JavaAgents 以 -javaagent: 形式追加在主类与 JVM 参数之前。
func TestPrepareJavaAgents(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17})

	agent := `D:\data\authlib-injector.jar`
	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex"},
		JavaAgents:      []string{agent, "  "},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	args := plan.Arguments
	agentArg := "-javaagent:" + agent
	agentIdx := indexOfArg(args, agentArg)
	if agentIdx < 0 {
		t.Fatalf("参数里缺少 %q: %v", agentArg, args)
	}
	if mainIdx := indexOfArg(args, "net.minecraft.client.main.Main"); mainIdx < 0 || agentIdx > mainIdx {
		t.Errorf("-javaagent 必须在主类之前（agent=%d，主类=%d）", agentIdx, mainIdx)
	}
	// 空白项被忽略，不会产生空的 -javaagent:。
	if got := strings.Count(strings.Join(args, "\n"), "-javaagent:"); got != 1 {
		t.Errorf("-javaagent 出现 %d 次，期望 1 次", got)
	}
}

// TestPrepareAccountFields 断言账号字段对占位符的影响：离线账号保持兼容，
// 提供了令牌 / 类型 / 微软字段时按账号取值。
func TestPrepareAccountFields(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17})

	offline, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex", UUID: "11111111-2222-3333-4444-555555555555"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	joined := strings.Join(offline.Arguments, "\n")
	for _, want := range []string{"--accessToken\n0", "--userType\nlegacy"} {
		if !strings.Contains(joined, want) {
			t.Errorf("离线账号参数里缺少 %q\n实际参数: %v", want, offline.Arguments)
		}
	}
	if !containsArg(offline.Arguments, "${clientid}") {
		t.Errorf("离线账号未提供 clientid 时应保持占位符原样")
	}

	online, err := Prepare(&Options{
		GameDir:    g.root,
		InstanceID: "1.20.1",
		Account: Account{
			Name:        "Alex",
			UUID:        "11111111-2222-3333-4444-555555555555",
			AccessToken: "eyJhbGciOi",
			UserType:    "msa",
			ClientID:    "00000000402b5328",
			XUID:        "2535412345678901",
		},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	joined = strings.Join(online.Arguments, "\n")
	for _, want := range []string{
		"--accessToken\neyJhbGciOi",
		"--userType\nmsa",
		"--clientId\n00000000402b5328",
		"--xuid\n2535412345678901",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("登录账号参数里缺少 %q\n实际参数: %v", want, online.Arguments)
		}
	}
}

// TestPrepareSessionPlaceholder 断言旧版参数里的 ${auth_session}：
// 离线账号是 "0"，提供了令牌时是 token:<令牌>:<UUID>。
func TestPrepareSessionPlaceholder(t *testing.T) {
	values := placeholderValues(&argsContext{
		accountName:     "Alex",
		accountUUID:     "11111111-2222-3333-4444-555555555555",
		accountToken:    "token-value",
		accountUserType: "msa",
	})
	if got := values["${auth_session}"]; got != "token:token-value:11111111-2222-3333-4444-555555555555" {
		t.Errorf("${auth_session} = %q", got)
	}
	offline := placeholderValues(&argsContext{accountName: "Alex"})
	if got := offline["${auth_session}"]; got != "0" {
		t.Errorf("离线账号 ${auth_session} = %q，期望 0", got)
	}
	if got := offline["${auth_access_token}"]; got != "0" {
		t.Errorf("离线账号 ${auth_access_token} = %q，期望 0", got)
	}
	if got := offline["${user_type}"]; got != "legacy" {
		t.Errorf("离线账号 ${user_type} = %q，期望 legacy", got)
	}
}

// TestRepairIgnoreListForge 断言 Forge / NeoForge 的 BootstrapLauncher 会把客户端 jar
// 补进 -DignoreList（实例改名后 ${version_name}.jar 与实际 jar 名对不上）。
func TestRepairIgnoreListForge(t *testing.T) {
	clientJar := filepath.Join(`D:\game`, "versions", "1.20.1", "1.20.1.jar")
	ctx := &argsContext{
		mainClass:        bootstrapLauncherMain,
		clientJar:        clientJar,
		bootstrapVersion: "1.1.2",
		classpath:        []string{`D:\game\libraries\cpw\mods\bootstraplauncher\1.1.2\bootstraplauncher-1.1.2.jar`, clientJar},
	}

	got := repairIgnoreList([]string{"-DignoreList=client-extra,Forge 生存.jar"}, ctx)
	want := "-DignoreList=client-extra,Forge 生存.jar,1.20.1.jar"
	if len(got) != 1 || got[0] != want {
		t.Errorf("ignoreList = %v，期望 [%s]", got, want)
	}

	// 已经写了客户端 jar 名时不重复追加。
	same := []string{"-DignoreList=client-extra,1.20.1.jar"}
	if got := repairIgnoreList(same, ctx); got[0] != same[0] {
		t.Errorf("已有客户端 jar 名时不该改动: %v", got)
	}

	// 非 BootstrapLauncher 主类不动。
	other := &argsContext{mainClass: "net.minecraft.client.main.Main", clientJar: clientJar}
	if got := repairIgnoreList([]string{"-DignoreList=client-extra"}, other); got[0] != "-DignoreList=client-extra" {
		t.Errorf("非 BootstrapLauncher 不该改动: %v", got)
	}
}

// TestRepairIgnoreListLegacyBootstrap 断言旧版 BootstrapLauncher（< 0.1.17）把忽略词
// 换成精确的 classpath 路径。
func TestRepairIgnoreListLegacyBootstrap(t *testing.T) {
	clientJar := filepath.Join(`D:\game`, "versions", "1.20.1", "1.20.1.jar")
	asmLib := `D:\game\libraries\org\ow2\asm\asm\9.9.1\asm-9.9.1.jar`
	otherLib := `D:\game\libraries\com\example\other\1.0\other-1.0.jar`
	ctx := &argsContext{
		mainClass:        bootstrapLauncherMain,
		clientJar:        clientJar,
		bootstrapVersion: "0.1.10",
		classpath:        []string{asmLib, otherLib, clientJar},
	}

	got := repairIgnoreList([]string{"-DignoreList=bootstraplauncher,asm,client-extra"}, ctx)
	want := "-DignoreList=" + clientJar + "," + asmLib
	if len(got) != 1 || got[0] != want {
		t.Errorf("ignoreList = %v，期望 [%s]", got, want)
	}
}
