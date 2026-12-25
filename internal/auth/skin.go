package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// 皮肤相关的常量。
const (
	// SkinModelWide 是宽型（Steve）皮肤模型；SkinModelSlim 是纤细（Alex）模型。
	SkinModelWide = "wide"
	SkinModelSlim = "slim"

	// SkinModelSteve / SkinModelAlex 是 HMCL 皮肤模型取值（wide / slim）的同义写法，
	// 从设置或前端传进来的旧写法统一规整到 SkinModelWide / SkinModelSlim。
	SkinModelSteve = SkinModelWide
	SkinModelAlex  = SkinModelSlim

	// maxSkinFileBytes 是读入皮肤 PNG 的大小上限。
	maxSkinFileBytes = 4 << 20

	// minecraftSkinUploadURL 是微软账号上传皮肤的接口地址。
	minecraftSkinUploadURL = "https://api.minecraftservices.com/minecraft/profile/skins"
	// defaultMinecraftLicenseURL 是查询 Minecraft 许可证明细的接口地址。
	defaultMinecraftLicenseURL = "https://api.minecraftservices.com/entitlements/license"
)

// SkinModel 规整皮肤模型取值：slim / alex 视为纤细，其余（含空串）视为宽型。
//
// 对齐 HMCL 的 TextureModel：皮肤模型只有 WIDE 与 SLIM 两种，未知值退回 WIDE。
func SkinModel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case SkinModelSlim, "alex", "slim_model":
		return SkinModelSlim
	default:
		return SkinModelWide
	}
}

// SkinInfo 是皮肤 PNG 的规整结果。
//
// 对齐 HMCL 的 NormalizedSkin：老格式（64×32 或等比放大）会被补成 64×64，
// 并据手臂区域是否透明/全黑判断模型。
type SkinInfo struct {
	// Width / Height 是原始图片尺寸（像素）。
	Width  int
	Height int
	// Scale 是相对 64 像素的放大倍数（64×64 为 1，128×128 为 2）。
	Scale int
	// OldFormat 是否是 1.8 之前的 64×32 老格式皮肤。
	OldFormat bool
	// Slim 是否是纤细（Alex）模型。
	Slim bool
}

// SkinInfoFromPNG 解析皮肤 PNG，校验尺寸并判断模型。
//
// 尺寸不合规（不是 64 的整数倍，或高既不是宽的 1/2 也不是与宽相等）时返回中文错误，
// 与 HMCL 上传皮肤前的检查一致。
func SkinInfoFromPNG(data []byte) (SkinInfo, error) {
	if len(data) == 0 {
		return SkinInfo{}, errors.New("皮肤图片为空")
	}
	if len(data) > maxSkinFileBytes {
		return SkinInfo{}, errors.New("皮肤图片过大")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return SkinInfo{}, errors.New("无法识别的皮肤文件")
	}
	return SkinInfoFromImage(img)
}

// SkinInfoFromImage 从已解码的图片判断尺寸与模型。
func SkinInfoFromImage(img image.Image) (SkinInfo, error) {
	if img == nil {
		return SkinInfo{}, errors.New("无法识别的皮肤文件")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return SkinInfo{}, fmt.Errorf("皮肤尺寸不受支持：%dx%d", w, h)
	}
	if w%64 != 0 {
		return SkinInfo{}, fmt.Errorf("皮肤尺寸不受支持：%dx%d", w, h)
	}
	switch {
	case w == h:
	case w == h*2:
	default:
		return SkinInfo{}, fmt.Errorf("皮肤尺寸不受支持：%dx%d", w, h)
	}

	normalized := normalizeSkin(img)
	scale := w / 64
	return SkinInfo{
		Width:     w,
		Height:    h,
		Scale:     scale,
		OldFormat: w == h*2,
		Slim:      isSlimSkin(normalized, scale),
	}, nil
}

// normalizeSkin 把皮肤图片统一成 64×64 的规范形态（等比放大的按比例缩小到 64）。
//
// 老格式（64×32）只复制上半身，与 HMCL 一样不额外补腿/手臂的镜像区域：模型判定只
// 依赖手臂区域，那些区域在两种格式里都在 48–64 行之内。
func normalizeSkin(img image.Image) *image.NRGBA {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	scale := w / 64
	if scale < 1 {
		scale = 1
	}
	out := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < h; y++ {
		dy := y / scale
		if dy >= 64 {
			break
		}
		for x := 0; x < w; x++ {
			dx := x / scale
			if dx >= 64 {
				break
			}
			out.SetNRGBA(dx, dy, color.NRGBAModel.Convert(img.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA))
		}
	}
	return out
}

// isSlimSkin 判断皮肤是否是纤细（Alex）模型。
//
// 对齐 HMCL NormalizedSkin.isSlim：手臂的几处「变细裁掉」区域（50,16 / 54,20 / 42,48 /
// 46,52，各 2×4 或 2×12）有透明像素，或者全部为纯黑（不透明黑）时，判为纤细模型。
func isSlimSkin(img *image.NRGBA, scale int) bool {
	areas := [][4]int{
		{50, 16, 2, 4},
		{54, 20, 2, 12},
		{42, 48, 2, 4},
		{46, 52, 2, 12},
	}
	anyTransparent := false
	allBlack := true
	for _, area := range areas {
		transparent, black := areaTransparency(img, area[0], area[1], area[2], area[3], scale)
		if transparent {
			anyTransparent = true
		}
		if !black {
			allBlack = false
		}
	}
	return anyTransparent || allBlack
}

// areaTransparency 返回一个区域内是否含透明像素、是否整块都是 0xff000000。
func areaTransparency(img *image.NRGBA, x0, y0, w, h, scale int) (transparent, black bool) {
	if scale < 1 {
		scale = 1
	}
	black = true
	for y := y0 * scale; y < (y0+h)*scale; y++ {
		for x := x0 * scale; x < (x0+w)*scale; x++ {
			pixel := img.NRGBAAt(x, y)
			if pixel.A != 0xff {
				transparent = true
				black = false
				continue
			}
			if pixel.R != 0 || pixel.G != 0 || pixel.B != 0 {
				black = false
			}
		}
	}
	return transparent, black
}

// UploadMicrosoftSkin 把皮肤 PNG 上传到微软账号。
//
// 对齐 HMCL MicrosoftService.uploadSkin：POST 到
// https://api.minecraftservices.com/minecraft/profile/skins，Bearer 认证，
// multipart 里带 variant（slim / classic）与 file 两部分。文件先按 HMCL 与
// SkinInfoFromPNG 的规则校验尺寸，不合规时返回「无法识别的皮肤文件」。
func (c *MicrosoftClient) UploadMicrosoftSkin(ctx context.Context, accessToken, skinPath, model string) error {
	if strings.TrimSpace(accessToken) == "" {
		return errors.New("微软账号登录已过期，请重新登录")
	}
	data, name, err := readSkinFile(skinPath)
	if err != nil {
		return err
	}
	if _, err := SkinInfoFromPNG(data); err != nil {
		return err
	}

	variant := "classic"
	if SkinModel(model) == SkinModelSlim {
		variant = "slim"
	}

	endpoint := strings.TrimSpace(c.Endpoints.MinecraftSkinUpload)
	if endpoint == "" {
		endpoint = minecraftSkinUploadURL
	}

	var body bytes.Buffer
	if err := writeMultipart(&body, map[string]string{"variant": variant}, "file", name, "image/png", data); err != nil {
		return fmt.Errorf("构造皮肤上传请求失败：%w", err)
	}

	status, respBody, err := c.do(ctx, http.MethodPost, endpoint, "multipart/form-data; boundary="+multipartBoundary, body.Bytes(),
		map[string]string{
			"Accept":        "application/json",
			"Authorization": "Bearer " + accessToken,
		})
	if err != nil {
		return fmt.Errorf("上传皮肤失败：%w", err)
	}
	if status/100 != 2 {
		return fmt.Errorf("上传皮肤失败：%s", describeXboxError(status, respBody))
	}
	return nil
}

// readSkinFile 读入皮肤文件，返回内容与用于 multipart 的文件名。
func readSkinFile(skinPath string) (data []byte, name string, err error) {
	path := strings.TrimSpace(skinPath)
	if path == "" {
		return nil, "", errors.New("未指定皮肤文件")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, "", fmt.Errorf("读取皮肤文件失败：%w", err)
	}
	if info.IsDir() {
		return nil, "", errors.New("皮肤路径是目录，不是 PNG 文件")
	}
	if info.Size() > maxSkinFileBytes {
		return nil, "", errors.New("皮肤图片过大")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, "", fmt.Errorf("读取皮肤文件失败：%w", err)
	}
	defer file.Close()
	data, err = io.ReadAll(io.LimitReader(file, maxSkinFileBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("读取皮肤文件失败：%w", err)
	}
	if len(data) > maxSkinFileBytes {
		return nil, "", errors.New("皮肤图片过大")
	}
	return data, filepath.Base(path), nil
}

// multipartBoundary 是上传皮肤时使用的 multipart 分隔串。
const multipartBoundary = "MCMiyinLauncherSkinBoundary"

// writeMultipart 把普通字段与一个文件字段拼成 multipart/form-data 请求体。
func writeMultipart(body *bytes.Buffer, fields map[string]string, fileField, fileName, contentType string, fileData []byte) error {
	for name, value := range fields {
		fmt.Fprintf(body, "--%s\r\n", multipartBoundary)
		fmt.Fprintf(body, "Content-Disposition: form-data; name=%q\r\n\r\n", name)
		body.WriteString(value)
		body.WriteString("\r\n")
	}
	if fileField != "" {
		fmt.Fprintf(body, "--%s\r\n", multipartBoundary)
		fmt.Fprintf(body, "Content-Disposition: form-data; name=%q; filename=%q\r\n", fileField, escapeMultipartName(fileName))
		fmt.Fprintf(body, "Content-Type: %s\r\n\r\n", contentType)
		body.Write(fileData)
		body.WriteString("\r\n")
	}
	fmt.Fprintf(body, "--%s--\r\n", multipartBoundary)
	return nil
}

// escapeMultipartName 转义 multipart 头里的文件名（换行会截断头部）。
func escapeMultipartName(name string) string {
	name = strings.ReplaceAll(name, "\\", "\\\\")
	name = strings.ReplaceAll(name, `"`, `\"`)
	name = strings.ReplaceAll(name, "\r", "")
	name = strings.ReplaceAll(name, "\n", "")
	if name == "" {
		return "skin.png"
	}
	return url.PathEscape(name)
}
