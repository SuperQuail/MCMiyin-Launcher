package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/avatar"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/content"
)

// alignSkinPNG 生成一张 64×64 的皮肤 PNG（脸部红色）。
func alignSkinPNG(t *testing.T, slim bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 8; y < 16; y++ {
		for x := 8; x < 16; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	if slim {
		for y := 20; y < 32; y++ {
			for x := 54; x < 56; x++ {
				img.SetNRGBA(x, y, color.NRGBA{})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码皮肤失败: %v", err)
	}
	return buf.Bytes()
}

// TestSetOfflineSkinAndAvatar 检查离线账号的本地皮肤设置会落盘并影响头像。
func TestSetOfflineSkinAndAvatar(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	account, err := auth.AddOffline(app.dataDir, "Steve")
	if err != nil {
		t.Fatalf("新建离线账号失败: %v", err)
	}

	// 初始：没有皮肤设置，头像用默认皮肤（不报错）。
	avatarURI, err := app.GetAccountAvatarOrFallback(account.ID)
	if err != nil {
		t.Fatalf("GetAccountAvatarOrFallback 失败: %v", err)
	}
	if !strings.HasPrefix(avatarURI, "data:image/png;base64,") {
		t.Errorf("默认头像应当是 data URI，实际 %q", avatarURI[:40])
	}

	// 皮肤信息：默认皮肤。
	skin, err := app.GetAccountSkin(account.ID)
	if err != nil {
		t.Fatalf("GetAccountSkin 失败: %v", err)
	}
	if skin.Source != "default" || !skin.Offline {
		t.Errorf("默认皮肤的 GetAccountSkin = %+v", skin)
	}
	if skin.DataURI != "" {
		t.Error("默认皮肤不该带皮肤图（由界面用内置皮肤）")
	}

	// 设置本地皮肤：文件被复制进 <dataDir>/skins。
	src := filepath.Join(t.TempDir(), "my-skin.png")
	if err := os.WriteFile(src, alignSkinPNG(t, true), 0o644); err != nil {
		t.Fatalf("写皮肤文件失败: %v", err)
	}
	updated, err := app.SetOfflineSkin(account.ID, auth.OfflineSkin{
		Source:   auth.SkinSourceLocal,
		SkinPath: src,
		Model:    "slim",
	})
	if err != nil {
		t.Fatalf("SetOfflineSkin 失败: %v", err)
	}
	if updated.Skin == nil || updated.Skin.Source != auth.SkinSourceLocal {
		t.Fatalf("设置后的皮肤 = %+v", updated.Skin)
	}
	if !strings.HasPrefix(updated.Skin.SkinPath, filepath.Join(app.dataDir, "skins")) {
		t.Errorf("本地皮肤应当复制进数据目录，实际 %q", updated.Skin.SkinPath)
	}

	// GetAccountSkin 给出皮肤 PNG 与模型。
	skin, err = app.GetAccountSkin(account.ID)
	if err != nil {
		t.Fatalf("GetAccountSkin 失败: %v", err)
	}
	if skin.Model != "slim" || skin.Source != auth.SkinSourceLocal || skin.DataURI == "" {
		t.Errorf("本地皮肤的 GetAccountSkin = %+v", skin)
	}

	// 头像用本地皮肤裁出来（不是默认皮肤）。
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(mustAvatarURI(t, app, account.ID), "data:image/png;base64,"))
	if err != nil {
		t.Fatalf("头像 base64 解码失败: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("头像不是 PNG: %v", err)
	}
	if img.Bounds().Dx() != avatar.AvatarSize {
		t.Errorf("头像尺寸 = %d，期望 %d", img.Bounds().Dx(), avatar.AvatarSize)
	}
	r, _, _, a := img.At(32, 32).RGBA()
	if a == 0 || r>>8 < 200 {
		t.Errorf("头像中央应取自皮肤的红色脸部，实际 r=%d a=%d", r>>8, a>>8)
	}

	// 清除皮肤后回到默认。
	cleared, err := app.ClearOfflineSkin(account.ID)
	if err != nil {
		t.Fatalf("ClearOfflineSkin 失败: %v", err)
	}
	if cleared.Skin != nil {
		t.Errorf("清除后皮肤应为空，实际 %+v", cleared.Skin)
	}
}

// mustAvatarURI 取账号头像 data URI。
func mustAvatarURI(t *testing.T, app *App, id string) string {
	t.Helper()
	uri, err := app.GetAccountAvatarOrFallback(id)
	if err != nil {
		t.Fatalf("GetAccountAvatarOrFallback 失败: %v", err)
	}
	return uri
}

// TestSetOfflineSkinRejectsNonOffline 检查绑定层对非离线账号的拒绝。
func TestSetOfflineSkinRejectsNonOffline(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	account := addAvatarTestAccount(t, app, "ms-1")

	if _, err := app.SetOfflineSkin(account.ID, auth.OfflineSkin{Source: auth.SkinSourceSteve}); err == nil {
		t.Error("微软账号应当拒绝离线皮肤设置")
	}
	if _, err := app.SetOfflineSkin("", auth.OfflineSkin{}); err == nil ||
		!strings.Contains(err.Error(), "未指定账号") {
		t.Errorf("空账号应当报错，实际: %v", err)
	}
	if _, err := app.ClearOfflineSkin("ghost"); err == nil {
		t.Error("未知账号应当报错")
	}
}

// TestCanUploadAccountSkin 检查能否上传皮肤的判定。
func TestCanUploadAccountSkin(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)

	offline, err := auth.AddOffline(app.dataDir, "Steve")
	if err != nil {
		t.Fatalf("新建离线账号失败: %v", err)
	}
	if ok, err := app.CanUploadAccountSkin(offline.ID); err != nil || ok {
		t.Errorf("离线账号不该能上传皮肤，实际 ok=%v err=%v", ok, err)
	}

	ms := addAvatarTestAccount(t, app, "ms-upload")
	if ok, err := app.CanUploadAccountSkin(ms.ID); err != nil || !ok {
		t.Errorf("微软账号应当可以上传皮肤，实际 ok=%v err=%v", ok, err)
	}

	// 外置账号缺认证服务器地址：不能上传。
	authlibAcc, err := auth.Upsert(app.dataDir, auth.Account{
		ID: "authlib-1", Type: auth.TypeAuthlib, Name: "Alex", UUID: avatarTestUUID,
	})
	if err != nil {
		t.Fatalf("写外置账号失败: %v", err)
	}
	if ok, err := app.CanUploadAccountSkin(authlibAcc.ID); err != nil || ok {
		t.Errorf("缺认证服务器的外置账号不该能上传皮肤，实际 ok=%v err=%v", ok, err)
	}
}

// TestUploadAccountSkinOfflineRejected 检查离线账号走上传接口时给出可操作提示。
func TestUploadAccountSkinOfflineRejected(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	offline, err := auth.AddOffline(app.dataDir, "Steve")
	if err != nil {
		t.Fatalf("新建离线账号失败: %v", err)
	}
	skinPath := filepath.Join(t.TempDir(), "s.png")
	if err := os.WriteFile(skinPath, alignSkinPNG(t, false), 0o644); err != nil {
		t.Fatalf("写皮肤文件失败: %v", err)
	}
	err = app.UploadAccountSkin(offline.ID, skinPath, "")
	if err == nil || !strings.Contains(err.Error(), "离线账号") {
		t.Errorf("离线账号应当报错，实际: %v", err)
	}
	if err := app.UploadAccountSkin("ghost", skinPath, ""); err == nil {
		t.Error("未知账号应当报错")
	}
	if err := app.UploadAccountSkin(offline.ID, "", ""); err == nil ||
		!strings.Contains(err.Error(), "请选择皮肤图片文件") {
		t.Errorf("缺皮肤路径应当报错，实际: %v", err)
	}
}

// TestListContentCategoriesRequiresDownloader 检查内容分类绑定在下载器缺失时的错误。
func TestListContentCategoriesRequiresDownloader(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	// 没有下载器时 contentClient 会报错（与 SearchContent 一致）。
	app.downloader = nil
	if _, err := app.ListContentCategories(content.CategoriesRequest{Source: content.SourceModrinth, Kind: content.KindMod}); err == nil {
		t.Error("下载器未就绪时应当报错")
	}
}

// TestDownloadCacheInfoAndClear 检查下载缓存信息的读取与清空绑定。
func TestDownloadCacheInfoAndClear(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)

	cacheDir := filepath.Join(app.dataDir, "cache")
	if err := os.MkdirAll(filepath.Join(cacheDir, "SHA1", "ab"), 0o755); err != nil {
		t.Fatalf("创建缓存目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "SHA1", "ab", "abcd"), bytes.Repeat([]byte("x"), 100), 0o644); err != nil {
		t.Fatalf("写缓存对象失败: %v", err)
	}

	info, err := app.GetDownloadCacheInfo()
	if err != nil {
		t.Fatalf("GetDownloadCacheInfo 失败: %v", err)
	}
	if info.Dir != cacheDir {
		t.Errorf("缓存目录 = %q，期望 %q", info.Dir, cacheDir)
	}
	if info.Files != 1 || info.SizeBytes != 100 {
		t.Errorf("缓存信息 = %+v，期望 1 个文件 100 字节", info)
	}

	// 清空缓存：目录保留、内容消失。
	if err := app.ClearDownloadCache(); err != nil {
		t.Fatalf("ClearDownloadCache 失败: %v", err)
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatalf("读取缓存目录失败: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("清空后缓存目录应当为空，实际还有 %d 个条目", len(entries))
	}
	if _, err := os.Stat(cacheDir); err != nil {
		t.Errorf("清空缓存不该删掉缓存目录本身: %v", err)
	}

	// 缓存目录不存在时读取信息不报错（全零）。
	if err := os.RemoveAll(cacheDir); err != nil {
		t.Fatalf("删除缓存目录失败: %v", err)
	}
	info, err = app.GetDownloadCacheInfo()
	if err != nil {
		t.Fatalf("缓存目录不存在时不该报错: %v", err)
	}
	if info.Files != 0 || info.SizeBytes != 0 {
		t.Errorf("缓存目录不存在时信息应当全零，实际 %+v", info)
	}
}
