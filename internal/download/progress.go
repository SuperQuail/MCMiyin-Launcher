package download

import (
	"sync"
	"sync/atomic"
	"time"
)

// progressInterval 是进度回调的节流间隔（100~200ms 区间内）。
const progressInterval = 120 * time.Millisecond

// progress 汇总下载进度并按固定间隔回调，保证回调不会卡住传输 goroutine。
//
// 传输侧只做原子加法（add/setDone），真正的回调发生在单独的分发 goroutine
// 里，因此 onProgress 再慢也只会拖住它自己。finish 保证最终恰好回调一次
// done == total。
type progress struct {
	onProgress func(done, total int64)

	done  atomic.Int64
	total atomic.Int64

	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// newProgress 创建进度汇总器。total <= 0 表示总量未知；onProgress 为 nil
// 时不做任何回调，也不启动分发 goroutine。
func newProgress(total int64, onProgress func(done, total int64)) *progress {
	p := &progress{onProgress: onProgress, stopCh: make(chan struct{})}
	p.total.Store(total)
	if onProgress == nil {
		return p
	}
	p.wg.Add(1)
	go p.loop()
	return p
}

// loop 每 progressInterval 回调一次，进度没变就跳过。
func (p *progress) loop() {
	defer p.wg.Done()
	ticker := time.NewTicker(progressInterval)
	defer ticker.Stop()

	last := int64(-1)
	for {
		select {
		case <-p.stopCh:
			return
		case <-ticker.C:
			done := p.done.Load()
			if done == last {
				continue
			}
			last = done
			p.onProgress(done, p.total.Load())
		}
	}
}

// add 累加已下载字节。
func (p *progress) add(n int64) {
	if n != 0 {
		p.done.Add(n)
	}
}

// setDone 直接设定已下载字节（续传起点、单线程重试清零时用）。
func (p *progress) setDone(n int64) {
	p.done.Store(n)
}

// setTotal 设定总量（-1 表示未知）。
func (p *progress) setTotal(total int64) {
	p.total.Store(total)
}

// stop 停掉分发 goroutine，可重复调用。
func (p *progress) stop() {
	p.stopOnce.Do(func() { close(p.stopCh) })
	p.wg.Wait()
}

// finish 停掉分发并发送最终进度：保证回调一次 done == total。
func (p *progress) finish(size int64) {
	p.stop()
	if size < 0 {
		size = 0
	}
	if p.onProgress != nil {
		p.onProgress(size, size)
	}
}
