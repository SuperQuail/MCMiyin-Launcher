package launch

import (
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// TestPrepareExtraJVMArgsOrder 断言账号级固定 JVM 参数排在 -javaagent 之后、
// 用户附加 JVM 参数之前，且都在主类之前；空白项被忽略。
func TestPrepareExtraJVMArgsOrder(t *testing.T) {
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17})

	agent := `D:\data\authlib-injector.jar=https://a.test/`
	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex"},
		JavaAgents:      []string{agent},
		ExtraJVMArgs:    []string{"-Dauthlibinjector.side=client", "  ", "-Dauthlibinjector.yggdrasil.prefetched=e30="},
		JVMArgs:         []string{"-Duser.arg=1"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}

	args := plan.Arguments
	agentIdx := indexOfArg(args, "-javaagent:"+agent)
	sideIdx := indexOfArg(args, "-Dauthlibinjector.side=client")
	prefetchIdx := indexOfArg(args, "-Dauthlibinjector.yggdrasil.prefetched=e30=")
	userIdx := indexOfArg(args, "-Duser.arg=1")
	mainIdx := indexOfArg(args, "net.minecraft.client.main.Main")
	for name, idx := range map[string]int{
		"-javaagent": agentIdx,
		"side":       sideIdx,
		"prefetched": prefetchIdx,
		"用户参数":       userIdx,
		"主类":         mainIdx,
	} {
		if idx < 0 {
			t.Fatalf("参数里缺少 %s: %v", name, args)
		}
	}
	if !(agentIdx < sideIdx && sideIdx < prefetchIdx) {
		t.Errorf("-Dauthlibinjector.* 必须排在 -javaagent 之后（agent=%d side=%d prefetched=%d）", agentIdx, sideIdx, prefetchIdx)
	}
	if !(prefetchIdx < userIdx) {
		t.Errorf("账号级固定参数必须排在用户附加 JVM 参数之前（prefetched=%d user=%d）", prefetchIdx, userIdx)
	}
	if !(userIdx < mainIdx) {
		t.Errorf("账号级固定参数必须在主类之前（user=%d main=%d）", userIdx, mainIdx)
	}
	// 空白项不会产生空参数。
	for _, a := range args {
		if a == "" {
			t.Errorf("参数里出现空字符串: %v", args)
		}
	}
}

// TestPrepareUserPropertiesPlaceholder 断言 ${user_properties} 按账号取值，
// 没有提供时保持 "{}"。
func TestPrepareUserPropertiesPlaceholder(t *testing.T) {
	version := modernVersion1201()
	game := version["arguments"].(map[string]any)["game"].([]any)
	version["arguments"].(map[string]any)["game"] = append(game, "--userProperties", "${user_properties}")
	g := prepareModernGame(t, version)
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17})

	value := `{"preferredLanguage":["zh_CN"]}`
	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      "1.20.1",
		Account:         Account{Name: "Alex", UUID: "069a79f4-44e9-4726-a5be-fca90e38aaf5", AccessToken: "token", UserType: "msa", UserProperties: value},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	idx := indexOfArg(plan.Arguments, "--userProperties")
	if idx < 0 || idx+1 >= len(plan.Arguments) {
		t.Fatalf("参数里缺少 --userProperties: %v", plan.Arguments)
	}
	if got := plan.Arguments[idx+1]; got != value {
		t.Errorf("--userProperties = %q，期望 %q", got, value)
	}

	// 没有提供用户属性时沿用 "{}"。
	offline, err := Prepare(&Options{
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
	idx = indexOfArg(offline.Arguments, "--userProperties")
	if idx < 0 || idx+1 >= len(offline.Arguments) || offline.Arguments[idx+1] != "{}" {
		t.Errorf("离线账号的 --userProperties 应为 {}: %v", offline.Arguments)
	}
	if strings.Contains(strings.Join(offline.Arguments, " "), "preferredLanguage") {
		t.Error("离线账号不应带上用户属性")
	}
}
