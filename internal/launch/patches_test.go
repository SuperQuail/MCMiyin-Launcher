package launch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// patchesFabricManifest 造一份 HMCL 3.17 风格的根清单：基础游戏与 Fabric 加载器
// 分别写在 patches 的两个组件里，顶层没有 libraries / mainClass / arguments。
func patchesFabricManifest(id string) map[string]any {
	return map[string]any{
		"id":   id,
		"root": true,
		"patches": []any{
			map[string]any{
				"id":        "fabric",
				"version":   "0.16.10",
				"priority":  30000,
				"mainClass": "net.fabricmc.loader.impl.launch.knot.KnotClient",
				"libraries": []any{
					map[string]any{
						"name":      "net.fabricmc:fabric-loader:0.16.10",
						"downloads": map[string]any{"artifact": map[string]any{"path": "net/fabricmc/fabric-loader/0.16.10/fabric-loader-0.16.10.jar"}},
					},
				},
				"arguments": map[string]any{
					"jvm": []any{"-DFabricLoader=1"},
				},
			},
			map[string]any{
				"id":        "game",
				"version":   "1.20.1",
				"priority":  0,
				"mainClass": "net.minecraft.client.main.Main",
				"javaVersion": map[string]any{
					"component":    "java-runtime-gamma",
					"majorVersion": 17,
				},
				"assets":     "5",
				"assetIndex": map[string]any{"id": "5"},
				"arguments": map[string]any{
					"game": []any{
						"--username", "${auth_player_name}",
						"--version", "${version_name}",
						"--gameDir", "${game_directory}",
						map[string]any{
							"rules": []any{map[string]any{"action": "allow", "features": map[string]any{"has_custom_resolution": true}}},
							"value": []any{"--width", "${resolution_width}", "--height", "${resolution_height}"},
						},
					},
					"jvm": []any{
						"-Djava.library.path=${natives_directory}",
						"-cp", "${classpath}",
					},
				},
				"libraries": []any{
					map[string]any{
						"name":      "org.lwjgl:lwjgl:3.3.3",
						"downloads": map[string]any{"artifact": map[string]any{"path": "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar"}},
					},
					map[string]any{
						"name":      "org.lwjgl:lwjgl:3.3.3:natives-windows",
						"downloads": map[string]any{"artifact": map[string]any{"path": "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar"}},
					},
				},
			},
		},
	}
}

// writePatchesFabricGame 搭一个 HMCL 3.17 风格的 Fabric 实例（含客户端 jar、资源索引与库）。
func writePatchesFabricGame(t *testing.T) (*fakeGameDir, string) {
	t.Helper()
	g := newFakeGameDir(t)
	instanceID := "1.20.1-fabric"
	g.writeVersion(instanceID, patchesFabricManifest(instanceID))
	// 根清单的 jar 默认成实例 id：客户端 jar 在实例目录里。
	g.writeClientJar(instanceID)
	g.writeAssetIndex("5")
	g.writeLibrary("net/fabricmc/fabric-loader/0.16.10/fabric-loader-0.16.10.jar")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0",
		"lwjgl.dll":            "fake dll",
	})
	return g, instanceID
}

// TestPreparePatchesManifest 断言 HMCL 3.17 风格的 patches 清单能正常启动：
// 主类与库来自加载器组件、游戏版本取自 game 组件（自定义分辨率与日志配置都按它判断）、
// 加载器的库排在游戏库之前、客户端 jar 用实例自己的。
func TestPreparePatchesManifest(t *testing.T) {
	g, instanceID := writePatchesFabricGame(t)
	stubJava(t, java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"})

	plan, err := Prepare(&Options{
		GameDir:         g.root,
		InstanceID:      instanceID,
		Account:         Account{Name: "Steve"},
		LauncherVersion: "0.1.0",
		OS:              "windows",
		Arch:            "x86_64",
		WindowWidth:     1280,
		WindowHeight:    720,
	})
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.MainClass != "net.fabricmc.loader.impl.launch.knot.KnotClient" {
		t.Errorf("MainClass = %q，期望加载器 patch 的主类", plan.MainClass)
	}
	if plan.RequiredJavaMajor != 17 {
		t.Errorf("RequiredJavaMajor = %d，期望取自 game patch 的 javaVersion 17", plan.RequiredJavaMajor)
	}

	// classpath：加载器库在前、客户端 jar 在最后（客户端 jar 是实例自己的 jar）。
	loaderJar := filepath.Join(g.root, "libraries", "net", "fabricmc", "fabric-loader", "0.16.10", "fabric-loader-0.16.10.jar")
	lwjglJar := filepath.Join(g.root, "libraries", "org", "lwjgl", "lwjgl", "3.3.3", "lwjgl-3.3.3.jar")
	clientJar := filepath.Join(g.root, "versions", instanceID, instanceID+".jar")
	loaderIdx := indexOfArg(plan.Classpath, loaderJar)
	lwjglIdx := indexOfArg(plan.Classpath, lwjglJar)
	clientIdx := indexOfArg(plan.Classpath, clientJar)
	if loaderIdx < 0 || lwjglIdx < 0 || clientIdx < 0 {
		t.Fatalf("classpath 缺少条目：loader=%d lwjgl=%d client=%d（%v）", loaderIdx, lwjglIdx, clientIdx, plan.Classpath)
	}
	if loaderIdx > lwjglIdx {
		t.Errorf("加载器库应排在游戏库之前: %v", plan.Classpath)
	}
	if clientIdx != len(plan.Classpath)-1 {
		t.Errorf("客户端 jar 应排在 classpath 最后: %v", plan.Classpath)
	}

	// 加载器 patch 的 jvm 参数与游戏 patch 的 jvm 参数都保留（游戏在前、加载器在后）。
	if countArg(plan.Arguments, "-DFabricLoader=1") != 1 {
		t.Errorf("缺少加载器 patch 的 jvm 参数: %v", plan.Arguments)
	}
	if countArg(plan.Arguments, "-Djava.library.path="+plan.NativesDir) != 1 {
		t.Errorf("缺少游戏 patch 的 java.library.path: %v", plan.Arguments)
	}

	// 自定义分辨率按 game patch 的游戏版本（1.20.1）判断为支持。
	if got := argPairs(plan.Arguments, "--width"); len(got) != 1 || got[0] != "1280" {
		t.Errorf("--width = %v，期望 1280（游戏版本应识别为 1.20.1）", got)
	}
	if got := argPairs(plan.Arguments, "--height"); len(got) != 1 || got[0] != "720" {
		t.Errorf("--height = %v，期望 720", got)
	}
	for _, w := range plan.Warnings {
		if strings.Contains(w, "不支持自定义分辨率") {
			t.Errorf("不应出现自定义分辨率不支持的提示: %v", plan.Warnings)
		}
	}

	// 日志配置按 1.12 及以上的布局生成（游戏版本 1.20.1）。
	if plan.LogConfig != filepath.Join(g.root, "versions", instanceID, "log4j2.xml") {
		t.Fatalf("LogConfig = %q，期望实例目录的 log4j2.xml", plan.LogConfig)
	}
	data, err := os.ReadFile(plan.LogConfig)
	if err != nil {
		t.Fatalf("读取日志配置失败: %v", err)
	}
	if !strings.Contains(string(data), "nolookups") {
		t.Errorf("1.20.1 应使用 1.12 及以上布局（带 nolookups）: %s", data)
	}
}

// TestPreparePatchesManifestOverridesTopLevel 断言 patches 里的 mainClass 覆盖清单顶层
// 已写的同名值（非根清单保留顶层字段、patch 覆盖它写了的字段）。
func TestPreparePatchesManifestOverridesTopLevel(t *testing.T) {
	g := newFakeGameDir(t)
	instanceID := "1.20.1-patched"
	g.writeVersion(instanceID, map[string]any{
		"id":        instanceID,
		"mainClass": "top.level.Main",
		"javaVersion": map[string]any{
			"majorVersion": 17,
		},
		"assets":     "5",
		"assetIndex": map[string]any{"id": "5"},
		"arguments": map[string]any{
			"game": []any{"--username", "${auth_player_name}"},
			"jvm":  []any{"-cp", "${classpath}"},
		},
		"libraries": []any{
			map[string]any{
				"name":      "org.lwjgl:lwjgl:3.3.3",
				"downloads": map[string]any{"artifact": map[string]any{"path": "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar"}},
			},
			map[string]any{
				"name":      "org.lwjgl:lwjgl:3.3.3:natives-windows",
				"downloads": map[string]any{"artifact": map[string]any{"path": "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar"}},
			},
		},
		"patches": []any{
			map[string]any{
				"id":        "fabric",
				"priority":  30000,
				"mainClass": "net.fabricmc.loader.impl.launch.knot.KnotClient",
				"libraries": []any{
					map[string]any{
						"name":      "net.fabricmc:fabric-loader:0.16.10",
						"downloads": map[string]any{"artifact": map[string]any{"path": "net/fabricmc/fabric-loader/0.16.10/fabric-loader-0.16.10.jar"}},
					},
				},
			},
		},
	})
	g.writeClientJar(instanceID)
	g.writeAssetIndex("5")
	g.writeLibrary("net/fabricmc/fabric-loader/0.16.10/fabric-loader-0.16.10.jar")
	g.writeLibrary("org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3.jar")
	g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar", map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0",
		"lwjgl.dll":            "fake dll",
	})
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
	if plan.MainClass != "net.fabricmc.loader.impl.launch.knot.KnotClient" {
		t.Errorf("MainClass = %q，期望被 patch 覆盖", plan.MainClass)
	}
	if indexOfArg(plan.Classpath, filepath.Join(g.root, "libraries", "net", "fabricmc", "fabric-loader", "0.16.10", "fabric-loader-0.16.10.jar")) < 0 {
		t.Errorf("classpath 应含 patch 的加载器库: %v", plan.Classpath)
	}
	if indexOfArg(plan.Classpath, filepath.Join(g.root, "libraries", "org", "lwjgl", "lwjgl", "3.3.3", "lwjgl-3.3.3.jar")) < 0 {
		t.Errorf("classpath 应保留顶层 libraries 的库: %v", plan.Classpath)
	}
}
