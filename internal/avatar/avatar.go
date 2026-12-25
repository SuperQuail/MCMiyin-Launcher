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
	"net/url"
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
	// SkinCacheDir 是皮肤原图 PNG 的缓存目录；空表示不缓存。
	//
	// 对齐 HMCL TexturesLoader：皮肤按纹理地址里最后一段的哈希分两级目录缓存
	// （<dir>/<哈希前两位>/<哈希>），换皮肤后地址变了就是新文件，不会读到旧皮肤。
	SkinCacheDir string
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

// AccountTexture 返回账号会话服务器上的皮肤原图（PNG 字节）与模型。
//
// 对齐 HMCL TexturesLoader.skinBinding：先查会话服务器档案的 textures 属性拿到皮肤
// 地址，再下载皮肤原图（按地址哈希缓存）。皮肤读不到时返回错误，由调用方退回默认
// 皮肤（DefaultSkin）。
func (c *Client) AccountTexture(ctx context.Context, account auth.Account) (Texture, error) {
	if err := checkAccount(account); err != nil {
		return Texture{}, err
	}
	uuid, err := compactUUID(account.UUID)
	if err != nil {
		return Texture{}, err
	}
	profileURL, err := c.profileURL(account, uuid)
	if err != nil {
		return Texture{}, err
	}
	return c.fetchTexture(ctx, profileURL)
}

// AvatarForUUID 返回指定玩家 UUID 的头像 PNG 字节。
//
// 供只拿到 UUID 的调用方使用（例如实例列表里显示角色头像）：走 Mojang 会话服务器
// 查档案并裁头像，命中头像缓存时不重复请求。
func (c *Client) AvatarForUUID(ctx context.Context, uuid string) ([]byte, error) {
	compact, err := compactUUID(uuid)
	if err != nil {
		return nil, err
	}
	account := auth.Account{Type: auth.TypeMicrosoft, UUID: compact, ID: compact}
	return c.Avatar(ctx, account)
}

// DefaultSkin 按玩家 UUID 返回默认皮肤的 PNG 字节与模型。
//
// 对齐 HMCL TexturesLoader.getDefaultSkin：9 个默认皮肤（alex / ari / efe / kai /
// makena / noor / steve / sunny / zuri）各有纤细与宽型两版，按 UUID 的哈希取一个，
// 因此同一个人每次拿到的默认皮肤都相同。
func DefaultSkin(uuid string) (Texture, error) {
	model, color := defaultSkinOf(uuid)
	return Texture{Model: model, Data: proceduralSkin(model, color)}, nil
}

// DefaultAvatar 按玩家 UUID 返回默认头像 PNG 字节。
//
// 对齐 HMCL TexturesLoader：账号没有皮肤（离线账号、档案没设皮肤、皮肤下载失败）时
// 用默认皮肤裁出的头像，而不是空洞的纯色块。
func DefaultAvatar(uuid string) ([]byte, error) {
	texture, err := DefaultSkin(uuid)
	if err != nil {
		return nil, err
	}
	skin, err := decodeSkin(texture.Data)
	if err != nil {
		return nil, err
	}
	return encodePNG(drawAvatar(skin))
}

// AvatarFromSkinPNG 用给定的皮肤 PNG 裁出 64×64 头像。
//
// 供离线账号的自定义皮肤用：皮肤来自本地文件或皮肤站，不经过会话服务器。
// 皮肤尺寸不合规（需要 64×32 / 64×64 或其等比放大）时返回错误。
func AvatarFromSkinPNG(data []byte) ([]byte, error) {
	skin, err := decodeSkin(data)
	if err != nil {
		return nil, err
	}
	return encodePNG(drawAvatar(skin))
}

// 默认皮肤列表（名字与 HMCL 一致，仅用于确定配色与模型的取值顺序）。
var defaultSkinNames = []string{"alex", "ari", "efe", "kai", "makena", "noor", "steve", "sunny", "zuri"}

// defaultSkinPalette 是默认皮肤的主色（每个默认皮肤一段不透明颜色）。
var defaultSkinPalette = []color.NRGBA{
	{R: 0x8e, G: 0x5a, B: 0x3c, A: 0xff}, // alex
	{R: 0x6b, G: 0x4f, B: 0x3a, A: 0xff}, // ari
	{R: 0x4f, G: 0x3b, B: 0x2f, A: 0xff}, // efe
	{R: 0x9c, G: 0x6a, B: 0x43, A: 0xff}, // kai
	{R: 0x74, G: 0x52, B: 0x3c, A: 0xff}, // makena
	{R: 0x5b, G: 0x40, B: 0x33, A: 0xff}, // noor
	{R: 0xb3, G: 0x77, B: 0x50, A: 0xff}, // steve
	{R: 0x87, G: 0x62, B: 0x49, A: 0xff}, // sunny
	{R: 0x63, G: 0x47, B: 0x36, A: 0xff}, // zuri
}

// defaultSkinOf 按 UUID 决定默认皮肤的模型与主色。
func defaultSkinOf(uuid string) (model string, palette color.NRGBA) {
	index := uuidHashIndex(uuid, len(defaultSkinNames)*2)
	if index < len(defaultSkinNames) {
		model = "slim"
		palette = defaultSkinPalette[index]
		return model, palette
	}
	index -= len(defaultSkinNames)
	return "wide", defaultSkinPalette[index]
}

// uuidHashIndex 复刻 Java 的 Math.floorMod(uuid.hashCode(), n)：UUID 字符串（按账号
// 记录里的带连字符小写形态）的 String.hashCode 对 n 取正模。
func uuidHashIndex(uuid string, n int) int {
	if n <= 0 {
		return 0
	}
	hash := int32(0)
	for _, r := range strings.ToLower(strings.TrimSpace(uuid)) {
		hash = hash*31 + int32(r)
	}
	mod := int(hash) % n
	if mod < 0 {
		mod += n
	}
	return mod
}

// proceduralSkin 画一张 64×64 的默认皮肤：脸部与身体用主色，帽子层透明。
//
// 只需要一张像样的脸：默认皮肤不参与上传，也不追求与官方皮肤逐像素一致。
func proceduralSkin(model string, base color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	body := color.NRGBA{
		R: uint8(int(base.R) * 3 / 4),
		G: uint8(int(base.G) * 3 / 4),
		B: uint8(int(base.B) * 3 / 4),
		A: 0xff,
	}
	hair := color.NRGBA{
		R: uint8(int(base.R) * 2 / 5),
		G: uint8(int(base.G) * 2 / 5),
		B: uint8(int(base.B) * 2 / 5),
		A: 0xff,
	}
	fillRectRaw(img, 8, 8, 16, 16, base)   // 脸部
	fillRectRaw(img, 8, 8, 16, 10, hair)   // 额头（刘海）
	fillRectRaw(img, 8, 10, 10, 16, hair)  // 左侧鬢角
	fillRectRaw(img, 14, 10, 16, 16, hair) // 右侧鬢角
	fillRectRaw(img, 10, 12, 11, 13, hair) // 右眼
	fillRectRaw(img, 13, 12, 14, 13, hair) // 左眼
	fillRectRaw(img, 20, 16, 28, 20, body) // 躯干顶部
	fillRectRaw(img, 4, 16, 8, 20, body)   // 手臂
	fillRectRaw(img, 44, 16, 48, 20, body) // 手臂
	if model == "slim" {
		// 纤细模型的手臂像素少 2 列（与 slim 皮肤的空白区域对应）。
		fillRectRaw(img, 46, 20, 48, 32, color.NRGBA{})
	}
	return mustEncodePNG(img)
}

// fillRectRaw 把矩形填成指定颜色。
func fillRectRaw(img *image.NRGBA, x0, y0, x1, y1 int, c color.NRGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if image.Pt(x, y).In(img.Bounds()) {
				img.SetNRGBA(x, y, c)
			}
		}
	}
}

// mustEncodePNG 编码 PNG，失败时返回 nil（调用方按「没有默认皮肤」处理）。
func mustEncodePNG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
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
	texture, err := c.fetchTexture(ctx, profileURL)
	if err != nil {
		return nil, err
	}
	skin, err := decodeSkin(texture.Data)
	if err != nil {
		return nil, err
	}
	return encodePNG(drawAvatar(skin))
}

// Texture 是会话服务器档案里的一份皮肤纹理。
type Texture struct {
	// URL 皮肤地址（会话服务器给出的完整 URL）。
	URL string
	// Model 皮肤模型："slim" 或 "wide"（档案里没写时为空）。
	Model string
	// Data 皮肤 PNG 原始字节。
	Data []byte
}

// fetchTexture 查询档案并取到皮肤 PNG 原始字节（命中皮肤缓存时不重复下载）。
//
// 对齐 HMCL TexturesLoader.loadTexture：先查档案里的 textures 属性拿到皮肤地址，
// 按地址里的哈希命中皮肤缓存，未命中才下载并写缓存。下载失败时如果有同名缓存则
// 退回缓存（与头像缓存一样，网络抖动不至于让皮肤消失）。
func (c *Client) fetchTexture(ctx context.Context, profileURL string) (Texture, error) {
	body, status, err := c.get(ctx, profileURL, "application/json", maxProfileBytes)
	if err != nil {
		return Texture{}, fmt.Errorf("查询玩家档案失败：%v", err)
	}
	if status == http.StatusNotFound {
		return Texture{}, errors.New("未找到该账号的 Minecraft 档案")
	}
	if status != http.StatusOK {
		return Texture{}, fmt.Errorf("查询玩家档案失败（HTTP %d）", status)
	}

	var profile profileResponse
	if err := json.Unmarshal(body, &profile); err != nil {
		return Texture{}, fmt.Errorf("解析玩家档案失败：%v", err)
	}
	skinURL, model, err := skinURLAndModelOf(profile)
	if err != nil {
		return Texture{}, err
	}

	texture := Texture{URL: skinURL, Model: model}
	if cached, ok := c.readSkinCache(skinURL); ok {
		texture.Data = cached
		return texture, nil
	}

	skinData, status, err := c.get(ctx, skinURL, "image/png", maxSkinBytes)
	if err != nil {
		return Texture{}, fmt.Errorf("下载皮肤失败：%v", err)
	}
	if status != http.StatusOK {
		return Texture{}, fmt.Errorf("下载皮肤失败（HTTP %d）", status)
	}
	_ = c.writeSkinCache(skinURL, skinData)
	texture.Data = skinData
	return texture, nil
}

// 皮肤缓存的目录层级与文件名取自纹理地址里最后一段（去掉扩展名），与 HMCL
// TexturesLoader.getTexturePath 一致：<SkinCacheDir>/<哈希前两位>/<哈希>。
func (c *Client) skinCachePath(textureURL string) string {
	dir := strings.TrimSpace(c.SkinCacheDir)
	if dir == "" {
		return ""
	}
	hash := textureHash(textureURL)
	if hash == "" {
		return ""
	}
	prefix := "xx"
	if len(hash) > 2 {
		prefix = hash[:2]
	}
	return filepath.Join(dir, prefix, hash)
}

// textureHash 取纹理地址最后一段的文件名（去掉扩展名）；取不到时返回空串。
func textureHash(textureURL string) string {
	trimmed := strings.TrimSpace(textureURL)
	if trimmed == "" {
		return ""
	}
	if parsed, err := url.Parse(trimmed); err == nil && parsed.Path != "" {
		trimmed = parsed.Path
	}
	slash := strings.LastIndex(trimmed, "/")
	name := trimmed[slash+1:]
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[:dot]
	}
	// 文件名里不能出现路径分隔符（防止越出缓存目录）。
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) {
		return ""
	}
	return name
}

// readSkinCache 读取皮肤原图缓存。
func (c *Client) readSkinCache(textureURL string) ([]byte, bool) {
	path := c.skinCachePath(textureURL)
	if path == "" {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

// writeSkinCache 把皮肤原图原子写入缓存目录。
func (c *Client) writeSkinCache(textureURL string, data []byte) error {
	path := c.skinCachePath(textureURL)
	if path == "" || len(data) == 0 {
		return nil
	}
	return writeCache(path, data)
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
//
// metadata.model 是皮肤模型取值（"slim" / 空即 wide）；会话服务器的 textures 属性
// 按官方格式带这个字段，外置认证服务器可省略。
type texturePayload struct {
	Textures struct {
		Skin struct {
			URL      string `json:"url"`
			Metadata struct {
				Model string `json:"model"`
			} `json:"metadata"`
		} `json:"SKIN"`
	} `json:"textures"`
}

// skinURLAndModelOf 从档案响应里取出皮肤地址与模型。
func skinURLAndModelOf(profile profileResponse) (string, string, error) {
	for _, prop := range profile.Properties {
		if prop.Name != "textures" {
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(prop.Value))
		if err != nil {
			return "", "", errors.New("解析皮肤信息失败：textures 属性不是合法的 base64")
		}
		var payload texturePayload
		if err := json.Unmarshal(decoded, &payload); err != nil {
			return "", "", errors.New("解析皮肤信息失败：textures 属性不是合法的 JSON")
		}
		url := strings.TrimSpace(payload.Textures.Skin.URL)
		if url == "" {
			return "", "", errors.New("该账号没有设置皮肤")
		}
		model := ""
		if strings.EqualFold(strings.TrimSpace(payload.Textures.Skin.Metadata.Model), "slim") {
			model = "slim"
		}
		return url, model, nil
	}
	return "", "", errors.New("玩家档案里没有皮肤信息")
}

// skinURLOf 从档案响应里取出皮肤地址。
func skinURLOf(profile profileResponse) (string, error) {
	url, _, err := skinURLAndModelOf(profile)
	return url, err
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
