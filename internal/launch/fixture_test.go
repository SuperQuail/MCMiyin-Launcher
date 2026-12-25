package launch

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// fakeGameDir 是用 t.TempDir 搭出来的假 .minecraft，所有测试都基于它离线运行。
type fakeGameDir struct {
	t    *testing.T
	root string
}

// newFakeGameDir 建一个空的假游戏目录。
func newFakeGameDir(t *testing.T) *fakeGameDir {
	t.Helper()
	return &fakeGameDir{t: t, root: t.TempDir()}
}

// writeFile 写一个相对 root 的文件（自动建目录）。
func (g *fakeGameDir) writeFile(rel string, data []byte) string {
	g.t.Helper()
	path := filepath.Join(g.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		g.t.Fatalf("建目录失败: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		g.t.Fatalf("写文件失败: %v", err)
	}
	return path
}

// writeVersion 把版本 JSON 写到 versions/<id>/<id>.json。
func (g *fakeGameDir) writeVersion(id string, v any) string {
	g.t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		g.t.Fatalf("序列化版本 JSON 失败: %v", err)
	}
	return g.writeFile("versions/"+id+"/"+id+".json", data)
}

// writeClientJar 造一个客户端 jar（内容无所谓，只要文件存在）。
func (g *fakeGameDir) writeClientJar(id string) string {
	g.t.Helper()
	return g.writeFile("versions/"+id+"/"+id+".jar", []byte("fake client jar"))
}

// writeLibrary 造一个依赖库 jar（内容无所谓，只要文件存在）。
func (g *fakeGameDir) writeLibrary(rel string) string {
	g.t.Helper()
	return g.writeFile("libraries/"+rel, []byte("fake library"))
}

// writeZip 造一个 zip 文件（用来模拟 natives 包）。
func (g *fakeGameDir) writeZip(rel string, entries map[string]string) string {
	g.t.Helper()
	path := filepath.Join(g.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		g.t.Fatalf("建目录失败: %v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		g.t.Fatalf("创建 zip 失败: %v", err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			g.t.Fatalf("写 zip 条目失败: %v", err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			g.t.Fatalf("写 zip 内容失败: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		g.t.Fatalf("关闭 zip 失败: %v", err)
	}
	return path
}

// writeAssetIndex 造一个资源索引文件。
func (g *fakeGameDir) writeAssetIndex(id string) string {
	g.t.Helper()
	return g.writeFile("assets/indexes/"+id+".json", []byte(`{"objects":{}}`))
}

// path 返回 root 下的绝对路径。
func (g *fakeGameDir) path(rel string) string {
	return filepath.Join(g.root, filepath.FromSlash(rel))
}

// stubJava 把 Java 探测替换成固定结果，返回恢复函数。
//
// Prepare 里的 Java 选择走 javaFindSuitable / javaVerify 两个包级变量，测试里替换掉
// 它们就不依赖本机装了什么 Java。
func stubJava(t *testing.T, j java.Java) {
	t.Helper()
	oldFind, oldVerify := javaFindSuitable, javaVerify
	javaFindSuitable = func(want java.Constraints, customPath string, extraDirs ...string) (java.Java, []java.Java, error) {
		return j, []java.Java{j}, nil
	}
	javaVerify = func(path string) (java.Java, error) {
		return j, nil
	}
	t.Cleanup(func() {
		javaFindSuitable, javaVerify = oldFind, oldVerify
	})
}

// legacyVersion1710 是 1.7.10 风格的版本 JSON（legacy minecraftArguments + 旧式 natives 映射）。
func legacyVersion1710() map[string]any {
	return map[string]any{
		"id":        "1.7.10",
		"type":      "release",
		"mainClass": "net.minecraft.client.main.Main",
		"minecraftArguments": "--username ${auth_player_name} --version ${version_name} " +
			"--gameDir ${game_directory} --assetsDir ${assets_root} --assetIndex ${assets_index_name} " +
			"--uuid ${auth_uuid} --accessToken ${auth_access_token} --userProperties ${user_properties} " +
			"--userType ${user_type}",
		"assets":     "1.7.10",
		"assetIndex": map[string]any{"id": "1.7.10"},
		"javaVersion": map[string]any{
			"component":    "jre-legacy",
			"majorVersion": 8,
		},
		"libraries": []any{
			map[string]any{
				"name": "com.mojang:netty:1.8.8",
				"downloads": map[string]any{
					"artifact": map[string]any{"path": "com/mojang/netty/1.8.8/netty-1.8.8.jar"},
				},
			},
			map[string]any{
				"name": "org.lwjgl.lwjgl:lwjgl:2.9.1",
				"downloads": map[string]any{
					"artifact": map[string]any{"path": "org/lwjgl/lwjgl/lwjgl/2.9.1/lwjgl-2.9.1.jar"},
				},
			},
			map[string]any{
				"name":    "org.lwjgl.lwjgl:lwjgl-platform:2.9.1",
				"natives": map[string]any{"windows": "natives-windows", "linux": "natives-linux", "osx": "natives-osx"},
				"extract": map[string]any{"exclude": []any{"META-INF/"}},
				"downloads": map[string]any{
					"classifiers": map[string]any{
						"natives-windows": map[string]any{"path": "org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-natives-windows.jar"},
						"natives-linux":   map[string]any{"path": "org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-natives-linux.jar"},
					},
				},
			},
		},
		"downloads": map[string]any{
			"client": map[string]any{"url": "https://example.invalid/client.jar", "size": 1},
		},
	}
}

// modernVersion1201 是 1.20.1 风格的版本 JSON（arguments + 现代 natives 库）。
func modernVersion1201() map[string]any {
	return map[string]any{
		"id":        "1.20.1",
		"type":      "release",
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
				"--assetsDir", "${assets_root}",
				"--assetIndex", "${assets_index_name}",
				"--uuid", "${auth_uuid}",
				"--accessToken", "${auth_access_token}",
				"--clientId", "${clientid}",
				"--xuid", "${auth_xuid}",
				"--userType", "${user_type}",
				"--versionType", "${version_type}",
				map[string]any{
					"rules": []any{map[string]any{"action": "allow", "features": map[string]any{"has_custom_resolution": true}}},
					"value": []any{"--width", "${resolution_width}", "--height", "${resolution_height}"},
				},
				map[string]any{
					"rules": []any{map[string]any{"action": "allow", "os": map[string]any{"name": "windows"}}},
					"value": "--win-only-flag",
				},
				map[string]any{
					"rules": []any{map[string]any{"action": "allow", "features": map[string]any{"is_demo": true}}},
					"value": []any{"--demo-world"},
				},
			},
			"jvm": []any{
				map[string]any{
					"rules": []any{map[string]any{"action": "allow", "os": map[string]any{"name": "windows", "version": "^10\\."}}},
					"value": []any{"-Dos.name=Windows 10", "-Dos.version=10.0"},
				},
				map[string]any{
					"rules": []any{map[string]any{"action": "allow", "os": map[string]any{"arch": "x86"}}},
					"value": []any{"-Xss1M"},
				},
				"-Djava.library.path=${natives_directory}",
				"-Dminecraft.launcher.brand=${launcher_name}",
				"-Dminecraft.launcher.version=${launcher_version}",
				"-cp",
				"${classpath}",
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
			map[string]any{
				"name":      "org.lwjgl:lwjgl:3.3.3:natives-windows-arm64",
				"downloads": map[string]any{"artifact": map[string]any{"path": "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows-arm64.jar"}},
				"rules":     []any{map[string]any{"action": "allow", "os": map[string]any{"arch": "arm64"}}},
			},
			map[string]any{
				"name":      "org.lwjgl:lwjgl:3.3.3:natives-windows-x86",
				"downloads": map[string]any{"artifact": map[string]any{"path": "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows-x86.jar"}},
				"rules":     []any{map[string]any{"action": "allow", "os": map[string]any{"arch": "x86"}}},
			},
			map[string]any{
				"name":      "org.lwjgl:lwjgl:3.3.3:natives-linux",
				"downloads": map[string]any{"artifact": map[string]any{"path": "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-linux.jar"}},
				"rules":     []any{map[string]any{"action": "allow", "os": map[string]any{"name": "linux"}}},
			},
		},
		"downloads": map[string]any{
			"client": map[string]any{"url": "https://example.invalid/client.jar", "size": 1},
		},
	}
}
