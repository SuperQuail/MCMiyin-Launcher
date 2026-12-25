package instance

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/jpeg" // 注册 JPEG 解码器
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 截图缩略图与实例图标相关的约定。
const (
	// thumbMaxSide 是缩略图最长边的最大像素数。
	thumbMaxSide = 320
	// thumbJPEGQuality 是缩略图编码成 JPEG 时的质量。
	thumbJPEGQuality = 80
	// maxThumbSourceBytes 是读取截图源文件的大小上限（防超大文件解码）。
	maxThumbSourceBytes = 32 << 20
	// maxThumbPixels 是缩略图解码时的像素总数上限（防解压炸弹式的大图）。
	maxThumbPixels = 40_000_000
	// thumbCacheSize 是内存里缓存的缩略图条数上限。
	thumbCacheSize = 64

	// iconFileName 是实例自定义图标的文件名（与 internal/game 的检测规则一致）。
	iconFileName = "icon.png"
	// maxIconBytes 是图标文件的大小上限。
	maxIconBytes = 4 << 20
	// maxIconSide 是图标边长（宽高都不得超过）。
	maxIconSide = 1024
)

// imageCache 是一个按 key 缓存 data URI 的简单 LRU（条数上限）。
type imageCache struct {
	mu      sync.Mutex
	entries map[string]imageCacheEntry
	order   []string
	limit   int
}

// imageCacheEntry 是缓存里的一项：data URI 与源文件的修改时间 / 大小。
type imageCacheEntry struct {
	uri     string
	modTime time.Time
	size    int64
}

// thumbnails 是截图缩略图的内存缓存。
var thumbnails = &imageCache{entries: map[string]imageCacheEntry{}, limit: thumbCacheSize}

// get 读取缓存项；key、修改时间与大小都匹配时命中。
func (c *imageCache) get(key string, modTime time.Time, size int64) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || !entry.modTime.Equal(modTime) || entry.size != size {
		return "", false
	}
	return entry.uri, true
}

// put 写入缓存项，超出上限时丢弃最旧的一项。
func (c *imageCache) put(key string, modTime time.Time, size int64, uri string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists {
		if len(c.order) >= c.limit {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, oldest)
		}
		c.order = append(c.order, key)
	}
	c.entries[key] = imageCacheEntry{uri: uri, modTime: modTime, size: size}
}

// ScreenshotThumbnail 返回截图的缩略图 data URI（最长边不超过 320px）。
//
// fileName 必须是 screenshots 目录下的单个文件名（不含路径分隔符）。PNG 与 JPEG
// 会被缩小并编码成 JPEG（质量 80）返回；带透明通道的 PNG 若放大后走 PNG 也能
// 正常显示——这里统一输出 JPEG。其他格式、损坏文件或不存在的文件返回错误。
func (m *Manager) ScreenshotThumbnail(id, fileName string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	dir, err := m.contentDir(id, KindScreenshots)
	if err != nil {
		return "", err
	}
	target, err := safeJoin(dir, fileName)
	if err != nil {
		return "", fmt.Errorf("截图文件名 %q 非法", fileName)
	}
	info, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("未找到截图 %s", filepath.Base(target))
		}
		return "", fmt.Errorf("读取截图失败：%w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s 不是截图文件", filepath.Base(target))
	}
	if info.Size() > maxThumbSourceBytes {
		return "", fmt.Errorf("截图 %s 过大（%d 字节）", filepath.Base(target), info.Size())
	}

	cacheKey := target
	if uri, ok := thumbnails.get(cacheKey, info.ModTime(), info.Size()); ok {
		return uri, nil
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "", fmt.Errorf("读取截图失败：%w", err)
	}
	uri, err := encodeThumbnail(data)
	if err != nil {
		return "", err
	}
	thumbnails.put(cacheKey, info.ModTime(), info.Size(), uri)
	return uri, nil
}

// encodeThumbnail 把一张 PNG / JPEG 图片编码成缩略图 data URI。
func encodeThumbnail(data []byte) (string, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", errors.New("截图不是有效的图片文件")
	}
	if format != "png" && format != "jpeg" {
		return "", fmt.Errorf("不支持的图片格式：%s", format)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return "", errors.New("截图尺寸不合法")
	}
	if int64(config.Width)*int64(config.Height) > maxThumbPixels {
		return "", fmt.Errorf("截图尺寸过大（%d×%d）", config.Width, config.Height)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", errors.New("截图文件已损坏，无法解码")
	}
	scaled := scaleImage(src, thumbMaxSide)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: thumbJPEGQuality}); err != nil {
		return "", fmt.Errorf("编码缩略图失败：%w", err)
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// scaleImage 按最长边不超过 maxSide 等比缩小图片；原本就不超过时直接返回。
func scaleImage(src image.Image, maxSide int) image.Image {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return src
	}
	if width <= maxSide && height <= maxSide {
		return src
	}
	if width >= height {
		scaledHeight := int(float64(height) * float64(maxSide) / float64(width))
		width, height = maxSide, scaledHeight
	} else {
		scaledWidth := int(float64(width) * float64(maxSide) / float64(height))
		width, height = scaledWidth, maxSide
	}
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	// 输出不透明底色的 RGBA 图，避免透明 PNG 转 JPEG 时出现脏色块（底色用白色）。
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := range dst.Pix {
		dst.Pix[i] = 0xff
	}
	for y := 0; y < height; y++ {
		sy := bounds.Min.Y + y*height/bounds.Dy()
		if sy >= bounds.Max.Y {
			sy = bounds.Max.Y - 1
		}
		for x := 0; x < width; x++ {
			sx := bounds.Min.X + x*width/bounds.Dx()
			if sx >= bounds.Max.X {
				sx = bounds.Max.X - 1
			}
			r, g, b, a := src.At(sx, sy).RGBA()
			off := dst.PixOffset(x, y)
			dst.Pix[off+0] = uint8(r >> 8)
			dst.Pix[off+1] = uint8(g >> 8)
			dst.Pix[off+2] = uint8(b >> 8)
			// alpha 直接丢弃：目标底色是不透明的，JPEG 也不带透明通道。
			_ = a
		}
	}
	return dst
}

// ---------- 实例自定义图标 ----------

// iconPath 返回实例目录下自定义图标的路径。
func (m *Manager) iconPath(id string) (string, error) {
	id, err := m.checkID(id)
	if err != nil {
		return "", err
	}
	return filepath.Join(m.InstanceDir(id), iconFileName), nil
}

// SetIcon 把 imagePath 指向的 PNG 图片复制成实例的自定义图标 icon.png。
//
// imagePath 必须是 PNG（由 image.DecodeConfig 校验），边长不超过 1024 像素、文件
// 不超过 4 MiB；写入采用「临时文件 + 替换」的原子写。internal/game 扫描实例时会
// 自动把 icon.png 填进 game.Instance.Icon。
func (m *Manager) SetIcon(id, imagePath string) error {
	target, err := m.iconPath(id)
	if err != nil {
		return err
	}
	source := strings.TrimSpace(imagePath)
	if source == "" {
		return errors.New("未指定图标文件")
	}
	info, err := os.Stat(source)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("图标文件不存在")
		}
		return fmt.Errorf("读取图标文件失败：%w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("图标文件不是普通文件")
	}
	if info.Size() > maxIconBytes {
		return fmt.Errorf("图标文件过大（%d 字节，上限 %d）", info.Size(), int64(maxIconBytes))
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("读取图标文件失败：%w", err)
	}
	if err := validateIconPNG(data); err != nil {
		return err
	}
	if err := writeFileAtomic(target, data); err != nil {
		return fmt.Errorf("写入图标失败：%w", err)
	}
	return nil
}

// validateIconPNG 校验图标数据：必须是合法的 PNG，边长不超过 maxIconSide。
func validateIconPNG(data []byte) error {
	if len(data) > maxIconBytes {
		return fmt.Errorf("图标文件过大（%d 字节，上限 %d）", len(data), int64(maxIconBytes))
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return errors.New("图标文件不是有效的图片")
	}
	if format != "png" {
		return errors.New("图标必须是 PNG 图片")
	}
	if config.Width <= 0 || config.Height <= 0 {
		return errors.New("图标尺寸不合法")
	}
	if config.Width > maxIconSide || config.Height > maxIconSide {
		return fmt.Errorf("图标尺寸过大（%d×%d，最长边不能超过 %d）", config.Width, config.Height, maxIconSide)
	}
	// 完整解码一次，确保文件没有被截断或损坏。
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return errors.New("图标文件已损坏，无法解码")
	}
	return nil
}

// ClearIcon 删除实例的自定义图标；图标本来就不存在时不做任何操作。
func (m *Manager) ClearIcon(id string) error {
	target, err := m.iconPath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除图标失败：%w", err)
	}
	return nil
}

// Icon 返回实例自定义图标的 data URI；没有自定义图标时返回空串。
func (m *Manager) Icon(id string) (string, error) {
	target, err := m.iconPath(id)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("读取图标失败：%w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("图标不是普通文件")
	}
	if info.Size() > maxIconBytes {
		return "", fmt.Errorf("图标文件过大（%d 字节，上限 %d）", info.Size(), int64(maxIconBytes))
	}
	data, rerr := os.ReadFile(target)
	if rerr != nil {
		return "", fmt.Errorf("读取图标失败：%w", rerr)
	}
	if err := validateIconPNG(data); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), nil
}
