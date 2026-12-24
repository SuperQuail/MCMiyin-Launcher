package download

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestIsRetryableStatus 检查哪些状态码值得重试。
func TestIsRetryableStatus(t *testing.T) {
	retryable := []int{
		http.StatusRequestTimeout,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout,
	}
	for _, code := range retryable {
		if !isRetryableStatus(code) {
			t.Errorf("HTTP %d 应当可重试", code)
		}
	}
	permanent := []int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusGone}
	for _, code := range permanent {
		if isRetryableStatus(code) {
			t.Errorf("HTTP %d 不该重试", code)
		}
	}
}

// TestRetryDelayFor 检查 Retry-After 的解析与夹取范围。
func TestRetryDelayFor(t *testing.T) {
	header := func(value string) *http.Response {
		resp := &http.Response{Header: http.Header{}}
		if value != "" {
			resp.Header.Set("Retry-After", value)
		}
		return resp
	}

	if got := retryDelayFor(nil); got != retryDelay {
		t.Errorf("没有响应时应当用默认等待 %s，实际 %s", retryDelay, got)
	}
	if got := retryDelayFor(header("")); got != retryDelay {
		t.Errorf("没有 Retry-After 时应当用默认等待 %s，实际 %s", retryDelay, got)
	}
	if got := retryDelayFor(header("5")); got != 5*time.Second {
		t.Errorf("Retry-After: 5 应当等待 5s，实际 %s", got)
	}
	if got := retryDelayFor(header("0")); got != retryDelay {
		t.Errorf("Retry-After: 0 应当退到默认等待 %s，实际 %s", retryDelay, got)
	}
	if got := retryDelayFor(header("3600")); got != maxRetryAfter {
		t.Errorf("过大的 Retry-After 应当被夹到 %s，实际 %s", maxRetryAfter, got)
	}
	if got := retryDelayFor(header("not-a-number")); got != retryDelay {
		t.Errorf("无法解析的 Retry-After 应当用默认等待 %s，实际 %s", retryDelay, got)
	}

	// HTTP 日期形式：取「距今的等待时间」，允许一点误差。
	when := time.Now().Add(3 * time.Second).UTC().Format(http.TimeFormat)
	got := retryDelayFor(header(when))
	if got < 2*time.Second || got > 4*time.Second {
		t.Errorf("HTTP 日期形式的 Retry-After 应当等到该时刻（约 3s），实际 %s", got)
	}
}

// TestFetchRetriesTransientStatus 检查瞬时失败（408 / 429 / 503）会重试并最终成功。
func TestFetchRetriesTransientStatus(t *testing.T) {
	cases := []struct {
		name   string
		status int
	}{
		{"请求超时 408", http.StatusRequestTimeout},
		{"限流 429", http.StatusTooManyRequests},
		{"服务不可用 503", http.StatusServiceUnavailable},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := randomBytes(1024)
			s := newTestServer(t, data, false)
			s.setTransientFailure(c.status, 1, "")

			eng := newEngine(Settings{Enabled: false, Retries: 2}, nil, nil)
			dest := filepath.Join(t.TempDir(), "out.bin")

			began := time.Now()
			if err := eng.fetch(context.Background(), s.URL(), dest, sha1Hex(data), nil); err != nil {
				t.Fatalf("瞬时失败后应当重试成功，实际错误: %v", err)
			}
			if elapsed := time.Since(began); elapsed < retryDelay {
				t.Errorf("重试前应当等待至少 %s，实际只等了 %s", retryDelay, elapsed)
			}

			got, err := os.ReadFile(dest)
			if err != nil {
				t.Fatalf("读取下载结果失败: %v", err)
			}
			if string(got) != string(data) {
				t.Errorf("下载内容不符：长度 %d，期望 %d", len(got), len(data))
			}
		})
	}
}

// TestFetchRetryAfterIsHonored 检查带 Retry-After 的 429 会按该时长等待。
func TestFetchRetryAfterIsHonored(t *testing.T) {
	data := randomBytes(512)
	s := newTestServer(t, data, false)
	s.setTransientFailure(http.StatusTooManyRequests, 1, "1")

	eng := newEngine(Settings{Enabled: false, Retries: 1}, nil, nil)
	dest := filepath.Join(t.TempDir(), "out.bin")

	began := time.Now()
	if err := eng.fetch(context.Background(), s.URL(), dest, "", nil); err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if elapsed := time.Since(began); elapsed < time.Second {
		t.Errorf("Retry-After: 1 应当等待 1s，实际 %s", elapsed)
	}
	if got, err := os.ReadFile(dest); err != nil || len(got) != len(data) {
		t.Errorf("下载结果不对：长度 %d（err=%v）", len(got), err)
	}
}

// TestFetchPermanentStatusNotRetried 检查 404 这类永久失败不重试。
func TestFetchPermanentStatusNotRetried(t *testing.T) {
	s := newTestServer(t, randomBytes(128), false)
	s.setTransientFailure(http.StatusNotFound, 100, "")

	eng := newEngine(Settings{Enabled: false, Retries: 3}, nil, nil)
	dest := filepath.Join(t.TempDir(), "out.bin")

	err := eng.fetch(context.Background(), s.URL(), dest, "", nil)
	if err == nil {
		t.Fatal("404 应当返回错误")
	}
	if !isPermanent(err) {
		t.Errorf("404 应当被标记为永久错误: %v", err)
	}
	if n := len(s.userAgentList()); n != 1 {
		t.Errorf("404 不该重试，实际发了 %d 个请求", n)
	}
}

// TestRetryDelayBounds 用数字形式确认上下界常量关系正确。
func TestRetryDelayBounds(t *testing.T) {
	if retryDelay <= 0 || maxRetryAfter <= retryDelay {
		t.Fatalf("常量取值不合理：retryDelay=%s maxRetryAfter=%s", retryDelay, maxRetryAfter)
	}
	if got := retryDelayFor(&http.Response{Header: http.Header{
		"Retry-After": []string{strconv.Itoa(int(maxRetryAfter/time.Second) + 10)},
	}}); got != maxRetryAfter {
		t.Errorf("超过上限的 Retry-After 应当被夹到 %s，实际 %s", maxRetryAfter, got)
	}
}
