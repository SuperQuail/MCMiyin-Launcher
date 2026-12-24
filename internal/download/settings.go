package download

// 默认值与取值范围，口径与 internal/config 里的 Download 保持一致。
const (
	defaultEnabled   = true
	defaultThreads   = 8
	minThreads       = 1
	maxThreads       = 32
	defaultChunkSize = 2 << 20
	minChunkSize     = 256 << 10
	maxChunkSize     = 32 << 20
	defaultRetries   = 5
	minRetries       = 0
	maxRetries       = 10
)

// Settings 是下载器设置。字段名与 json tag 与 internal/config 的 Download 一一
// 对应，由 app.go 负责转换；本包不依赖 internal/config。
type Settings struct {
	// Enabled 是否启用多线程（并发 Range 分片）。false 时单线程，但仍保留
	// 续传与校验能力。
	Enabled bool `json:"enabled"`
	// Threads 并发线程数，默认 8，范围 1..32。
	Threads int `json:"threads"`
	// ChunkSize 单个分片大小（字节），默认 2 MiB，范围 256 KiB..32 MiB。
	ChunkSize int64 `json:"chunk_size"`
	// Retries 每个分片的重试次数，默认 5（对齐 HMCL FetchTask 的 DEFAULT_RETRY），范围 0..10。
	Retries int `json:"retries"`
}

// DefaultSettings 返回默认设置。
func DefaultSettings() Settings {
	return Settings{
		Enabled:   defaultEnabled,
		Threads:   defaultThreads,
		ChunkSize: defaultChunkSize,
		Retries:   defaultRetries,
	}
}

// Normalized 把越界的字段拉回合法范围，返回一份可安全使用的设置。
//
// 与 internal/config 的 Normalize 保持同样的口径：
//   - Threads <= 0 视为「没填」→ 默认 8，大于 32 截到 32；
//   - ChunkSize <= 0 视为「没填」→ 默认 2 MiB，其余截到 [256 KiB, 32 MiB]；
//   - Retries < 0 视为「没填」→ 默认 5，大于 10 截到 10（0 是合法值：不重试）；
//   - Enabled 不做「纠正」：false 是合法且常见的选择（单线程），不能依默认值推断。
func (s Settings) Normalized() Settings {
	out := s

	if out.Threads <= 0 {
		out.Threads = defaultThreads
	}
	if out.Threads < minThreads {
		out.Threads = minThreads
	}
	if out.Threads > maxThreads {
		out.Threads = maxThreads
	}

	if out.ChunkSize <= 0 {
		out.ChunkSize = defaultChunkSize
	}
	if out.ChunkSize < minChunkSize {
		out.ChunkSize = minChunkSize
	}
	if out.ChunkSize > maxChunkSize {
		out.ChunkSize = maxChunkSize
	}

	if out.Retries < minRetries {
		out.Retries = defaultRetries
	}
	if out.Retries > maxRetries {
		out.Retries = maxRetries
	}

	return out
}

// workers 返回实际使用的并发数：关闭多线程时固定为 1。
func (s Settings) workers() int {
	if !s.Enabled {
		return 1
	}
	return max(s.Threads, 1)
}
