package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeSkinPNG 生成一张指定尺寸的皮肤 PNG；paint 可为 nil。
func makeSkinPNG(t *testing.T, width, height int, paint func(img *image.NRGBA)) []byte {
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

// paintRect 把矩形涂成指定颜色。
func paintRect(img *image.NRGBA, x0, y0, x1, y1 int, c color.NRGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

func TestSkinInfoWideAndSlim(t *testing.T) {
	// 宽型皮肤：手臂的四处「纤细裁掉」区域完全不透明且不是全黑。
	wide := makeSkinPNG(t, 64, 64, func(img *image.NRGBA) {
		paintRect(img, 0, 0, 64, 64, color.NRGBA{R: 20, G: 120, B: 200, A: 0xff})
	})
	info, err := SkinInfoFromPNG(wide)
	if err != nil {
		t.Fatalf("宽型皮肤解析失败: %v", err)
	}
	if info.Slim {
		t.Error("手臂区域不透明且非全黑时应当是宽型")
	}
	if info.Scale != 1 || info.OldFormat {
		t.Errorf("64×64 皮肤应当 scale=1 且不是老格式，实际 %+v", info)
	}

	// 纤细皮肤：手臂区域有透明像素。
	slim := makeSkinPNG(t, 64, 64, func(img *image.NRGBA) {
		paintRect(img, 0, 0, 64, 64, color.NRGBA{R: 20, G: 120, B: 200, A: 0xff})
		paintRect(img, 54, 20, 56, 32, color.NRGBA{})
	})
	info, err = SkinInfoFromPNG(slim)
	if err != nil {
		t.Fatalf("纤细皮肤解析失败: %v", err)
	}
	if !info.Slim {
		t.Error("手臂区域有透明像素时应当是纤细模型")
	}

	// 手臂区域全黑（不透明黑）也判为纤细，对齐 HMCL 的 isAreaBlackRelative 规则。
	black := makeSkinPNG(t, 64, 64, func(img *image.NRGBA) {
		paintRect(img, 0, 0, 64, 64, color.NRGBA{R: 20, G: 120, B: 200, A: 0xff})
		for _, area := range [][4]int{{50, 16, 2, 4}, {54, 20, 2, 12}, {42, 48, 2, 4}, {46, 52, 2, 12}} {
			paintRect(img, area[0], area[1], area[0]+area[2], area[1]+area[3], color.NRGBA{A: 0xff})
		}
	})
	info, err = SkinInfoFromPNG(black)
	if err != nil {
		t.Fatalf("全黑手臂皮肤解析失败: %v", err)
	}
	if !info.Slim {
		t.Error("手臂四处区域全黑时应当判为纤细模型")
	}
}

func TestSkinInfoOldFormatAndScale(t *testing.T) {
	old := makeSkinPNG(t, 64, 32, nil)
	info, err := SkinInfoFromPNG(old)
	if err != nil {
		t.Fatalf("64×32 皮肤解析失败: %v", err)
	}
	if !info.OldFormat {
		t.Error("64×32 应当是老格式")
	}

	hd := makeSkinPNG(t, 128, 128, nil)
	info, err = SkinInfoFromPNG(hd)
	if err != nil {
		t.Fatalf("128×128 皮肤解析失败: %v", err)
	}
	if info.Scale != 2 {
		t.Errorf("128×128 的 scale = %d，期望 2", info.Scale)
	}

	for _, tc := range []struct{ w, h int }{{64, 40}, {48, 64}, {63, 63}, {64, 96}} {
		data := makeSkinPNG(t, tc.w, tc.h, nil)
		if _, err := SkinInfoFromPNG(data); err == nil {
			t.Errorf("%d×%d 应当被判为非法尺寸", tc.w, tc.h)
		}
	}

	if _, err := SkinInfoFromPNG([]byte("not a png")); err == nil ||
		!strings.Contains(err.Error(), "无法识别") {
		t.Errorf("非 PNG 数据应当报「无法识别的皮肤文件」，实际: %v", err)
	}
}

func TestSkinModelNormalization(t *testing.T) {
	cases := map[string]string{
		"":        SkinModelWide,
		"wide":    SkinModelWide,
		"steve":   SkinModelWide,
		"classic": SkinModelWide,
		"slim":    SkinModelSlim,
		"ALEX":    SkinModelSlim,
		" Slim ":  SkinModelSlim,
	}
	for input, want := range cases {
		if got := SkinModel(input); got != want {
			t.Errorf("SkinModel(%q) = %q，期望 %q", input, got, want)
		}
	}
}

// TestUploadMicrosoftSkinSendsMultipart 检查微软账号皮肤上传的请求形态。
func TestUploadMicrosoftSkinSendsMultipart(t *testing.T) {
	skinPath := filepath.Join(t.TempDir(), "my skin.png")
	if err := os.WriteFile(skinPath, makeSkinPNG(t, 64, 64, func(img *image.NRGBA) {
		paintRect(img, 54, 20, 56, 32, color.NRGBA{})
	}), 0o644); err != nil {
		t.Fatalf("写皮肤文件失败: %v", err)
	}

	var gotPath, gotAuth, gotVariant, gotFile string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Errorf("解析 multipart 失败: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		gotVariant = r.FormValue("variant")
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("缺少 file 字段: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		gotFile = header.Filename
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := NewMicrosoftClient(server.Client())
	client.Endpoints.MinecraftSkinUpload = server.URL + "/minecraft/profile/skins"

	if err := client.UploadMicrosoftSkin(context.Background(), "token-1", skinPath, SkinModelSlim); err != nil {
		t.Fatalf("上传皮肤失败: %v", err)
	}
	if gotPath != "/minecraft/profile/skins" {
		t.Errorf("请求路径 = %q", gotPath)
	}
	if gotAuth != "Bearer token-1" {
		t.Errorf("Authorization = %q，期望 Bearer token-1", gotAuth)
	}
	if gotVariant != "slim" {
		t.Errorf("variant = %q，期望 slim", gotVariant)
	}
	if gotFile == "" {
		t.Error("multipart 里应当带文件名")
	}

	// 宽型皮肤传 classic。
	if err := client.UploadMicrosoftSkin(context.Background(), "token-1", skinPath, ""); err != nil {
		t.Fatalf("上传皮肤失败: %v", err)
	}
	if gotVariant != "classic" {
		t.Errorf("宽型皮肤的 variant = %q，期望 classic", gotVariant)
	}

	// 尺寸不合规的图片在本地就被拒掉，不发请求。
	bad := filepath.Join(t.TempDir(), "bad.png")
	if err := os.WriteFile(bad, makeSkinPNG(t, 50, 50, nil), 0o644); err != nil {
		t.Fatalf("写皮肤文件失败: %v", err)
	}
	if err := client.UploadMicrosoftSkin(context.Background(), "token-1", bad, SkinModelWide); err == nil ||
		!strings.Contains(err.Error(), "皮肤尺寸") {
		t.Errorf("非法尺寸应当报皮肤尺寸错误，实际: %v", err)
	}

	// 缺令牌直接报错。
	if err := client.UploadMicrosoftSkin(context.Background(), "", skinPath, SkinModelWide); err == nil {
		t.Error("缺少访问令牌应当报错")
	}
}

// TestUploadSkinReportsServerError 检查上传失败时带出服务端的说明。
func TestUploadSkinReportsServerError(t *testing.T) {
	skinPath := filepath.Join(t.TempDir(), "skin.png")
	if err := os.WriteFile(skinPath, makeSkinPNG(t, 64, 64, nil), 0o644); err != nil {
		t.Fatalf("写皮肤文件失败: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error":        "Unauthorized",
			"errorMessage": "Invalid token",
		})
	}))
	defer server.Close()

	client := NewMicrosoftClient(server.Client())
	client.Endpoints.MinecraftSkinUpload = server.URL + "/skins"
	err := client.UploadMicrosoftSkin(context.Background(), "bad-token", skinPath, SkinModelWide)
	if err == nil || !strings.Contains(err.Error(), "Invalid token") {
		t.Errorf("应当带出服务端错误说明，实际: %v", err)
	}
}
