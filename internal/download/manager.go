package download

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// tasksFileName 是自定义下载任务列表的持久化文件名（位于 dataDir 下）。
const tasksFileName = "downloads.json"

// Manager 管理下载设置、自定义链接下载任务与任务列表持久化。
//
// 它同时实现 install.Fetcher（Fetch 方法），供原版安装流水线下载资源文件。
// Manager 可以被并发使用；所有导出方法都是安全的。
type Manager struct {
	// mu 保护任务表、设置、引擎与事件回调。
	mu sync.Mutex
	// persistMu 串行化 downloads.json 的写盘，保证后写的快照一定更新。
	persistMu sync.Mutex

	dataDir  string
	settings Settings
	proxy    func(*http.Request) (*url.URL, error)
	events   Events
	eng      *engine
	// cache 是 <dataDir>/cache 的缓存仓库（dataDir 为空时为 nil）：
	// 下载引擎用它复用 BMCLAPI 已缓存的对象，元数据客户端共用同一份索引。
	cache *CacheRepository

	tasks map[string]*taskState
	order []string

	// idSeq 生成任务 ID，genSeq 生成「运行代号」。
	idSeq  uint64
	genSeq uint64
}

// taskState 是任务在内存里的运行时状态；task 字段只在持有 Manager.mu 时读写。
type taskState struct {
	task Task
	// gen 是当前运行的代号：控制方法把它清零后，旧 goroutine 的回调全部作废，
	// 不会覆盖新状态。
	gen uint64
	// cancel 取消当前运行；finished 在当前运行的 goroutine 完全退出后关闭。
	cancel   context.CancelFunc
	finished chan struct{}
}

// NewManager 创建下载管理器并读取 <dataDir>/downloads.json 里的历史任务。
//
// dataDir 为空时跳过持久化（内存态运行）。读取时把上次退出前未完成的
// running/pending 任务恢复成 paused，不自动开始——是否续传由用户决定。
// 缓存仓库固定在 <dataDir>/cache，与元数据客户端共用同一份索引。
func NewManager(dataDir string, settings Settings) *Manager {
	m := &Manager{
		dataDir:  strings.TrimSpace(dataDir),
		settings: settings.Normalized(),
		tasks:    make(map[string]*taskState),
	}
	if m.dataDir != "" {
		m.cache = NewCacheRepository(filepath.Join(m.dataDir, "cache"))
	}
	m.eng = newEngine(m.settings, m.proxy, m.cache)
	m.load()
	return m
}

// SetCache 设置缓存仓库（正在进行的下载继续由旧引擎完成），并重建内部下载引擎。
func (m *Manager) SetCache(cache *CacheRepository) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.cache == cache {
		m.mu.Unlock()
		return
	}
	old := m.eng
	m.cache = cache
	m.eng = newEngine(m.settings, m.proxy, cache)
	m.mu.Unlock()

	old.closeIdle()
}

// Cache 返回下载管理器使用的缓存仓库（未配置时为 nil）。
func (m *Manager) Cache() *CacheRepository {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cache
}

// SetSettings 更新下载设置并重建内部下载引擎（正在进行的下载继续由旧引擎完成）。
func (m *Manager) SetSettings(s Settings) {
	if m == nil {
		return
	}
	next := s.Normalized()

	m.mu.Lock()
	if next == m.settings {
		m.mu.Unlock()
		return
	}
	old := m.eng
	m.settings = next
	m.eng = newEngine(next, m.proxy, m.cache)
	m.mu.Unlock()

	old.closeIdle()
}

// Settings 返回当前生效的下载设置。
func (m *Manager) Settings() Settings {
	if m == nil {
		return DefaultSettings()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings
}

// SetEvents 设置事件回调（零值表示不回调）。
func (m *Manager) SetEvents(e Events) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.events = e
	m.mu.Unlock()
}

// SetProxy 设置代理函数（nil 恢复默认，即跟随环境变量代理），并重建内部引擎。
func (m *Manager) SetProxy(proxy func(*http.Request) (*url.URL, error)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	old := m.eng
	m.proxy = proxy
	m.eng = newEngine(m.settings, proxy, m.cache)
	m.mu.Unlock()

	old.closeIdle()
}

// engine 返回当前引擎；引擎为空时（理论上不会）按当前设置补建。
func (m *Manager) engine() *engine {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.eng == nil {
		m.eng = newEngine(m.settings, m.proxy, m.cache)
	}
	return m.eng
}

// Fetch 下载 url 到 dest，是 install.Fetcher 的实现。
//
// sha1Hex 非空时校验摘要：dest 已存在且摘要一致则直接成功（不发任何请求）并
// 回调 onProgress(size, size)。onProgress 汇报节流后的累计字节与总量（未知时
// total <= 0），结束时必定再回调一次 done == total。
//
// <dest>.part 与 <dest>.part.json 是暂存与续传文件：中断后对同一 url/dest 再次
// 调用 Fetch 会自动从已下载的分片继续。
func (m *Manager) Fetch(ctx context.Context, rawURL, dest, sha1Hex string, onProgress func(done, total int64)) error {
	if m == nil {
		return errors.New("下载器未初始化")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := m.engine().fetch(ctx, rawURL, dest, sha1Hex, onProgress); err != nil {
		return wrapError(rawURL, err)
	}
	return nil
}

// AddCustom 添加一个自定义链接下载任务并立即开始。
func (m *Manager) AddCustom(rawURL, dest string) (Task, error) {
	if m == nil {
		return Task{}, errors.New("下载器未初始化")
	}
	rawURL = strings.TrimSpace(rawURL)
	dest = strings.TrimSpace(dest)
	if err := validateURL(rawURL); err != nil {
		return Task{}, wrapError(rawURL, err)
	}
	if dest == "" {
		return Task{}, errors.New("下载失败：未指定保存路径")
	}
	dest = filepath.Clean(dest)

	now := time.Now().UnixMilli()

	m.mu.Lock()
	m.idSeq++
	id := fmt.Sprintf("dl-%d-%d", now, m.idSeq)
	ts := &taskState{task: Task{
		ID:          id,
		URL:         rawURL,
		Destination: dest,
		Name:        filepath.Base(dest),
		Kind:        taskKindCustom,
		Status:      StatusPending,
		Done:        0,
		Total:       -1,
		CreatedAt:   now,
	}}
	m.tasks[id] = ts
	m.order = append(m.order, id)
	m.beginLocked(ts)
	task := ts.task
	m.mu.Unlock()

	m.publish(task)
	return task, nil
}

// Pause 暂停正在下载的任务：取消本次运行并保留暂存文件，状态变为 paused，之后
// 可以用 Resume 续传。
func (m *Manager) Pause(id string) error {
	if m == nil {
		return errors.New("下载器未初始化")
	}

	m.mu.Lock()
	ts, ok := m.tasks[id]
	if !ok {
		m.mu.Unlock()
		return taskNotFound(id)
	}
	if ts.task.Status != StatusRunning || ts.cancel == nil {
		status := ts.task.Status
		m.mu.Unlock()
		return fmt.Errorf("任务当前不可暂停（状态：%s）", status)
	}
	cancel, finished := ts.cancel, ts.finished
	ts.gen = 0
	ts.cancel = nil
	ts.finished = nil
	ts.task.Status = StatusPaused
	ts.task.Error = ""
	task := ts.task
	m.mu.Unlock()

	interruptRun(cancel, finished)

	m.publish(task)
	return nil
}

// Resume 恢复已暂停（或失败）的任务：从 <dest>.part / .part.json 记录的进度续传。
func (m *Manager) Resume(id string) error {
	if m == nil {
		return errors.New("下载器未初始化")
	}

	m.mu.Lock()
	ts, ok := m.tasks[id]
	if !ok {
		m.mu.Unlock()
		return taskNotFound(id)
	}
	switch ts.task.Status {
	case StatusPaused, StatusFailed:
	default:
		status := ts.task.Status
		m.mu.Unlock()
		return fmt.Errorf("任务当前不可恢复（状态：%s）", status)
	}
	m.beginLocked(ts)
	task := ts.task
	m.mu.Unlock()

	m.publish(task)
	return nil
}

// Redownload 重新下载：停掉当前运行、清掉暂存与已存在的目标文件，然后从头开始。
func (m *Manager) Redownload(id string) error {
	if m == nil {
		return errors.New("下载器未初始化")
	}

	m.mu.Lock()
	ts, ok := m.tasks[id]
	if !ok {
		m.mu.Unlock()
		return taskNotFound(id)
	}
	cancel, finished := takeRunLocked(ts)
	dest := ts.task.Destination
	ts.task.Status = StatusPaused
	ts.task.Done = 0
	ts.task.Total = -1
	ts.task.Error = ""
	m.mu.Unlock()

	interruptRun(cancel, finished)

	// 等旧运行完全退出后再清暂存，避免与正在收尾的下载冲突。
	if err := discardStaging(dest); err != nil {
		m.emitPaused(ts)
		return fmt.Errorf("清理暂存文件失败: %w", err)
	}
	if err := os.Remove(dest); err != nil && !errors.Is(err, os.ErrNotExist) {
		m.emitPaused(ts)
		return fmt.Errorf("删除旧文件 %s 失败: %w", dest, err)
	}

	m.mu.Lock()
	if cur, exists := m.tasks[id]; !exists || cur != ts {
		m.mu.Unlock()
		return fmt.Errorf("任务已被移除：%s", id)
	}
	m.beginLocked(ts)
	task := ts.task
	m.mu.Unlock()

	m.publish(task)
	return nil
}

// Cancel 取消任务：停掉当前运行、清理暂存文件，状态变为 canceled。
// 目标文件（如果已经存在）保持原样。
func (m *Manager) Cancel(id string) error {
	if m == nil {
		return errors.New("下载器未初始化")
	}

	m.mu.Lock()
	ts, ok := m.tasks[id]
	if !ok {
		m.mu.Unlock()
		return taskNotFound(id)
	}
	cancel, finished := takeRunLocked(ts)
	dest := ts.task.Destination
	ts.task.Status = StatusCanceled
	ts.task.Error = ""
	task := ts.task
	m.mu.Unlock()

	interruptRun(cancel, finished)

	stagingErr := discardStaging(dest)

	m.publish(task)

	if stagingErr != nil {
		return fmt.Errorf("清理暂存文件失败: %w", stagingErr)
	}
	return nil
}

// Remove 从任务列表移除任务：运行中先停掉；已完成的目标文件保留，未完成的
// 暂存残留会被清理。
func (m *Manager) Remove(id string) error {
	if m == nil {
		return errors.New("下载器未初始化")
	}

	m.mu.Lock()
	ts, ok := m.tasks[id]
	if !ok {
		m.mu.Unlock()
		return taskNotFound(id)
	}
	cancel, finished := takeRunLocked(ts)
	dest := ts.task.Destination
	completed := ts.task.Status == StatusCompleted
	delete(m.tasks, id)
	for i, taskID := range m.order {
		if taskID == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()

	interruptRun(cancel, finished)

	if !completed {
		_ = discardStaging(dest)
	}

	m.persist()
	return nil
}

// List 返回任务列表的副本（按添加顺序）。
func (m *Manager) List() []Task {
	if m == nil {
		return []Task{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listLocked()
}

// Get 返回指定任务的副本。
func (m *Manager) Get(id string) (Task, bool) {
	if m == nil {
		return Task{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ts, ok := m.tasks[id]
	if !ok {
		return Task{}, false
	}
	return ts.task, true
}

// ---------- 内部实现 ----------

// taskNotFound 返回统一的「任务不存在」错误。
func taskNotFound(id string) error {
	return fmt.Errorf("下载任务不存在：%s", id)
}

// takeRunLocked 取走任务当前的运行凭据并把代号清零，使旧 goroutine 的
// 状态更新全部作废。调用方必须持有 m.mu，并在释放锁之后调用 interruptRun。
func takeRunLocked(ts *taskState) (cancel context.CancelFunc, finished chan struct{}) {
	cancel, finished = ts.cancel, ts.finished
	ts.gen = 0
	ts.cancel = nil
	ts.finished = nil
	return cancel, finished
}

// interruptRun 取消一次运行并等待它的 goroutine 完全退出。
//
// 等待是必须的：下载 goroutine 退出前要把 sidecar 落盘，Pause 返回后调用方
// 才能看到 .part.json。
func interruptRun(cancel context.CancelFunc, finished chan struct{}) {
	if cancel != nil {
		cancel()
	}
	if finished != nil {
		<-finished
	}
}

// beginLocked 为任务开一次新的运行：分配新代号、起 goroutine，并把状态置为
// running。调用方必须持有 m.mu。
func (m *Manager) beginLocked(ts *taskState) {
	m.genSeq++
	gen := m.genSeq

	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	ts.gen = gen
	ts.cancel = cancel
	ts.finished = finished
	ts.task.Status = StatusRunning
	ts.task.Error = ""

	rawURL := ts.task.URL
	dest := ts.task.Destination
	// 引擎在这里取：m.engine() 会加 m.mu，调用方已经持锁，不能在 goroutine 里再取。
	eng := m.eng
	if eng == nil {
		eng = newEngine(m.settings, m.proxy, m.cache)
		m.eng = eng
	}

	go func() {
		defer close(finished)
		defer cancel()

		// 进度回调由内部的进度分发 goroutine 触发，不阻塞下载。
		onProgress := func(done, total int64) { m.applyProgress(ts, gen, done, total) }
		err := eng.fetch(ctx, rawURL, dest, "", onProgress)
		if err != nil {
			err = wrapError(rawURL, err)
		}
		m.finishRun(ts, gen, ctx, err)
	}()
}

// applyProgress 更新任务的进度并通知调用方；旧运行的更新一律丢弃。
func (m *Manager) applyProgress(ts *taskState, gen uint64, done, total int64) {
	m.mu.Lock()
	if ts.gen != gen || ts.task.Status != StatusRunning {
		m.mu.Unlock()
		return
	}
	ts.task.Done = done
	if total >= 0 {
		ts.task.Total = total
	}
	task := ts.task
	m.mu.Unlock()

	m.emit(task)
}

// finishRun 收尾一次运行：写入最终状态、通知并持久化。
func (m *Manager) finishRun(ts *taskState, gen uint64, ctx context.Context, err error) {
	m.mu.Lock()
	if ts.gen != gen {
		// 代号已作废（Pause/Cancel/Remove/Redownload 已经把状态改掉了）。
		m.mu.Unlock()
		return
	}
	ts.cancel = nil
	ts.finished = nil

	switch {
	case err == nil:
		ts.task.Status = StatusCompleted
		ts.task.Error = ""
		if ts.task.Total < 0 {
			ts.task.Total = ts.task.Done
		}
		if ts.task.Done != ts.task.Total {
			// 完成时 done 必须等于 total。
			ts.task.Done = ts.task.Total
		}
	case errors.Is(err, context.Canceled) || ctx.Err() != nil:
		// 被取消不算失败：控制路径已经设好目标状态，这里只兜底。
		if ts.task.Status == StatusRunning {
			ts.task.Status = StatusPaused
		}
		ts.task.Error = ""
	default:
		ts.task.Status = StatusFailed
		ts.task.Error = err.Error()
	}
	task := ts.task
	m.mu.Unlock()

	m.publish(task)
}

// emitPaused 在锁内取一份当前快照，然后在锁外发布（清理失败时的兜底通知）。
func (m *Manager) emitPaused(ts *taskState) {
	m.mu.Lock()
	task := ts.task
	m.mu.Unlock()
	m.publish(task)
}

// publish 先持久化再通知：观察者看到状态变化时，磁盘上的任务列表已经是最新的。
func (m *Manager) publish(task Task) {
	m.persist()
	m.emit(task)
}

// emit 在锁外调用 OnUpdate 回调。
func (m *Manager) emit(task Task) {
	m.mu.Lock()
	fn := m.events.OnUpdate
	m.mu.Unlock()
	if fn != nil {
		fn(task)
	}
}

// listLocked 返回任务列表副本。调用方必须持有 m.mu。
func (m *Manager) listLocked() []Task {
	out := make([]Task, 0, len(m.order))
	for _, id := range m.order {
		if ts, ok := m.tasks[id]; ok {
			out = append(out, ts.task)
		}
	}
	return out
}

// persist 把任务列表原子写入 <dataDir>/downloads.json。失败一律忽略：
// 任务列表写入失败不应影响下载本身。
func (m *Manager) persist() {
	if m == nil {
		return
	}
	m.persistMu.Lock()
	defer m.persistMu.Unlock()

	m.mu.Lock()
	dir := m.dataDir
	tasks := m.listLocked()
	m.mu.Unlock()

	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(tasks, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(filepath.Join(dir, tasksFileName), data)
}

// load 读取历史任务列表。文件缺失或内容损坏都当作「没有历史任务」。
func (m *Manager) load() {
	if m.dataDir == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(m.dataDir, tasksFileName))
	if err != nil {
		return
	}
	var tasks []Task
	if err := json.Unmarshal(data, &tasks); err != nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range tasks {
		if t.ID == "" || strings.TrimSpace(t.Destination) == "" {
			continue
		}
		if _, exists := m.tasks[t.ID]; exists {
			continue
		}
		if t.Name == "" {
			t.Name = filepath.Base(t.Destination)
		}
		if t.Kind == "" {
			t.Kind = taskKindCustom
		}
		switch t.Status {
		case StatusRunning, StatusPending:
			// 上次退出时尚未完成：恢复为 paused，不自动开始。
			t.Status = StatusPaused
			t.Error = ""
		}
		m.tasks[t.ID] = &taskState{task: t}
		m.order = append(m.order, t.ID)
	}
}

// wrapError 给下载错误加上中文上下文并把链接脱敏。
func wrapError(rawURL string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("下载 %s 已中断: %w", redactURL(rawURL), err)
	}
	return fmt.Errorf("下载 %s 失败: %w", redactURL(rawURL), err)
}
