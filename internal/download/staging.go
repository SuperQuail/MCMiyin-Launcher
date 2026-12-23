package download

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
)

// 暂存文件后缀：下载中的内容写在 <dest>.part，续传状态写在 <dest>.part.json。
const (
	partSuffix    = ".part"
	sidecarSuffix = ".part.json"
)

// stagingPaths 返回 dest 对应的暂存文件与续传 sidecar 路径。
func stagingPaths(dest string) (partPath, sidePath string) {
	return dest + partSuffix, dest + sidecarSuffix
}

// chunkState 是分片在 sidecar 里的持久化形态。
type chunkState struct {
	// Start 分片起始偏移（含）。
	Start int64 `json:"start"`
	// End 分片结束偏移（不含）。
	End int64 `json:"end"`
	// Done 该分片已写入的字节数（从 Start 起算）。
	Done int64 `json:"done"`
}

// sidecar 是 <dest>.part.json 的内容，用于断点续传。
type sidecar struct {
	URL       string       `json:"url"`
	Total     int64        `json:"total"`
	SHA1      string       `json:"sha1"`
	ChunkSize int64        `json:"chunk_size"`
	ETag      string       `json:"etag,omitempty"`
	Modified  string       `json:"last_modified,omitempty"`
	Chunks    []chunkState `json:"chunks"`
}

// chunk 是运行期的分片：done 由持有它的 worker 更新，快照从别的 goroutine 读，
// 所以用原子量。
type chunk struct {
	start int64
	end   int64 // 不含
	done  atomic.Int64
}

// newChunk 创建分片，done 为已落盘字节数（续传时非 0）。
func newChunk(start, end, done int64) *chunk {
	c := &chunk{start: start, end: end}
	c.done.Store(done)
	return c
}

// remaining 返回分片还差多少字节。
func (c *chunk) remaining() int64 {
	return c.end - c.start - c.done.Load()
}

// planChunks 把 [0, total) 按 chunkSize 切成一份全新计划。
func planChunks(total, chunkSize int64) []*chunk {
	if total <= 0 {
		return nil
	}
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	}
	out := make([]*chunk, 0, (total+chunkSize-1)/chunkSize)
	for start := int64(0); start < total; start += chunkSize {
		end := start + chunkSize
		if end > total {
			end = total
		}
		out = append(out, newChunk(start, end, 0))
	}
	return out
}

// loadSidecar 读取续传 sidecar；文件不存在或内容不可用时返回 nil。
func loadSidecar(path string) *sidecar {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var sc sidecar
	if err := json.Unmarshal(data, &sc); err != nil {
		return nil
	}
	if sc.Total < 0 || len(sc.Chunks) == 0 {
		return nil
	}
	return &sc
}

// saveSidecar 原子写 sidecar。
func saveSidecar(path string, sc *sidecar) error {
	data, err := json.Marshal(sc)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// resumeChunks 尝试用 sidecar 里的分片恢复续传。
//
// 只有 sidecar 完整覆盖 [0, total) 且与本次资源（url/total/sha1/校验器）一致时
// 才复用，否则返回 ok=false 由调用方重新分片——宁可重新下载，也不拼出错误的文件。
func resumeChunks(sc *sidecar, rawURL string, total int64, sha1Hex, etag, modified string) ([]*chunk, int64, bool) {
	if sc == nil || sc.Total != total || len(sc.Chunks) == 0 {
		return nil, 0, false
	}
	if sc.URL != rawURL || sc.SHA1 != sha1Hex {
		return nil, 0, false
	}
	// 服务器给了校验器就必须对得上：资源换了内容，旧的字节不能复用。
	if sc.ETag != "" && etag != "" && sc.ETag != etag {
		return nil, 0, false
	}
	if sc.ETag == "" && sc.Modified != "" && modified != "" && sc.Modified != modified {
		return nil, 0, false
	}

	out := make([]*chunk, 0, len(sc.Chunks))
	var cursor, done int64
	for _, cs := range sc.Chunks {
		if cs.Start != cursor || cs.End <= cs.Start || cs.End > total {
			return nil, 0, false
		}
		d := cs.Done
		if d < 0 {
			d = 0
		}
		if d > cs.End-cs.Start {
			d = cs.End - cs.Start
		}
		out = append(out, newChunk(cs.Start, cs.End, d))
		done += d
		cursor = cs.End
	}
	if cursor != total {
		return nil, 0, false
	}
	return out, done, true
}

// snapshotChunks 把运行期分片转成可持久化的形态。
func snapshotChunks(chunks []*chunk) []chunkState {
	out := make([]chunkState, 0, len(chunks))
	for _, c := range chunks {
		out = append(out, chunkState{Start: c.start, End: c.end, Done: c.done.Load()})
	}
	return out
}

// discardStaging 删除 dest 的暂存文件与续传 sidecar（不存在不算错）。
func discardStaging(dest string) error {
	partPath, sidePath := stagingPaths(dest)
	var firstErr error
	for _, p := range []string{partPath, sidePath} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// hashFileSHA1 流式计算文件的 sha1（小写十六进制）与大小。
func hashFileSHA1(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()

	h := sha1.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// writeFileAtomic 用「同目录临时文件 + rename」原子替换目标文件：
// 临时文件与目标同分区，rename 才是原子的，写到一半崩溃也不会留下半个文件。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录 %s 失败: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	// rename 成功后临时文件名已经不存在，这里只是兜底清理。
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入临时文件失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("刷盘临时文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换文件 %s 失败: %w", path, err)
	}
	return nil
}
