package install

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// ---------- 计量器单元测试 ----------

// TestMeterWrapAccumulates 检查按文件记录最高 done 的增量算法：
// 每个包装独立记基准，done 回退视为重置，已累计字节不回退也不重复累加；
// addTotal 按路径去重。
func TestMeterWrapAccumulates(t *testing.T) {
	m := newMeter()

	// 同一个文件的两次回调：只累加增量。
	var forwarded []int64
	cb := m.wrap(func(done, _ int64) { forwarded = append(forwarded, done) })
	cb(50, 100)
	cb(100, 100)
	if done, total, speed := m.snapshot(); done != 100 || total != 0 || speed != 0 {
		t.Fatalf("累计字节应为 100 / 0 / 0，实际 %d / %d / %d", done, total, speed)
	}
	if len(forwarded) != 2 || forwarded[0] != 50 || forwarded[1] != 100 {
		t.Fatalf("包装后应当原样转发进度，实际 %v", forwarded)
	}

	// 新的一次 Fetch 拿新包装：基准从 0 起算。
	// 下载器跳过已存在文件时只回调一次 (size, size)，按字节照常计入。
	m.wrap(nil)(100, 100)
	if done, _, _ := m.snapshot(); done != 200 {
		t.Fatalf("跳过已存在文件时应当按字节计入，累计应为 200，实际 %d", done)
	}

	// done 回退（换源重下 / 单线程重试清零）：已下载只按最高水位累计。
	reset := m.wrap(nil)
	reset(30, 100) // +30
	reset(10, 100) // 重置：不累加，也不回退已累计的 30
	reset(40, 100) // 只累加超过历史最高点的 10
	if done, _, _ := m.snapshot(); done != 240 {
		t.Fatalf("重置后应当只累加超过最高水位的增量，累计应为 240，实际 %d", done)
	}

	// 进度为 0 的回调不改动任何东西。
	m.wrap(nil)(0, 100)
	if done, _, _ := m.snapshot(); done != 240 {
		t.Fatalf("0 进度不应改变累计值，实际 %d", done)
	}

	// addTotal：按目标路径去重，size <= 0 不计。
	m.addTotal("a.jar", 10)
	m.addTotal("a.jar", 10)
	m.addTotal("b.jar", 5)
	m.addTotal("c.jar", 0)
	m.addTotal("d.jar", -3)
	if _, total, _ := m.snapshot(); total != 15 {
		t.Fatalf("BytesTotal 应为 15（去重、忽略非正数），实际 %d", total)
	}
}

// TestMeterRetryKeepsSpeedButNotDoubleCountsProgress 检查重试时：
// bytesDone 按高水位不重复累计，而速度窗口仍统计重新下载产生的流量。
func TestMeterRetryKeepsSpeedButNotDoubleCountsProgress(t *testing.T) {
	m := newMeter()
	cb := m.wrap(nil)
	cb(30, 100)
	cb(10, 100) // 单线程重试清零
	cb(40, 100)

	if done, _, _ := m.snapshot(); done != 40 {
		t.Fatalf("重试后已下载应为 40，不能把重复传输的字节计入，实际 %d", done)
	}
	// 速度窗口：首轮 30 + 重试后新增的 30 = 60（回退本身不产生负速度）。
	if got := m.sample(); got != 60 {
		t.Fatalf("重试产生的实际流量应计入速度窗口，期望 60，实际 %d", got)
	}

	cb(100, 100)
	if done, _, _ := m.snapshot(); done != 100 {
		t.Fatalf("下完后已下载应为 100，实际 %d", done)
	}
	if got := m.sample(); got != 60 {
		t.Fatalf("从 40 下到 100 应新增 60 字节速度，实际 %d", got)
	}
}

// TestMeterSpeedWindow 检查 1 秒窗口的采样：取走窗口字节作为速度并清零。
func TestMeterSpeedWindow(t *testing.T) {
	m := newMeter()
	m.wrap(nil)(400, 1000)
	if _, _, speed := m.snapshot(); speed != 0 {
		t.Fatalf("采样之前速度应当还是 0，实际 %d", speed)
	}
	if got := m.sample(); got != 400 {
		t.Fatalf("第一次采样应当拿到窗口里的 400 字节，实际 %d", got)
	}
	if _, _, speed := m.snapshot(); speed != 400 {
		t.Fatalf("采样后速度应当是 400，实际 %d", speed)
	}
	// 窗口已经清零：没有新字节时速度就是 0。
	if got := m.sample(); got != 0 {
		t.Fatalf("空窗口采样应当是 0，实际 %d", got)
	}
	if _, _, speed := m.snapshot(); speed != 0 {
		t.Fatalf("空窗口采样后速度应当是 0，实际 %d", speed)
	}
	// clearSpeed 收尾：把速度与窗口都清掉。
	m.wrap(nil)(123, 123)
	m.clearSpeed()
	if _, _, speed := m.snapshot(); speed != 0 {
		t.Fatalf("clearSpeed 后速度应当是 0，实际 %d", speed)
	}
	if got := m.sample(); got != 0 {
		t.Fatalf("clearSpeed 后窗口应当也是空的，实际 %d", got)
	}
}

// ---------- 安装流水线的聚合字节 ----------

// TestInstallVersionByteAccounting 走完整条流水线，断言聚合字节：
// BytesDone 单调递增、最终等于各文件实际下载字节之和；BytesTotal 等于
// client + 依赖库 artifact + natives 包 + 去重资源对象的 size 之和；
// done 阶段两者相等且速度归零。
func TestInstallVersionByteAccounting(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})
	rec := &progressRecorder{}
	if err := inst.InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	// 计划内的下载：客户端 jar + 4 个依赖库 artifact（通用库、老式 natives 库、
	// classifiers 键原生库、现代原生库）+ 3 个要下的 natives 包（现代原生库的 jar
	// 在 libraries 阶段已下载，natives 阶段不下载也不重复计入）+ 2 个资源对象。
	assetBytes := int64(0)
	for _, body := range f.assetContents {
		assetBytes += int64(len(body))
	}
	wantTotal := int64(len(f.clientJar)) +
		int64(len(f.commonLib)) + int64(len(f.nativeLib)) +
		int64(len(f.classifierNativeArtifact)) + int64(len(f.modernNativesZip)) +
		int64(len(f.nativesZip)) + int64(len(f.classifierNativeZip)) + int64(len(f.pureNativesZip)) +
		assetBytes

	events := rec.all()
	if len(events) == 0 {
		t.Fatal("没有收到任何进度事件")
	}
	var lastDone, lastTotal int64
	for idx, e := range events {
		if e.BytesDone < 0 || e.BytesTotal < 0 || e.Speed < 0 {
			t.Fatalf("第 %d 条事件的聚合值不合理: %+v", idx, e)
		}
		if e.BytesDone < lastDone {
			t.Fatalf("BytesDone 必须单调递增：第 %d 条 %d < 上一条 %d（%+v）", idx, e.BytesDone, lastDone, e)
		}
		if e.BytesTotal < lastTotal {
			t.Fatalf("BytesTotal 必须单调递增：第 %d 条 %d < 上一条 %d（%+v）", idx, e.BytesTotal, lastTotal, e)
		}
		if e.BytesDone > e.BytesTotal {
			t.Fatalf("已下载字节不应超过已知总量：%+v", e)
		}
		lastDone, lastTotal = e.BytesDone, e.BytesTotal
	}

	last := rec.last(t)
	if last.Stage != StageDone {
		t.Fatalf("最后一条事件应当是 done 阶段，实际 %+v", last)
	}
	if last.BytesTotal != wantTotal {
		t.Fatalf("BytesTotal 不符：期望 %d，实际 %d", wantTotal, last.BytesTotal)
	}
	if last.BytesDone != wantTotal {
		t.Fatalf("安装完成时 BytesDone 应当等于实际下载字节总和 %d，实际 %d", wantTotal, last.BytesDone)
	}
	if last.Speed != 0 {
		t.Fatalf("done 阶段的速度应当归零，实际 %d", last.Speed)
	}

	// 客户端阶段的事件必须带上当时的累计值（这一阶段是字节进度透传）。
	clientEvents := rec.ofStage(StageClient)
	if len(clientEvents) == 0 {
		t.Fatal("没有收到客户端阶段的事件")
	}
	if clientEvents[0].BytesTotal != int64(len(f.clientJar)) {
		t.Fatalf("客户端阶段开始时 BytesTotal 应当就是客户端 jar 的大小 %d，实际 %d",
			len(f.clientJar), clientEvents[0].BytesTotal)
	}
	for _, e := range clientEvents {
		if e.BytesDone > int64(len(f.clientJar)) {
			t.Fatalf("客户端阶段不该有别的下载字节: %+v", e)
		}
	}

	// 每个阶段的收尾事件都要带上累计值，且后面的阶段不少于前面的阶段。
	var prevDone int64
	for _, stage := range []string{StageClient, StageLibraries, StageNatives, StageAssets} {
		evs := rec.ofStage(stage)
		if len(evs) == 0 {
			t.Fatalf("阶段 %s 没有进度事件", stage)
		}
		if evs[len(evs)-1].BytesDone < prevDone {
			t.Fatalf("阶段 %s 的累计字节回退了: %+v", stage, evs[len(evs)-1])
		}
		prevDone = evs[len(evs)-1].BytesDone
	}
}

// ---------- 每秒采样的周期事件 ----------

// fetchStep 是脚本下载器的一步：先等 sleep，再回调一次进度（done <= 0 表示不回调）。
type fetchStep struct {
	sleep time.Duration
	done  int64
	total int64
}

// scriptedFetcher 是按脚本回调进度的假下载器：可以给某个 URL 配一串「等待 + 回调」，
// 用来制造跨过 1 秒采样窗口的慢下载与停顿（fakeFetcher 的 delay 是每个文件固定耗时，
// 无法在下载中途分批回调）。
type scriptedFetcher struct {
	mu      sync.Mutex
	content map[string][]byte
	steps   map[string][]fetchStep
}

// newScriptedFetcher 创建脚本下载器。
func newScriptedFetcher() *scriptedFetcher {
	return &scriptedFetcher{content: map[string][]byte{}, steps: map[string][]fetchStep{}}
}

// copyFrom 把 fakeFetcher 登记的内容搬过来，复用 fixture 的测试数据。
func (f *scriptedFetcher) copyFrom(src *fakeFetcher) {
	src.mu.Lock()
	defer src.mu.Unlock()
	for url, body := range src.content {
		f.content[url] = body
	}
}

// setSteps 给某个 URL 配上下载期间的进度脚本。
func (f *scriptedFetcher) setSteps(url string, steps ...fetchStep) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steps[url] = steps
}

// Fetch 实现 Fetcher 接口：按脚本回调进度，然后落盘并回调最终进度。
func (f *scriptedFetcher) Fetch(ctx context.Context, url, dest, sha1Hex string, onProgress func(done, total int64)) error {
	f.mu.Lock()
	body, ok := f.content[url]
	steps := f.steps[url]
	f.mu.Unlock()
	if !ok {
		return fmt.Errorf("脚本下载器：没有 %s 的预设内容", url)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, step := range steps {
		if step.sleep > 0 {
			timer := time.NewTimer(step.sleep)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		if step.done > 0 && onProgress != nil {
			total := step.total
			if total <= 0 {
				total = int64(len(body))
			}
			onProgress(step.done, total)
		}
	}
	if sha1Hex != "" && sha1HexOf(body) != sha1Hex {
		return fmt.Errorf("脚本下载器：%s 的 sha1 不匹配", url)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dest, body, 0o644); err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(int64(len(body)), int64(len(body)))
	}
	return nil
}

// tickEvents 挑出「周期采样」补发的事件：阶段、文案与 Done/Total 都和上一条一样，
// 只有聚合字节 / 速度在刷新（对齐 HMCL FetchTask.SPEED_EVENT 每秒一次）。
func tickEvents(events []StageProgress) []StageProgress {
	var out []StageProgress
	for idx := 1; idx < len(events); idx++ {
		prev, cur := events[idx-1], events[idx]
		if cur.Stage == prev.Stage && cur.Message == prev.Message &&
			cur.Done == prev.Done && cur.Total == prev.Total {
			out = append(out, cur)
		}
	}
	return out
}

// TestInstallVersionSpeedSampling 检查 1 秒窗口的速度采样与周期事件：
//   - 下载中途（没有阶段切换、没有文件完成）也会收到周期事件，速度 > 0；
//   - 完全没有新字节的窗口采样出来是 0（对齐 HMCL 的 downloadSpeed.getAndSet(0)）。
func TestInstallVersionSpeedSampling(t *testing.T) {
	f := newFixture(t)
	sf := newScriptedFetcher()
	sf.copyFrom(f.fetcher)
	// 版本 JSON 阶段停顿 1.2 秒且不上报任何字节：这 1 秒窗口是空的 → speed = 0。
	sf.setSteps(urlVersionJSON, fetchStep{sleep: 1200 * time.Millisecond})
	// 客户端 jar 分三批、跨过 1.2 秒：期间至少有一次采样落在有字节的窗口上 → speed > 0。
	size := int64(len(f.clientJar))
	sf.setSteps(urlClientJar,
		fetchStep{sleep: 400 * time.Millisecond, done: size / 3},
		fetchStep{sleep: 400 * time.Millisecond, done: size * 2 / 3},
		fetchStep{sleep: 400 * time.Millisecond},
	)

	inst := NewInstaller(f.gameDir, sf, Options{})
	rec := &progressRecorder{}
	if err := inst.InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	ticks := tickEvents(rec.all())
	if len(ticks) == 0 {
		t.Fatal("安装期间应当每秒补发周期事件，但一条都没收到")
	}

	var zeroTick, busyTick *StageProgress
	for idx := range ticks {
		switch {
		case ticks[idx].Stage == StageVersion && ticks[idx].Speed == 0 && zeroTick == nil:
			zeroTick = &ticks[idx]
		case ticks[idx].Stage == StageClient && ticks[idx].Speed > 0 && busyTick == nil:
			busyTick = &ticks[idx]
		}
	}
	if zeroTick == nil {
		t.Fatalf("停顿的 1 秒窗口应当补发一条 speed = 0 的周期事件，实际周期事件: %+v", ticks)
	}
	if busyTick == nil {
		t.Fatalf("慢下载的 1 秒窗口应当补发一条 speed > 0 的周期事件，实际周期事件: %+v", ticks)
	}
	if busyTick.BytesDone <= 0 {
		t.Fatalf("周期事件应当带上当时的累计字节，实际 %+v", busyTick)
	}
	if busyTick.Message != "下载客户端 jar" || busyTick.Total != size {
		t.Fatalf("周期事件应当保持当前阶段与 Done/Total，实际 %+v", busyTick)
	}

	// 周期事件不改变阶段顺序，也不影响收尾。
	last := rec.last(t)
	if last.Stage != StageDone || last.Speed != 0 {
		t.Fatalf("最后一条事件应当是 done 且速度为 0，实际 %+v", last)
	}
}

// TestInstallVersionTickerStops 安装返回后（成功 / 失败 / 取消）必须已经停掉速度
// 采样：返回后等待一个采样周期，不应再收到任何事件，也不应留下 goroutine。
func TestInstallVersionTickerStops(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, f *fixture) (context.Context, context.CancelFunc)
	}{
		{
			name: "成功",
			setup: func(t *testing.T, f *fixture) (context.Context, context.CancelFunc) {
				return context.WithCancel(context.Background())
			},
		},
		{
			name: "失败",
			setup: func(t *testing.T, f *fixture) (context.Context, context.CancelFunc) {
				f.fetcher.failPrefix(f.urlCommonLib)
				return context.WithCancel(context.Background())
			},
		},
		{
			name: "取消",
			setup: func(t *testing.T, f *fixture) (context.Context, context.CancelFunc) {
				return context.WithCancel(context.Background())
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx, cancel := tc.setup(t, f)
			defer cancel()

			rec := &progressRecorder{}
			onProgress := func(p StageProgress) {
				rec.add(p)
				if tc.name == "取消" && p.Stage == StageClient {
					cancel()
				}
			}
			inst := f.newInstaller(Options{})
			err := inst.InstallVersion(ctx, testVersionID, onProgress)
			switch tc.name {
			case "失败", "取消":
				if err == nil {
					t.Fatal("这条路径应当返回错误")
				}
			default:
				if err != nil {
					t.Fatalf("安装失败: %v", err)
				}
			}

			// 返回后等一个采样周期：ticker 已经停了，不该再有事件。
			before := len(rec.all())
			time.Sleep(1200 * time.Millisecond)
			if after := len(rec.all()); after != before {
				t.Fatalf("InstallVersion 返回后又收到了 %d 条进度事件（速度采样 goroutine 没停）", after-before)
			}
		})
	}
}

// TestInstallVersionNoGoroutineLeak 安装结束后速度采样 goroutine 必须退出。
func TestInstallVersionNoGoroutineLeak(t *testing.T) {
	base := runtime.NumGoroutine()

	for i := 0; i < 3; i++ {
		f := newFixture(t)
		inst := f.newInstaller(Options{})
		if err := inst.InstallVersion(context.Background(), testVersionID, func(StageProgress) {}); err != nil {
			t.Fatalf("安装失败: %v", err)
		}
	}

	// 允许运行时自己有少量波动，轮询等 goroutine 数回落到基线。
	deadline := time.Now().Add(2 * time.Second)
	for {
		if runtime.NumGoroutine() <= base {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("安装结束后仍有 goroutine 没退出：基线 %d，当前 %d", base, runtime.NumGoroutine())
		}
		time.Sleep(20 * time.Millisecond)
	}
}
