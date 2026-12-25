package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// 离线账号的皮肤设置来源（对齐 HMCL Skin.Type）。
const (
	// SkinSourceDefault 用默认皮肤（按玩家 UUID 选的默认角色皮肤）。
	SkinSourceDefault = "default"
	// SkinSourceSteve / SkinSourceAlex 用内置的 Steve / Alex 皮肤。
	SkinSourceSteve = "steve"
	SkinSourceAlex  = "alex"
	// SkinSourceLocal 用本地图片文件（skin_path / cape_path）。
	SkinSourceLocal = "local"
	// SkinSourceLittleSkin 用 LittleSkin 皮肤站（按玩家名取同名的角色皮肤）。
	SkinSourceLittleSkin = "little_skin"
	// SkinSourceCustomAPI 用自定义的 CustomSkinAPI（csl_api 指向服务地址）。
	SkinSourceCustomAPI = "custom_skin_loader_api"
)

// OfflineSkin 是离线账号的皮肤设置。
//
// 对齐 HMCL 的 Skin record：来源、CustomSkinAPI 地址、模型（wide / slim）与本地图片路径。
// 只有 SkinSourceLocal 会用到本机路径；皮肤站与 CustomSkinAPI 按玩家名远程取皮肤。
type OfflineSkin struct {
	// Source 皮肤来源，见 SkinSource* 常量；空或未知按默认处理。
	Source string `json:"source,omitempty"`
	// Model 皮肤模型："wide" | "slim"，空按 wide。
	Model string `json:"model,omitempty"`
	// CSLAPI 自定义 CustomSkinAPI 地址（只有 SkinSourceCustomAPI 使用）。
	CSLAPI string `json:"csl_api,omitempty"`
	// SkinPath 本地皮肤图片路径（只有 SkinSourceLocal 使用）。
	SkinPath string `json:"skin_path,omitempty"`
	// CapePath 本地披风图片路径（可选）。
	CapePath string `json:"cape_path,omitempty"`
}

// Normalize 规整皮肤设置：未知来源按默认、模型统一成 wide / slim、去掉首尾空白。
//
// Model 保留「未填」这个状态（空串）：皮肤站与 CustomSkinAPI 给出的皮肤可能自带
// 纤细模型，留空让取皮肤时按服务端的模型走；显式填 wide / slim 则以用户的选择为准。
func (s OfflineSkin) Normalize() OfflineSkin {
	out := OfflineSkin{
		CSLAPI:   strings.TrimSpace(s.CSLAPI),
		SkinPath: strings.TrimSpace(s.SkinPath),
		CapePath: strings.TrimSpace(s.CapePath),
	}
	if model := strings.TrimSpace(s.Model); model != "" {
		out.Model = SkinModel(model)
	} else {
		out.Model = ""
	}
	switch strings.ToLower(strings.TrimSpace(s.Source)) {
	case SkinSourceSteve:
		out.Source = SkinSourceSteve
	case SkinSourceAlex:
		out.Source = SkinSourceAlex
	case SkinSourceLocal:
		out.Source = SkinSourceLocal
	case SkinSourceLittleSkin:
		out.Source = SkinSourceLittleSkin
	case SkinSourceCustomAPI:
		out.Source = SkinSourceCustomAPI
	default:
		out.Source = SkinSourceDefault
	}
	if out.Source != SkinSourceCustomAPI {
		out.CSLAPI = ""
	}
	if out.Source != SkinSourceLocal {
		out.SkinPath = ""
		out.CapePath = ""
	}
	return out
}

// IsDefault 判断皮肤设置是否等于「不设皮肤」。
func (s OfflineSkin) IsDefault() bool {
	normalized := s.Normalize()
	return normalized.Source == SkinSourceDefault
}

// SetOfflineSkin 保存离线账号的皮肤设置，返回更新后的账号。
//
// 账号不存在、或账号不是离线账号时返回错误（微软与外置账号的皮肤走各自的服务器）。
func SetOfflineSkin(dataDir, id string, skin OfflineSkin) (Account, error) {
	accounts, err := load(dataDir)
	if err != nil {
		return Account{}, err
	}
	idx := indexOf(accounts, strings.TrimSpace(id))
	if idx < 0 {
		return Account{}, fmt.Errorf("auth: 设置皮肤失败: %w: %s", ErrAccountNotFound, id)
	}
	if accounts[idx].Type != TypeOffline {
		return Account{}, errors.New("auth: 只有离线账号可以设置本地皮肤，请到账号所在服务器更换皮肤")
	}
	normalized := skin.Normalize()
	if normalized.Source == SkinSourceLocal {
		if normalized.SkinPath == "" {
			return Account{}, errors.New("auth: 请选择本地皮肤图片文件")
		}
		if _, err := os.Stat(normalized.SkinPath); err != nil {
			return Account{}, fmt.Errorf("auth: 皮肤图片不可用: %w", err)
		}
	}
	if normalized.Source == SkinSourceCustomAPI && normalized.CSLAPI == "" {
		return Account{}, errors.New("auth: 请填写 CustomSkinAPI 地址")
	}
	accounts[idx].Skin = &normalized
	if err := save(dataDir, accounts); err != nil {
		return Account{}, err
	}
	return accounts[idx], nil
}

// ClearOfflineSkin 清除离线账号的皮肤设置（回到默认皮肤）。
func ClearOfflineSkin(dataDir, id string) (Account, error) {
	accounts, err := load(dataDir)
	if err != nil {
		return Account{}, err
	}
	idx := indexOf(accounts, strings.TrimSpace(id))
	if idx < 0 {
		return Account{}, fmt.Errorf("auth: 清除皮肤失败: %w: %s", ErrAccountNotFound, id)
	}
	accounts[idx].Skin = nil
	if err := save(dataDir, accounts); err != nil {
		return Account{}, err
	}
	return accounts[idx], nil
}

// 皮肤站（LittleSkin）与 CustomSkinAPI 的固定取值。
const (
	// littleSkinCSLAPI 是 LittleSkin 皮肤站的 CustomSkinAPI 地址（对齐 HMCL）。
	littleSkinCSLAPI = "https://littleskin.cn/csl"
	// maxCSLResponseBytes 是 CustomSkinAPI 响应体的读取上限。
	maxCSLResponseBytes = 1 << 20
	// maxOfflineSkinBytes 是离线皮肤 PNG 的读取上限。
	maxOfflineSkinBytes = 4 << 20
)

// cslSkinJSON 是 CustomSkinAPI 的 <玩家名>.json 响应。
//
// 两种写法都接受：老格式（textures.default / textures.slim / textures.cape）与新
// 格式（skins.slim / skins.default）。哈希是皮肤在该 API 下的文件标识。
type cslSkinJSON struct {
	Username string `json:"username"`
	Skin     string `json:"skin"`
	Cape     string `json:"cape"`
	Textures *struct {
		DefaultSkin string `json:"default"`
		Slim        string `json:"slim"`
		Cape        string `json:"cape"`
	} `json:"textures"`
	Skins *struct {
		DefaultSkin string `json:"default"`
		Slim        string `json:"slim"`
		Cape        string `json:"cape"`
	} `json:"skins"`
}

// hash 返回该玩家在该 API 下应当使用的皮肤文件标识（纤细 / 宽型各自一份）。
func (c cslSkinJSON) hash() string {
	slim, wide := c.hashes()
	if strings.TrimSpace(slim) != "" {
		return strings.TrimSpace(slim)
	}
	return strings.TrimSpace(wide)
}

// hashes 返回纤细与宽型两份皮肤的文件标识。
func (c cslSkinJSON) hashes() (slim, wide string) {
	if c.Textures != nil {
		return c.Textures.Slim, firstNonEmpty(c.Textures.DefaultSkin, c.Skin)
	}
	if c.Skins != nil {
		return c.Skins.Slim, firstNonEmpty(c.Skins.DefaultSkin, c.Skin)
	}
	return "", c.Skin
}

// capeHash 返回披风的文件标识。
func (c cslSkinJSON) capeHash() string {
	if c.Textures != nil && strings.TrimSpace(c.Textures.Cape) != "" {
		return strings.TrimSpace(c.Textures.Cape)
	}
	if c.Skins != nil && strings.TrimSpace(c.Skins.Cape) != "" {
		return strings.TrimSpace(c.Skins.Cape)
	}
	return strings.TrimSpace(c.Cape)
}

// model 判断该玩家在 API 上的皮肤模型：有纤细皮肤即 slim，否则 wide。
func (c cslSkinJSON) model() string {
	if slim, _ := c.hashes(); strings.TrimSpace(slim) != "" {
		return SkinModelSlim
	}
	return SkinModelWide
}

// firstNonEmpty 返回第一个非空字符串（去空白后）。
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// OfflineSkinTexture 取到离线账号在皮肤站 / CustomSkinAPI 上的皮肤原图与模型。
//
// 对齐 HMCL Skin.load：GET <api>/<玩家名>.json 拿到哈希，再 GET <api>/textures/<哈希>
// 取皮肤 PNG。api 为 SkinSourceLittleSkin 时用 LittleSkin 的固定地址，为
// SkinSourceCustomAPI 时用账号设置里的地址（缺 scheme 时补 https）。
// 玩家名在 API 上没有角色（响应里 username 为空）时返回错误。
func (c *AuthlibClient) OfflineSkinTexture(ctx context.Context, account Account, skin OfflineSkin) ([]byte, string, error) {
	normalized := skin.Normalize()
	api := ""
	switch normalized.Source {
	case SkinSourceLittleSkin:
		api = littleSkinCSLAPI
	case SkinSourceCustomAPI:
		api = addHTTPSIfMissing(strings.TrimRight(normalized.CSLAPI, "/"))
	default:
		return nil, "", errors.New("该皮肤来源不需要联网取皮肤")
	}
	if api == "" {
		return nil, "", errors.New("请填写 CustomSkinAPI 地址")
	}
	username := strings.TrimSpace(account.Name)
	if username == "" {
		return nil, "", errors.New("离线账号缺少玩家名")
	}

	metaURL := api + "/" + url.PathEscape(username) + ".json"
	status, body, _, err := c.get(ctx, metaURL)
	if err != nil {
		return nil, "", fmt.Errorf("读取皮肤站信息失败：%w", err)
	}
	if status != http.StatusOK {
		return nil, "", fmt.Errorf("读取皮肤站信息失败：HTTP %d", status)
	}

	var meta cslSkinJSON
	if err := json.Unmarshal(body, &meta); err != nil {
		return nil, "", fmt.Errorf("解析皮肤站响应失败：%w", err)
	}
	if strings.TrimSpace(meta.Username) == "" {
		return nil, "", errors.New("皮肤站上没有与玩家同名的角色")
	}
	hash := meta.hash()
	if hash == "" {
		return nil, "", errors.New("皮肤站上没有为该角色设置皮肤")
	}

	// 皮肤站给出了纤细皮肤就用纤细模型，否则用皮肤站/设置里的宽型。
	model := meta.model()
	if strings.TrimSpace(normalized.Model) != "" {
		model = normalized.Model
	}

	textureURL := api + "/textures/" + url.PathEscape(hash)
	status, data, _, err := c.get(ctx, textureURL)
	if err != nil {
		return nil, "", fmt.Errorf("下载皮肤失败：%w", err)
	}
	if status != http.StatusOK {
		return nil, "", fmt.Errorf("下载皮肤失败：HTTP %d", status)
	}
	if len(data) > maxOfflineSkinBytes {
		return nil, "", errors.New("皮肤图片过大")
	}
	if _, err := SkinInfoFromPNG(data); err != nil {
		return nil, "", err
	}
	return data, skinModelOrDefault(model), nil
}

// addHTTPSIfMissing 给缺少 scheme 的地址补上 https://。
func addHTTPSIfMissing(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || strings.Contains(value, "://") {
		return value
	}
	return "https://" + value
}

// skinModelOrDefault 规整模型：空按 wide。
func skinModelOrDefault(value string) string {
	if strings.TrimSpace(value) == "" {
		return SkinModelWide
	}
	return SkinModel(value)
}

// OfflineSkinPNG 读取离线账号本地皮肤设置对应的 PNG（本地文件 / 皮肤站 / 内置角色）。
//
// 返回值是皮肤 PNG 字节与模型；SkinSourceDefault 返回 ErrDefaultSkin（调用方用默认皮肤）。
func (c *AuthlibClient) OfflineSkinPNG(ctx context.Context, account Account, skin OfflineSkin) ([]byte, string, error) {
	normalized := skin.Normalize()
	switch normalized.Source {
	case SkinSourceDefault:
		return nil, normalized.Model, ErrDefaultSkin
	case SkinSourceLocal:
		data, _, err := readSkinFile(normalized.SkinPath)
		if err != nil {
			return nil, normalized.Model, err
		}
		if _, err := SkinInfoFromPNG(data); err != nil {
			return nil, normalized.Model, err
		}
		return data, normalized.Model, nil
	case SkinSourceLittleSkin, SkinSourceCustomAPI:
		data, model, err := c.OfflineSkinTexture(ctx, account, normalized)
		if err != nil {
			return nil, normalized.Model, err
		}
		if normalized.Model != "" {
			return data, normalized.Model, nil
		}
		return data, model, nil
	case SkinSourceSteve, SkinSourceAlex:
		// 内置角色皮肤由界面侧绘制，这里给出模型供界面选择对应的 DefaultSkin。
		model := SkinModelWide
		if normalized.Source == SkinSourceAlex {
			model = SkinModelSlim
		}
		if normalized.Model != "" {
			model = normalized.Model
		}
		return nil, model, ErrBuiltinSkin
	default:
		return nil, normalized.Model, ErrDefaultSkin
	}
}

// 离线皮肤的哨兵错误。
var (
	// ErrDefaultSkin 表示该皮肤设置是「默认皮肤」，没有具体皮肤文件。
	ErrDefaultSkin = errors.New("使用默认皮肤")
	// ErrBuiltinSkin 表示该皮肤设置是内置角色皮肤（Steve / Alex），由界面绘制。
	ErrBuiltinSkin = errors.New("使用内置角色皮肤")
)

// CopySkinToDataDir 把本地皮肤图片复制进数据目录，返回可用路径。
//
// 只有当本机绝对路径与启动器数据目录不在同一台机器视图（例如账号文件被同步到另一台
// 电脑）时才需要复制；这里在设置皮肤前调用，把用户选的文件复制到
// <dataDir>/skins/<账号 id>-<文件名>，避免原文件被删除后皮肤消失。
func CopySkinToDataDir(dataDir, sourcePath string) (string, error) {
	data, name, err := readSkinFile(sourcePath)
	if err != nil {
		return "", err
	}
	if _, err := SkinInfoFromPNG(data); err != nil {
		return "", err
	}
	dir := filepath.Join(dataDir, "skins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("auth: 创建皮肤目录失败: %w", err)
	}
	base := filepath.Base(name)
	if validSafety := strings.ContainsAny(base, `/\:`); validSafety || base == "" {
		base = "skin.png"
	}
	dest := filepath.Join(dir, base)
	if err := writeFileAtomic(dest, data); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(dest)
	if err != nil {
		return dest, nil
	}
	return abs, nil
}

// SkinFromStorage 从存储的 map 形态解析皮肤设置（供外部包读取账号 JSON 用）。
func SkinFromStorage(raw json.RawMessage) *OfflineSkin {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var skin OfflineSkin
	if err := json.Unmarshal(raw, &skin); err != nil {
		return nil
	}
	normalized := skin.Normalize()
	if normalized.IsDefault() && normalized.Model == SkinModelWide {
		return nil
	}
	return &normalized
}
