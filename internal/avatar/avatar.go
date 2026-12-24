// Package avatar 读取 Minecraft 账号的皮肤并裁成方形头像。
//
// 行为对齐 HMCL 的 TexturesLoader：先向会话服务器查玩家档案拿到 textures 属性里的
// 皮肤地址，下载皮肤 PNG，再按「脸部放大 + 帽子层叠加」的规则画成 64×64 头像。
// 只需要标准库，不访问磁盘以外的外部状态；所有网络访问都走调用方给的 http.Client。
package avatar

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
)

const (
	// DefaultSessionURL 是 Mojang 会话服务器查询玩家档案的地址前缀。
	DefaultSessionURL = "https://sessionserver.mojang.com/session/minecraft/profile/"
	// AvatarSize 是输出头像的边长（像素）。
	AvatarSize = 64
	// cacheTTL 是头像缓存的有效期。
	cacheTTL = 6 * time.Hour
	// maxSkinBytes 是皮肤 PNG 的响应体上限。
	maxSkinBytes = 4 << 20
	// maxProfileBytes 是档案 JSON 的响应体上限。
	maxProfileBytes = 1 << 20
	// defaultHTTPTimeout 是 Client.HTTP 为空时使用的超时。
	defaultHTTPTimeout = 15 * time.Second
	// faceOffset 是头像里脸部区域距边缘的像素数（对齐 HMCL 的 round(64/18)）。
	faceOffset = 4
)

// Client 读取账号头像。
type Client struct {
	// CacheDir 是头像 PNG 的缓存目录；空表示不缓存。
	CacheDir string
	// HTTP 访问会话服务器与皮肤下载用的客户端；空时用 15 秒超时的默认客户端。
	HTTP *http.Client
	// MicrosoftSessionURL 是会话服务器查询档案的地址前缀；空时用 DefaultSessionURL。
	MicrosoftSessionURL string
	// Now 返回当前时间（缓存有效期判断用）；空时用 time.Now。
	Now func() time.Time
}

// Avatar 返回账号的 64×64 头像 PNG 字节。
//
// 离线账号与 UUID 非法的账号返回错误（由界面退回名字首字母）；缓存未过期时直接读
// 缓存，过期或被刷新时重新查询，查询失败但还有旧缓存时返回旧缓存。
func (c *Client) Avatar(ctx context.Context, account auth.Account) ([]byte, error) {
	if err := checkAccount(account); err != nil {
		return nil, err
	}
	uuid, err := compactUUID(account.UUID)
	if err != nil {
		return nil, err
	}
	profileURL, err := c.profileURL(account, uuid)
	if err != nil {
		return nil, err
	}

	cachePath := c.cachePath(account)
	if cachePath != "" {
		if data, ok := c.readFreshCache(cachePath); ok {
			return data, nil
		}
	}

	data, fetchErr := c.fetchAvatar(ctx, profileURL)
	if fetchErr != nil {
		// 网络不可用或皮肤变动时回退到过期缓存，头像不至于消失。
		if cachePath != "" {
			if cached, err := os.ReadFile(cachePath); err == nil && len(cached) > 0 {
				return cached, nil
			}
		}
		return nil, fetchErr
	}
	if cachePath != "" {
		_ = writeCache(cachePath, data)
	}
	return data, nil
}

// checkAccount 校验账号类型：离线账号没有皮肤。
func checkAccount(account auth.Account) error {
	switch strings.ToLower(strings.TrimSpace(account.Type)) {
	case "", auth.TypeOffline:
		return errors.New("离线账号没有 Minecraft 皮肤")
	default:
		return nil
	}
}

// compactUUID 把账号 UUID 规整成会话服务器要的 32 位小写十六进制。
func compactUUID(value string) (string, error) {
	cleaned := strings.ToLower(strings.TrimSpace(value))
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	if len(cleaned) != 32 {
		return "", errors.New("账号 UUID 无效，无法读取皮肤")
	}
	for _, r := range cleaned {
		if !isHexDigit(r) {
			return "", errors.New("账号 UUID 无效，无法读取皮肤")
		}
	}
	return cleaned, nil
}

// isHexDigit 判断字符是否是十六进制数字。
func isHexDigit(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')
}

// profileURL 返回查询档案的地址：外置账号走认证服务器自己的会话服务器，其余走 Mojang。
func (c *Client) profileURL(account auth.Account, uuid string) (string, error) {
	if strings.EqualFold(strings.TrimSpace(account.Type), auth.TypeAuthlib) {
		server := strings.TrimRight(strings.TrimSpace(account.AuthServer), "/")
		if server == "" {
			return "", errors.New("外置账号缺少认证服务器地址，无法读取皮肤")
		}
		return server + "/sessionserver/session/minecraft/profile/" + uuid, nil
	}
	return c.sessionURL() + uuid, nil
}

// sessionURL 返回会话服务器地址前缀（保证带结尾斜杠）。
func (c *Client) sessionURL() string {
	base := strings.TrimSpace(c.MicrosoftSessionURL)
	if base == "" {
		base = DefaultSessionURL
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base
}

// cachePath 返回账号头像的缓存文件路径；CacheDir 为空时返回空串。
func (c *Client) cachePath(account auth.Account) string {
	dir := strings.TrimSpace(c.CacheDir)
	if dir == "" {
		return ""
	}
	key := strings.TrimSpace(account.ID)
	if key == "" {
		key = account.Type + "|" + account.UUID + "|" + account.AuthServer
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(dir, hex.EncodeToString(sum[:])+".png")
}

// readFreshCache 读取未过期的缓存头像。
func (c *Client) readFreshCache(path string) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil, false
	}
	if c.now().Sub(info.ModTime()) >= cacheTTL {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

// now 返回当前时间。
func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// httpClient 返回访问网络用的客户端。
func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: defaultHTTPTimeout}
}

// fetchAvatar 查询档案、下载皮肤并裁成头像。
func (c *Client) fetchAvatar(ctx context.Context, profileURL string) ([]byte, error) {
	body, status, err := c.get(ctx, profileURL, "application/json", maxProfileBytes)
	if err != nil {
		return nil, fmt.Errorf("查询玩家档案失败：%v", err)
	}
	if status == http.StatusNotFound {
		return nil, errors.New("未找到该账号的 Minecraft 档案")
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("查询玩家档案失败（HTTP %d）", status)
	}

	var profile profileResponse
	if err := json.Unmarshal(body, &profile); err != nil {
		return nil, fmt.Errorf("解析玩家档案失败：%v", err)
	}
	skinURL, err := skinURLOf(profile)
	if err != nil {
		return nil, err
	}

	skinData, status, err := c.get(ctx, skinURL, "image/png", maxSkinBytes)
	if err != nil {
		return nil, fmt.Errorf("下载皮肤失败：%v", err)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("下载皮肤失败（HTTP %d）", status)
	}
	skin, err := decodeSkin(skinData)
	if err != nil {
		return nil, err
	}
	return encodePNG(drawAvatar(skin))
}

// get 发起一次 GET 请求并读出响应体（超过 limit 时报错）。
func (c *Client) get(ctx context.Context, rawURL, accept string, limit int64) ([]byte, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Accept", accept)
	response, err := c.httpClient().Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()

	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, response.StatusCode, err
	}
	if int64(len(data)) > limit {
		return nil, response.StatusCode, errors.New("响应内容过大")
	}
	return data, response.StatusCode, nil
}

// profileResponse 是会话服务器档案响应里关心的字段。
type profileResponse struct {
	Properties []profileProperty `json:"properties"`
}

// profileProperty 是档案的一条签名属性。
type profileProperty struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// texturePayload 是 textures 属性解码后的内容。
type texturePayload struct {
	Textures struct {
		Skin struct {
			URL string `json:"url"`
		} `json:"SKIN"`
	} `json:"textures"`
}

// skinURLOf 从档案响应里取出皮肤地址。
func skinURLOf(profile profileResponse) (string, error) {
	for _, prop := range profile.Properties {
		if prop.Name != "textures" {
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(prop.Value))
		if err != nil {
			return "", errors.New("解析皮肤信息失败：textures 属性不是合法的 base64")
		}
		var payload texturePayload
		if err := json.Unmarshal(decoded, &payload); err != nil {
			return "", errors.New("解析皮肤信息失败：textures 属性不是合法的 JSON")
		}
		url := strings.TrimSpace(payload.Textures.Skin.URL)
		if url == "" {
			return "", errors.New("该账号没有设置皮肤")
		}
		return url, nil
	}
	return "", errors.New("玩家档案里没有皮肤信息")
}

// decodeSkin 解码皮肤 PNG 并检查尺寸（宽 64、高 32 或 64）。
func decodeSkin(data []byte) (image.Image, error) {
	skin, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("皮肤图片无效：不是可识别的 PNG")
	}
	bounds := skin.Bounds()
	if bounds.Dx() != 64 || (bounds.Dy() != 32 && bounds.Dy() != 64) {
		return nil, fmt.Errorf("皮肤尺寸不受支持：%dx%d（需要 64×32 或 64×64）", bounds.Dx(), bounds.Dy())
	}
	return skin, nil
}

// drawAvatar 按 HMCL TexturesLoader.drawAvatar 的规则把皮肤裁成 64×64 头像。
//
// 透明底；把脸部（8,8 起的 8×8）最近邻放大到 (faceOffset, faceOffset, 64-2×faceOffset)，
// 皮肤高 64（有帽子层）时再把帽子层（40,8 起的 8×8）最近邻叠到整张头像上。
func drawAvatar(skin image.Image) *image.NRGBA {
	bounds := skin.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	scale := width / AvatarSize
	if scale < 1 {
		scale = 1
	}
	out := image.NewNRGBA(image.Rect(0, 0, AvatarSize, AvatarSize))
	blitNearest(out, skin,
		bounds.Min.X+8*scale, bounds.Min.Y+8*scale, 8*scale, 8*scale,
		image.Rect(faceOffset, faceOffset, AvatarSize-faceOffset, AvatarSize-faceOffset), false)
	if height >= 64 {
		blitNearest(out, skin,
			bounds.Min.X+40*scale, bounds.Min.Y+8*scale, 8*scale, 8*scale,
			image.Rect(0, 0, AvatarSize, AvatarSize), true)
	}
	return out
}

// blitNearest 把 src 的矩形区域用最近邻缩放到 dst 的 dest 区域；
// blend 为 true 时按 source-over 规则与已有像素做 alpha 混合。
func blitNearest(dst *image.NRGBA, src image.Image, srcX, srcY, srcW, srcH int, dest image.Rectangle, blend bool) {
	destW, destH := dest.Dx(), dest.Dy()
	for y := dest.Min.Y; y < dest.Max.Y; y++ {
		sy := srcY + (y-dest.Min.Y)*srcH/destH
		for x := dest.Min.X; x < dest.Max.X; x++ {
			sx := srcX + (x-dest.Min.X)*srcW/destW
			pixel := color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA)
			if blend && pixel.A != 0xFF {
				under := dst.NRGBAAt(x, y)
				if under.A != 0 {
					pixel = blendOver(pixel, under)
				}
			}
			dst.SetNRGBA(x, y, pixel)
		}
	}
}

// blendOver 把 src 按 source-over 规则叠到不透明的 dst 上（两者都是非预乘 alpha）。
func blendOver(src, dst color.NRGBA) color.NRGBA {
	sa := float64(src.A) / 255
	da := float64(dst.A) / 255
	outA := sa + da*(1-sa)
	if outA <= 0 {
		return color.NRGBA{}
	}
	mix := func(s, d uint8) uint8 {
		value := (float64(s)*sa + float64(d)*da*(1-sa)) / outA
		return uint8(math.Round(value))
	}
	return color.NRGBA{
		R: mix(src.R, dst.R),
		G: mix(src.G, dst.G),
		B: mix(src.B, dst.B),
		A: uint8(math.Round(outA * 255)),
	}
}

// writeCache 把头像原子写入缓存目录（同目录临时文件 + rename）。
func writeCache(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "avatar-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	_ = os.Chmod(tmpName, 0o644)
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// encodePNG 把头像编码成 PNG 字节。
func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("编码头像失败：%v", err)
	}
	return buf.Bytes(), nil
}
