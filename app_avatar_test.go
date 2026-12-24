package main

import (
	"bytes"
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

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/avatar"
)

// avatarTestUUID 是测试账号的 UUID（带横线与大写，验证请求路径的规整）。
const avatarTestUUID = "B50AD385-829D-3141-A216-7E7D7539BA7F"

// avatarTestStub 是假会话服务器 + 假皮肤服务器。
type avatarTestStub struct {
	server *httptest.Server

	mu       sync.Mutex
	profiles int
	skins    int
}

// newAvatarTestStub 启动假服务（返回固定皮肤）。
func newAvatarTestStub(t *testing.T) *avatarTestStub {
	t.Helper()
	stub := &avatarTestStub{}
	mux := http.NewServeMux()
	mux.HandleFunc("/session/minecraft/profile/", func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		stub.profiles++
		stub.mu.Unlock()

		payload, _ := json.Marshal(map[string]any{
			"textures": map[string]any{
				"SKIN": map[string]any{"url": stub.server.URL + "/skin/alex.png"},
			},
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":   "b50ad385829d3141a2167e7d7539ba7f",
			"name": "Alex",
			"properties": []any{
				map[string]any{"name": "textures", "value": base64.StdEncoding.EncodeToString(payload)},
			},
		})
	})
	mux.HandleFunc("/skin/", func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		stub.skins++
		stub.mu.Unlock()

		img := image.NewNRGBA(image.Rect(0, 0, 64, 32))
		for y := 8; y < 16; y++ {
			for x := 8; x < 16; x++ {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			}
		}
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		_, _ = w.Write(buf.Bytes())
	})
	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

// hits 返回档案与皮肤的请求次数。
func (s *avatarTestStub) hits() (profiles, skins int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profiles, s.skins
}

// addAvatarTestAccount 写入一个微软账号。
func addAvatarTestAccount(t *testing.T, app *App, id string) auth.Account {
	t.Helper()
	account, err := auth.Upsert(app.dataDir, auth.Account{
		ID:   id,
		Type: auth.TypeMicrosoft,
		Name: "Alex",
		UUID: avatarTestUUID,
	})
	if err != nil {
		t.Fatalf("写账号失败: %v", err)
	}
	return account
}

// TestGetAccountAvatarReturnsDataURI 检查绑定返回 data URI，内容是 64×64 PNG。
func TestGetAccountAvatarReturnsDataURI(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	account := addAvatarTestAccount(t, app, "ms-1")

	stub := newAvatarTestStub(t)
	cacheDir := filepath.Join(root, "avatars")
	var gotClient *http.Client
	app.avatarNewClient = func(client *http.Client) *avatar.Client {
		gotClient = client
		return &avatar.Client{
			CacheDir:            cacheDir,
			HTTP:                stub.server.Client(),
			MicrosoftSessionURL: stub.server.URL + "/session/minecraft/profile/",
		}
	}

	dataURI, err := app.GetAccountAvatar(account.ID)
	if err != nil {
		t.Fatalf("GetAccountAvatar 失败: %v", err)
	}
	if gotClient == nil {
		t.Error("头像客户端应当用 httpClientFor 构造的客户端")
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(dataURI, prefix) {
		t.Fatalf("返回值不是 data URI: %q", dataURI)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURI, prefix))
	if err != nil {
		t.Fatalf("base64 解码失败: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("头像不是合法 PNG: %v", err)
	}
	if img.Bounds().Dx() != avatar.AvatarSize || img.Bounds().Dy() != avatar.AvatarSize {
		t.Errorf("头像尺寸 = %dx%d，期望 %d×%d", img.Bounds().Dx(), img.Bounds().Dy(), avatar.AvatarSize, avatar.AvatarSize)
	}
	// 脸部缩放后中央应当是不透明的红色（假皮肤的脸部颜色）。
	r, g, b, a := img.At(32, 32).RGBA()
	if a != 0xFFFF || r>>8 != 255 || g>>8 != 0 || b>>8 != 0 {
		t.Errorf("像素 (32,32) = (%d,%d,%d,%d)，期望不透明红", r>>8, g>>8, b>>8, a>>8)
	}
}

// TestGetAccountAvatarReusesCache 检查同一账号第二次读取走缓存、不再请求服务器。
func TestGetAccountAvatarReusesCache(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	account := addAvatarTestAccount(t, app, "ms-cache")

	stub := newAvatarTestStub(t)
	cacheDir := filepath.Join(root, "avatars")
	app.avatarNewClient = func(*http.Client) *avatar.Client {
		return &avatar.Client{
			CacheDir:            cacheDir,
			HTTP:                stub.server.Client(),
			MicrosoftSessionURL: stub.server.URL + "/session/minecraft/profile/",
		}
	}

	first, err := app.GetAccountAvatar(account.ID)
	if err != nil {
		t.Fatalf("GetAccountAvatar 失败: %v", err)
	}
	second, err := app.GetAccountAvatar(account.ID)
	if err != nil {
		t.Fatalf("GetAccountAvatar 失败: %v", err)
	}
	if first != second {
		t.Error("缓存命中时两次返回的 data URI 应一致")
	}
	if profiles, skins := stub.hits(); profiles != 1 || skins != 1 {
		t.Errorf("第二次读取应走缓存（档案 %d / 皮肤 %d）", profiles, skins)
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil || len(entries) != 1 {
		t.Errorf("缓存目录应当有 1 个文件（实际 %d，错误 %v）", len(entries), err)
	}
}

// TestGetAccountAvatarErrors 检查离线账号、未知账号与空账号 id 的错误文案。
func TestGetAccountAvatarErrors(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	offline, err := auth.AddOffline(app.dataDir, "Steve")
	if err != nil {
		t.Fatalf("新建离线账号失败: %v", err)
	}

	if _, err := app.GetAccountAvatar(""); err == nil || !strings.Contains(err.Error(), "未指定账号") {
		t.Errorf("空账号 id 应当报错，实际: %v", err)
	}
	if _, err := app.GetAccountAvatar("ghost"); err == nil || !strings.Contains(err.Error(), "未找到账号") {
		t.Errorf("未知账号应当报错，实际: %v", err)
	}
	if _, err := app.GetAccountAvatar(offline.ID); err == nil || !strings.Contains(err.Error(), "离线账号") {
		t.Errorf("离线账号应当报错，实际: %v", err)
	}
}

// TestAvatarClientDefaults 检查默认头像客户端把缓存放在 <dataDir>/cache/avatars。
func TestAvatarClientDefaults(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)

	client := app.avatarClient()
	want := filepath.Join(app.dataDir, "cache", "avatars")
	if client.CacheDir != want {
		t.Errorf("CacheDir = %q，期望 %q", client.CacheDir, want)
	}
	if client.HTTP == nil {
		t.Error("默认头像客户端应当带 HTTP 客户端（走网络代理设置）")
	}
}
