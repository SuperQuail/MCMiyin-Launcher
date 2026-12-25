package avatar

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
)

// 测试用账号的 UUID（带横线大写，验证规整成紧凑小写）。
const testUUID = "B50AD385-829D-3141-A216-7E7D7539BA7F"

// avatarStub 是假会话服务器 + 假皮肤服务器。
type avatarStub struct {
	server *httptest.Server

	mu            sync.Mutex
	profileHits   int
	skinHits      int
	lastProfile   string
	profileStatus int
	skinStatus    int
	skin          []byte
	// textures 非空时直接作为 textures 属性的 value；noTextures 为 true 时不返回 properties。
	textures   string
	noTextures bool
}

// newAvatarStub 启动假服务。
func newAvatarStub(t *testing.T, skin []byte) *avatarStub {
	t.Helper()
	stub := &avatarStub{skin: skin}
	mux := http.NewServeMux()
	mux.HandleFunc("/session/minecraft/profile/", func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		stub.profileHits++
		stub.lastProfile = r.URL.Path
		status := stub.profileStatus
		noTextures := stub.noTextures
		textures := stub.textures
		stub.mu.Unlock()

		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		body := map[string]any{"id": "b50ad385829d3141a2167e7d7539ba7f", "name": "Alex"}
		if !noTextures {
			value := textures
			if value == "" {
				value = texturesValue(stub.server.URL + "/skin/alex.png")
			}
			body["properties"] = []any{map[string]any{"name": "textures", "value": value}}
		}
		_ = json.NewEncoder(w).Encode(body)
	})
	// 外置账号（authlib-injector）的会话服务器带 sessionserver 前缀。
	mux.HandleFunc("/sessionserver/session/minecraft/profile/", func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		stub.profileHits++
		stub.lastProfile = strings.TrimPrefix(r.URL.Path, "/sessionserver")
		status := stub.profileStatus
		textures := stub.textures
		stub.mu.Unlock()

		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		value := textures
		if value == "" {
			value = texturesValue(stub.server.URL + "/skin/alex.png")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":         "b50ad385829d3141a2167e7d7539ba7f",
			"name":       "Alex",
			"properties": []any{map[string]any{"name": "textures", "value": value}},
		})
	})
	mux.HandleFunc("/skin/", func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		stub.skinHits++
		status := stub.skinStatus
		skin := stub.skin
		stub.mu.Unlock()

		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(skin)
	})
	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

// texturesValue 把皮肤地址包成档案响应里的 textures 属性值（base64）。
func texturesValue(skinURL string) string {
	payload := map[string]any{
		"textures": map[string]any{
			"SKIN": map[string]any{"url": skinURL},
		},
	}
	data, _ := json.Marshal(payload)
	return base64.StdEncoding.EncodeToString(data)
}

// client 构造指向假服务的头像客户端。
func (s *avatarStub) client(cacheDir string, now func() time.Time) *Client {
	return &Client{
		CacheDir:            cacheDir,
		HTTP:                s.server.Client(),
		MicrosoftSessionURL: s.server.URL + "/session/minecraft/profile/",
		Now:                 now,
	}
}

// hits 返回档案与皮肤的请求次数。
func (s *avatarStub) hits() (profile, skin int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profileHits, s.skinHits
}

// microsoftAccount 返回一个微软账号。
func microsoftAccount() auth.Account {
	return auth.Account{ID: "account-1", Type: auth.TypeMicrosoft, Name: "Alex", UUID: testUUID}
}

// skinPNG 生成指定尺寸的皮肤 PNG；paint 负责上色。
func skinPNG(t *testing.T, width, height int, paint func(img *image.NRGBA)) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	if paint != nil {
		paint(img)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码皮肤失败: %v", err)
	}
	return buf.Bytes()
}

// fillRect 把 img 的矩形区域涂成指定的非预乘颜色。
func fillRect(img *image.NRGBA, x0, y0, x1, y1 int, c color.NRGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

// decodeAvatar 解码头像 PNG。
func decodeAvatar(t *testing.T, data []byte) *image.NRGBA {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("头像不是合法的 PNG: %v", err)
	}
	if img.Bounds().Dx() != AvatarSize || img.Bounds().Dy() != AvatarSize {
		t.Fatalf("头像尺寸 = %dx%d，期望 %d×%d", img.Bounds().Dx(), img.Bounds().Dy(), AvatarSize, AvatarSize)
	}
	out := image.NewNRGBA(image.Rect(0, 0, AvatarSize, AvatarSize))
	for y := 0; y < AvatarSize; y++ {
		for x := 0; x < AvatarSize; x++ {
			out.Set(x, y, img.At(x, y))
		}
	}
	return out
}

// TestAvatarComposesFaceAndHat 检查 64×64 皮肤：脸部放大到中央、帽子层按 alpha 叠到整张头像。
func TestAvatarComposesFaceAndHat(t *testing.T) {
	skin := skinPNG(t, 64, 64, func(img *image.NRGBA) {
		fillRect(img, 8, 8, 16, 16, color.NRGBA{R: 255, A: 255})  // 脸部：不透明红
		fillRect(img, 40, 8, 48, 16, color.NRGBA{B: 255, A: 128}) // 帽子层：半透明蓝
	})
	stub := newAvatarStub(t, skin)
	data, err := stub.client("", nil).Avatar(context.Background(), microsoftAccount())
	if err != nil {
		t.Fatalf("Avatar 失败: %v", err)
	}
	out := decodeAvatar(t, data)

	// (0,0) 只有帽子层：半透明蓝。
	corner := out.NRGBAAt(0, 0)
	if corner.R != 0 || corner.G != 0 || corner.B != 255 || corner.A != 128 {
		t.Errorf("像素 (0,0) = %+v，期望半透明蓝 (0,0,255,128)", corner)
	}
	// 中央：帽子层叠在脸上 = 红蓝混合成不透明。
	center := out.NRGBAAt(32, 32)
	if center.A != 255 {
		t.Errorf("像素 (32,32) 的 alpha = %d，期望 255", center.A)
	}
	if center.R < 124 || center.R > 129 {
		t.Errorf("像素 (32,32) 的 R = %d，期望约 127", center.R)
	}
	if center.B < 125 || center.B > 131 {
		t.Errorf("像素 (32,32) 的 B = %d，期望约 128", center.B)
	}
}

// TestAvatarSkin64x32HasNoHatLayer 检查 64×32 皮肤只画脸部：四角透明，中央是脸部颜色。
func TestAvatarSkin64x32HasNoHatLayer(t *testing.T) {
	skin := skinPNG(t, 64, 32, func(img *image.NRGBA) {
		fillRect(img, 8, 8, 16, 16, color.NRGBA{R: 255, A: 255})
		// 64×32 皮肤的 (40,8) 是腿部而不是帽子层，不该被当成头像覆盖层。
		fillRect(img, 40, 8, 48, 16, color.NRGBA{G: 255, A: 255})
	})
	stub := newAvatarStub(t, skin)
	data, err := stub.client("", nil).Avatar(context.Background(), microsoftAccount())
	if err != nil {
		t.Fatalf("Avatar 失败: %v", err)
	}
	out := decodeAvatar(t, data)

	if got := out.NRGBAAt(0, 0); got.A != 0 {
		t.Errorf("像素 (0,0) = %+v，期望透明", got)
	}
	if got := out.NRGBAAt(3, 3); got.A != 0 {
		t.Errorf("像素 (3,3) = %+v，期望透明（脸部从 faceOffset=4 开始）", got)
	}
	want := color.NRGBA{R: 255, A: 255}
	if got := out.NRGBAAt(4, 4); got != want {
		t.Errorf("像素 (4,4) = %+v，期望 %+v", got, want)
	}
	if got := out.NRGBAAt(32, 32); got != want {
		t.Errorf("像素 (32,32) = %+v，期望 %+v", got, want)
	}
	if got := out.NRGBAAt(59, 59); got != want {
		t.Errorf("像素 (59,59) = %+v，期望 %+v", got, want)
	}
	if got := out.NRGBAAt(60, 60); got.A != 0 {
		t.Errorf("像素 (60,60) = %+v，期望透明（脸部到 64-faceOffset 结束）", got)
	}
}

// TestAvatarRequestsCompactUUIDPath 检查请求路径用紧凑小写 UUID。
func TestAvatarRequestsCompactUUIDPath(t *testing.T) {
	skin := skinPNG(t, 64, 32, nil)
	stub := newAvatarStub(t, skin)
	if _, err := stub.client("", nil).Avatar(context.Background(), microsoftAccount()); err != nil {
		t.Fatalf("Avatar 失败: %v", err)
	}
	stub.mu.Lock()
	path := stub.lastProfile
	stub.mu.Unlock()
	if want := "/session/minecraft/profile/b50ad385829d3141a2167e7d7539ba7f"; path != want {
		t.Errorf("请求路径 = %q，期望 %q", path, want)
	}
}

// TestAvatarAuthlibAccountUsesOwnSessionServer 检查外置账号走认证服务器自己的会话服务器。
func TestAvatarAuthlibAccountUsesOwnSessionServer(t *testing.T) {
	skin := skinPNG(t, 64, 32, nil)
	stub := newAvatarStub(t, skin)
	client := &Client{
		HTTP: stub.server.Client(),
		// 故意指向一个不可达的 Mojang 地址：外置账号不该用它。
		MicrosoftSessionURL: "http://127.0.0.1:1/session/minecraft/profile/",
	}
	account := auth.Account{
		ID:         "authlib-1",
		Type:       auth.TypeAuthlib,
		Name:       "Alex",
		UUID:       testUUID,
		AuthServer: stub.server.URL + "/",
	}
	if _, err := client.Avatar(context.Background(), account); err != nil {
		t.Fatalf("Avatar 失败: %v", err)
	}
	if profile, _ := stub.hits(); profile != 1 {
		t.Errorf("档案请求次数 = %d，期望 1", profile)
	}

	// 缺少认证服务器地址时直接报错。
	account.AuthServer = ""
	if _, err := client.Avatar(context.Background(), account); err == nil || !strings.Contains(err.Error(), "认证服务器") {
		t.Errorf("缺少认证服务器地址时应当报错，实际: %v", err)
	}
}

// TestAvatarErrors 检查各种失败场景的中文错误。
func TestAvatarErrors(t *testing.T) {
	stub := newAvatarStub(t, skinPNG(t, 64, 32, nil))

	cases := []struct {
		name    string
		account auth.Account
		setup   func(stub *avatarStub)
		want    string
	}{
		{
			name:    "离线账号",
			account: auth.Account{ID: "offline", Type: auth.TypeOffline, Name: "Alex", UUID: testUUID},
			want:    "离线账号",
		},
		{
			name:    "缺少类型",
			account: auth.Account{ID: "x", Name: "Alex", UUID: testUUID},
			want:    "离线账号",
		},
		{
			name:    "UUID 非法",
			account: auth.Account{ID: "x", Type: auth.TypeMicrosoft, Name: "Alex", UUID: "not-a-uuid"},
			want:    "UUID",
		},
		{
			name:    "档案 404",
			account: microsoftAccount(),
			setup:   func(s *avatarStub) { s.profileStatus = http.StatusNotFound },
			want:    "档案",
		},
		{
			name:    "档案 500",
			account: microsoftAccount(),
			setup:   func(s *avatarStub) { s.profileStatus = http.StatusInternalServerError },
			want:    "HTTP 500",
		},
		{
			name:    "没有 textures 属性",
			account: microsoftAccount(),
			setup:   func(s *avatarStub) { s.noTextures = true },
			want:    "没有皮肤信息",
		},
		{
			name:    "textures 不是 base64",
			account: microsoftAccount(),
			setup:   func(s *avatarStub) { s.textures = "!!!" },
			want:    "base64",
		},
		{
			name:    "没有 SKIN",
			account: microsoftAccount(),
			setup: func(s *avatarStub) {
				s.textures = base64.StdEncoding.EncodeToString([]byte(`{"textures":{}}`))
			},
			want: "没有设置皮肤",
		},
		{
			name:    "皮肤 404",
			account: microsoftAccount(),
			setup:   func(s *avatarStub) { s.skinStatus = http.StatusNotFound },
			want:    "下载皮肤失败",
		},
		{
			name:    "坏 PNG",
			account: microsoftAccount(),
			setup:   func(s *avatarStub) { s.skin = []byte("not a png") },
			want:    "皮肤图片无效",
		},
		{
			name:    "尺寸不支持",
			account: microsoftAccount(),
			setup:   func(s *avatarStub) { s.skin = skinPNG(t, 128, 128, nil) },
			want:    "尺寸不受支持",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// 每个用例独立一份假服务，避免状态互相污染。
			localStub := newAvatarStub(t, stub.skin)
			if c.setup != nil {
				c.setup(localStub)
			}
			_, err := localStub.client("", nil).Avatar(context.Background(), c.account)
			if err == nil {
				t.Fatalf("期望返回错误（%s）", c.want)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("错误 %q 里缺少 %q", err.Error(), c.want)
			}
		})
	}
}

// stampCache 把缓存文件的 mtime 设成注入的时间（缓存写入用的是真实时钟）。
func stampCache(t *testing.T, client *Client, account auth.Account, at time.Time) {
	t.Helper()
	path := client.cachePath(account)
	if path == "" {
		t.Fatal("没有缓存路径")
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatalf("设置缓存时间失败: %v", err)
	}
}

// TestAvatarCacheHitSkipsNetwork 检查缓存命中不请求网络，过期后重新请求。
func TestAvatarCacheHitSkipsNetwork(t *testing.T) {
	stub := newAvatarStub(t, skinPNG(t, 64, 32, nil))
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cacheDir := filepath.Join(t.TempDir(), "avatars")
	client := stub.client(cacheDir, func() time.Time { return now })

	first, err := client.Avatar(context.Background(), microsoftAccount())
	if err != nil {
		t.Fatalf("Avatar 失败: %v", err)
	}
	if profile, skin := stub.hits(); profile != 1 || skin != 1 {
		t.Fatalf("首次请求次数 = 档案 %d / 皮肤 %d，期望 1 / 1", profile, skin)
	}
	if entries, err := os.ReadDir(cacheDir); err != nil || len(entries) != 1 {
		t.Fatalf("缓存目录应当有 1 个文件（实际 %d，错误 %v）", len(entries), err)
	}
	// 缓存写入的 mtime 是真实时间，这里改成注入的 now，缓存有效期才可断言。
	stampCache(t, client, microsoftAccount(), now)

	now = now.Add(time.Hour)
	second, err := client.Avatar(context.Background(), microsoftAccount())
	if err != nil {
		t.Fatalf("Avatar 失败: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Error("缓存命中时返回的头像应与首次一致")
	}
	if profile, skin := stub.hits(); profile != 1 || skin != 1 {
		t.Errorf("缓存命中不该再请求网络（档案 %d / 皮肤 %d）", profile, skin)
	}

	// 超过 6 小时有效期后重新请求。
	now = now.Add(cacheTTL + time.Minute)
	if _, err := client.Avatar(context.Background(), microsoftAccount()); err != nil {
		t.Fatalf("Avatar 失败: %v", err)
	}
	if profile, skin := stub.hits(); profile != 2 || skin != 2 {
		t.Errorf("缓存过期后应重新请求（档案 %d / 皮肤 %d）", profile, skin)
	}
}

// TestAvatarFallsBackToStaleCache 检查刷新失败时返回过期缓存。
func TestAvatarFallsBackToStaleCache(t *testing.T) {
	stub := newAvatarStub(t, skinPNG(t, 64, 32, nil))
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cacheDir := filepath.Join(t.TempDir(), "avatars")
	client := stub.client(cacheDir, func() time.Time { return now })

	first, err := client.Avatar(context.Background(), microsoftAccount())
	if err != nil {
		t.Fatalf("Avatar 失败: %v", err)
	}
	stampCache(t, client, microsoftAccount(), now)

	// 缓存过期后假服务开始报错：仍应返回旧缓存。
	now = now.Add(cacheTTL + time.Minute)
	stub.mu.Lock()
	stub.profileStatus = http.StatusInternalServerError
	stub.mu.Unlock()

	fallback, err := client.Avatar(context.Background(), microsoftAccount())
	if err != nil {
		t.Fatalf("有过期缓存时不该报错: %v", err)
	}
	if !bytes.Equal(first, fallback) {
		t.Error("回退时应返回旧缓存的内容")
	}
	if profile, _ := stub.hits(); profile != 2 {
		t.Errorf("过期后应当尝试刷新（档案请求 %d 次）", profile)
	}

	// 没有缓存时同样的失败要报错。
	empty := stub.client("", func() time.Time { return now })
	if _, err := empty.Avatar(context.Background(), microsoftAccount()); err == nil {
		t.Error("没有缓存时应当返回错误")
	}
}

// TestAccountTextureReturnsRawSkinAndCachesByURL 检查皮肤原图按纹理地址哈希缓存。
func TestAccountTextureReturnsRawSkinAndCachesByURL(t *testing.T) {
	skin := skinPNG(t, 64, 64, func(img *image.NRGBA) {
		fillRect(img, 8, 8, 16, 16, color.NRGBA{R: 255, A: 255})
	})
	stub := newAvatarStub(t, skin)
	skinDir := filepath.Join(t.TempDir(), "skins")
	client := stub.client("", nil)
	client.SkinCacheDir = skinDir

	texture, err := client.AccountTexture(context.Background(), microsoftAccount())
	if err != nil {
		t.Fatalf("AccountTexture 失败: %v", err)
	}
	if !bytes.Equal(texture.Data, skin) {
		t.Error("返回的皮肤字节应与假皮肤一致")
	}
	if texture.Model != "" {
		t.Errorf("档案里的 textures 没写 metadata.model 时模型应为空，实际 %q", texture.Model)
	}

	// 缓存落在 <SkinCacheDir>/<哈希前两位>/<哈希>（哈希取自皮肤地址最后一段）。
	wantPath := filepath.Join(skinDir, "al", "alex")
	if _, err := os.Stat(wantPath); err != nil {
		t.Errorf("皮肤缓存应写到 %q: %v", wantPath, err)
	}

	// 第二次取皮肤不该再下载（档案仍要查一次以拿到最新皮肤地址）。
	if _, err := client.AccountTexture(context.Background(), microsoftAccount()); err != nil {
		t.Fatalf("AccountTexture 失败: %v", err)
	}
	if profile, skinHits := stub.hits(); profile != 2 || skinHits != 1 {
		t.Errorf("命中皮肤缓存时不该重复下载（档案 %d / 皮肤 %d）", profile, skinHits)
	}
}

// TestAccountTextureReportsSlimModel 检查档案的 textures 属性里 metadata.model=slim 能被读出。
func TestAccountTextureReportsSlimModel(t *testing.T) {
	skin := skinPNG(t, 64, 64, nil)
	stub := newAvatarStub(t, skin)
	stub.mu.Lock()
	stub.textures = texturesValueWithModel(stub.server.URL+"/skin/slim.png", "slim")
	stub.mu.Unlock()

	texture, err := stub.client("", nil).AccountTexture(context.Background(), microsoftAccount())
	if err != nil {
		t.Fatalf("AccountTexture 失败: %v", err)
	}
	if texture.Model != "slim" {
		t.Errorf("Model = %q，期望 slim", texture.Model)
	}
}

// texturesValueWithModel 生成带 metadata.model 的 textures 属性值。
func texturesValueWithModel(skinURL, model string) string {
	payload := map[string]any{
		"textures": map[string]any{
			"SKIN": map[string]any{
				"url":      skinURL,
				"metadata": map[string]any{"model": model},
			},
		},
	}
	data, _ := json.Marshal(payload)
	return base64.StdEncoding.EncodeToString(data)
}

// TestDefaultSkinIsStablePerUUID 检查同一个 UUID 每次拿到的默认皮肤与模型都相同。
func TestDefaultSkinIsStablePerUUID(t *testing.T) {
	first, err := DefaultSkin(testUUID)
	if err != nil {
		t.Fatalf("DefaultSkin 失败: %v", err)
	}
	second, err := DefaultSkin(testUUID)
	if err != nil {
		t.Fatalf("DefaultSkin 失败: %v", err)
	}
	if !bytes.Equal(first.Data, second.Data) || first.Model != second.Model {
		t.Error("同一 UUID 的默认皮肤应稳定不变")
	}
	if first.Model != "slim" && first.Model != "wide" {
		t.Errorf("默认皮肤模型 = %q，期望 slim 或 wide", first.Model)
	}
	if _, err := decodeSkin(first.Data); err != nil {
		t.Errorf("默认皮肤应当是合法的 64×64 皮肤: %v", err)
	}

	// 不同 UUID 至少不能全部落到同一个默认皮肤上（9 个默认皮肤 × 2 种模型）。
	models := map[string]bool{}
	datas := map[string]bool{}
	for i := 0; i < 32; i++ {
		uuid := auth.OfflineUUID(string(rune('a'+i%26)) + "player")
		texture, err := DefaultSkin(uuid)
		if err != nil {
			t.Fatalf("DefaultSkin 失败: %v", err)
		}
		models[texture.Model] = true
		datas[string(texture.Data)] = true
	}
	if len(models) < 2 {
		t.Error("不同 UUID 应当覆盖 slim 与 wide 两种默认皮肤模型")
	}
	if len(datas) < 4 {
		t.Errorf("不同 UUID 应当覆盖多个默认皮肤（实际只出现 %d 种）", len(datas))
	}
}

// TestDefaultAvatarIs64x64 检查默认头像能产出 64×64 PNG 且带不透明的脸部。
func TestDefaultAvatarIs64x64(t *testing.T) {
	data, err := DefaultAvatar(testUUID)
	if err != nil {
		t.Fatalf("DefaultAvatar 失败: %v", err)
	}
	out := decodeAvatar(t, data)
	if got := out.NRGBAAt(32, 32); got.A != 0xff {
		t.Errorf("默认头像中央像素应不透明，实际 %+v", got)
	}
}

// TestAvatarForUUID 检查按 UUID 取头像走 Mojang 会话服务器。
func TestAvatarForUUID(t *testing.T) {
	skin := skinPNG(t, 64, 64, func(img *image.NRGBA) {
		fillRect(img, 8, 8, 16, 16, color.NRGBA{G: 255, A: 255})
	})
	stub := newAvatarStub(t, skin)
	client := stub.client("", nil)

	data, err := client.AvatarForUUID(context.Background(), testUUID)
	if err != nil {
		t.Fatalf("AvatarForUUID 失败: %v", err)
	}
	out := decodeAvatar(t, data)
	if got := out.NRGBAAt(32, 32); got.G != 255 {
		t.Errorf("头像中央应为假皮肤的脸色，实际 %+v", got)
	}
	if _, err := client.AvatarForUUID(context.Background(), "not-a-uuid"); err == nil {
		t.Error("非法 UUID 应当报错")
	}
}

// TestUUIDSkinCachePathRejectsUnsafeHash 检查皮肤缓存路径不会越出缓存目录。
func TestSkinCachePathRejectsUnsafeHash(t *testing.T) {
	client := &Client{SkinCacheDir: t.TempDir()}
	for _, raw := range []string{"", "https://example.com/", "https://example.com/skin/..", "https://example.com/skin/../evil"} {
		path := client.skinCachePath(raw)
		if path == "" {
			continue
		}
		clean := filepath.Clean(client.SkinCacheDir)
		if !strings.HasPrefix(filepath.Clean(path), clean+string(os.PathSeparator)) {
			t.Errorf("皮肤缓存路径 %q 越出了缓存目录 %q", path, clean)
		}
	}
}
