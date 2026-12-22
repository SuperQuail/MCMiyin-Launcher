package install

import (
	"context"
	"runtime"
	"sync"
)

const (
	// maxDownloadWorkers 是安装器并发下载的 worker 数上限，对齐 HMCL
	// FetchTask.DEFAULT_CONCURRENCY = min(availableProcessors * 4, 64)。
	maxDownloadWorkers = 64
	// minDownloadWorkers 是 worker 数下限：核数再少也留 4 个，否则并发没有意义。
	minDownloadWorkers = 4
)

// downloadWorkers 返回多文件阶段使用的 worker 数：min(NumCPU*4, 64)，至少 4。
//
// 一个 worker 同一时刻只处理一个文件，文件内部的并发（分片）由下载引擎自己负责，
// 所以这里对齐 HMCL 的并发度公式，让「多文件之间」的并发把连接吃满。
func downloadWorkers() int {
	return min(max(runtime.NumCPU()*4, minDownloadWorkers), maxDownloadWorkers)
}

// downloadAll 用固定数量的 worker 并发跑完 tasks 的每一项，返回第一个错误。
//
// workerFn 拿到的 ctx 是本次批量的子 context：任一任务失败就取消它，其余 worker
// 因此立刻停下、不再开始新任务。返回前会等所有 worker 退出（不会留下还在写文件的
// goroutine）。ctx 本身被取消时同样立刻停并返回 ctx.Err()。
func downloadAll[T any](ctx context.Context, tasks []T, workerFn func(ctx context.Context, idx int, task T) error) error {
	if len(tasks) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	workers := min(downloadWorkers(), len(tasks))

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	// fail 记下第一个错误并取消其余 worker（只取消，不覆盖已记录的错误）。
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
		cancel()
	}

	jobs := make(chan int)
	feederDone := make(chan struct{})
	go func() {
		defer close(feederDone)
		defer close(jobs)
		for idx := range tasks {
			select {
			case jobs <- idx:
			case <-runCtx.Done():
				return
			}
		}
	}()

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if err := workerFn(runCtx, idx, tasks[idx]); err != nil {
					fail(err)
					return
				}
			}
		}()
	}

	wg.Wait()
	<-feederDone

	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}
