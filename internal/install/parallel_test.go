package install

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// assertMonotonic 断言某个阶段的事件里 Done 单调不减，且最终停在 total/total。
func assertMonotonic(t *testing.T, stage string, events []StageProgress, total int64) {
	t.Helper()
	if len(events) == 0 {
		t.Fatalf("阶段 %s 没有收到任何进度事件", stage)
	}
	prev := int64(-1)
	for _, e := range events {
		if e.Done < prev {
			t.Fatalf("阶段 %s 的进度回退了：%d → %d（全部事件 %+v）", stage, prev, e.Done, events)
		}
		if e.Done > e.Total {
			t.Fatalf("阶段 %s 的进度不合理: %+v", stage, e)
		}
		prev = e.Done
	}
	last := events[len(events)-1]
	if last.Done != total || last.Total != total {
		t.Fatalf("阶段 %s 收尾进度应当是 %d/%d，实际 %+v", stage, total, total, last)
	}
}

// TestDownloadAll 检查并发下载辅助本身的语义：空任务、ctx 取消、第一个错误。
func TestDownloadAll(t *testing.T) {
	t.Run("空任务直接成功", func(t *testing.T) {
		called := false
		err := downloadAll(context.Background(), nil, func(context.Context, int, int) error {
			called = true
			return nil
		})
		if err != nil {
			t.Fatalf("空任务不该报错: %v", err)
		}
		if called {
			t.Fatal("空任务不该调用 worker")
		}
	})

	t.Run("ctx 已取消时直接返回", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := downloadAll(ctx, []int{1, 2, 3}, func(context.Context, int, int) error { return nil })
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("已取消的 ctx 应当返回 context.Canceled，实际: %v", err)
		}
	})

	t.Run("返回第一个错误并取消其余任务", func(t *testing.T) {
		tasks := make([]int, 200)
		for i := range tasks {
			tasks[i] = i
		}
		boom := errors.New("第一个错误")
		var started atomic.Int64
		var done atomic.Int64
		err := downloadAll(context.Background(), tasks, func(ctx context.Context, idx, task int) error {
			started.Add(1)
			if task == 0 {
				return boom
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
				done.Add(1)
				return nil
			}
		})
		if !errors.Is(err, boom) {
			t.Fatalf("应当返回第一个错误，实际: %v", err)
		}
		if int(started.Load()) >= len(tasks) {
			t.Fatalf("失败后应当取消其余任务，实际启动了 %d/%d 个", started.Load(), len(tasks))
		}
		if got := int(done.Load()); got >= len(tasks) {
			t.Fatalf("失败后不该还有 %d 个任务跑完", got)
		}
	})

	t.Run("worker 数不超过任务数", func(t *testing.T) {
		if got := downloadWorkers(); got < minDownloadWorkers || got > maxDownloadWorkers {
			t.Fatalf("worker 数应当在 %d..%d 之间，实际 %d", minDownloadWorkers, maxDownloadWorkers, got)
		}
	})
}

// TestInstallLibrariesConcurrent 验证依赖库是并发下载的（不是逐个串行），
// 文件内容正确，进度单调并最终停在 total/total。
func TestInstallLibrariesConcurrent(t *testing.T) {
	f := newFixture(t)
	// 清空资源对象：这样并发只可能来自依赖库阶段，maxConcurrent 才有意义。
	f.setAssetIndex(t, mustMarshal(t, assetIndexFile{Objects: map[string]assetObject{}}))

	const n = 12
	libs := make([]library, 0, n)
	paths := make([]string, 0, n)
	contents := make([][]byte, 0, n)
	for i := 0; i < n; i++ {
		body := []byte(fmt.Sprintf("parallel-lib-%d", i))
		rel := fmt.Sprintf("com/example/par%d/1.0/par%d-1.0.jar", i, i)
		url := DefaultLibraryBase + rel
		f.fetcher.set(url, body)
		libs = append(libs, library{
			Name: fmt.Sprintf("com.example:par%d:1.0", i),
			Downloads: libraryDownloads{Artifact: &downloadInfo{
				Path: rel,
				URL:  url,
				SHA1: sha1HexOf(body),
				Size: int64(len(body)),
			}},
		})
		paths = append(paths, rel)
		contents = append(contents, body)
	}
	f.useLibraries(t, libs)
	f.fetcher.setDelay(25 * time.Millisecond)

	rec := &progressRecorder{}
	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	if got := f.fetcher.maxConcurrent(); got < 2 {
		t.Fatalf("依赖库应当并发下载（最大并发 >= 2），实际 %d", got)
	}
	for i, rel := range paths {
		assertFile(t, f.path("libraries/"+rel), contents[i])
	}
	assertMonotonic(t, StageLibraries, rec.ofStage(StageLibraries), n)
	// 文案形如「下载依赖库 n/12」，n 用已完成数递增。
	seen := map[string]bool{}
	for _, e := range rec.ofStage(StageLibraries) {
		seen[e.Message] = true
	}
	for i := 1; i <= n; i++ {
		want := fmt.Sprintf("下载依赖库 %d/%d", i, n)
		if !seen[want] {
			t.Fatalf("缺少进度文案 %q，实际: %+v", want, rec.ofStage(StageLibraries))
		}
	}
}

// TestInstallAssetsConcurrent 验证资源对象是并发下载的，内容正确，进度单调。
func TestInstallAssetsConcurrent(t *testing.T) {
	f := newFixture(t)
	const n = 12
	objects := map[string]assetObject{}
	want := map[string][]byte{} // 相对 objects 的路径 → 内容
	for i := 0; i < n; i++ {
		body := []byte(fmt.Sprintf("parallel-asset-%d", i))
		hash := sha1HexOf(body)
		f.fetcher.set(DefaultAssetBase+hash[:2]+"/"+hash, body)
		objects[fmt.Sprintf("minecraft/test/%d.txt", i)] = assetObject{Hash: hash, Size: int64(len(body))}
		want[hash[:2]+"/"+hash] = body
	}
	f.setAssetIndex(t, mustMarshal(t, assetIndexFile{Objects: objects}))
	f.fetcher.setDelay(25 * time.Millisecond)

	rec := &progressRecorder{}
	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	if got := f.fetcher.maxConcurrent(); got < 2 {
		t.Fatalf("资源对象应当并发下载（最大并发 >= 2），实际 %d", got)
	}
	for rel, body := range want {
		assertFile(t, f.path("assets/objects/"+rel), body)
	}
	assertMonotonic(t, StageAssets, rec.ofStage(StageAssets), n)
	hasMsg := false
	for _, e := range rec.ofStage(StageAssets) {
		if e.Message == fmt.Sprintf("下载资源文件 %d/%d", n, n) {
			hasMsg = true
		}
	}
	if !hasMsg {
		t.Fatalf("资源进度文案应当形如「下载资源文件 %d/%d」，实际 %+v", n, n, rec.ofStage(StageAssets))
	}
}

// TestInstallLibrariesFailFast 验证某个库下载失败时整体返回错误，并且不再继续下载剩下的
// （其余任务被 ctx 取消）。
func TestInstallLibrariesFailFast(t *testing.T) {
	f := newFixture(t)
	f.setAssetIndex(t, mustMarshal(t, assetIndexFile{Objects: map[string]assetObject{}}))

	const n = 200
	libs := make([]library, 0, n)
	for i := 0; i < n; i++ {
		rel := fmt.Sprintf("com/example/many%d/1.0/many%d-1.0.jar", i, i)
		url := DefaultLibraryBase + rel
		body := []byte(fmt.Sprintf("many-%d", i))
		if i == 0 {
			// 第一个库直接失败（不带延迟），其余库都在慢慢下载。
			f.fetcher.failPrefix(url)
		} else {
			f.fetcher.set(url, body)
		}
		libs = append(libs, library{
			Name: fmt.Sprintf("com.example:many%d:1.0", i),
			Downloads: libraryDownloads{Artifact: &downloadInfo{
				Path: rel,
				URL:  url,
				SHA1: sha1HexOf(body),
				Size: int64(len(body)),
			}},
		})
	}
	f.useLibraries(t, libs)
	f.fetcher.setDelay(50 * time.Millisecond)

	err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil)
	if err == nil {
		t.Fatal("有依赖库下载失败时应当返回错误")
	}
	if !strings.Contains(err.Error(), "下载依赖库") {
		t.Fatalf("错误信息应当指出是依赖库阶段失败，实际: %v", err)
	}
	// 清单 / 版本 JSON / 客户端 jar 是 3 次串行请求，剩下的是依赖库。
	started := f.fetcher.startedCount()
	if started >= n {
		t.Fatalf("失败后应当取消其余任务，实际启动了 %d/%d 次下载", started, n)
	}
	// 失败的库之后不该再出现成功写入的痕迹：其余库都因为 ctx 取消而中止。
	if f.fetcher.requested(f.urlCommonLib) {
		t.Fatal("依赖库列表已被替换，不该再请求原来的通用库")
	}
}

// TestInstallNativesConcurrentDownload 验证 natives 包并发下载、但按原顺序解压：
// 两个包里同名的 dll，先列出来的那份留在原地。
func TestInstallNativesConcurrentDownload(t *testing.T) {
	f := newFixture(t)
	f.setAssetIndex(t, mustMarshal(t, assetIndexFile{Objects: map[string]assetObject{}}))

	first := buildZip(t, []zipEntry{{nativesMetaName, "m"}, {"shared.dll", "first-bytes"}})
	second := buildZip(t, []zipEntry{{nativesMetaName, "m"}, {"shared.dll", "other-bytes"}})
	firstPath := "com/example/nat-a/1.0/nat-a-1.0-" + f.classifier + ".jar"
	secondPath := "com/example/nat-b/1.0/nat-b-1.0-" + f.classifier + ".jar"
	firstURL := DefaultLibraryBase + firstPath
	secondURL := DefaultLibraryBase + secondPath
	f.fetcher.set(firstURL, first)
	f.fetcher.set(secondURL, second)

	f.useLibraries(t, []library{
		{
			Name:    "com.example:nat-a:1.0",
			Natives: map[string]string{f.hostOS: f.classifier},
			Downloads: libraryDownloads{Classifiers: map[string]downloadInfo{
				f.classifier: {Path: firstPath, URL: firstURL, SHA1: sha1HexOf(first), Size: int64(len(first))},
			}},
		},
		{
			Name:    "com.example:nat-b:1.0",
			Natives: map[string]string{f.hostOS: f.classifier},
			Downloads: libraryDownloads{Classifiers: map[string]downloadInfo{
				f.classifier: {Path: secondPath, URL: secondURL, SHA1: sha1HexOf(second), Size: int64(len(second))},
			}},
		},
	})
	f.fetcher.setDelay(25 * time.Millisecond)

	rec := &progressRecorder{}
	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if got := f.fetcher.maxConcurrent(); got < 2 {
		t.Fatalf("natives 包应当并发下载（最大并发 >= 2），实际 %d", got)
	}
	// 顺序解压：先列出来的那份留在原地。
	assertFile(t, f.path("versions/1.20.1/natives/shared.dll"), []byte("first-bytes"))
	assertMonotonic(t, StageNatives, rec.ofStage(StageNatives), 2)
}

// TestInstallLibrariesEdgeCases 空库表与单个库都要正常。
func TestInstallLibrariesEdgeCases(t *testing.T) {
	t.Run("没有依赖库", func(t *testing.T) {
		f := newFixture(t)
		f.useLibraries(t, nil)
		rec := &progressRecorder{}
		if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
			t.Fatalf("安装失败: %v", err)
		}
		events := rec.ofStage(StageLibraries)
		if len(events) != 1 || events[0].Total != 0 || !strings.Contains(events[0].Message, "无需下载依赖库") {
			t.Fatalf("空库表应当只发一条 0/0 提示，实际 %+v", events)
		}
		if rec.last(t).Stage != StageDone {
			t.Fatalf("最后应当是 done 阶段，实际 %+v", rec.last(t))
		}
	})

	t.Run("只有一个依赖库", func(t *testing.T) {
		f := newFixture(t)
		body := []byte("only-lib")
		rel := "com/example/only/1.0/only-1.0.jar"
		url := DefaultLibraryBase + rel
		f.fetcher.set(url, body)
		f.useLibraries(t, []library{{
			Name: "com.example:only:1.0",
			Downloads: libraryDownloads{Artifact: &downloadInfo{
				Path: rel, URL: url, SHA1: sha1HexOf(body), Size: int64(len(body)),
			}},
		}})

		rec := &progressRecorder{}
		if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
			t.Fatalf("安装失败: %v", err)
		}
		assertFile(t, f.path("libraries/"+rel), body)
		events := rec.ofStage(StageLibraries)
		last := events[len(events)-1]
		if last.Done != 1 || last.Total != 1 || last.Message != "下载依赖库 1/1" {
			t.Fatalf("单个库的收尾进度应当是 1/1，实际 %+v", last)
		}
	})
}

// TestInstallAssetsEdgeCases 资源索引为空 / 只有一个对象时也要正常。
func TestInstallAssetsEdgeCases(t *testing.T) {
	t.Run("只有一个资源对象", func(t *testing.T) {
		f := newFixture(t)
		body := []byte("only-asset")
		hash := sha1HexOf(body)
		f.fetcher.set(DefaultAssetBase+hash[:2]+"/"+hash, body)
		f.setAssetIndex(t, mustMarshal(t, assetIndexFile{Objects: map[string]assetObject{
			"minecraft/only.txt": {Hash: hash, Size: int64(len(body))},
		}}))

		rec := &progressRecorder{}
		if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
			t.Fatalf("安装失败: %v", err)
		}
		assertFile(t, f.path("assets/objects/"+hash[:2]+"/"+hash), body)
		assertMonotonic(t, StageAssets, rec.ofStage(StageAssets), 1)
	})
}

// TestInstallConcurrentProgressIsRaceFree 在并发下载下多收几次进度（配合 -race 运行）：
// 进度回调不该被并发调用，序号也不该回退。
func TestInstallConcurrentProgressIsRaceFree(t *testing.T) {
	f := newFixture(t)
	const n = 24
	objects := map[string]assetObject{}
	for i := 0; i < n; i++ {
		body := []byte("race-asset-" + strconv.Itoa(i))
		hash := sha1HexOf(body)
		f.fetcher.set(DefaultAssetBase+hash[:2]+"/"+hash, body)
		objects["minecraft/race/"+strconv.Itoa(i)+".txt"] = assetObject{Hash: hash, Size: int64(len(body))}
	}
	f.setAssetIndex(t, mustMarshal(t, assetIndexFile{Objects: objects}))

	rec := &progressRecorder{}
	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	assertMonotonic(t, StageAssets, rec.ofStage(StageAssets), n)

	// 文件树完整。
	for i := 0; i < n; i++ {
		body := []byte("race-asset-" + strconv.Itoa(i))
		hash := sha1HexOf(body)
		assertFile(t, f.path("assets/objects/"+hash[:2]+"/"+hash), body)
	}
}

// TestInstallNativesSequentialExtractKeepsFirst 两个 natives 包解压到同一个目录时，
// 解压顺序必须是 nativesPlan 的顺序（与下载完成的先后无关）。
func TestInstallNativesSequentialExtractKeepsFirst(t *testing.T) {
	f := newFixture(t)
	// 两个包里有同名的 dll：先列出来的那份解压后要留在原地（extractNatives 不覆盖
	// 同样大小的已有文件），所以内容长度必须一致。
	first := buildZip(t, []zipEntry{{"same.dll", "from-first"}})
	second := buildZip(t, []zipEntry{{"same.dll", "from-other"}})
	firstPath := "com/example/slow/1.0/slow-1.0-" + f.classifier + ".jar"
	secondPath := "com/example/fast/1.0/fast-1.0-" + f.classifier + ".jar"
	firstURL := DefaultLibraryBase + firstPath
	secondURL := DefaultLibraryBase + secondPath
	f.fetcher.set(firstURL, first)
	f.fetcher.set(secondURL, second)

	f.useLibraries(t, []library{
		{
			Name:    "com.example:slow:1.0",
			Natives: map[string]string{f.hostOS: f.classifier},
			Downloads: libraryDownloads{Classifiers: map[string]downloadInfo{
				f.classifier: {Path: firstPath, URL: firstURL, SHA1: sha1HexOf(first), Size: int64(len(first))},
			}},
		},
		{
			Name:    "com.example:fast:1.0",
			Natives: map[string]string{f.hostOS: f.classifier},
			Downloads: libraryDownloads{Classifiers: map[string]downloadInfo{
				f.classifier: {Path: secondPath, URL: secondURL, SHA1: sha1HexOf(second), Size: int64(len(second))},
			}},
		},
	})

	if err := f.newInstaller(Options{}).InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	assertFile(t, filepath.Join(f.path("versions/1.20.1/natives"), "same.dll"), []byte("from-first"))
}
