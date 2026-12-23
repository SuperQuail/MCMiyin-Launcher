package launch

import "sync"

// DefaultLogCapacity 是每个实例会话默认保留的日志行数（环形缓冲，超出丢最旧的）。
const DefaultLogCapacity = 5000

// LogRing 是固定容量的日志行环形缓冲。
//
// 前端日志窗口可能在后端已经推了一批 launch:log 之后才挂载，GetLaunchLog 就是
// 用来补齐这些「早期日志」的：后端每收到一行就 Add 一次，前端来取时 Lines 返回
// 当前缓冲里的全部行（从旧到新）。容量满了以后丢最旧的，保证内存有上限。
//
// 所有方法都是并发安全的（启动 goroutine 在写，Wails 绑定线程在读）。
type LogRing struct {
	mu    sync.Mutex
	lines []string
	// start 是环形缓冲的写入位置（lines 满了以后按 (start+i) % cap 取第 i 行）。
	start int
	full  bool
	cap   int
}

// NewLogRing 创建一个最多保存 capacity 行的环形缓冲；capacity <= 0 时用 DefaultLogCapacity。
func NewLogRing(capacity int) *LogRing {
	if capacity <= 0 {
		capacity = DefaultLogCapacity
	}
	return &LogRing{lines: make([]string, 0, min(capacity, 1024)), cap: capacity}
}

// Add 追加一行日志。
func (r *LogRing) Add(line string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(r.lines) < r.cap {
		r.lines = append(r.lines, line)
		return
	}
	// 满了：覆盖最旧的一行。
	r.lines[r.start] = line
	r.start = (r.start + 1) % r.cap
	r.full = true
}

// Lines 返回缓冲里的全部日志行（从旧到新）的副本；没有日志时返回空切片。
func (r *LogRing) Lines() []string {
	if r == nil {
		return []string{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]string, 0, len(r.lines))
	if !r.full {
		out = append(out, r.lines...)
		return out
	}
	out = append(out, r.lines[r.start:]...)
	out = append(out, r.lines[:r.start]...)
	return out
}

// Len 返回缓冲里当前的行数。
func (r *LogRing) Len() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.lines)
}
