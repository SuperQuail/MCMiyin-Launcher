package download

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// testServer 是一个可控的下载测试服务器：支持 Range（可关掉）、限速（便于中途
// 取消/暂停），并记录每一次请求，供测试断言「发生了多个并发 Range 请求」。
type testServer struct {
	srv *httptest.Server

	data         []byte
	etag         string
	lastModified string
	supportRange bool
	// rate 是限速（字节/秒），0 表示不限速。
	rate int64
	// capRange 是单次区间响应的最大字节数，0 表示不截短（模拟会截短区间的 CDN）。
	capRange int64
	// ignoreRangeAfterProbe 为 true 时，除了带 Range: bytes=0-0 的请求，其余请求
	// 一律返回 200 整包（模拟「声明支持 Range 却忽略它」的不靠谱服务器）。
	ignoreRangeAfterProbe bool

	// transientStatus / transientLeft / transientRetryAfter 模拟瞬时失败：前
	// transientLeft 个请求返回 transientStatus（并带上 transientRetryAfter 头）。
	transientStatus     int
	transientLeft       int
	transientRetryAfter string

	mu          sync.Mutex
	records     []reqRecord
	userAgents  []string
	served      int64
	inFlight    int
	maxInFlight int
}

// reqRecord 是一次请求的记录。
type reqRecord struct {
	method string
	// rangeHeader 是请求头 Range 的原值。
	rangeHeader string
	// acceptEncoding 是请求头 Accept-Encoding 的原值。
	acceptEncoding string
	status         int
	// partial 表示返回了 206。
	partial bool
	// start / end 是本次响应的字节区间（含两端）。
	start int64
	end   int64
}

// rangeBytes 返回本次响应覆盖的字节数。
func (r reqRecord) rangeBytes() int64 {
	if r.end < r.start {
		return 0
	}
	return r.end - r.start + 1
}

// newTestServer 启动测试服务器。etag 固定，便于验证续传时资源未变的判断。
func newTestServer(t *testing.T, data []byte, supportRange bool) *testServer {
	t.Helper()
	s := &testServer{
		data:         data,
		etag:         `"mcm-` + strconv.Itoa(len(data)) + `"`,
		lastModified: "Mon, 02 Jan 2006 15:04:05 GMT",
		supportRange: supportRange,
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	return s
}

// URL 返回测试资源的地址。
func (s *testServer) URL() string { return s.srv.URL + "/resource.bin" }

// Close 关闭测试服务器（一般由 t.Cleanup 调用）。
func (s *testServer) Close() { s.srv.Close() }

// resetStats 清空请求记录与统计，用于区分「第一次运行」和「续传」。
func (s *testServer) resetStats() {
	s.mu.Lock()
	s.records = nil
	s.served = 0
	s.maxInFlight = 0
	s.mu.Unlock()
}

// setTransientFailure 让接下来的 count 个请求返回 status（并带上 Retry-After 头），
// 之后的请求正常响应。
func (s *testServer) setTransientFailure(status, count int, retryAfter string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.transientStatus = status
	s.transientLeft = count
	s.transientRetryAfter = retryAfter
}

// snapshot 返回当前统计的快照。
func (s *testServer) snapshot() (records []reqRecord, served int64, maxInFlight int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	records = append([]reqRecord(nil), s.records...)
	return records, s.served, s.maxInFlight
}

// userAgentList 返回记录到的所有请求的 User-Agent。
func (s *testServer) userAgentList() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.userAgents...)
}

// chunkRequests 返回「成规模的 Range 请求」列表（排除只取 1 字节的探测请求）。
//
// 首请求不带 Range，所以这里列出来的都是真正切片的 Range 请求。
func (s *testServer) chunkRequests() []reqRecord {
	records, _, _ := s.snapshot()
	out := make([]reqRecord, 0, len(records))
	for _, r := range records {
		if r.partial && r.rangeBytes() > 1 {
			out = append(out, r)
		}
	}
	return out
}

func (s *testServer) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.inFlight++
	if s.inFlight > s.maxInFlight {
		s.maxInFlight = s.inFlight
	}
	s.userAgents = append(s.userAgents, r.Header.Get("User-Agent"))
	if s.transientLeft > 0 {
		s.transientLeft--
		status, retryAfter := s.transientStatus, s.transientRetryAfter
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			s.inFlight--
			s.mu.Unlock()
		}()
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.WriteHeader(status)
		return
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.inFlight--
		s.mu.Unlock()
	}()

	total := int64(len(s.data))
	rangeHeader := r.Header.Get("Range")
	start, end := int64(0), total-1
	partial := false

	if rangeHeader != "" {
		if total == 0 {
			w.Header().Set("Content-Range", "bytes */0")
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			s.mu.Lock()
			s.records = append(s.records, reqRecord{
				method:         r.Method,
				rangeHeader:    rangeHeader,
				acceptEncoding: r.Header.Get("Accept-Encoding"),
				status:         http.StatusRequestedRangeNotSatisfiable,
				start:          0,
				end:            -1,
			})
			s.mu.Unlock()
			return
		}
		if s.supportRange && !(s.ignoreRangeAfterProbe && rangeHeader != "bytes=0-0") {
			if a, b, ok := parseTestRange(rangeHeader, total); ok {
				if s.capRange > 0 && b-a+1 > s.capRange {
					b = a + s.capRange - 1
				}
				start, end, partial = a, b, true
			}
		}
	}

	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("ETag", s.etag)
	h.Set("Last-Modified", s.lastModified)
	if s.supportRange {
		h.Set("Accept-Ranges", "bytes")
	} else {
		h.Set("Accept-Ranges", "none")
	}
	if partial {
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
	}
	h.Set("Content-Length", strconv.FormatInt(end-start+1, 10))

	status := http.StatusOK
	if partial {
		status = http.StatusPartialContent
	}
	w.WriteHeader(status)

	rec := reqRecord{
		method:         r.Method,
		rangeHeader:    rangeHeader,
		acceptEncoding: r.Header.Get("Accept-Encoding"),
		status:         status,
		partial:        partial,
		start:          start,
		end:            end,
	}
	if r.Method == http.MethodHead {
		rec.start, rec.end = total-1, 0
		s.mu.Lock()
		s.records = append(s.records, rec)
		s.mu.Unlock()
		return
	}
	// 先登记请求再写响应体：客户端读完响应时记录一定已经可见，避免并发时序导致
	// 快照偶尔看到空记录。
	s.mu.Lock()
	s.records = append(s.records, rec)
	s.mu.Unlock()
	served := s.writeBody(w, r, start, end)
	s.mu.Lock()
	s.served += served
	s.mu.Unlock()
}

// writeBody 按区间把数据写给客户端，必要时限速。返回实际写出的字节数。
func (s *testServer) writeBody(w http.ResponseWriter, r *http.Request, start, end int64) int64 {
	flusher, _ := w.(http.Flusher)
	buf := s.data[start : end+1]
	chunk := 32 << 10
	if s.rate > 0 {
		chunk = 8 << 10
	}

	var sent int64
	began := time.Now()
	for len(buf) > 0 {
		if s.rate > 0 {
			want := time.Duration(sent) * time.Second / time.Duration(s.rate)
			if d := want - time.Since(began); d > 0 {
				timer := time.NewTimer(d)
				select {
				case <-r.Context().Done():
					timer.Stop()
					return sent
				case <-timer.C:
				}
			}
		}
		select {
		case <-r.Context().Done():
			return sent
		default:
		}

		n := min(chunk, len(buf))
		nw, err := w.Write(buf[:n])
		if nw > 0 {
			sent += int64(nw)
			buf = buf[nw:]
		}
		if flusher != nil {
			flusher.Flush()
		}
		if err != nil {
			// 客户端断开（取消/暂停）：记下已发送的字节数就结束。
			return sent
		}
	}
	return sent
}

// parseTestRange 解析测试用的 Range 请求头。
func parseTestRange(header string, total int64) (start, end int64, ok bool) {
	spec, found := strings.CutPrefix(header, "bytes=")
	if !found {
		return 0, 0, false
	}
	a, b, found := strings.Cut(spec, "-")
	if !found {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil || start < 0 || start >= total {
		return 0, 0, false
	}
	end = total - 1
	if b != "" {
		end, err = strconv.ParseInt(b, 10, 64)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= total {
			end = total - 1
		}
	}
	return start, end, true
}

// randomBytes 生成确定性的随机字节（固定种子，失败可复现）。
func randomBytes(n int) []byte {
	r := rand.New(rand.NewSource(42))
	b := make([]byte, n)
	_, _ = r.Read(b)
	return b
}

// sha1Hex 计算字节串的 sha1 十六进制（小写）。
func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}
