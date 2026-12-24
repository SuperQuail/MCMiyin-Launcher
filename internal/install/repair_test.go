package install

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repairFixture 走一遍完整安装，得到一份「所有文件都在」的 .minecraft，
// 供补全测试按需删掉某个文件再验证 RepairVersion。
func repairFixture(t *testing.T) (*fixture, *Installer) {
	t.Helper()
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("准备完整安装失败: %v", err)
	}
	return f, inst
}

// removeFile 删掉 fixture 里的一个文件，失败时终止测试。
func removeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatalf("删除 %s 失败: %v", path, err)
	}
}

// TestRepairVersionCompleteIsNoop 文件完整时不做任何下载，只发一条 done 事件。
func TestRepairVersionCompleteIsNoop(t *testing.T) {
	f, inst := repairFixture(t)
	before := f.fetcher.startedCount()

	rec := &progressRecorder{}
	if err := inst.RepairVersion(context.Background(), testVersionID, true, rec.add); err != nil {
		t.Fatalf("补全失败: %v", err)
	}

	if got := f.fetcher.startedCount(); got != before {
		t.Fatalf("文件完整时不应发起任何下载，实际新增 %d 次请求: %v", got-before, f.fetcher.urls())
	}
	events := rec.all()
	if len(events) != 1 {
		t.Fatalf("文件完整时只应发一条 done 事件，实际 %d 条: %+v", len(events), events)
	}
	last := rec.last(t)
	if last.Stage != StageDone || last.Message != "游戏文件完整" || last.Done != 1 || last.Total != 1 {
		t.Fatalf("收尾事件应当是 done 1/1「游戏文件完整」，实际 %+v", last)
	}
	if last.Version != testVersionID {
		t.Fatalf("事件缺少版本号: %+v", last)
	}
	if last.BytesDone != 0 || last.Speed != 0 {
		t.Fatalf("没有下载时聚合字节与速度应当为 0，实际 %+v", last)
	}
}

// TestRepairVersionMissingClientJar 缺客户端 jar 时按 downloads.client 补下。
func TestRepairVersionMissingClientJar(t *testing.T) {
	f, inst := repairFixture(t)
	removeFile(t, f.path("versions/1.20.1/1.20.1.jar"))
	before := f.fetcher.startedCount()

	rec := &progressRecorder{}
	if err := inst.RepairVersion(context.Background(), testVersionID, false, rec.add); err != nil {
		t.Fatalf("补全失败: %v", err)
	}

	assertFile(t, f.path("versions/1.20.1/1.20.1.jar"), f.clientJar)
	if got := f.fetcher.startedCount() - before; got != 1 {
		t.Fatalf("只应补下客户端 jar 一个文件，实际 %d 次请求: %v", got, f.fetcher.urls())
	}
	calls := f.fetcher.callsFor(urlClientJar)
	if len(calls) != 2 || calls[len(calls)-1].SHA1 != sha1HexOf(f.clientJar) {
		t.Fatalf("客户端 jar 应当带 sha1 重新下载，实际 %+v", calls)
	}
	if len(rec.ofStage(StageClient)) == 0 {
		t.Fatal("补全客户端 jar 应当发 client 阶段事件")
	}
	if got := rec.last(t).Message; got != "游戏文件已就绪（补全 1 个文件）" {
		t.Fatalf("收尾文案不符，实际 %q", got)
	}
}

// TestRepairVersionMissingFiles 缺依赖库、natives 包、资源索引与资源对象时按需补全，
// 已就位的文件不重复下载。
func TestRepairVersionMissingFiles(t *testing.T) {
	f, inst := repairFixture(t)

	// 删掉一个普通库、一个 natives 包、资源索引与一个资源对象。
	removeFile(t, f.path("libraries/"+libPathCommon))
	removeFile(t, f.path("libraries/com/example/native/1.0/native-1.0-"+f.classifier+".jar"))
	removeFile(t, f.path("assets/indexes/"+testAssetIndexID+".json"))
	missingHash := f.assetHashes[0]
	removeFile(t, f.path("assets/objects/"+missingHash[:2]+"/"+missingHash))

	keptHash := f.assetHashes[1]
	keptURL := DefaultAssetBase + keptHash[:2] + "/" + keptHash
	keptCalls := len(f.fetcher.callsFor(keptURL))
	libCalls := len(f.fetcher.callsFor(f.urlNativeLib))

	rec := &progressRecorder{}
	if err := inst.RepairVersion(context.Background(), testVersionID, true, rec.add); err != nil {
		t.Fatalf("补全失败: %v", err)
	}

	// 被删掉的文件都补回来了。
	assertFile(t, f.path("libraries/"+libPathCommon), f.commonLib)
	assertFile(t, f.path("libraries/com/example/native/1.0/native-1.0-"+f.classifier+".jar"), f.nativesZip)
	assertFile(t, f.path("assets/indexes/"+testAssetIndexID+".json"), f.assetIndex)
	assertFile(t, f.path("assets/objects/"+missingHash[:2]+"/"+missingHash), f.assetContents[missingHash])

	// 未受影响的资源对象不再请求。
	if calls := len(f.fetcher.callsFor(keptURL)); calls != keptCalls {
		t.Fatalf("已就位的资源对象不应重新下载，实际新增 %d 次请求", calls-keptCalls)
	}
	// 未受影响的库也不请求（安装时请求过 1 次，补全后仍是 1 次）。
	if calls := len(f.fetcher.callsFor(f.urlNativeLib)); calls != libCalls {
		t.Fatalf("已就位的依赖库不应重新下载，实际新增 %d 次请求", calls-libCalls)
	}

	// 补全的阶段按顺序出现，且每条事件都带版本号与中文文案。
	got := rec.stages()
	want := []string{StageLibraries, StageNatives, StageAssets, StageDone}
	if len(got) != len(want) {
		t.Fatalf("阶段顺序不符：期望 %v，实际 %v", want, got)
	}
	for idx := range want {
		if got[idx] != want[idx] {
			t.Fatalf("第 %d 个阶段不符：期望 %q，实际 %q", idx+1, want[idx], got[idx])
		}
	}
	if len(rec.ofStage(StageClient)) != 0 {
		t.Fatalf("客户端 jar 完整时不应发 client 阶段事件: %+v", rec.ofStage(StageClient))
	}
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

	// 收尾：4 个文件（库 + natives 包 + 资源索引 + 资源对象）。
	last := rec.last(t)
	if last.Stage != StageDone || last.Message != "游戏文件已就绪（补全 4 个文件）" {
		t.Fatalf("收尾事件不符，实际 %+v", last)
	}
	if last.Speed != 0 {
		t.Fatalf("收尾事件的速度应当归零，实际 %+v", last)
	}

	// 补全只下载不解压：natives 目录里原有的解压结果保持不变。
	assertFile(t, f.path("versions/1.20.1/natives/"+nativesEntryName), []byte("native-bytes"))
}

// TestRepairVersionDoesNotExtractNatives natives 包只补下载，解压交给启动流程。
func TestRepairVersionDoesNotExtractNatives(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	// 只补全 natives 包所在的目录：natives 目录不存在。
	if err := os.MkdirAll(f.path("libraries"), 0o755); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}
	if err := os.RemoveAll(f.path("versions/1.20.1/natives")); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}
	if err := inst.RepairVersion(context.Background(), testVersionID, false, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	assertFile(t, f.path("libraries/com/example/native/1.0/native-1.0-"+f.classifier+".jar"), f.nativesZip)
	assertNoFile(t, f.path("versions/1.20.1/natives"))
}

// TestRepairVersionIntegrityCheck 大小一致但内容被篡改的文件：默认不重下，
// 打开 integrityCheck 后才重新下载。
func TestRepairVersionIntegrityCheck(t *testing.T) {
	f, inst := repairFixture(t)
	target := f.path("libraries/" + libPathCommon)
	tampered := []byte(strings.Repeat("X", len(f.commonLib)))
	if err := os.WriteFile(target, tampered, 0o644); err != nil {
		t.Fatalf("篡改文件失败: %v", err)
	}

	before := f.fetcher.startedCount()
	if err := inst.RepairVersion(context.Background(), testVersionID, false, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	if got := f.fetcher.startedCount(); got != before {
		t.Fatalf("integrityCheck 为 false 时大小一致的文件不应重下，实际新增 %d 次请求", got-before)
	}
	assertFile(t, target, tampered)

	if err := inst.RepairVersion(context.Background(), testVersionID, true, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	if got := f.fetcher.startedCount() - before; got != 1 {
		t.Fatalf("integrityCheck 为 true 时应当重下 1 个文件，实际 %d 次请求: %v", got, f.fetcher.urls())
	}
	assertFile(t, target, f.commonLib)
}

// TestRepairVersionSizeMismatch 大小不符的文件即使不校验 sha1 也要重下。
func TestRepairVersionSizeMismatch(t *testing.T) {
	f, inst := repairFixture(t)
	target := f.path("versions/1.20.1/1.20.1.jar")
	if err := os.WriteFile(target, []byte("half"), 0o644); err != nil {
		t.Fatalf("写半成品失败: %v", err)
	}
	if err := inst.RepairVersion(context.Background(), testVersionID, false, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	assertFile(t, target, f.clientJar)
}

// TestRepairVersionCorruptJarRedownloaded 没有声明 sha1 的依赖库只比大小识别不出损坏：
// 打开 integrityCheck 时按 zip 结构校验，结构损坏就当作缺失重新下载。
func TestRepairVersionCorruptJarRedownloaded(t *testing.T) {
	f, inst := repairFixture(t)

	const libPath = "net/example/legacy/1.0/legacy-1.0.jar"
	good := jarBytes(t, "legacy.txt", "legacy-lib-content")
	f.fetcher.set(DefaultLibraryBase+libPath, good)

	// 子版本新增一个老式库：只声明大小，没有 sha1。
	childID := testVersionID + "-legacy"
	child := versionJSON{
		ID:           childID,
		InheritsFrom: testVersionID,
		Type:         "release",
		Libraries: []library{{
			Name: "net.example:legacy:1.0",
			Size: int64(len(good)),
		}},
	}
	if err := os.MkdirAll(f.path("versions/"+childID), 0o755); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}
	if err := os.WriteFile(f.path("versions/"+childID+"/"+childID+".json"), mustMarshal(t, child), 0o644); err != nil {
		t.Fatalf("写子版本 JSON 失败: %v", err)
	}

	// 本地文件大小与声明一致，但内容不是 zip 包。
	broken := bytes.Repeat([]byte("X"), len(good))
	target := f.path("libraries/" + libPath)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}
	if err := os.WriteFile(target, broken, 0o644); err != nil {
		t.Fatalf("写损坏文件失败: %v", err)
	}

	// 不校验完整性：只比大小，视为已就位，不发起下载。
	before := f.fetcher.startedCount()
	if err := inst.RepairVersion(context.Background(), childID, false, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	if got := f.fetcher.startedCount(); got != before {
		t.Fatalf("integrityCheck 为 false 时大小一致的库不应重下，实际新增 %d 次请求", got-before)
	}
	assertFile(t, target, broken)

	// 打开完整性校验：zip 结构损坏，按缺失重新下载。
	if err := inst.RepairVersion(context.Background(), childID, true, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	assertFile(t, target, good)
	if got := f.fetcher.startedCount() - before; got != 1 {
		t.Fatalf("integrityCheck 为 true 时应当重下 1 个损坏的 jar，实际 %d 次请求: %v", got, f.fetcher.urls())
	}
}

// TestZipIntact 直接校验 zip 结构判定的几个边界：完好的包、被截断的包、非 zip 文件。
func TestZipIntact(t *testing.T) {
	dir := t.TempDir()
	good := buildZip(t, []zipEntry{
		{"META-INF/MANIFEST.MF", "Manifest-Version: 1.0"},
		{"a/b.txt", strings.Repeat("payload", 64)},
	})

	goodPath := filepath.Join(dir, "good.jar")
	if err := os.WriteFile(goodPath, good, 0o644); err != nil {
		t.Fatalf("写 zip 失败: %v", err)
	}
	if !zipIntact(goodPath) {
		t.Error("完好的 zip 应当通过校验")
	}
	if !jarReady(goodPath, int64(len(good)), "", true) {
		t.Error("完好的 jar 应当视为已就位")
	}

	truncated := filepath.Join(dir, "truncated.jar")
	if err := os.WriteFile(truncated, good[:len(good)/2], 0o644); err != nil {
		t.Fatalf("写截断 zip 失败: %v", err)
	}
	if zipIntact(truncated) {
		t.Error("被截断的 zip 不应通过校验")
	}
	if jarReady(truncated, int64(len(good)/2), "", true) {
		t.Error("被截断的 jar 不应视为已就位")
	}
	// 不校验完整性时只看存在与大小。
	if !jarReady(truncated, int64(len(good)/2), "", false) {
		t.Error("integrityCheck 为 false 时不应做 zip 校验")
	}

	plain := filepath.Join(dir, "plain.jar")
	if err := os.WriteFile(plain, []byte("not-a-zip"), 0o644); err != nil {
		t.Fatalf("写非 zip 文件失败: %v", err)
	}
	if zipIntact(plain) {
		t.Error("不是 zip 的文件不应通过校验")
	}

	// 非 .jar 文件不做 zip 校验（资源索引、日志配置等 JSON 文件）。
	jsonPath := filepath.Join(dir, "index.json")
	if err := os.WriteFile(jsonPath, []byte(`{"objects":{}}`), 0o644); err != nil {
		t.Fatalf("写 JSON 文件失败: %v", err)
	}
	if !jarReady(jsonPath, 0, "", true) {
		t.Error("非 .jar 文件应当只做存在性校验")
	}
}

// TestRepairVersionFromScratch 只有版本 JSON 之外什么都没有时，补全等价于一次完整安装
// （natives 只下载不解压），再次补全不再发起请求。
func TestRepairVersionFromScratch(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	if err := os.MkdirAll(f.path("versions/1.20.1"), 0o755); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}

	rec := &progressRecorder{}
	if err := inst.RepairVersion(context.Background(), testVersionID, true, rec.add); err != nil {
		t.Fatalf("补全失败: %v", err)
	}

	// 版本描述文件从版本清单补下来。
	assertFile(t, f.path("versions/1.20.1/1.20.1.json"), f.versionJSON)
	assertFile(t, f.path("versions/1.20.1/1.20.1.jar"), f.clientJar)
	assertFile(t, f.path("libraries/"+libPathCommon), f.commonLib)
	assertFile(t, f.path("libraries/com/example/native/1.0/native-1.0-"+f.classifier+".jar"), f.nativesZip)
	assertFile(t, f.path("assets/indexes/"+testAssetIndexID+".json"), f.assetIndex)
	for _, hash := range f.assetHashes {
		assertFile(t, f.path("assets/objects/"+hash[:2]+"/"+hash), f.assetContents[hash])
	}
	if !f.fetcher.requested(ManifestURL) {
		t.Fatal("版本描述文件缺失时应当从版本清单补全")
	}

	got := rec.stages()
	want := []string{
		StageManifest, StageVersion, StageClient,
		StageLibraries, StageNatives, StageAssets, StageDone,
	}
	if len(got) != len(want) {
		t.Fatalf("阶段顺序不符：期望 %v，实际 %v", want, got)
	}
	for idx := range want {
		if got[idx] != want[idx] {
			t.Fatalf("第 %d 个阶段不符：期望 %q，实际 %q", idx+1, want[idx], got[idx])
		}
	}

	// 再次补全：全部就位，不再发起请求。
	before := f.fetcher.startedCount()
	if err := inst.RepairVersion(context.Background(), testVersionID, true, nil); err != nil {
		t.Fatalf("再次补全失败: %v", err)
	}
	if got := f.fetcher.startedCount(); got != before {
		t.Fatalf("文件已完整时不应再下载，实际新增 %d 次请求: %v", got-before, f.fetcher.urls())
	}
}

// TestRepairVersionInheritsFrom 带 inheritsFrom 的实例：子版本的库与父版本的
// 客户端 jar、资源索引都纳入检查，子库在前、父库在后。
func TestRepairVersionInheritsFrom(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})

	// 子版本（加载器补丁）：只有自己的库与 inheritsFrom。
	childLibBody := jarBytes(t, "child-lib.txt", "child-lib-content")
	childLibPath := "net/example/loader/1.0/loader-1.0.jar"
	f.fetcher.set(DefaultLibraryBase+childLibPath, childLibBody)
	child := versionJSON{
		ID:           "1.20.1-loader",
		InheritsFrom: testVersionID,
		Type:         "release",
		Libraries: []library{{
			Name: "net.example:loader:1.0",
			Downloads: libraryDownloads{Artifact: &downloadInfo{
				Path: childLibPath,
				SHA1: sha1HexOf(childLibBody),
				Size: int64(len(childLibBody)),
			}},
		}},
	}
	if err := os.MkdirAll(f.path("versions/1.20.1-loader"), 0o755); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}
	if err := os.WriteFile(f.path("versions/1.20.1-loader/1.20.1-loader.json"), mustMarshal(t, child), 0o644); err != nil {
		t.Fatalf("写子版本 JSON 失败: %v", err)
	}
	if err := os.MkdirAll(f.path("versions/"+testVersionID), 0o755); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}
	if err := os.WriteFile(f.path("versions/"+testVersionID+"/"+testVersionID+".json"), f.versionJSON, 0o644); err != nil {
		t.Fatalf("写父版本 JSON 失败: %v", err)
	}

	if err := inst.RepairVersion(context.Background(), "1.20.1-loader", true, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}

	// 子库与父库都在。
	assertFile(t, f.path("libraries/"+childLibPath), childLibBody)
	assertFile(t, f.path("libraries/"+libPathCommon), f.commonLib)
	// 客户端 jar 与资源索引取根版本的字段。
	assertFile(t, f.path("versions/"+testVersionID+"/"+testVersionID+".jar"), f.clientJar)
	assertFile(t, f.path("assets/indexes/"+testAssetIndexID+".json"), f.assetIndex)
	if f.fetcher.requested(urlVersionJSON) {
		t.Fatal("版本描述文件已存在时不应重新下载")
	}
	assertNoFile(t, f.path("versions/1.20.1-loader/1.20.1-loader.jar"))
}

// TestRepairVersionInstanceOwnJar 实例自带 <id>.jar 时以它为准，不再检查根版本 jar。
func TestRepairVersionInstanceOwnJar(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})

	child := versionJSON{ID: "1.20.1-loader", InheritsFrom: testVersionID, Type: "release"}
	if err := os.MkdirAll(f.path("versions/1.20.1-loader"), 0o755); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}
	if err := os.WriteFile(f.path("versions/1.20.1-loader/1.20.1-loader.json"), mustMarshal(t, child), 0o644); err != nil {
		t.Fatalf("写子版本 JSON 失败: %v", err)
	}
	if err := os.MkdirAll(f.path("versions/"+testVersionID), 0o755); err != nil {
		t.Fatalf("准备目录失败: %v", err)
	}
	if err := os.WriteFile(f.path("versions/"+testVersionID+"/"+testVersionID+".json"), f.versionJSON, 0o644); err != nil {
		t.Fatalf("写父版本 JSON 失败: %v", err)
	}
	ownJar := jarBytes(t, "own-jar.txt", "loader-own-jar")
	if err := os.WriteFile(f.path("versions/1.20.1-loader/1.20.1-loader.jar"), ownJar, 0o644); err != nil {
		t.Fatalf("写实例 jar 失败: %v", err)
	}

	if err := inst.RepairVersion(context.Background(), "1.20.1-loader", true, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	if f.fetcher.requested(urlClientJar) {
		t.Fatal("实例自带 jar 时不应再下载根版本的客户端 jar")
	}
	assertFile(t, f.path("versions/1.20.1-loader/1.20.1-loader.jar"), ownJar)
}

// TestRepairVersionVirtualAssets 老版本（virtual + map_to_resources）索引在资源
// 对象齐备但虚拟资源目录缺失时重建虚拟资源。
func TestRepairVersionVirtualAssets(t *testing.T) {
	f := newFixture(t)
	names := []string{"minecraft/sounds/a.ogg", "minecraft/lang/zh_cn.json"}
	contents := virtualAssetIndex(t, f, true, true, names...)
	inst := f.newInstaller(Options{})

	// 只装资源对象，虚拟资源目录缺失：补全应当重建两处目录。
	if err := inst.RepairVersion(context.Background(), testVersionID, false, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	for _, name := range names {
		assertFile(t, f.path("assets/virtual/"+testAssetIndexID+"/"+name), contents[name])
		assertFile(t, f.path("resources/"+name), contents[name])
	}

	// 虚拟资源齐全后再次补全：不再发起请求，也不再写文件。
	if err := os.Remove(f.path("resources/minecraft/sounds/a.ogg")); err != nil {
		t.Fatalf("删除虚拟资源失败: %v", err)
	}
	before := f.fetcher.startedCount()
	rec := &progressRecorder{}
	if err := inst.RepairVersion(context.Background(), testVersionID, true, rec.add); err != nil {
		t.Fatalf("再次补全失败: %v", err)
	}
	assertFile(t, f.path("resources/minecraft/sounds/a.ogg"), contents["minecraft/sounds/a.ogg"])
	if got := f.fetcher.startedCount(); got != before {
		t.Fatalf("资源对象齐全时不应重新下载，实际新增 %d 次请求", got-before)
	}
	last := rec.last(t)
	if last.Stage != StageDone || !strings.Contains(last.Message, "补全 1 个文件") {
		t.Fatalf("重建 1 个虚拟资源后收尾文案不符，实际 %+v", last)
	}
}

// TestRepairVersionContextCanceled 取消的 ctx 立即返回 ctx.Err()。
func TestRepairVersionContextCanceled(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := inst.RepairVersion(ctx, testVersionID, false, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后应当返回 context.Canceled，实际: %v", err)
	}

	// 补全途中取消：在第一条进度事件里掐掉。
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	rec := &progressRecorder{}
	err := inst.RepairVersion(ctx2, testVersionID, false, func(p StageProgress) {
		rec.add(p)
		if p.Stage == StageClient {
			cancel2()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("途中取消应当返回 context.Canceled，实际: %v", err)
	}
	if rec.last(t).Stage == StageDone {
		t.Fatal("途中取消不应走到 done 阶段")
	}
}

// TestRepairVersionDownloadFailure 补全失败的错误带「自动补全…」上下文。
func TestRepairVersionDownloadFailure(t *testing.T) {
	f, inst := repairFixture(t)
	removeFile(t, f.path("libraries/"+libPathCommon))
	f.fetcher.failPrefix(f.urlCommonLib)

	err := inst.RepairVersion(context.Background(), testVersionID, false, nil)
	if err == nil {
		t.Fatal("依赖库下载失败时应当返回错误")
	}
	if !strings.Contains(err.Error(), "自动补全依赖库") {
		t.Fatalf("错误信息应当说明补全失败，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "com.example:common:1.0") {
		t.Fatalf("错误信息应当带上库名，实际: %v", err)
	}
}

// TestRepairVersionMissingVersionJSONOffline 版本描述文件缺失且清单不可用时给出明确错误。
func TestRepairVersionMissingVersionJSONOffline(t *testing.T) {
	f := newFixture(t)
	f.fetcher.failPrefix(ManifestURL)
	f.fetcher.failPrefix(MirrorBase)

	err := f.newInstaller(Options{UseMirrors: true}).RepairVersion(context.Background(), testVersionID, false, nil)
	if err == nil {
		t.Fatal("版本描述文件缺失且清单不可用时应当返回错误")
	}
	if !strings.Contains(err.Error(), "版本清单") {
		t.Fatalf("错误信息应当说明版本清单不可用，实际: %v", err)
	}
}

// TestRepairVersionUnknownVersion 版本描述文件缺失且清单里没有该版本时报错。
func TestRepairVersionUnknownVersion(t *testing.T) {
	f := newFixture(t)
	err := f.newInstaller(Options{}).RepairVersion(context.Background(), "9.9.9", false, nil)
	if err == nil || !strings.Contains(err.Error(), "9.9.9") {
		t.Fatalf("清单里找不到的版本应当报错，实际: %v", err)
	}
}

// TestRepairVersionBrokenChain 继承链上的父版本描述文件缺失或损坏时报错。
func TestRepairVersionBrokenChain(t *testing.T) {
	t.Run("环形继承", func(t *testing.T) {
		f := newFixture(t)
		inst := f.newInstaller(Options{})
		for _, id := range []string{"loop-a", "loop-b"} {
			parent := "loop-b"
			if id == "loop-b" {
				parent = "loop-a"
			}
			if err := os.MkdirAll(f.path("versions/"+id), 0o755); err != nil {
				t.Fatalf("准备目录失败: %v", err)
			}
			body := mustMarshal(t, versionJSON{ID: id, InheritsFrom: parent})
			if err := os.WriteFile(f.path("versions/"+id+"/"+id+".json"), body, 0o644); err != nil {
				t.Fatalf("写版本 JSON 失败: %v", err)
			}
		}
		err := inst.RepairVersion(context.Background(), "loop-a", false, nil)
		if err == nil || !strings.Contains(err.Error(), "环形继承") {
			t.Fatalf("环形继承应当报错，实际: %v", err)
		}
	})

	t.Run("版本 JSON 损坏", func(t *testing.T) {
		f := newFixture(t)
		if err := os.MkdirAll(f.path("versions/1.20.1"), 0o755); err != nil {
			t.Fatalf("准备目录失败: %v", err)
		}
		if err := os.WriteFile(f.path("versions/1.20.1/1.20.1.json"), []byte("{ 这不是 JSON"), 0o644); err != nil {
			t.Fatalf("写版本 JSON 失败: %v", err)
		}
		err := f.newInstaller(Options{}).RepairVersion(context.Background(), testVersionID, false, nil)
		if err == nil || !strings.Contains(err.Error(), "解析版本描述文件") {
			t.Fatalf("损坏的版本 JSON 应当报解析失败，实际: %v", err)
		}
	})
}

// TestRepairVersionValidation 参数校验与 nil 安装器。
func TestRepairVersionValidation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	var nilInstaller *Installer
	if err := nilInstaller.RepairVersion(ctx, testVersionID, false, nil); err == nil {
		t.Fatal("空安装器应当报错")
	}
	if err := NewInstaller(f.gameDir, nil, Options{}).RepairVersion(ctx, testVersionID, false, nil); err == nil {
		t.Fatal("Fetcher 为空时应当报错")
	}
	if err := NewInstaller("", f.fetcher, Options{}).RepairVersion(ctx, testVersionID, false, nil); err == nil {
		t.Fatal("游戏目录为空时应当报错")
	}
	if err := f.newInstaller(Options{}).RepairVersion(ctx, "  ", false, nil); err == nil {
		t.Fatal("版本 id 为空时应当报错")
	}
	if err := f.newInstaller(Options{}).RepairVersion(ctx, "../evil", false, nil); err == nil {
		t.Fatal("非法版本 id 应当被拒绝")
	}
}

// TestRepairVersionMirrorFallback 打开镜像时补全优先走 BMCLAPI，镜像失败回退官方。
func TestRepairVersionMirrorFallback(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{UseMirrors: true})
	// 只登记镜像地址，官方地址缺失：镜像成功即可。
	f.fetcher.mirrorAll()
	if err := inst.RepairVersion(context.Background(), testVersionID, true, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	mirror := MirrorURL(urlClientJar)
	if !f.fetcher.requested(mirror) {
		t.Fatalf("打开镜像时应当优先请求镜像地址: %s", mirror)
	}
	assertFile(t, f.path("versions/1.20.1/1.20.1.jar"), f.clientJar)
}

// TestFileReady 直接检验就位判定：存在性、大小与 sha1。
func TestFileReady(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.bin")
	body := []byte("hello")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatalf("准备文件失败: %v", err)
	}
	sum := sha1HexOf(body)

	if !fileReady(path, 0, "", false) {
		t.Fatal("文件存在时应当就位")
	}
	if !fileReady(path, int64(len(body)), sum, true) {
		t.Fatal("大小与 sha1 一致时应当就位")
	}
	if fileReady(path, int64(len(body))+1, sum, true) {
		t.Fatal("大小不符时不应就位")
	}
	if fileReady(path, int64(len(body)), sha1HexOf([]byte("other")), true) {
		t.Fatal("sha1 不符时不应就位")
	}
	if !fileReady(path, int64(len(body)), sha1HexOf([]byte("other")), false) {
		t.Fatal("不校验 sha1 时大小一致即就位")
	}
	if fileReady(filepath.Join(dir, "缺失.bin"), 0, "", false) {
		t.Fatal("文件不存在时不应就位")
	}
	if fileReady(dir, 0, "", false) {
		t.Fatal("目录不算就位")
	}
}
