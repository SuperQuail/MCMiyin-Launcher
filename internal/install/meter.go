package install

import (
	"sync"
	"time"
)

// speedSampleInterval 是聚合下载速度的采样周期。
//
// 对齐 HMCL 的 FetchTask：DownloadSpeedRecorder 是一个静态 Timer，每 1000ms
// fire 一次 SpeedEvent，把这一秒内所有下载流累加的字节数当作「字节/秒」发出去
// 并清零（downloadSpeed.getAndSet(0)）。这里同样按 1 秒窗口采样。
const speedSampleInterval = time.Second

// meter 统计一次安装的下载字节：累计已下载字节、已知的计划下载总字节，以及
// 「最近 1 秒窗口」的聚合下载速度。
//
// 一次 InstallVersion 内部创建一份（见 InstallVersion），不跨次复用：每次安装
// 的 BytesDone / BytesTotal 都从 0 开始算。
//
// 并发安全：安装器在多个 worker goroutine 里并发下载（见 parallel.go），各下载
// 引擎的分片也可能并发上报字节进度，所以所有字段都由 mu 保护。
type meter struct {
	mu sync.Mutex
	// bytesDone 本次安装已完成的计划下载量（只增不减）：每个文件只按已上报的
	// 最高进度计入，重试、换源与资源变化后重下不会重复累加。
	bytesDone int64
	// bytesTotal 已知的计划下载字节总数（0 表示还不知道 / 没有可下的文件）。
	bytesTotal int64
	// planned 是已计入 bytesTotal 的目标路径，用来去重（同一个文件只算一次）。
	planned map[string]struct{}
	// window 是当前 1 秒窗口内实际收到的字节数（重试重新下载的字节同样计入）；
	// speed 是最近一次采样得到的速度。
	window int64
	speed  int64
}

// newMeter 创建一份空的计量器。
func newMeter() *meter {
	return &meter{planned: make(map[string]struct{})}
}

// wrap 给一次 Fetcher.Fetch 的进度回调包一层计量，返回包装后的回调。
//
// 已下载量（bytesDone）按「高水位」累计：记录这个回调已经上报过的最高 done，
// 只有超过历史最高点的部分才计入。下载器重置 done（单线程重试清零、镜像回退后
// 重新开始、远程资源变化重新探测）时，done 会回落到较低的值；此时已累计的字节
// 不回退，重新下载到上次最高点之前也不会再次计入，避免重试或换源重复累计已
// 完成的进度。
//
// 下载速度（window）另按实际收到的字节统计：done 回退后再增长的部分仍算作这一秒
// 的新增流量，避免重试时速度无故归零。
//
// 下载器跳过已存在文件时会回调一次 (size, size)，这里按字节照常计入：首次安装
// 完全准确，重装时表现为一次突发（文件已存在，未实际走网络）。
//
// onProgress 可以为 nil（多文件阶段只计量、不上报字节进度）。
func (m *meter) wrap(onProgress func(done, total int64)) func(done, total int64) {
	// last 记录上一次上报的 done（算速度用），highest 记录已经计入 bytesDone 的
	// 最高 done（防止重试重复累计）。两者只在这个闭包里读写，且全部在 m.mu
	// 保护下：下载引擎可能从多个分片 goroutine 上报进度，这样才不会有竞争。
	var last, highest int64
	return func(done, total int64) {
		m.mu.Lock()
		if delta := done - last; delta > 0 {
			m.window += delta
		}
		last = done
		if done > highest {
			m.bytesDone += done - highest
			highest = done
		}
		m.mu.Unlock()
		// 先放锁再转发：onProgress 里会走 progressEmitter.emit（e.mu），而速度采样是
		// e.mu → m.mu 的加锁顺序，这里持着 m.mu 回调就会锁序颠倒。
		if onProgress != nil {
			onProgress(done, total)
		}
	}
}

// addTotal 累计一个「计划内下载文件」的字节数（BytesTotal 的来源）。
//
// 按目标路径去重：现代版本 JSON 里的原生库既是 libraries 阶段的 artifact、又出现
// 在 natives 计划里，按路径去重才不会把它算两遍。size <= 0（版本 JSON 没给 size）
// 时不计入，BytesTotal 因此只覆盖「知道大小」的文件。
//
// 统计口径（与 BytesDone 一致）：只算真正要下载的文件 —— 客户端 jar、依赖库
// artifact、natives 包、去重后的资源对象与日志配置。版本清单 / 版本 JSON /
// 资源索引这类元数据文件不计（它们的体积不在计划里，计进去会让 BytesDone 永远
// 超过 BytesTotal），虚拟资源重建是本地复制，同样不算。
func (m *meter) addTotal(dest string, size int64) {
	if size <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.planned == nil {
		m.planned = make(map[string]struct{})
	}
	if _, ok := m.planned[dest]; ok {
		return
	}
	m.planned[dest] = struct{}{}
	m.bytesTotal += size
}

// sample 取走当前 1 秒窗口的字节数作为速度（字节/秒）并清零窗口。
//
// 没有新字节的窗口采样出来就是 0，对齐 HMCL 的 downloadSpeed.getAndSet(0)。
func (m *meter) sample() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.speed = m.window
	m.window = 0
	return m.speed
}

// clearSpeed 把速度与窗口清零。安装收尾时使用：此时已无下载，速度归零。
func (m *meter) clearSpeed() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.window = 0
	m.speed = 0
}

// snapshot 读取当前累计字节、已知总字节与最近一次采样的速度。
func (m *meter) snapshot() (bytesDone, bytesTotal, speed int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bytesDone, m.bytesTotal, m.speed
}
