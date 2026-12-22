package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstallVersionLayout 走完整条安装流水线，并断言 .minecraft 下的文件树。
func TestInstallVersionLayout(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	rec := &progressRecorder{}

	if err := inst.InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	// 版本描述文件与客户端 jar。
	assertFile(t, f.path("versions/1.20.1/1.20.1.json"), f.versionJSON)
	assertFile(t, f.path("versions/1.20.1/1.20.1.jar"), f.clientJar)

	// 依赖库（含 natives 分类器包），被 rules 排除的那个不应出现。
	assertFile(t, f.path("libraries/"+libPathCommon), f.commonLib)
	assertFile(t, f.path("libraries/"+libPathNative), f.nativeLib)
	assertFile(t, f.path("libraries/com/example/native/1.0/native-1.0-"+f.classifier+".jar"), f.nativesZip)
	assertNoFile(t, f.path("libraries/"+libPathOther))
	if f.fetcher.requested(f.urlOtherLib) {
		t.Fatal("被 rules 排除的依赖库不应发起下载")
	}

	// natives 解压结果：只留该留的。
	nativesDir := f.path("versions/1.20.1/natives")
	assertFile(t, filepath.Join(nativesDir, "test-native.dll"), []byte("native-bytes"))
	assertFile(t, filepath.Join(nativesDir, "sub", "dir", "helper.dll"), []byte("nested-bytes"))
	assertNoFile(t, filepath.Join(nativesDir, "META-INF"))
	assertNoFile(t, filepath.Join(nativesDir, "excluded"))

	// 资源索引与资源对象。
	assertFile(t, f.path("assets/indexes/5.json"), f.assetIndex)
	if len(f.assetHashes) != 2 {
		t.Fatalf("测试数据应当有 2 个资源对象，实际 %d 个", len(f.assetHashes))
	}
	for _, hash := range f.assetHashes {
		assertFile(t, f.path("assets/objects/"+hash[:2]+"/"+hash), f.assetContents[hash])
	}

	// 版本清单缓存。
	assertFile(t, f.path("versions/.manifest.json"), f.manifestJSON)
}

// TestInstallVersionFetcherArguments 检查传给 Fetcher 的 sha1 与目标路径。
func TestInstallVersionFetcherArguments(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	clientCalls := f.fetcher.callsFor(urlClientJar)
	if len(clientCalls) != 1 {
		t.Fatalf("客户端 jar 应当只下载 1 次，实际 %d 次", len(clientCalls))
	}
	if clientCalls[0].SHA1 != sha1HexOf(f.clientJar) {
		t.Fatalf("客户端 jar 的 sha1 传错了: %s", clientCalls[0].SHA1)
	}
	if clientCalls[0].Dest != f.path("versions/1.20.1/1.20.1.jar") {
		t.Fatalf("客户端 jar 的目标路径不对: %s", clientCalls[0].Dest)
	}
	if clientCalls[0].Progress == 0 {
		t.Fatal("客户端 jar 阶段应当把字节进度透传给调用方")
	}

	// 版本 JSON 的 sha1 来自清单。
	versionCalls := f.fetcher.callsFor(urlVersionJSON)
	if len(versionCalls) != 1 || versionCalls[0].SHA1 != sha1HexOf(f.versionJSON) {
		t.Fatalf("版本 JSON 应当用清单里的 sha1 下载，实际调用: %+v", versionCalls)
	}

	// artifact.url 为空时走 name 推导出的 Maven 地址。
	commonCalls := f.fetcher.callsFor(f.urlCommonLib)
	if len(commonCalls) != 1 {
		t.Fatalf("通用库应当按 Maven 路径推导地址下载，实际 %d 次", len(commonCalls))
	}
	if commonCalls[0].Dest != f.path("libraries/"+libPathCommon) {
		t.Fatalf("依赖库的目标路径不对: %s", commonCalls[0].Dest)
	}

	// 资源对象：URL 与 sha1 都是 hash 本身。
	for _, hash := range f.assetHashes {
		url := DefaultAssetBase + hash[:2] + "/" + hash
		calls := f.fetcher.callsFor(url)
		if len(calls) != 1 {
			t.Fatalf("资源对象 %s 应当下载 1 次，实际 %d 次", hash, len(calls))
		}
		if calls[0].SHA1 != hash {
			t.Fatalf("资源对象的 sha1 应当是 hash 本身: %s", calls[0].SHA1)
		}
	}
}

// TestInstallVersionProgress 检查进度事件的阶段顺序与最终状态。
func TestInstallVersionProgress(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	rec := &progressRecorder{}
	if err := inst.InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	want := []string{
		StageManifest, StageVersion, StageClient,
		StageLibraries, StageNatives, StageAssets, StageDone,
	}
	got := rec.stages()
	if len(got) != len(want) {
		t.Fatalf("阶段顺序不符：期望 %v，实际 %v", want, got)
	}
	for idx := range want {
		if got[idx] != want[idx] {
			t.Fatalf("第 %d 个阶段不符：期望 %q，实际 %q", idx+1, want[idx], got[idx])
		}
	}

	// 每条事件都要带版本号与中文短语。
	for _, e := range rec.all() {
		if e.Version != testVersionID {
			t.Fatalf("事件缺少版本号: %+v", e)
		}
		if strings.TrimSpace(e.Message) == "" {
			t.Fatalf("事件缺少提示文案: %+v", e)
		}
		if e.Done < 0 || e.Total < 0 || e.Done > e.Total {
			t.Fatalf("进度数值不合理: %+v", e)
		}
	}

	// 收尾事件。
	last := rec.last(t)
	if last.Stage != StageDone || last.Message != "安装完成" || last.Done != 1 || last.Total != 1 {
		t.Fatalf("最后一条事件应当是 done 1/1，实际 %+v", last)
	}

	// 依赖库：4 个（通用库 + 老式 natives 库 + classifiers 键原生库 + 现代原生库），
	// 不含两个被 rules 排除的异平台库，也不含纯 natives 库（它交给 natives 阶段）。
	libEvents := rec.ofStage(StageLibraries)
	libLast := libEvents[len(libEvents)-1]
	if libLast.Done != 4 || libLast.Total != 4 {
		t.Fatalf("依赖库进度应当是 4/4，实际 %+v", libLast)
	}
	foundMsg := false
	for _, e := range libEvents {
		if e.Message == "下载依赖库 1/4" || e.Message == "下载依赖库 4/4" {
			foundMsg = true
		}
	}
	if !foundMsg {
		t.Fatalf("依赖库进度文案应当形如「下载依赖库 1/4」，实际 %+v", libEvents)
	}

	// natives：4 个（老式分类器包 + classifiers 键分类器包 + 纯 natives 库 + 现代原生库）。
	nativeEvents := rec.ofStage(StageNatives)
	nativeLast := nativeEvents[len(nativeEvents)-1]
	if nativeLast.Done != 4 || nativeLast.Total != 4 {
		t.Fatalf("natives 进度应当是 4/4，实际 %+v", nativeLast)
	}

	// 资源：2 个对象。
	assetEvents := rec.ofStage(StageAssets)
	assetLast := assetEvents[len(assetEvents)-1]
	if assetLast.Done != 2 || assetLast.Total != 2 {
		t.Fatalf("资源进度应当是 2/2，实际 %+v", assetLast)
	}
	hasAssetMsg := false
	for _, e := range assetEvents {
		if e.Message == "下载资源文件 2/2" {
			hasAssetMsg = true
		}
	}
	if !hasAssetMsg {
		t.Fatalf("资源进度文案应当形如「下载资源文件 2/2」，实际 %+v", assetEvents)
	}
}

// TestInstallVersionUnknownVersion 版本不存在时给出明确的中文错误。
func TestInstallVersionUnknownVersion(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	err := inst.InstallVersion(context.Background(), "9.9.9", nil)
	if err == nil {
		t.Fatal("版本不存在时应当返回错误")
	}
	if !strings.Contains(err.Error(), "9.9.9") || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("错误信息应当明确指出找不到该版本，实际: %v", err)
	}
	assertNoFile(t, f.path("versions/9.9.9"))
}

// TestInstallVersionBadVersionJSON 版本描述文件解析失败时返回中文错误。
func TestInstallVersionBadVersionJSON(t *testing.T) {
	f := newFixture(t)
	f.setVersionJSON(t, []byte("{ 这不是 JSON"))

	inst := f.newInstaller(Options{})
	err := inst.InstallVersion(context.Background(), testVersionID, nil)
	if err == nil {
		t.Fatal("版本描述文件损坏时应当返回错误")
	}
	if !strings.Contains(err.Error(), "解析版本描述文件") {
		t.Fatalf("错误信息应当说明解析失败，实际: %v", err)
	}
}

// TestInstallVersionMissingClient 版本 JSON 里没有客户端下载地址。
func TestInstallVersionMissingClient(t *testing.T) {
	f := newFixture(t)
	v := versionJSON{ID: testVersionID, Type: "release"}
	f.setVersionJSON(t, mustMarshal(t, v))

	inst := f.newInstaller(Options{})
	err := inst.InstallVersion(context.Background(), testVersionID, nil)
	if err == nil || !strings.Contains(err.Error(), "客户端") {
		t.Fatalf("应当报缺少客户端下载地址，实际: %v", err)
	}
}

// TestInstallVersionContextCanceled 取消的 ctx 应当返回 ctx.Err()。
func TestInstallVersionContextCanceled(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := inst.InstallVersion(ctx, testVersionID, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后应当返回 context.Canceled，实际: %v", err)
	}

	// 中途取消：清单阶段之后就掐掉。
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	rec := &progressRecorder{}
	err = inst.InstallVersion(ctx2, testVersionID, func(p StageProgress) {
		rec.add(p)
		if p.Stage == StageClient {
			cancel2()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("中途取消后应当返回 context.Canceled，实际: %v", err)
	}
	if rec.last(t).Stage == StageDone {
		t.Fatal("中途取消不应走到 done 阶段")
	}
}

// TestInstallVersionWithoutAssetIndex 没有资源索引的版本应当跳过资源阶段。
func TestInstallVersionWithoutAssetIndex(t *testing.T) {
	f := newFixture(t)
	// 清掉版本 JSON 里的 assetIndex 与 libraries。
	f.setVersionJSON(t, []byte(`{"id":"1.20.1","type":"release","downloads":{"client":{"url":"`+
		urlClientJar+`","sha1":"`+sha1HexOf(f.clientJar)+`"}},"libraries":[]}`))

	inst := f.newInstaller(Options{})
	rec := &progressRecorder{}
	if err := inst.InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	assetEvents := rec.ofStage(StageAssets)
	if len(assetEvents) == 0 || assetEvents[0].Total != 0 {
		t.Fatalf("没有资源索引时应当发一条不确定进度的提示，实际 %+v", assetEvents)
	}
	if rec.last(t).Stage != StageDone {
		t.Fatalf("最后应当是 done 阶段，实际 %+v", rec.last(t))
	}
	assertNoFile(t, f.path("assets"))
}

// TestInstallerValidation 检查参数校验的错误路径。
func TestInstallerValidation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	if err := NewInstaller(f.gameDir, nil, Options{}).InstallVersion(ctx, testVersionID, nil); err == nil {
		t.Fatal("Fetcher 为空时应当报错")
	} else if !strings.Contains(err.Error(), "下载器") {
		t.Fatalf("错误信息应当说明缺少下载器，实际: %v", err)
	}

	if err := NewInstaller("", f.fetcher, Options{}).InstallVersion(ctx, testVersionID, nil); err == nil {
		t.Fatal("游戏目录为空时应当报错")
	} else if !strings.Contains(err.Error(), "游戏目录") {
		t.Fatalf("错误信息应当说明缺少游戏目录，实际: %v", err)
	}

	if err := f.newInstaller(Options{}).InstallVersion(ctx, "  ", nil); err == nil {
		t.Fatal("版本 id 为空时应当报错")
	}

	for _, bad := range []string{"../evil", "a/b", `a\b`, "C:evil"} {
		err := f.newInstaller(Options{}).InstallVersion(ctx, bad, nil)
		if err == nil {
			t.Fatalf("非法版本 id %q 应当被拒绝", bad)
		}
		if !strings.Contains(err.Error(), "非法") {
			t.Fatalf("错误信息应当说明 id 非法，实际: %v", err)
		}
	}

	var nilInstaller *Installer
	if err := nilInstaller.InstallVersion(ctx, testVersionID, nil); err == nil {
		t.Fatal("空安装器应当报错")
	}
}

// TestInstallVersionIsResumable 重复安装同一版本应当幂等（覆盖已有文件）。
func TestInstallVersionIsResumable(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	ctx := context.Background()
	if err := inst.InstallVersion(ctx, testVersionID, nil); err != nil {
		t.Fatalf("第一次安装失败: %v", err)
	}
	if err := inst.InstallVersion(ctx, testVersionID, nil); err != nil {
		t.Fatalf("第二次安装失败: %v", err)
	}
	assertFile(t, f.path("versions/1.20.1/1.20.1.jar"), f.clientJar)
	assertFile(t, f.path("versions/1.20.1/natives/test-native.dll"), []byte("native-bytes"))
}

// TestInstallVersionCreatesGameDir 游戏目录不存在时应当自动创建。
func TestInstallVersionCreatesGameDir(t *testing.T) {
	f := newFixture(t)
	f.gameDir = filepath.Join(t.TempDir(), "深", "层级", ".minecraft")
	inst := f.newInstaller(Options{})
	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if info, err := os.Stat(f.path("versions/1.20.1/1.20.1.jar")); err != nil || info.IsDir() {
		t.Fatalf("客户端 jar 未创建: %v", err)
	}
}

// TestInstallVersionAssetsErrors 资源阶段的错误路径。
func TestInstallVersionAssetsErrors(t *testing.T) {
	t.Run("资源索引解析失败", func(t *testing.T) {
		f := newFixture(t)
		f.setAssetIndex(t, []byte("这不是 JSON"))
		err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil)
		if err == nil || !strings.Contains(err.Error(), "解析资源索引") {
			t.Fatalf("应当报资源索引解析失败，实际: %v", err)
		}
	})

	t.Run("资源对象 hash 非法", func(t *testing.T) {
		for _, bad := range []string{"zz", "", "ab/cd", ".."} {
			f := newFixture(t)
			f.setAssetIndex(t, mustMarshal(t, assetIndexFile{Objects: map[string]assetObject{
				"minecraft/bad.txt": {Hash: bad, Size: 1},
			}}))
			err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil)
			if err == nil || !strings.Contains(err.Error(), "hash") {
				t.Fatalf("hash %q 应当被拒绝，实际: %v", bad, err)
			}
		}
	})

	t.Run("资源对象下载失败", func(t *testing.T) {
		f := newFixture(t)
		f.fetcher.failPrefix(DefaultAssetBase)
		err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil)
		if err == nil || !strings.Contains(err.Error(), "下载资源文件") {
			t.Fatalf("应当报资源下载失败，实际: %v", err)
		}
	})

	t.Run("资源索引里没有对象", func(t *testing.T) {
		f := newFixture(t)
		f.setAssetIndex(t, mustMarshal(t, assetIndexFile{Objects: map[string]assetObject{}}))
		rec := &progressRecorder{}
		if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
			t.Fatalf("安装失败: %v", err)
		}
		if rec.last(t).Stage != StageDone {
			t.Fatalf("最后应当是 done 阶段，实际 %+v", rec.last(t))
		}
	})
}

// TestInstallVersionNativesErrors 本地库阶段的错误与空分支。
func TestInstallVersionNativesErrors(t *testing.T) {
	t.Run("分类器包下载失败", func(t *testing.T) {
		f := newFixture(t)
		f.fetcher.failPrefix(f.urlNativesZip)
		err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil)
		if err == nil || !strings.Contains(err.Error(), "下载本地库") {
			t.Fatalf("应当报本地库下载失败，实际: %v", err)
		}
	})

	t.Run("版本 JSON 声明了 natives 但没有分类器条目", func(t *testing.T) {
		f := newFixture(t)
		v := versionJSON{ID: testVersionID, Type: "release"}
		v.Downloads.Client = downloadInfo{
			URL:  urlClientJar,
			SHA1: sha1HexOf(f.clientJar),
			Size: int64(len(f.clientJar)),
		}
		v.Libraries = []library{{
			Name:      "com.example:native:1.0",
			Natives:   map[string]string{f.hostOS: f.classifier},
			Downloads: libraryDownloads{Artifact: &downloadInfo{Path: libPathNative, URL: f.urlNativeLib, SHA1: sha1HexOf(f.nativeLib)}},
		}}
		f.setVersionJSON(t, mustMarshal(t, v))

		rec := &progressRecorder{}
		if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
			t.Fatalf("安装失败: %v", err)
		}
		nativeEvents := rec.ofStage(StageNatives)
		if len(nativeEvents) == 0 || nativeEvents[len(nativeEvents)-1].Total != 0 {
			t.Fatalf("没有可解压的本地库时应当发一条提示，实际 %+v", nativeEvents)
		}
		assertNoFile(t, f.path("libraries/com/example/native/1.0/native-1.0-"+f.classifier+".jar"))
	})
}

// TestInstallPureNativesLibrary 1.7.10 那类「只有 classifiers + natives 映射、没有
// artifact」的库（org.lwjgl.lwjgl:lwjgl-platform:2.9.1）不该在 libraries 阶段按 Maven
// 坐标猜一个并不存在的 jar（真实环境里镜像与官方都是 404），而是交给 natives 阶段
// 按当前平台的分类器下载并解压。
func TestInstallPureNativesLibrary(t *testing.T) {
	f := newFixture(t)
	rec := &progressRecorder{}
	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	// (a) 不出现假 URL：既没有按 Maven 坐标猜出来的 artifact，也没有它的镜像地址。
	if f.fetcher.requested(f.urlPureNativesFakeJar) {
		t.Fatalf("纯 natives 库不该去下载按 Maven 坐标猜出来的 jar: %s", f.urlPureNativesFakeJar)
	}
	for _, url := range f.fetcher.urls() {
		if strings.Contains(url, "lwjgl-platform-2.9.1.jar") {
			t.Fatalf("出现了不存在的 artifact 请求: %s", url)
		}
	}
	assertNoFile(t, f.path("libraries/org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1.jar"))

	// (b) natives 阶段按 classifier 下载并解压。
	if calls := f.fetcher.callsFor(f.urlPureNatives); len(calls) != 1 {
		t.Fatalf("纯 natives 库应当按分类器下载 1 次，实际 %d 次", len(calls))
	}
	assertFile(t, f.path("libraries/"+f.libPathPureNatives), f.pureNativesZip)
	assertFile(t, f.path("versions/1.20.1/natives/"+pureNativesEntryName), []byte("pure-native-bytes"))
	assertNoFile(t, f.path("versions/1.20.1/natives/META-INF"))

	// (c) 老用例不回归：现代原生库（有 artifact）仍在 libraries 阶段下载，
	// 普通库与 classifiers 键原生库的 artifact 也照旧。
	if calls := f.fetcher.callsFor(f.urlModernNatives); len(calls) != 1 {
		t.Fatalf("现代原生库应当只下载 1 次，实际 %d 次", len(calls))
	}
	if calls := f.fetcher.callsFor(f.urlCommonLib); len(calls) != 1 {
		t.Fatalf("通用库应当只下载 1 次，实际 %d 次", len(calls))
	}
	if calls := f.fetcher.callsFor(f.urlClassifierNativeArtifact); len(calls) != 1 {
		t.Fatalf("classifiers 键原生库的 artifact 应当下载 1 次，实际 %d 次", len(calls))
	}
}

// TestLibraryPlanPureNatives 直接盯住 libraryPlan 的判定：
// artifact 有就下 artifact；纯 natives 库跳过；只有 name 的 legacy 库按 Maven 回退。
func TestLibraryPlanPureNatives(t *testing.T) {
	gameDir := filepath.Join(t.TempDir(), ".minecraft")
	inst := NewInstaller(gameDir, newFakeFetcher(), Options{})

	v := versionJSON{Libraries: []library{
		{
			// 有 artifact：照常下载。
			Name:      "com.example:with-artifact:1.0",
			Downloads: libraryDownloads{Artifact: &downloadInfo{Path: "com/example/with-artifact/1.0/with-artifact-1.0.jar"}},
		},
		{
			// 现代原生库：artifact 的分类器就是 natives-<平台>，照样在 libraries 阶段下载。
			Name:      "org.lwjgl:lwjgl:3.3.3:natives-windows",
			Downloads: libraryDownloads{Artifact: &downloadInfo{Path: "org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-windows.jar"}},
		},
		{
			// 纯 natives 库（1.7.10 的 lwjgl-platform）：没有 artifact → 跳过。
			Name: "org.lwjgl.lwjgl:lwjgl-platform:2.9.1",
			Natives: map[string]string{
				"windows": "natives-windows",
			},
			Downloads: libraryDownloads{Classifiers: map[string]downloadInfo{
				"natives-windows": {Path: "org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-natives-windows.jar"},
			}},
		},
		{
			// 只有 classifiers、没有 natives 映射：也是纯 natives 库 → 跳过。
			Name: "com.example:only-classifiers:1.0",
			Downloads: libraryDownloads{Classifiers: map[string]downloadInfo{
				"natives-windows": {Path: "com/example/only-classifiers/1.0/only-classifiers-1.0-natives-windows.jar"},
			}},
		},
		{
			// legacy：只有 name，downloads 完全为空 → 按 Maven 坐标回退。
			Name: "com.example:legacy:1.0",
		},
	}}

	plan, err := inst.libraryPlan(v)
	if err != nil {
		t.Fatalf("计算依赖库计划失败: %v", err)
	}
	got := make([]string, 0, len(plan))
	for _, item := range plan {
		got = append(got, item.lib.Name)
	}
	want := []string{
		"com.example:with-artifact:1.0",
		"org.lwjgl:lwjgl:3.3.3:natives-windows",
		"com.example:legacy:1.0",
	}
	if len(got) != len(want) {
		t.Fatalf("依赖库计划不符：期望 %v，实际 %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 个库不符：期望 %q，实际 %q（全部: %v）", i+1, want[i], got[i], got)
		}
	}
	// legacy 库回退到 libraries.minecraft.net。
	legacy := plan[len(plan)-1]
	if legacy.url != DefaultLibraryBase+"com/example/legacy/1.0/legacy-1.0.jar" {
		t.Fatalf("legacy 库应当按 Maven 坐标回退，实际地址: %s", legacy.url)
	}
}

// virtualAssetIndex 造一份带 virtual / map_to_resources 标记的资源索引，
// 并把资源对象登记到假下载器里。返回 资源名 → 内容。
func virtualAssetIndex(t *testing.T, f *fixture, virtual, mapToResources bool, names ...string) map[string][]byte {
	t.Helper()
	objects := map[string]assetObject{}
	contents := map[string][]byte{}
	for _, name := range names {
		body := []byte("virtual-content:" + name)
		hash := sha1HexOf(body)
		contents[name] = body
		objects[name] = assetObject{Hash: hash, Size: int64(len(body))}
		f.fetcher.set(DefaultAssetBase+hash[:2]+"/"+hash, body)
	}
	f.setAssetIndex(t, mustMarshal(t, assetIndexFile{
		Virtual:        virtual,
		MapToResources: mapToResources,
		Objects:        objects,
	}))
	return contents
}

// TestInstallVirtualAssets 老版本资源索引（virtual + map_to_resources）要把资源按
// 原文件名重建到 assets/virtual/<索引 id>/ 与 resources/ 两处。
func TestInstallVirtualAssets(t *testing.T) {
	f := newFixture(t)
	names := []string{"minecraft/sounds/a.ogg", "minecraft/lang/zh_cn.json", "pack.mcmeta"}
	contents := virtualAssetIndex(t, f, true, true, names...)

	rec := &progressRecorder{}
	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	for _, name := range names {
		// objects 里的原件照旧。
		hash := sha1HexOf(contents[name])
		assertFile(t, f.path("assets/objects/"+hash[:2]+"/"+hash), contents[name])
		// 虚拟资源目录：assets/virtual/<assetIndex.id>/<资源名>。
		assertFile(t, f.path("assets/virtual/"+testAssetIndexID+"/"+name), contents[name])
		// 旧版资源目录：resources/<资源名>。
		assertFile(t, f.path("resources/"+name), contents[name])
	}

	// 进度：下载完对象后换一条「重建虚拟资源」的文案，进度不回退。
	assetEvents := rec.ofStage(StageAssets)
	last := assetEvents[len(assetEvents)-1]
	if last.Done != int64(len(names)) || last.Total != int64(len(names)) {
		t.Fatalf("资源阶段收尾进度应当是 %d/%d，实际 %+v", len(names), len(names), last)
	}
	if !strings.Contains(last.Message, "虚拟资源") {
		t.Fatalf("收尾文案应当说明在重建虚拟资源，实际 %+v", last)
	}
	for _, e := range assetEvents {
		if e.Done > e.Total {
			t.Fatalf("进度数值不合理: %+v", e)
		}
	}
}

// TestInstallVirtualAssetsOnly 只有 virtual 时只建 assets/virtual，不建 resources。
func TestInstallVirtualAssetsOnly(t *testing.T) {
	f := newFixture(t)
	contents := virtualAssetIndex(t, f, true, false, "minecraft/sounds/a.ogg")

	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	assertFile(t, f.path("assets/virtual/"+testAssetIndexID+"/minecraft/sounds/a.ogg"), contents["minecraft/sounds/a.ogg"])
	assertNoFile(t, f.path("resources"))
}

// TestInstallMapToResourcesOnly 只有 map_to_resources 时两处都要建
// （HMCL 的 AssetIndex 把两个标记都视为「需要虚拟资源」）。
func TestInstallMapToResourcesOnly(t *testing.T) {
	f := newFixture(t)
	contents := virtualAssetIndex(t, f, false, true, "minecraft/sounds/a.ogg")

	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	assertFile(t, f.path("assets/virtual/"+testAssetIndexID+"/minecraft/sounds/a.ogg"), contents["minecraft/sounds/a.ogg"])
	assertFile(t, f.path("resources/minecraft/sounds/a.ogg"), contents["minecraft/sounds/a.ogg"])
}

// TestInstallPlainIndexHasNoVirtualDir 普通索引不该凭空造出 virtual / resources 目录。
func TestInstallPlainIndexHasNoVirtualDir(t *testing.T) {
	f := newFixture(t)
	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	assertNoFile(t, f.path("assets/virtual"))
	assertNoFile(t, f.path("resources"))
}

// TestInstallVirtualAssetsSkipsExisting 目标已经是普通文件就跳过（对齐 HMCL）。
func TestInstallVirtualAssetsSkipsExisting(t *testing.T) {
	f := newFixture(t)
	contents := virtualAssetIndex(t, f, true, true, "minecraft/sounds/a.ogg")

	// 预先放一份「用户自己改过的」虚拟资源。
	virtualFile := f.path("assets/virtual/" + testAssetIndexID + "/minecraft/sounds/a.ogg")
	if err := os.MkdirAll(filepath.Dir(virtualFile), 0o755); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}
	if err := os.WriteFile(virtualFile, []byte("user-edited"), 0o644); err != nil {
		t.Fatalf("准备文件失败: %v", err)
	}

	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	assertFile(t, virtualFile, []byte("user-edited"))
	// resources 那边没被占用，照常重建。
	assertFile(t, f.path("resources/minecraft/sounds/a.ogg"), contents["minecraft/sounds/a.ogg"])
}

// TestInstallVirtualAssetsRejectsTraversal 资源索引里的 name 是相对路径，
// 带「..」的条目必须被拒绝，不能写到目标目录外面。
func TestInstallVirtualAssetsRejectsTraversal(t *testing.T) {
	for _, name := range []string{"../evil.txt", "minecraft/../../evil.txt", "/evil.txt"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			body := []byte("evil-content")
			hash := sha1HexOf(body)
			f.fetcher.set(DefaultAssetBase+hash[:2]+"/"+hash, body)
			f.setAssetIndex(t, mustMarshal(t, assetIndexFile{
				Virtual: true,
				Objects: map[string]assetObject{name: {Hash: hash, Size: int64(len(body))}},
			}))

			err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil)
			if err == nil {
				t.Fatal("带穿越的资源名应当被拒绝")
			}
			if !strings.Contains(err.Error(), "非法") {
				t.Fatalf("错误信息应当说明资源名非法，实际: %v", err)
			}
			assertNoFile(t, filepath.Join(f.gameDir, "evil.txt"))
			assertNoFile(t, filepath.Join(f.gameDir, "assets", "evil.txt"))
		})
	}
}

// TestCopyFileIfMissing 检查复制本身：目标不存在才写，源缺失要报错。
func TestCopyFileIfMissing(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	if err := os.WriteFile(src, []byte("source"), 0o644); err != nil {
		t.Fatalf("准备文件失败: %v", err)
	}

	dst := filepath.Join(dir, "deep", "dst.bin")
	if err := copyFileIfMissing(src, dst); err != nil {
		t.Fatalf("复制失败: %v", err)
	}
	assertFile(t, dst, []byte("source"))

	// 已经存在就跳过，不覆盖。
	if err := os.WriteFile(dst, []byte("keep"), 0o644); err != nil {
		t.Fatalf("准备文件失败: %v", err)
	}
	if err := copyFileIfMissing(src, dst); err != nil {
		t.Fatalf("复制失败: %v", err)
	}
	assertFile(t, dst, []byte("keep"))

	// 源不存在要报错，不能静默留下空文件。
	missing := filepath.Join(dir, "missing.bin")
	if err := copyFileIfMissing(missing, filepath.Join(dir, "out.bin")); err == nil {
		t.Fatal("源文件不存在时应当报错")
	}
}
