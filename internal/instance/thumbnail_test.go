package instance

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// encodeTestPNG 生成一张 width×height 的纯色 PNG。
func encodeTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 0x80, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码 PNG 失败: %v", err)
	}
	return buf.Bytes()
}

// encodeTestJPEG 生成一张 width×height 的 JPEG。
func encodeTestJPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 0x40, G: 0x60, B: 0x90, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("编码 JPEG 失败: %v", err)
	}
	return buf.Bytes()
}

// decodeDataURI 把 data URI 解码成图片。
func decodeDataURI(t *testing.T, uri string) image.Image {
	t.Helper()
	prefix, encoded, ok := strings.Cut(uri, ",")
	if !ok {
		t.Fatalf("data URI 格式不对: %q", uri[:min(len(uri), 40)])
	}
	if prefix != "data:image/jpeg;base64" {
		t.Errorf("data URI 前缀 = %q，期望 jpeg", prefix)
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("base64 解码失败: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("解码缩略图失败: %v", err)
	}
	return img
}

// min 返回两个整数里较小的一个（测试里用来截断日志输出）。
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// thumbInstance 建一个带 screenshots 目录的实例。
func thumbInstance(t *testing.T) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	return e
}

// TestScreenshotThumbnailScalesLargeImage 断言大图被等比缩到最长边 320，且宽高比不变。
func TestScreenshotThumbnailScalesLargeImage(t *testing.T) {
	e := thumbInstance(t)
	dir := filepath.Join(e.gameDir, "versions", "1.20.1", "screenshots")
	e.writeFile(filepath.Join(dir, "big.png"), encodeTestPNG(t, 1280, 640))

	uri, err := e.m.ScreenshotThumbnail("1.20.1", "big.png")
	if err != nil {
		t.Fatalf("ScreenshotThumbnail 失败: %v", err)
	}
	img := decodeDataURI(t, uri)
	bounds := img.Bounds()
	if bounds.Dx() != thumbMaxSide || bounds.Dy() != thumbMaxSide/2 {
		t.Errorf("缩略图尺寸 = %d×%d，期望 %d×%d", bounds.Dx(), bounds.Dy(), thumbMaxSide, thumbMaxSide/2)
	}
}

// TestScreenshotThumbnailKeepsSmallImage 断言小图不被放大。
func TestScreenshotThumbnailKeepsSmallImage(t *testing.T) {
	e := thumbInstance(t)
	dir := filepath.Join(e.gameDir, "versions", "1.20.1", "screenshots")
	e.writeFile(filepath.Join(dir, "small.png"), encodeTestPNG(t, 100, 50))

	uri, err := e.m.ScreenshotThumbnail("1.20.1", "small.png")
	if err != nil {
		t.Fatalf("ScreenshotThumbnail 失败: %v", err)
	}
	bounds := decodeDataURI(t, uri).Bounds()
	if bounds.Dx() != 100 || bounds.Dy() != 50 {
		t.Errorf("小图不应被缩放: %d×%d", bounds.Dx(), bounds.Dy())
	}
}

// TestScreenshotThumbnailHandlesJPEG 断言 JPEG 截图也能生成缩略图（竖图按高缩）。
func TestScreenshotThumbnailHandlesJPEG(t *testing.T) {
	e := thumbInstance(t)
	dir := filepath.Join(e.gameDir, "versions", "1.20.1", "screenshots")
	e.writeFile(filepath.Join(dir, "shot.jpg"), encodeTestJPEG(t, 600, 1200))

	uri, err := e.m.ScreenshotThumbnail("1.20.1", "shot.jpg")
	if err != nil {
		t.Fatalf("ScreenshotThumbnail 失败: %v", err)
	}
	bounds := decodeDataURI(t, uri).Bounds()
	if bounds.Dy() != thumbMaxSide || bounds.Dx() != 160 {
		t.Errorf("缩略图尺寸 = %d×%d，期望 160×%d", bounds.Dx(), bounds.Dy(), thumbMaxSide)
	}
}

// TestScreenshotThumbnailCached 断言同一张图第二次读取走缓存，内容一致。
func TestScreenshotThumbnailCached(t *testing.T) {
	e := thumbInstance(t)
	dir := filepath.Join(e.gameDir, "versions", "1.20.1", "screenshots")
	path := e.writeFile(filepath.Join(dir, "cache.png"), encodeTestPNG(t, 400, 400))

	first, err := e.m.ScreenshotThumbnail("1.20.1", "cache.png")
	if err != nil {
		t.Fatalf("ScreenshotThumbnail 失败: %v", err)
	}
	second, err := e.m.ScreenshotThumbnail("1.20.1", "cache.png")
	if err != nil {
		t.Fatalf("第二次 ScreenshotThumbnail 失败: %v", err)
	}
	if first != second {
		t.Errorf("两次结果不一致")
	}

	// 源文件改动后缓存失效：改内容并推进修改时间。
	if err := os.WriteFile(path, encodeTestPNG(t, 200, 200), 0o644); err != nil {
		t.Fatalf("改文件失败: %v", err)
	}
	third, err := e.m.ScreenshotThumbnail("1.20.1", "cache.png")
	if err != nil {
		t.Fatalf("第三次 ScreenshotThumbnail 失败: %v", err)
	}
	bounds := decodeDataURI(t, third).Bounds()
	if bounds.Dx() != 200 || bounds.Dy() != 200 {
		t.Errorf("缓存未失效: 尺寸 %d×%d", bounds.Dx(), bounds.Dy())
	}
}

// TestScreenshotThumbnailRejectsBadInput 断言非法文件名、不存在的文件与非图片都报错。
func TestScreenshotThumbnailRejectsBadInput(t *testing.T) {
	e := thumbInstance(t)
	dir := filepath.Join(e.gameDir, "versions", "1.20.1", "screenshots")
	e.writeFile(filepath.Join(dir, "bad.png"), []byte("not an image"))
	e.writeFile(filepath.Join(dir, "note.txt"), []byte("text"))

	cases := []struct {
		name string
		file string
	}{
		{"路径分隔符", "../secrets.png"},
		{"反斜杠", `a\b.png`},
		{"绝对路径", "/etc/passwd"},
		{"点点", ".."},
		{"空名", "  "},
		{"不存在", "nothing.png"},
		{"坏图片", "bad.png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := e.m.ScreenshotThumbnail("1.20.1", tc.file); err == nil {
				t.Fatalf("ScreenshotThumbnail(%q) 应该报错", tc.file)
			}
		})
	}
	if _, err := e.m.ScreenshotThumbnail("不存在", "bad.png"); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}

// TestSetIconCopiesPNG 断言设置图标后实例目录里有 icon.png，内容与原图一致。
func TestSetIconCopiesPNG(t *testing.T) {
	e := thumbInstance(t)
	iconData := encodeTestPNG(t, 64, 64)
	source := e.writeFile(filepath.Join(t.TempDir(), "icon-source.png"), iconData)

	if err := e.m.SetIcon("1.20.1", source); err != nil {
		t.Fatalf("SetIcon 失败: %v", err)
	}
	target := filepath.Join(e.gameDir, "versions", "1.20.1", iconFileName)
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("icon.png 应存在: %v", err)
	}

	uri, err := e.m.Icon("1.20.1")
	if err != nil {
		t.Fatalf("Icon 失败: %v", err)
	}
	if !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Errorf("图标 data URI 前缀错误: %q", uri[:min(len(uri), 32)])
	}
	encoded := strings.TrimPrefix(uri, "data:image/png;base64,")
	got, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("base64 解码失败: %v", err)
	}
	if !bytes.Equal(got, iconData) {
		t.Errorf("图标数据与源文件不一致")
	}
}

// TestSetIconRejectsBadFiles 断言非 PNG、超大、不存在与超尺寸的图片被拒绝。
func TestSetIconRejectsBadFiles(t *testing.T) {
	e := thumbInstance(t)
	dir := t.TempDir()

	jpegPath := e.writeFile(filepath.Join(dir, "photo.jpg"), encodeTestJPEG(t, 64, 64))
	notImage := e.writeFile(filepath.Join(dir, "text.png"), []byte("not an image"))
	tooBig := e.writeFile(filepath.Join(dir, "too-big.png"), encodeTestPNG(t, maxIconSide+1, 16))
	// 声明足够大但内容截断，验证损坏检测。
	broken := encodeTestPNG(t, 32, 32)
	brokenPath := e.writeFile(filepath.Join(dir, "broken.png"), broken[:len(broken)/2])

	cases := []struct {
		name string
		path string
	}{
		{"空路径", "  "},
		{"不存在", filepath.Join(dir, "nothing.png")},
		{"JPEG", jpegPath},
		{"非图片", notImage},
		{"超尺寸", tooBig},
		{"损坏", brokenPath},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := e.m.SetIcon("1.20.1", tc.path); err == nil {
				t.Fatalf("SetIcon(%q) 应该报错", tc.path)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(e.gameDir, "versions", "1.20.1", iconFileName)); !os.IsNotExist(err) {
		t.Errorf("失败时不该写出 icon.png: %v", err)
	}
	if err := e.m.SetIcon("不存在的实例", jpegPath); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}

// TestSetIconLimitsFileSize 断言超过 4 MiB 的图标文件被拒绝。
func TestSetIconLimitsFileSize(t *testing.T) {
	e := thumbInstance(t)
	big := make([]byte, maxIconBytes+1)
	copy(big, []byte("\x89PNG\r\n\x1a\n"))
	path := e.writeFile(filepath.Join(t.TempDir(), "huge.png"), big)
	if err := e.m.SetIcon("1.20.1", path); err == nil {
		t.Fatalf("超大图标文件应报错")
	}
}

// TestIconMissingReturnsEmpty 断言没有自定义图标时返回空串而不是错误。
func TestIconMissingReturnsEmpty(t *testing.T) {
	e := thumbInstance(t)
	uri, err := e.m.Icon("1.20.1")
	if err != nil {
		t.Fatalf("Icon 失败: %v", err)
	}
	if uri != "" {
		t.Fatalf("应返回空串，实际 %q", uri)
	}
	if _, err := e.m.Icon("不存在的实例"); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}

// TestIconCorruptFile 断言损坏的 icon.png 返回错误。
func TestIconCorruptFile(t *testing.T) {
	e := thumbInstance(t)
	e.writeFile(filepath.Join(e.gameDir, "versions", "1.20.1", iconFileName), []byte("not a png"))
	if _, err := e.m.Icon("1.20.1"); err == nil {
		t.Fatalf("损坏的图标应报错")
	}
}

// TestClearIconRemovesFile 断言清除图标会删掉 icon.png，且重复清除不报错。
func TestClearIconRemovesFile(t *testing.T) {
	e := thumbInstance(t)
	source := e.writeFile(filepath.Join(t.TempDir(), "icon.png"), encodeTestPNG(t, 32, 32))
	if err := e.m.SetIcon("1.20.1", source); err != nil {
		t.Fatalf("SetIcon 失败: %v", err)
	}

	if err := e.m.ClearIcon("1.20.1"); err != nil {
		t.Fatalf("ClearIcon 失败: %v", err)
	}
	target := filepath.Join(e.gameDir, "versions", "1.20.1", iconFileName)
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("icon.png 应被删除: %v", err)
	}
	// 再清一次应仍是成功（幂等）。
	if err := e.m.ClearIcon("1.20.1"); err != nil {
		t.Fatalf("重复 ClearIcon 失败: %v", err)
	}
	if _, err := e.m.Icon("1.20.1"); err != nil {
		t.Fatalf("清除后 Icon 失败: %v", err)
	}
	if err := e.m.ClearIcon("不存在的实例"); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}
