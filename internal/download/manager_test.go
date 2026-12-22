package download

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestExportedAPIMatchesContract 把导出 API 的形状钉死：签名一改，这里就编译不过。
func TestExportedAPIMatchesContract(t *testing.T) {
	var (
		_ func() Settings                                                                   = DefaultSettings
		_ func(Settings) Settings                                                           = Settings.Normalized
		_ func(string, Settings) *Manager                                                   = NewManager
		_ func(*Manager, Settings)                                                          = (*Manager).SetSettings
		_ func(*Manager) Settings                                                           = (*Manager).Settings
		_ func(*Manager, Events)                                                            = (*Manager).SetEvents
		_ func(*Manager, func(*http.Request) (*url.URL, error))                             = (*Manager).SetProxy
		_ func(*Manager, context.Context, string, string, string, func(int64, int64)) error = (*Manager).Fetch
		_ func(*Manager, string, string) (Task, error)                                      = (*Manager).AddCustom
		_ func(*Manager, string) error                                                      = (*Manager).Pause
		_ func(*Manager, string) error                                                      = (*Manager).Resume
		_ func(*Manager, string) error                                                      = (*Manager).Redownload
		_ func(*Manager, string) error                                                      = (*Manager).Cancel
		_ func(*Manager, string) error                                                      = (*Manager).Remove
		_ func(*Manager) []Task                                                             = (*Manager).List
		_ func(*Manager, string) (Task, bool)                                               = (*Manager).Get
	)

	// install.Fetcher 的形状（不能 import internal/install，这里用等价接口断言）。
	var _ interface {
		Fetch(context.Context, string, string, string, func(int64, int64)) error
	} = (*Manager)(nil)

	_ = Task{
		ID: "id", URL: "u", Destination: "d", Name: "n", Kind: "custom",
		Status: StatusPending, Done: 0, Total: -1, Error: "", CreatedAt: 0,
	}
	_ = Events{OnUpdate: func(Task) {}}
	_ = []Status{StatusPending, StatusRunning, StatusPaused, StatusCompleted, StatusFailed, StatusCanceled}
	_ = Settings{Enabled: true, Threads: 8, ChunkSize: 2 << 20, Retries: 3}
}

// TestSettingsNormalized 验证默认值与越界纠正。
func TestSettingsNormalized(t *testing.T) {
	def := DefaultSettings()
	if !def.Enabled || def.Threads != 8 || def.ChunkSize != 2<<20 || def.Retries != 3 {
		t.Fatalf("默认设置不对: %+v", def)
	}
	if got := def.Normalized(); got != def {
		t.Fatalf("默认设置应当已经规范: %+v", got)
	}

	cases := []struct {
		name string
		in   Settings
		want Settings
	}{
		{
			name: "关闭多线程要保留，其它字段补默认值",
			in:   Settings{Enabled: false},
			// Retries 的 0 是合法值（不重试），口径与 internal/config 的 Normalize 一致。
			want: Settings{Enabled: false, Threads: 8, ChunkSize: 2 << 20, Retries: 0},
		},
		{
			name: "线程数超上限截断",
			in:   Settings{Enabled: true, Threads: 999, ChunkSize: 1, Retries: 99},
			want: Settings{Enabled: true, Threads: 32, ChunkSize: 256 << 10, Retries: 10},
		},
		{
			name: "分片过大截断，重试 0 合法",
			in:   Settings{Enabled: true, Threads: 4, ChunkSize: 1 << 40, Retries: 0},
			want: Settings{Enabled: true, Threads: 4, ChunkSize: 32 << 20, Retries: 0},
		},
		{
			name: "负的重试次数回默认值",
			in:   Settings{Enabled: true, Threads: 1, ChunkSize: 8 << 20, Retries: -5},
			want: Settings{Enabled: true, Threads: 1, ChunkSize: 8 << 20, Retries: 3},
		},
	}
	for _, c := range cases {
		if got := c.in.Normalized(); got != c.want {
			t.Fatalf("%s: Normalized() = %+v，期望 %+v", c.name, got, c.want)
		}
	}
}

// TestManagerPauseResume 验证暂停保留暂存、恢复续传并最终完成。
func TestManagerPauseResume(t *testing.T) {
	data := randomBytes(4 << 20)
	srv := newTestServer(t, data, true)
	srv.rate = 1 << 20

	dir := t.TempDir()
	m := NewManager(dir, Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 2})
	dest := filepath.Join(dir, "paused.bin")

	task, err := m.AddCustom(srv.URL(), dest)
	if err != nil {
		t.Fatalf("AddCustom 失败: %v", err)
	}
	if task.Kind != taskKindCustom || task.Name != "paused.bin" || task.Status != StatusRunning {
		t.Fatalf("任务初始字段不对: %+v", task)
	}
	if task.ID == "" || task.CreatedAt == 0 || task.Total != -1 {
		t.Fatalf("任务初始字段不对: %+v", task)
	}

	waitFor(t, 20*time.Second, "任务开始下载", func() bool {
		cur, ok := m.Get(task.ID)
		return ok && cur.Done > 0
	})

	if err := m.Pause(task.ID); err != nil {
		t.Fatalf("Pause 失败: %v", err)
	}
	cur, ok := m.Get(task.ID)
	if !ok || cur.Status != StatusPaused {
		t.Fatalf("暂停后状态应为 paused，实际 %+v", cur)
	}

	sc := loadSidecar(dest + ".part.json")
	if sc == nil {
		t.Fatal("暂停后应保留 .part.json 续传 sidecar")
	}
	doneBefore := sumDone(sc)
	if doneBefore == 0 {
		t.Fatal("暂停时应已有数据落盘")
	}
	if _, err := os.Stat(dest + ".part"); err != nil {
		t.Fatalf("暂停后应保留 .part: %v", err)
	}
	assertNotExist(t, dest, "暂停时不应有目标文件")

	// 暂停后进度不应继续增长。
	time.Sleep(200 * time.Millisecond)
	if got := sumDone(loadSidecar(dest + ".part.json")); got != doneBefore {
		t.Fatalf("暂停后下载仍在继续: %d → %d", doneBefore, got)
	}
	// 重复 Pause 应当报错。
	if err := m.Pause(task.ID); err == nil {
		t.Fatal("重复 Pause 应当报错")
	}

	srv.resetStats()
	if err := m.Resume(task.ID); err != nil {
		t.Fatalf("Resume 失败: %v", err)
	}
	waitFor(t, 30*time.Second, "恢复后下载完成", func() bool {
		cur, ok := m.Get(task.ID)
		return ok && cur.Status == StatusCompleted
	})

	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("恢复后的内容不一致")
	}
	_, served, _ := srv.snapshot()
	remaining := int64(len(data)) - doneBefore
	if served > remaining+(64<<10) {
		t.Fatalf("恢复后请求了 %d 字节，而只剩 %d 字节，说明没有续传", served, remaining)
	}
	final, _ := m.Get(task.ID)
	if final.Done != int64(len(data)) || final.Total != int64(len(data)) {
		t.Fatalf("完成时 done/total 应等于文件大小: %+v", final)
	}
	assertNotExist(t, dest+".part", "完成后应清理")
	assertNotExist(t, dest+".part.json", "完成后应清理")
}

// TestManagerRedownloadFromPartial 验证「部分下载后重新下载」会清掉暂存从头开始。
func TestManagerRedownloadFromPartial(t *testing.T) {
	data := randomBytes(2 << 20)
	srv := newTestServer(t, data, true)
	srv.rate = 1 << 20

	dir := t.TempDir()
	m := NewManager(dir, Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 2})
	dest := filepath.Join(dir, "redownload.bin")

	task, err := m.AddCustom(srv.URL(), dest)
	if err != nil {
		t.Fatalf("AddCustom 失败: %v", err)
	}
	waitFor(t, 20*time.Second, "下载推进到一部分", func() bool {
		cur, ok := m.Get(task.ID)
		return ok && cur.Done > 0
	})
	if err := m.Pause(task.ID); err != nil {
		t.Fatalf("Pause 失败: %v", err)
	}

	srv.resetStats()
	if err := m.Redownload(task.ID); err != nil {
		t.Fatalf("Redownload 失败: %v", err)
	}
	cur, _ := m.Get(task.ID)
	if cur.Status != StatusRunning || cur.Done != 0 || cur.Total != -1 {
		t.Fatalf("重新下载后进度应归零并开始运行: %+v", cur)
	}
	waitFor(t, 30*time.Second, "重新下载完成", func() bool {
		c, ok := m.Get(task.ID)
		return ok && c.Status == StatusCompleted
	})

	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("重新下载后的内容不一致")
	}
	_, served, _ := srv.snapshot()
	if served < int64(len(data)) {
		t.Fatalf("重新下载应完整重下 %d 字节，实际只请求了 %d 字节", len(data), served)
	}
	if served > int64(len(data))+(64<<10) {
		t.Fatalf("重新下载请求了过多字节: %d（文件大小 %d）", served, len(data))
	}
}

// TestManagerCancel 验证取消会清理暂存，并且不留下目标文件。
func TestManagerCancel(t *testing.T) {
	data := randomBytes(2 << 20)
	srv := newTestServer(t, data, true)
	srv.rate = 1 << 20

	dir := t.TempDir()
	m := NewManager(dir, Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 1})
	dest := filepath.Join(dir, "canceled.bin")

	task, err := m.AddCustom(srv.URL(), dest)
	if err != nil {
		t.Fatalf("AddCustom 失败: %v", err)
	}
	waitFor(t, 20*time.Second, "下载推进到一部分", func() bool {
		cur, ok := m.Get(task.ID)
		return ok && cur.Done > 0
	})
	if err := m.Cancel(task.ID); err != nil {
		t.Fatalf("Cancel 失败: %v", err)
	}

	cur, ok := m.Get(task.ID)
	if !ok || cur.Status != StatusCanceled {
		t.Fatalf("取消后状态应为 canceled，实际 %+v", cur)
	}
	assertNotExist(t, dest+".part", "取消应清理暂存")
	assertNotExist(t, dest+".part.json", "取消应清理续传 sidecar")
	assertNotExist(t, dest, "取消不应留下目标文件")

	// 取消后不能再 Resume（此时没有可续传的暂存）。
	if err := m.Resume(task.ID); err == nil {
		t.Fatal("已取消的任务不应允许 Resume")
	}
}

// TestManagerRemove 验证移除：已完成的目标文件保留，未完成的暂存清理。
func TestManagerRemove(t *testing.T) {
	data := randomBytes(512 << 10)
	srv := newTestServer(t, data, true)

	dir := t.TempDir()
	m := NewManager(dir, Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 1})

	// 1) 已完成的任务：移除后目标文件保留。
	done := filepath.Join(dir, "done.bin")
	task, err := m.AddCustom(srv.URL(), done)
	if err != nil {
		t.Fatalf("AddCustom 失败: %v", err)
	}
	waitFor(t, 20*time.Second, "下载完成", func() bool {
		cur, ok := m.Get(task.ID)
		return ok && cur.Status == StatusCompleted
	})
	if err := m.Remove(task.ID); err != nil {
		t.Fatalf("Remove 失败: %v", err)
	}
	if _, ok := m.Get(task.ID); ok {
		t.Fatal("移除后不应还能查到任务")
	}
	if got := mustReadFile(t, done); !bytes.Equal(got, data) {
		t.Fatal("移除后已完成的目标文件应保留原样")
	}

	// 2) 暂停中的任务：移除后暂存被清理，不留目标文件。
	srv.rate = 1 << 20
	partial := filepath.Join(dir, "partial.bin")
	paused, err := m.AddCustom(srv.URL(), partial)
	if err != nil {
		t.Fatalf("AddCustom 失败: %v", err)
	}
	waitFor(t, 20*time.Second, "下载推进到一部分", func() bool {
		cur, ok := m.Get(paused.ID)
		return ok && cur.Done > 0
	})
	if err := m.Pause(paused.ID); err != nil {
		t.Fatalf("Pause 失败: %v", err)
	}
	if err := m.Remove(paused.ID); err != nil {
		t.Fatalf("Remove 失败: %v", err)
	}
	assertNotExist(t, partial+".part", "移除未完成任务应清理暂存")
	assertNotExist(t, partial+".part.json", "移除未完成任务应清理 sidecar")
	assertNotExist(t, partial, "未完成的任务不应留下目标文件")

	// 3) 正在运行的任务：移除会先停掉它再清理暂存。
	running := filepath.Join(dir, "running.bin")
	live, err := m.AddCustom(srv.URL(), running)
	if err != nil {
		t.Fatalf("AddCustom 失败: %v", err)
	}
	waitFor(t, 20*time.Second, "下载推进到一部分", func() bool {
		cur, ok := m.Get(live.ID)
		return ok && cur.Done > 0
	})
	if err := m.Remove(live.ID); err != nil {
		t.Fatalf("移除运行中的任务失败: %v", err)
	}
	if _, ok := m.Get(live.ID); ok {
		t.Fatal("移除后不应还能查到任务")
	}
	assertNotExist(t, running+".part", "移除运行中的任务应清理暂存")
	assertNotExist(t, running+".part.json", "移除运行中的任务应清理 sidecar")

	if list := m.List(); len(list) != 0 {
		t.Fatalf("列表应为空，实际 %+v", list)
	}
}

// TestManagerEventsAndPersistence 验证事件回调与任务列表持久化往返。
func TestManagerEventsAndPersistence(t *testing.T) {
	data := randomBytes(512 << 10)
	srv := newTestServer(t, data, true)

	dir := t.TempDir()
	m := NewManager(dir, Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 1})

	var mu sync.Mutex
	var events []Task
	m.SetEvents(Events{OnUpdate: func(task Task) {
		mu.Lock()
		events = append(events, task)
		mu.Unlock()
	}})

	dest := filepath.Join(dir, "event.bin")
	task, err := m.AddCustom(srv.URL(), dest)
	if err != nil {
		t.Fatalf("AddCustom 失败: %v", err)
	}
	waitFor(t, 20*time.Second, "事件里出现 completed", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, e := range events {
			if e.ID == task.ID && e.Status == StatusCompleted {
				return true
			}
		}
		return false
	})

	mu.Lock()
	seen := map[Status]bool{}
	var last Task
	for _, e := range events {
		if e.ID != task.ID {
			continue
		}
		seen[e.Status] = true
		last = e
	}
	mu.Unlock()
	if !seen[StatusRunning] {
		t.Fatal("事件里应出现 running 状态")
	}
	if !seen[StatusCompleted] {
		t.Fatal("事件里应出现 completed 状态")
	}
	if last.Done != int64(len(data)) || last.Total != int64(len(data)) {
		t.Fatalf("最终事件应是 done==total==%d，实际 %+v", len(data), last)
	}

	// 持久化文件存在且内容正确。
	path := filepath.Join(dir, tasksFileName)
	raw := mustReadFile(t, path)
	var saved []Task
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatalf("解析 %s 失败: %v", path, err)
	}
	if len(saved) != 1 || saved[0].ID != task.ID || saved[0].Status != StatusCompleted {
		t.Fatalf("持久化内容不对: %+v", saved)
	}

	// 新的 Manager 能读回历史任务。
	m2 := NewManager(dir, DefaultSettings())
	got, ok := m2.Get(task.ID)
	if !ok {
		t.Fatal("新 Manager 应读回历史任务")
	}
	if got.Status != StatusCompleted || got.Destination != dest || got.Kind != taskKindCustom || got.Total != int64(len(data)) {
		t.Fatalf("读回的任务字段不对: %+v", got)
	}
	if len(m2.List()) != 1 {
		t.Fatalf("读回的任务数量不对: %d", len(m2.List()))
	}

	// 上次退出时 running/pending 的任务应恢复成 paused，且不自动开始。
	saved[0].Status = StatusRunning
	saved = append(saved, Task{
		ID: "pending-1", URL: srv.URL(), Destination: filepath.Join(dir, "pending.bin"),
		Name: "pending.bin", Kind: taskKindCustom, Status: StatusPending, Total: 123,
	})
	blob, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	if err := writeFileAtomic(path, blob); err != nil {
		t.Fatalf("写入 %s 失败: %v", path, err)
	}

	m3 := NewManager(dir, DefaultSettings())
	if got, ok := m3.Get(task.ID); !ok || got.Status != StatusPaused {
		t.Fatalf("running 任务读回应变成 paused，实际 %+v", got)
	}
	if got, ok := m3.Get("pending-1"); !ok || got.Status != StatusPaused {
		t.Fatalf("pending 任务读回应变成 paused，实际 %+v", got)
	}
	time.Sleep(150 * time.Millisecond)
	if got, _ := m3.Get("pending-1"); got.Status != StatusPaused || got.Done != 0 {
		t.Fatalf("读回后不应自动开始下载: %+v", got)
	}
}

// TestManagerPersistenceSkippedWithoutDataDir 验证 dataDir 为空时不写盘。
func TestManagerPersistenceSkippedWithoutDataDir(t *testing.T) {
	data := randomBytes(64 << 10)
	srv := newTestServer(t, data, true)

	m := NewManager("", DefaultSettings())
	dest := filepath.Join(t.TempDir(), "nopersist.bin")
	task, err := m.AddCustom(srv.URL(), dest)
	if err != nil {
		t.Fatalf("AddCustom 失败: %v", err)
	}
	waitFor(t, 20*time.Second, "下载完成", func() bool {
		cur, ok := m.Get(task.ID)
		return ok && cur.Status == StatusCompleted
	})
	if got := mustReadFile(t, dest); !bytes.Equal(got, data) {
		t.Fatal("下载内容不一致")
	}
	if list := m.List(); len(list) != 1 {
		t.Fatalf("内存任务列表应保留 1 个任务，实际 %d", len(list))
	}
}

// TestManagerRejectsInvalidAddCustom 验证 AddCustom 的参数校验。
func TestManagerRejectsInvalidAddCustom(t *testing.T) {
	m := NewManager("", DefaultSettings())
	if _, err := m.AddCustom("ftp://example.com/a.bin", filepath.Join(t.TempDir(), "a.bin")); err == nil {
		t.Fatal("非 http/https 链接应当报错")
	}
	if _, err := m.AddCustom("https://example.com/a.bin", "   "); err == nil {
		t.Fatal("空的目标路径应当报错")
	}
	if err := m.Pause("no-such-task"); err == nil {
		t.Fatal("不存在的任务应当报错")
	}
	if err := m.Remove("no-such-task"); err == nil {
		t.Fatal("不存在的任务应当报错")
	}
	if _, ok := m.Get("no-such-task"); ok {
		t.Fatal("不存在的任务不应查得到")
	}
}

// TestManagerSetSettingsAndProxy 验证切换设置与代理后会重建引擎，下载仍然可用。
func TestManagerSetSettingsAndProxy(t *testing.T) {
	data := randomBytes(512 << 10)
	srv := newTestServer(t, data, true)

	m := NewManager("", Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 1})
	m.SetSettings(Settings{Enabled: false, Threads: 2, ChunkSize: 1 << 20, Retries: 0})
	got := m.Settings()
	if got.Enabled || got.Threads != 2 || got.ChunkSize != 1<<20 || got.Retries != 0 {
		t.Fatalf("设置没有更新: %+v", got)
	}

	// 走一遍代理函数（返回 nil 表示直连），再恢复默认。
	m.SetProxy(func(*http.Request) (*url.URL, error) { return nil, nil })
	dest := filepath.Join(t.TempDir(), "proxy.bin")
	if err := m.Fetch(context.Background(), srv.URL(), dest, sha1Hex(data), nil); err != nil {
		t.Fatalf("设置代理后下载失败: %v", err)
	}
	m.SetProxy(nil)

	dest2 := filepath.Join(t.TempDir(), "after.bin")
	if err := m.Fetch(context.Background(), srv.URL(), dest2, sha1Hex(data), nil); err != nil {
		t.Fatalf("恢复默认代理后下载失败: %v", err)
	}
	if got := mustReadFile(t, dest2); !bytes.Equal(got, data) {
		t.Fatal("下载内容不一致")
	}
}

// TestManagerConcurrentControl 并发地暂停/恢复/切设置/列任务，验证没有竞态也没有
// 被旧 goroutine 覆盖的状态（配合 -race 运行）。
func TestManagerConcurrentControl(t *testing.T) {
	data := randomBytes(1 << 20)
	srv := newTestServer(t, data, true)
	srv.rate = 1 << 20

	dir := t.TempDir()
	m := NewManager(dir, Settings{Enabled: true, Threads: 4, ChunkSize: 256 << 10, Retries: 1})

	ids := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		task, err := m.AddCustom(srv.URL(), filepath.Join(dir, fmt.Sprintf("c%d.bin", i)))
		if err != nil {
			t.Fatalf("AddCustom 失败: %v", err)
		}
		ids = append(ids, task.ID)
	}

	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 8; i++ {
				_ = m.List()
				for _, id := range ids {
					if _, ok := m.Get(id); !ok {
						continue
					}
					if (g+i)%3 == 0 {
						_ = m.Pause(id)
					} else {
						_ = m.Resume(id)
					}
				}
				m.SetSettings(Settings{
					Enabled: (g+i)%2 == 0, Threads: 4, ChunkSize: 256 << 10, Retries: 1,
				})
				m.SetProxy(nil)
			}
		}(g)
	}
	wg.Wait()

	// 最后把所有任务恢复并等它们跑完。
	for _, id := range ids {
		finalID := id
		waitFor(t, 60*time.Second, "任务最终完成", func() bool {
			cur, ok := m.Get(finalID)
			if !ok {
				return false
			}
			switch cur.Status {
			case StatusCompleted:
				return true
			case StatusPaused, StatusFailed:
				_ = m.Resume(finalID)
			}
			return false
		})
	}

	for i, id := range ids {
		cur, ok := m.Get(id)
		if !ok || cur.Status != StatusCompleted {
			t.Fatalf("任务 %s 未完成: %+v", id, cur)
		}
		if cur.Done != int64(len(data)) || cur.Total != int64(len(data)) {
			t.Fatalf("任务 %s 完成时 done/total 不对: %+v", id, cur)
		}
		got := mustReadFile(t, filepath.Join(dir, fmt.Sprintf("c%d.bin", i)))
		if !bytes.Equal(got, data) {
			t.Fatalf("任务 %s 的内容不一致", id)
		}
	}

	// 收尾：状态在锁内先改、再落盘（writeFileAtomic 先写 .tmp 再改名），所以测试
	// 看到 completed 时后台可能还在写 downloads.json。等最后一次落盘结束再返回，
	// 否则 t.TempDir() 的清理会和后台写盘撞上（Windows 上报「目录不为空」）。
	waitFor(t, 10*time.Second, "任务列表持久化收尾", func() bool {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return false
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".tmp") {
				return false
			}
		}
		raw, err := os.ReadFile(filepath.Join(dir, tasksFileName))
		if err != nil {
			return false
		}
		var saved []Task
		if err := json.Unmarshal(raw, &saved); err != nil {
			return false
		}
		if len(saved) != len(ids) {
			return false
		}
		for _, item := range saved {
			if item.Status != StatusCompleted {
				return false
			}
		}
		return true
	})
}
