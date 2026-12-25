package auth

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineSkinNormalize(t *testing.T) {
	cases := []struct {
		in   OfflineSkin
		want OfflineSkin
	}{
		// Model 留空表示「未指定」：取皮肤时按皮肤站给出的模型走。
		{OfflineSkin{}, OfflineSkin{Source: SkinSourceDefault}},
		{OfflineSkin{Source: "unknown", Model: "whatever"}, OfflineSkin{Source: SkinSourceDefault, Model: SkinModelWide}},
		{OfflineSkin{Source: "STEVE"}, OfflineSkin{Source: SkinSourceSteve}},
		{OfflineSkin{Source: SkinSourceLocal, SkinPath: "  /tmp/a.png  ", CSLAPI: "http://x"},
			OfflineSkin{Source: SkinSourceLocal, SkinPath: "/tmp/a.png"}},
		{OfflineSkin{Source: SkinSourceCustomAPI, CSLAPI: " https://csl.example/ ", SkinPath: "/tmp/a.png"},
			OfflineSkin{Source: SkinSourceCustomAPI, CSLAPI: "https://csl.example/"}},
		{OfflineSkin{Source: SkinSourceLittleSkin, Model: "slim"},
			OfflineSkin{Source: SkinSourceLittleSkin, Model: SkinModelSlim}},
	}
	for _, tc := range cases {
		if got := tc.in.Normalize(); got != tc.want {
			t.Errorf("Normalize(%+v) = %+v，期望 %+v", tc.in, got, tc.want)
		}
	}
	if !(OfflineSkin{}).IsDefault() {
		t.Error("空皮肤设置应当是「默认」")
	}
	if (OfflineSkin{Source: SkinSourceSteve}).IsDefault() {
		t.Error("Steve 皮肤不是「默认」")
	}
}

func TestSetOfflineSkinPersistsAndClears(t *testing.T) {
	dir := t.TempDir()
	acc, err := AddOffline(dir, "Steve")
	if err != nil {
		t.Fatalf("新建离线账号失败: %v", err)
	}
	skinPath := filepath.Join(t.TempDir(), "local.png")
	if err := os.WriteFile(skinPath, makeSkinPNG(t, 64, 64, nil), 0o644); err != nil {
		t.Fatalf("写皮肤文件失败: %v", err)
	}

	updated, err := SetOfflineSkin(dir, acc.ID, OfflineSkin{Source: SkinSourceLocal, SkinPath: skinPath, Model: "slim"})
	if err != nil {
		t.Fatalf("设置皮肤失败: %v", err)
	}
	if updated.Skin == nil || updated.Skin.Source != SkinSourceLocal || updated.Skin.Model != SkinModelSlim {
		t.Fatalf("保存后的皮肤设置 = %+v", updated.Skin)
	}

	// 落盘后重新读出来还在（供启动器重启后使用）。
	reloaded, err := Find(dir, acc.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if reloaded.Skin == nil || reloaded.Skin.SkinPath != skinPath {
		t.Fatalf("重新读取的皮肤设置 = %+v", reloaded.Skin)
	}
	// 选中状态不受影响。
	if !reloaded.Selected {
		t.Error("设置皮肤不该改掉选中状态")
	}

	cleared, err := ClearOfflineSkin(dir, acc.ID)
	if err != nil {
		t.Fatalf("清除皮肤失败: %v", err)
	}
	if cleared.Skin != nil {
		t.Errorf("清除后皮肤设置应为空，实际 %+v", cleared.Skin)
	}

	// 不存在的账号与缺失的本地文件都要报错。
	if _, err := SetOfflineSkin(dir, "ghost", OfflineSkin{Source: SkinSourceSteve}); err == nil {
		t.Error("未知账号应当报错")
	}
	if _, err := SetOfflineSkin(dir, acc.ID, OfflineSkin{Source: SkinSourceLocal, SkinPath: filepath.Join(t.TempDir(), "nope.png")}); err == nil {
		t.Error("本地皮肤文件不存在时应当报错")
	}
	if _, err := SetOfflineSkin(dir, acc.ID, OfflineSkin{Source: SkinSourceLocal}); err == nil ||
		!strings.Contains(err.Error(), "请选择本地皮肤图片文件") {
		t.Errorf("没有路径时应当报错，实际: %v", err)
	}
	if _, err := SetOfflineSkin(dir, acc.ID, OfflineSkin{Source: SkinSourceCustomAPI}); err == nil ||
		!strings.Contains(err.Error(), "CustomSkinAPI") {
		t.Errorf("CustomSkinAPI 缺地址时应当报错，实际: %v", err)
	}
}

func TestSetOfflineSkinRejectsNonOfflineAccount(t *testing.T) {
	dir := t.TempDir()
	acc, err := Upsert(dir, Account{ID: "ms-1", Type: TypeMicrosoft, Name: "Alex", UUID: "uuid-1"})
	if err != nil {
		t.Fatalf("保存微软账号失败: %v", err)
	}
	if _, err := SetOfflineSkin(dir, acc.ID, OfflineSkin{Source: SkinSourceSteve}); err == nil ||
		!strings.Contains(err.Error(), "只有离线账号") {
		t.Errorf("微软账号应当拒绝本地皮肤设置，实际: %v", err)
	}
}

func TestCopySkinToDataDir(t *testing.T) {
	dataDir := t.TempDir()
	src := filepath.Join(t.TempDir(), "my skin.png")
	if err := os.WriteFile(src, makeSkinPNG(t, 64, 64, nil), 0o644); err != nil {
		t.Fatalf("写皮肤文件失败: %v", err)
	}
	dest, err := CopySkinToDataDir(dataDir, src)
	if err != nil {
		t.Fatalf("复制皮肤失败: %v", err)
	}
	if filepath.Dir(dest) != filepath.Join(dataDir, "skins") {
		t.Errorf("复制后的路径 = %q，期望落在 <dataDir>/skins 下", dest)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Errorf("复制后的文件不存在: %v", err)
	}
	// 非 PNG 被拒绝。
	bad := filepath.Join(t.TempDir(), "bad.png")
	if err := os.WriteFile(bad, []byte("oops"), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	if _, err := CopySkinToDataDir(dataDir, bad); err == nil {
		t.Error("非 PNG 文件应当被拒绝")
	}
}

func TestSkinFromStorage(t *testing.T) {
	if got := SkinFromStorage(nil); got != nil {
		t.Errorf("空内容应当返回 nil，得到 %+v", got)
	}
	if got := SkinFromStorage(json.RawMessage(`null`)); got != nil {
		t.Errorf("null 应当返回 nil，得到 %+v", got)
	}
	if got := SkinFromStorage(json.RawMessage(`{"source":"default","model":"wide"}`)); got != nil {
		t.Errorf("默认皮肤设置应当归一成 nil，得到 %+v", got)
	}
	raw := json.RawMessage(`{"source":"local","model":"slim","skin_path":"/tmp/a.png"}`)
	got := SkinFromStorage(raw)
	if got == nil || got.Source != SkinSourceLocal || got.Model != SkinModelSlim {
		t.Errorf("解析结果 = %+v", got)
	}
}

// TestOfflineSkinTextureFromLittleSkin 检查 CustomSkinAPI 的 <玩家名>.json + textures/<哈希> 流程。
func TestOfflineSkinTextureFromLittleSkin(t *testing.T) {
	skin := makeSkinPNG(t, 64, 64, func(img *image.NRGBA) {
		paintRect(img, 54, 20, 56, 32, color.NRGBA{})
	})
	var gotMetaPath, gotTexturePath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".json"):
			gotMetaPath = r.URL.Path
			_ = json.NewEncoder(w).Encode(map[string]any{
				"username": "Steve",
				"textures": map[string]any{"slim": "abc123", "cape": "cap1"},
			})
		case strings.Contains(r.URL.Path, "/textures/"):
			gotTexturePath = r.URL.Path
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(skin)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	account := Account{ID: "offline-1", Type: TypeOffline, Name: "Steve", UUID: "uuid-1"}
	data, model, err := client.OfflineSkinTexture(context.Background(), account,
		OfflineSkin{Source: SkinSourceCustomAPI, CSLAPI: server.URL})
	if err != nil {
		t.Fatalf("取皮肤失败: %v", err)
	}
	if gotMetaPath != "/Steve.json" {
		t.Errorf("元数据路径 = %q，期望 /Steve.json", gotMetaPath)
	}
	if gotTexturePath != "/textures/abc123" {
		t.Errorf("皮肤路径 = %q，期望 /textures/abc123", gotTexturePath)
	}
	if model != SkinModelSlim {
		t.Errorf("模型 = %q，期望 slim（皮肤站给出了纤细皮肤）", model)
	}
	if len(data) != len(skin) {
		t.Errorf("返回的皮肤字节数 = %d，期望 %d", len(data), len(skin))
	}

	// 用户显式选了模型时以用户的选择为准。
	_, model, err = client.OfflineSkinTexture(context.Background(), account,
		OfflineSkin{Source: SkinSourceCustomAPI, CSLAPI: server.URL, Model: SkinModelWide})
	if err != nil {
		t.Fatalf("取皮肤失败: %v", err)
	}
	if model != SkinModelWide {
		t.Errorf("显式指定的模型应当保留，实际 %q", model)
	}
}

// TestOfflineSkinTextureMissingRole 检查皮肤站上没有同名角色时的提示。
func TestOfflineSkinTextureMissingRole(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"username": ""})
	}))
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	account := Account{ID: "offline-1", Type: TypeOffline, Name: "Steve", UUID: "uuid-1"}
	if _, _, err := client.OfflineSkinTexture(context.Background(), account,
		OfflineSkin{Source: SkinSourceCustomAPI, CSLAPI: server.URL}); err == nil ||
		!strings.Contains(err.Error(), "没有与玩家同名的角色") {
		t.Errorf("应当报同名角色不存在，实际: %v", err)
	}
}

// TestOfflineSkinPNGDefaultAndBuiltin 检查默认与内置皮肤的哨兵错误。
func TestOfflineSkinPNGDefaultAndBuiltin(t *testing.T) {
	client := NewAuthlibClient(nil)
	account := Account{ID: "offline-1", Type: TypeOffline, Name: "Steve"}
	if _, _, err := client.OfflineSkinPNG(context.Background(), account, OfflineSkin{}); err != ErrDefaultSkin {
		t.Errorf("默认皮肤应当返回 ErrDefaultSkin，实际: %v", err)
	}
	_, model, err := client.OfflineSkinPNG(context.Background(), account, OfflineSkin{Source: SkinSourceAlex})
	if err != ErrBuiltinSkin || model != SkinModelSlim {
		t.Errorf("Alex 内置皮肤应当返回 ErrBuiltinSkin 与 slim，实际: %v / %q", err, model)
	}
}

// TestUploadSkinAuthlibPutsMultipart 检查外置账号的皮肤上传形态。
func TestUploadSkinAuthlibPutsMultipart(t *testing.T) {
	skinPath := filepath.Join(t.TempDir(), "skin.png")
	if err := os.WriteFile(skinPath, makeSkinPNG(t, 64, 64, nil), 0o644); err != nil {
		t.Fatalf("写皮肤文件失败: %v", err)
	}

	var gotMethod, gotPath, gotAuth, gotModel string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Errorf("解析 multipart 失败: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		gotModel = r.FormValue("model")
		if _, _, err := r.FormFile("file"); err != nil {
			t.Errorf("缺少 file 字段: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	err := client.UploadSkin(context.Background(), server.URL+"/", "token-1", "B50AD385-829D-3141-A216-7E7D7539BA7F", skinPath, SkinModelSlim)
	if err != nil {
		t.Fatalf("上传皮肤失败: %v", err)
	}
	if gotMethod != http.MethodPut {
		t.Errorf("方法 = %q，期望 PUT", gotMethod)
	}
	if gotPath != "/api/user/profile/b50ad385829d3141a2167e7d7539ba7f/skin" {
		t.Errorf("路径 = %q", gotPath)
	}
	if gotAuth != "Bearer token-1" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotModel != "slim" {
		t.Errorf("model = %q，期望 slim", gotModel)
	}

	// 宽型模型的 model 参数是空串（Yggdrasil 约定）。
	if err := client.UploadSkin(context.Background(), server.URL+"/", "token-1", "b50ad385-829d-3141-a216-7e7d7539ba7f", skinPath, ""); err != nil {
		t.Fatalf("上传皮肤失败: %v", err)
	}
	if gotModel != "" {
		t.Errorf("宽型皮肤的 model = %q，期望空串", gotModel)
	}

	// 缺令牌 / 缺角色 UUID / 地址非法都要报错。
	if err := client.UploadSkin(context.Background(), server.URL+"/", "", "b50ad385829d3141a2167e7d7539ba7f", skinPath, ""); err == nil {
		t.Error("缺访问令牌应当报错")
	}
	if err := client.UploadSkin(context.Background(), server.URL+"/", "t", "", skinPath, ""); err == nil {
		t.Error("缺角色 UUID 应当报错")
	}
}

// TestUploadSkinAuthlibReportsYggdrasilError 检查认证服务器错误按 Yggdrasil 语义翻译。
func TestUploadSkinAuthlibReportsYggdrasilError(t *testing.T) {
	skinPath := filepath.Join(t.TempDir(), "skin.png")
	if err := os.WriteFile(skinPath, makeSkinPNG(t, 64, 64, nil), 0o644); err != nil {
		t.Fatalf("写皮肤文件失败: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error":        "ForbiddenOperationException",
			"errorMessage": "Invalid token",
		})
	}))
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	err := client.UploadSkin(context.Background(), server.URL+"/", "t", "b50ad385829d3141a2167e7d7539ba7f", skinPath, "")
	if err == nil || !strings.Contains(err.Error(), "登录令牌已失效") {
		t.Errorf("令牌失效应当报登录令牌已失效，实际: %v", err)
	}
}
