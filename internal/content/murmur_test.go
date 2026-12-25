package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMurmurHash32Vectors 用独立算出的参考值验证 32 位实现。
//
// 参考值按 MurmurHash2 的算法说明（seed ^ length 作初值、4 字节小端混合、尾部低位
// 先行、两轮收尾）用另一份实现算出，用来钉住本包实现的取整与字节序。
func TestMurmurHash32Vectors(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		seed uint32
		want uint32
	}{
		{"空串 seed=0", nil, 0, 0x00000000},
		{"空串 seed=1", nil, 1, 0x5BD15E36},
		{"abc seed=1", []byte("abc"), 1, 0x60A4FCC1},
		{"hello seed=1", []byte("hello"), 1, 0xA631918E},
		{"abcd seed=1", []byte("abcd"), 1, 0xC93F7A16},
		{"hello seed=0", []byte("hello"), 0, 0xE56129CB},
	}
	for _, tc := range cases {
		if got := murmurHash32(tc.data, tc.seed); got != tc.want {
			t.Errorf("%s: murmurHash32 = 0x%08X，期望 0x%08X", tc.name, got, tc.want)
		}
	}
}

// TestMurmurStreamMatchesOneShot 断言流式哈希与一次性哈希结果一致（任意切分）。
func TestMurmurStreamMatchesOneShot(t *testing.T) {
	data := []byte("the quick brown fox jumps over the lazy dog 0123456789")
	for _, chunk := range []int{1, 2, 3, 4, 5, 7, 11, len(data)} {
		stream := newMurmur32(uint32(len(data)), 1)
		for start := 0; start < len(data); start += chunk {
			end := start + chunk
			if end > len(data) {
				end = len(data)
			}
			stream.writeAll(data[start:end])
		}
		want := murmurHash32(data, 1)
		if got := stream.sum32(); got != want {
			t.Errorf("分块 %d：流式 = 0x%08X，一次性 = 0x%08X", chunk, got, want)
		}
	}
}

// TestCurseForgeFileFingerprintSkipsWhitespace 断言指纹会跳过空白字节。
func TestCurseForgeFileFingerprintSkipsWhitespace(t *testing.T) {
	dir := t.TempDir()
	// 「abc」+ 各种空白字节 → 过滤后的序列也是「abc」。
	plain := filepath.Join(dir, "plain.bin")
	if err := os.WriteFile(plain, []byte("abc"), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	withSpace := filepath.Join(dir, "space.bin")
	if err := os.WriteFile(withSpace, []byte(" a\tb\nc\r  "), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}

	plainHash, err := CurseForgeFileFingerprint(plain)
	if err != nil {
		t.Fatalf("计算指纹失败: %v", err)
	}
	spaceHash, err := CurseForgeFileFingerprint(withSpace)
	if err != nil {
		t.Fatalf("计算指纹失败: %v", err)
	}
	if plainHash != spaceHash {
		t.Errorf("空白字节应当被跳过：%q = 0x%08X，%q = 0x%08X",
			"abc", plainHash, " a\\tb\\nc ", spaceHash)
	}
	if plainHash != murmurHash32([]byte("abc"), 1) {
		t.Errorf("指纹应等于 murmurHash32(\"abc\", 1) = 0x%08X，实际 0x%08X",
			murmurHash32([]byte("abc"), 1), plainHash)
	}
}

// TestCurseForgeFileFingerprintLargeStreaming 断言大文件的流式处理结果与一次性计算一致。
func TestCurseForgeFileFingerprintLargeStreaming(t *testing.T) {
	dir := t.TempDir()
	// 造一个超过 1 MiB 缓冲的文件，让过滤与分块都跨过缓冲边界。
	chunk := []byte("0123456789abcdef ")
	body := make([]byte, 0, 2*fingerprintBufferSize)
	for len(body) < 2*fingerprintBufferSize {
		body = append(body, chunk...)
	}
	path := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}

	got, err := CurseForgeFileFingerprint(path)
	if err != nil {
		t.Fatalf("计算指纹失败: %v", err)
	}

	filtered := make([]byte, 0, len(body))
	for _, b := range body {
		if !isFingerprintWhitespace(b) {
			filtered = append(filtered, b)
		}
	}
	want := murmurHash32(filtered, 1)
	if got != want {
		t.Errorf("大文件指纹 = 0x%08X，期望 0x%08X", got, want)
	}
}

// TestCurseForgeFileFingerprintErrors 断言读不了的文件返回错误。
func TestCurseForgeFileFingerprintErrors(t *testing.T) {
	if _, err := CurseForgeFileFingerprint(filepath.Join(t.TempDir(), "nope.bin")); err == nil {
		t.Error("不存在的文件应当返回错误")
	}
}

// TestCurseForgeFingerprintIgnoredValue 断言 HMCL 忽略的那个已知错误指纹仍然被忽略。
func TestCurseForgeFingerprintIgnoredValue(t *testing.T) {
	if curseForgeIgnoredFingerprint != 811513880 {
		t.Errorf("忽略指纹应为 811513880，实际 %d", curseForgeIgnoredFingerprint)
	}
}

// TestIsFingerprintWhitespace 断言被跳过的字符集合与 HMCL 一致（0x09/0x0A/0x0D/0x20）。
func TestIsFingerprintWhitespace(t *testing.T) {
	skipped := []byte{0x09, 0x0a, 0x0d, 0x20}
	for _, b := range skipped {
		if !isFingerprintWhitespace(b) {
			t.Errorf("0x%02X 应当被跳过", b)
		}
	}
	kept := []byte{0x00, 0x0b, 0x0c, 0x21, 'a', 0xff}
	for _, b := range kept {
		if isFingerprintWhitespace(b) {
			t.Errorf("0x%02X 不该被跳过", b)
		}
	}
}

// TestFilteredLengthOf 断言过滤后长度的统计正确。
func TestFilteredLengthOf(t *testing.T) {
	got, err := filteredLengthOf(strings.NewReader(" a b\tc\n"))
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if got != 3 {
		t.Errorf("过滤后长度 = %d，期望 3", got)
	}
}
