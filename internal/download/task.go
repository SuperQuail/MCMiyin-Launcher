package download

// Status 是下载任务的状态。
type Status string

// 任务状态取值。
const (
	// StatusPending 已创建、尚未开始（读盘恢复时也可能见到）。
	StatusPending Status = "pending"
	// StatusRunning 正在下载。
	StatusRunning Status = "running"
	// StatusPaused 已暂停，暂存文件保留，可恢复续传。
	StatusPaused Status = "paused"
	// StatusCompleted 已完成，目标文件已就位。
	StatusCompleted Status = "completed"
	// StatusFailed 失败，Error 里有原因。
	StatusFailed Status = "failed"
	// StatusCanceled 已取消，暂存文件已清理。
	StatusCanceled Status = "canceled"
)

// Task 是一个自定义链接下载任务（也是持久化到 downloads.json 的形态）。
type Task struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Destination string `json:"destination"`
	// Name 是目标文件名（filepath.Base(Destination)）。
	Name string `json:"name"`
	// Kind 任务类型，自定义链接下载固定为 "custom"。
	Kind string `json:"kind"`
	// Status 当前状态。
	Status Status `json:"status"`
	// Done 已下载字节数。
	Done int64 `json:"done"`
	// Total 总字节数，-1 表示未知。
	Total int64 `json:"total"`
	// Error 失败原因（中文，链接已脱敏）。
	Error string `json:"error,omitempty"`
	// CreatedAt 创建时间（unix 毫秒）。
	CreatedAt int64 `json:"created_at"`
}

// taskKindCustom 是自定义链接任务的 Kind。
const taskKindCustom = "custom"

// Events 是下载管理器的事件回调。
//
// 回调在下载 goroutine 之外的调度点上同步执行，实现里不要阻塞：
// 状态变化（running/paused/completed/failed/canceled）必发，进度按约 120ms
// 节流发送。
type Events struct {
	// OnUpdate 在任务状态或进度变化时调用。
	OnUpdate func(Task)
}
