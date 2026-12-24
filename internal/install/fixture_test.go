package install

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// 测试固定数据（全部使用真实域名，以便覆盖镜像改写）。
const (
	testVersionID    = "1.20.1"
	testAssetIndexID = "5"

	urlVersionJSON = "https://piston-meta.mojang.com/v1/packages/aaa/1.20.1.json"
	urlClientJar   = "https://piston-data.mojang.com/v1/objects/bbb/client.jar"
	urlAssetIndex  = "https://piston-meta.mojang.com/v1/packages/ccc/5.json"

	libPathCommon = "com/example/common/1.0/common-1.0.jar"
	libPathNative = "com/example/native/1.0/native-1.0.jar"
	libPathOther  = "com/example/other/1.0/other-1.0.jar"

	nativesEntryName  = "test-native.dll"
	nativesNestedName = "sub/dir/helper.dll"
	nativesMetaName   = "META-INF/MANIFEST.MF"
	nativesExcluded   = "excluded/secret.txt"

	// 现代格式原生库解压出来的文件。
	modernNativesEntryName = "modern-native.dll"

	// 纯 natives 库（1.7.10 的 lwjgl-platform 那种）解压出来的文件。
	pureNativesEntryName = "pure-native.dll"
)

// zipEntry 是构造测试用 zip 的一条内容。
type zipEntry struct {
	name string
	body string
}

// jarBytes 把一段文本打成最小的 jar（单条目 zip）。
//
// 测试里的 jar 文件（客户端 jar、依赖库、natives 包）都必须是合法的 zip 包：
// 补全打开完整性校验时会校验 zip 结构，裸文本会被当成损坏文件重下。
func jarBytes(t *testing.T, name, body string) []byte {
	t.Helper()
	return buildZip(t, []zipEntry{{name, body}})
}

// buildZip 按给定条目打一个内存 zip。
func buildZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatalf("创建 zip 条目 %q 失败: %v", e.name, err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatalf("写入 zip 条目 %q 失败: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	return buf.Bytes()
}

// fixture 是一套最小可用的原版安装数据：一个通用库、一个带 natives 映射的老式库、
// 一个 classifiers 键的老式原生库、一个纯 natives 库（没有 artifact，只有 classifiers
// 与 natives 映射）、一个现代格式（1.19+）原生库、两个被 rules 排除的异平台库，
// 两个资源对象，一个客户端 jar。
type fixture struct {
	gameDir string
	fetcher *fakeFetcher
	version string
	hostOS  string
	otherOS string // 非当前平台的系统名

	classifier string // 当前平台的 natives 分类器名

	// 现代写法（1.19+）里的平台名：windows / macos / linux（与 rules 的 osx 不同）。
	modernNativeOS string
	otherNativeOS  string

	clientJar     []byte
	commonLib     []byte
	nativeLib     []byte
	otherLib      []byte
	nativesZip    []byte
	assetIndex    []byte
	assetContents map[string][]byte // hash → 内容
	assetHashes   []string          // 升序
	versionJSON   []byte
	manifestJSON  []byte

	// 现代格式原生库（没有 natives 字段，靠 artifact 的分类器 / 文件名认出）。
	modernNativesZip     []byte
	modernOtherZip       []byte
	libPathModernNatives string
	libPathModernOther   string
	urlModernNatives     string
	urlModernOther       string

	// classifiers 键的老式原生库（downloads.classifiers 直接以 natives-<平台> 为键）。
	classifierNativeArtifact    []byte
	classifierNativeZip         []byte
	libPathClassifierNative     string
	libPathClassifierNativeZip  string
	urlClassifierNativeArtifact string
	urlClassifierNativeZip      string

	// 纯 natives 库（没有 artifact，只有 downloads.classifiers + natives 映射）：
	// 1.7.10 的 org.lwjgl.lwjgl:lwjgl-platform:2.9.1 就是这个形状。按 Maven 坐标推断出的
	// artifact 地址并不存在（官方与镜像都是 404），因此不能请求它。
	pureNativesZip        []byte
	libPathPureNatives    string
	urlPureNatives        string
	urlPureNativesFakeJar string

	// 供断言使用的 URL。
	urlCommonLib  string
	urlNativeLib  string
	urlOtherLib   string
	urlNativesZip string
}

// modernNativeOS 把 rules 里的系统名（osx）换成现代 natives 分类器用的名字（macos）。
func modernNativeOS(platform string) string {
	if platform == osOSX {
		return "macos"
	}
	return platform
}

// newFixture 构造测试数据并登记到假下载器里。
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		gameDir:       filepath.Join(t.TempDir(), ".minecraft"),
		fetcher:       newFakeFetcher(),
		version:       testVersionID,
		hostOS:        hostOS(),
		assetContents: map[string][]byte{},
	}
	f.otherOS = "windows"
	if f.hostOS == "windows" {
		f.otherOS = "osx"
	}
	f.classifier = "natives-" + f.hostOS
	f.modernNativeOS = modernNativeOS(f.hostOS)
	f.otherNativeOS = modernNativeOS(f.otherOS)

	// —— 客户端 jar ——
	f.clientJar = jarBytes(t, "client.txt", "client-jar-content")
	f.fetcher.set(urlClientJar, f.clientJar)

	// —— 依赖库 ——
	f.commonLib = jarBytes(t, "common.txt", "common-lib-content")
	f.nativeLib = jarBytes(t, "native.txt", "native-lib-content")
	f.otherLib = jarBytes(t, "other.txt", "other-os-lib-content")
	f.nativesZip = buildZip(t, []zipEntry{
		{nativesMetaName, "Manifest-Version: 1.0"},
		{"META-INF/extra.txt", "meta"},
		{nativesExcluded, "should-not-be-extracted"},
		{nativesEntryName, "native-bytes"},
		{nativesNestedName, "nested-bytes"},
	})

	f.urlCommonLib = DefaultLibraryBase + libPathCommon
	f.urlNativeLib = DefaultLibraryBase + libPathNative
	f.urlOtherLib = DefaultLibraryBase + libPathOther
	f.urlNativesZip = DefaultLibraryBase + "com/example/native/1.0/native-1.0-" + f.classifier + ".jar"
	f.fetcher.set(f.urlCommonLib, f.commonLib)
	f.fetcher.set(f.urlNativeLib, f.nativeLib)
	f.fetcher.set(f.urlOtherLib, f.otherLib)
	f.fetcher.set(f.urlNativesZip, f.nativesZip)

	// —— 现代格式原生库（1.19+）：普通库条目，靠 artifact 的分类器 / 文件名认出 ——
	f.modernNativesZip = buildZip(t, []zipEntry{
		{nativesMetaName, "Manifest-Version: 1.0"},
		{modernNativesEntryName, "modern-native-bytes"},
	})
	f.modernOtherZip = buildZip(t, []zipEntry{
		{modernNativesEntryName, "other-os-native-bytes"},
	})
	f.libPathModernNatives = "com/example/modern/1.0/modern-1.0-natives-" + f.modernNativeOS + ".jar"
	f.libPathModernOther = "com/example/modern-other/1.0/modern-other-1.0-natives-" + f.otherNativeOS + ".jar"
	f.urlModernNatives = DefaultLibraryBase + f.libPathModernNatives
	f.urlModernOther = DefaultLibraryBase + f.libPathModernOther
	f.fetcher.set(f.urlModernNatives, f.modernNativesZip)
	f.fetcher.set(f.urlModernOther, f.modernOtherZip)

	// —— classifiers 键的老式原生库 ——
	f.classifierNativeArtifact = jarBytes(t, "classifier-native.txt", "classifier-native-artifact")
	f.classifierNativeZip = buildZip(t, []zipEntry{
		{nativesMetaName, "Manifest-Version: 1.0"},
		{"classifier-native.dll", "classifier-native-bytes"},
	})
	f.libPathClassifierNative = "com/example/classifier-native/1.0/classifier-native-1.0.jar"
	f.libPathClassifierNativeZip = "com/example/classifier-native/1.0/classifier-native-1.0-" + f.classifier + ".jar"
	f.urlClassifierNativeArtifact = DefaultLibraryBase + f.libPathClassifierNative
	f.urlClassifierNativeZip = DefaultLibraryBase + f.libPathClassifierNativeZip
	f.fetcher.set(f.urlClassifierNativeArtifact, f.classifierNativeArtifact)
	f.fetcher.set(f.urlClassifierNativeZip, f.classifierNativeZip)

	// —— 纯 natives 库：只有 classifiers + natives 映射，没有 artifact ——
	f.pureNativesZip = buildZip(t, []zipEntry{
		{nativesMetaName, "Manifest-Version: 1.0"},
		{pureNativesEntryName, "pure-native-bytes"},
	})
	f.libPathPureNatives = "org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-" + f.classifier + ".jar"
	f.urlPureNatives = DefaultLibraryBase + f.libPathPureNatives
	// 假 artifact 地址：若安装器按 Maven 坐标推断就会请求它（真实环境中是 404）。
	f.urlPureNativesFakeJar = DefaultLibraryBase + "org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1.jar"
	f.fetcher.set(f.urlPureNatives, f.pureNativesZip)

	// —— 资源索引与资源对象 ——
	objects := map[string]assetObject{}
	for i, name := range []string{"minecraft/test/a.txt", "minecraft/test/b.txt"} {
		body := []byte(fmt.Sprintf("asset-content-%d", i))
		hash := sha1HexOf(body)
		f.assetContents[hash] = body
		f.assetHashes = append(f.assetHashes, hash)
		objects[name] = assetObject{Hash: hash, Size: int64(len(body))}
		f.fetcher.set(DefaultAssetBase+hash[:2]+"/"+hash, body)
	}
	sort.Strings(f.assetHashes)
	f.assetIndex = mustMarshal(t, assetIndexFile{Objects: objects})
	f.fetcher.set(urlAssetIndex, f.assetIndex)

	// —— 版本描述文件 ——
	v := versionJSON{
		ID:        testVersionID,
		Type:      "release",
		MainClass: "net.minecraft.client.main.Main",
		Assets:    testAssetIndexID,
		AssetIndex: assetIndexInfo{
			ID:        testAssetIndexID,
			URL:       urlAssetIndex,
			SHA1:      sha1HexOf(f.assetIndex),
			Size:      int64(len(f.assetIndex)),
			TotalSize: int64(len(f.assetContents)),
		},
	}
	v.Downloads.Client = downloadInfo{
		URL:  urlClientJar,
		SHA1: sha1HexOf(f.clientJar),
		Size: int64(len(f.clientJar)),
	}
	v.Libraries = []library{
		{
			// artifact.url 留空：应当用 name 推导 Maven 路径走 libraries.minecraft.net。
			Name: "com.example:common:1.0",
			Downloads: libraryDownloads{Artifact: &downloadInfo{
				Path: libPathCommon,
				SHA1: sha1HexOf(f.commonLib),
				Size: int64(len(f.commonLib)),
			}},
		},
		{
			// 带 natives 映射的库：artifact 与分类器包都要下载，分类器包还要解压。
			Name: "com.example:native:1.0",
			Downloads: libraryDownloads{
				Artifact: &downloadInfo{
					Path: libPathNative,
					URL:  f.urlNativeLib,
					SHA1: sha1HexOf(f.nativeLib),
					Size: int64(len(f.nativeLib)),
				},
				Classifiers: map[string]downloadInfo{
					f.classifier: {
						Path: "com/example/native/1.0/native-1.0-" + f.classifier + ".jar",
						URL:  f.urlNativesZip,
						SHA1: sha1HexOf(f.nativesZip),
						Size: int64(len(f.nativesZip)),
					},
				},
			},
			Natives: map[string]string{f.hostOS: f.classifier},
			Extract: &extractRules{Exclude: []string{"excluded/", "META-INF/"}},
		},
		{
			// 只允许在别的平台上用：当前平台应当被 rules 排除。
			Name: "com.example:other:1.0",
			Rules: []rule{{
				Action: actionAllow,
				OS:     &ruleOS{Name: f.otherOS},
			}},
			Downloads: libraryDownloads{Artifact: &downloadInfo{
				Path: libPathOther,
				URL:  f.urlOtherLib,
				SHA1: sha1HexOf(f.otherLib),
				Size: int64(len(f.otherLib)),
			}},
		},
		{
			// 老式但不用 natives 映射：downloads.classifiers 直接以当前平台的
			// natives 描述符为键。
			Name: "com.example:classifier-native:1.0",
			Downloads: libraryDownloads{
				Artifact: &downloadInfo{
					Path: f.libPathClassifierNative,
					URL:  f.urlClassifierNativeArtifact,
					SHA1: sha1HexOf(f.classifierNativeArtifact),
					Size: int64(len(f.classifierNativeArtifact)),
				},
				Classifiers: map[string]downloadInfo{
					f.classifier: {
						Path: f.libPathClassifierNativeZip,
						URL:  f.urlClassifierNativeZip,
						SHA1: sha1HexOf(f.classifierNativeZip),
						Size: int64(len(f.classifierNativeZip)),
					},
				},
			},
		},
		{
			// 纯 natives 库：没有 downloads.artifact，只有 natives 映射与 classifiers。
			// libraries 阶段必须跳过它（按 Maven 坐标推断出的 jar 并不存在，会 404），
			// 由 natives 阶段按当前平台的分类器下载并解压。
			Name:    "org.lwjgl.lwjgl:lwjgl-platform:2.9.1",
			Natives: map[string]string{f.hostOS: f.classifier},
			Downloads: libraryDownloads{Classifiers: map[string]downloadInfo{
				f.classifier: {
					Path: f.libPathPureNatives,
					URL:  f.urlPureNatives,
					SHA1: sha1HexOf(f.pureNativesZip),
					Size: int64(len(f.pureNativesZip)),
				},
			}},
			Extract: &extractRules{Exclude: []string{"META-INF/"}},
		},
		{
			// 现代格式（1.19+）：没有 natives 字段，artifact 的分类器就是 natives-<平台>。
			Name: "com.example:modern:1.0:natives-" + f.modernNativeOS,
			Rules: []rule{{
				Action: actionAllow,
				OS:     &ruleOS{Name: f.hostOS},
			}},
			Downloads: libraryDownloads{Artifact: &downloadInfo{
				Path: f.libPathModernNatives,
				URL:  f.urlModernNatives,
				SHA1: sha1HexOf(f.modernNativesZip),
				Size: int64(len(f.modernNativesZip)),
			}},
		},
		{
			// 现代格式，但只允许在别的平台上用：当前平台既不该下也不该解压。
			Name: "com.example:modern-other:1.0:natives-" + f.otherNativeOS,
			Rules: []rule{{
				Action: actionAllow,
				OS:     &ruleOS{Name: f.otherOS},
			}},
			Downloads: libraryDownloads{Artifact: &downloadInfo{
				Path: f.libPathModernOther,
				URL:  f.urlModernOther,
				SHA1: sha1HexOf(f.modernOtherZip),
				Size: int64(len(f.modernOtherZip)),
			}},
		},
	}
	f.versionJSON = mustMarshal(t, v)
	f.fetcher.set(urlVersionJSON, f.versionJSON)

	// —— 版本清单 ——
	manifest := manifestFile{
		Latest: LatestVersions{Release: testVersionID, Snapshot: "24w99a"},
		Versions: []manifestEntry{
			{
				ID:              testVersionID,
				Type:            "release",
				URL:             urlVersionJSON,
				Time:            "2024-06-13T12:00:00+00:00",
				ReleaseTime:     "2024-06-13T12:00:00+00:00",
				SHA1:            sha1HexOf(f.versionJSON),
				ComplianceLevel: 1,
			},
			{
				ID:              "1.19.4",
				Type:            "release",
				URL:             "https://piston-meta.mojang.com/v1/packages/ddd/1.19.4.json",
				ReleaseTime:     "2023-03-14T12:00:00+00:00",
				SHA1:            "0000000000000000000000000000000000000000",
				ComplianceLevel: 1,
			},
			{
				ID:              "24w99a",
				Type:            "snapshot",
				URL:             "https://piston-meta.mojang.com/v1/packages/eee/24w99a.json",
				ReleaseTime:     "2024-12-01T12:00:00+00:00",
				SHA1:            "1111111111111111111111111111111111111111",
				ComplianceLevel: 1,
			},
		},
	}
	f.manifestJSON = mustMarshal(t, manifest)
	f.fetcher.set(ManifestURL, f.manifestJSON)

	return f
}

// newInstaller 用当前 fixture 造一个安装器。
func (f *fixture) newInstaller(opts Options) *Installer {
	return NewInstaller(f.gameDir, f.fetcher, opts)
}

// setVersionJSON 换掉版本描述文件，并同步更新清单里的 sha1（只留目标版本一条）。
func (f *fixture) setVersionJSON(t *testing.T, raw []byte) {
	t.Helper()
	f.versionJSON = raw
	f.fetcher.set(urlVersionJSON, raw)
	f.fetcher.set(ManifestURL, mustMarshal(t, manifestFile{
		Latest: LatestVersions{Release: testVersionID, Snapshot: "24w99a"},
		Versions: []manifestEntry{{
			ID:          testVersionID,
			Type:        "release",
			URL:         urlVersionJSON,
			ReleaseTime: "2024-06-13T12:00:00+00:00",
			SHA1:        sha1HexOf(raw),
		}},
	}))
}

// useLibraries 用给定的库列表重造版本描述文件（客户端 jar 与当前资源索引照旧），
// 方便测试自己控制依赖库的数量与内容。
func (f *fixture) useLibraries(t *testing.T, libs []library) {
	t.Helper()
	v := versionJSON{
		ID:        testVersionID,
		Type:      "release",
		MainClass: "net.minecraft.client.main.Main",
		Assets:    testAssetIndexID,
		AssetIndex: assetIndexInfo{
			ID:   testAssetIndexID,
			URL:  urlAssetIndex,
			SHA1: sha1HexOf(f.assetIndex),
			Size: int64(len(f.assetIndex)),
		},
		Libraries: libs,
	}
	v.Downloads.Client = downloadInfo{
		URL:  urlClientJar,
		SHA1: sha1HexOf(f.clientJar),
		Size: int64(len(f.clientJar)),
	}
	f.setVersionJSON(t, mustMarshal(t, v))
}

// setAssetIndex 换掉资源索引内容，并同步更新版本描述文件里的 sha1。
func (f *fixture) setAssetIndex(t *testing.T, raw []byte) {
	t.Helper()
	f.assetIndex = raw
	f.fetcher.set(urlAssetIndex, raw)
	v := versionJSON{
		ID:        testVersionID,
		Type:      "release",
		MainClass: "net.minecraft.client.main.Main",
		Assets:    testAssetIndexID,
		AssetIndex: assetIndexInfo{
			ID:   testAssetIndexID,
			URL:  urlAssetIndex,
			SHA1: sha1HexOf(raw),
			Size: int64(len(raw)),
		},
	}
	v.Downloads.Client = downloadInfo{
		URL:  urlClientJar,
		SHA1: sha1HexOf(f.clientJar),
		Size: int64(len(f.clientJar)),
	}
	f.setVersionJSON(t, mustMarshal(t, v))
}

// setLogging 给当前版本描述文件加上 logging.client 段，其余字段保持不变。
func (f *fixture) setLogging(t *testing.T, info loggingInfo) {
	t.Helper()
	var v versionJSON
	if err := json.Unmarshal(f.versionJSON, &v); err != nil {
		t.Fatalf("解析版本描述文件失败: %v", err)
	}
	v.Logging = map[string]loggingInfo{"client": info}
	f.setVersionJSON(t, mustMarshal(t, v))
}

// path 返回 .minecraft 下的绝对路径（参数用 '/' 分隔）。
func (f *fixture) path(rel string) string {
	return filepath.Join(f.gameDir, filepath.FromSlash(rel))
}

// mustMarshal 把值序列化成缩进 JSON，失败时终止测试。
func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("序列化测试数据失败: %v", err)
	}
	return data
}

// readFile 读取文件内容，失败时终止测试。
func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return data
}

// assertFile 断言文件存在且内容一致。
func assertFile(t *testing.T, path string, want []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("期望文件存在但读取失败: %s（%v）", path, err)
	}
	if !bytes.Equal(data, want) {
		t.Fatalf("文件 %s 内容不符：期望 %q，实际 %q", path, want, string(data))
	}
}

// assertNoFile 断言文件/目录不存在。
func assertNoFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("期望 %s 不存在，但它确实存在", path)
	} else if !os.IsNotExist(err) {
		t.Fatalf("检查 %s 失败: %v", path, err)
	}
}
