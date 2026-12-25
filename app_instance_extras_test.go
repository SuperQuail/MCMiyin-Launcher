package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/instance"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// stubExtrasOpenFileDialog 替换打开文件对话框并记录收到的选项。
func stubExtrasOpenFileDialog(t *testing.T, selected string, captured *runtime.OpenDialogOptions) {
	t.Helper()
	prev := appExtrasOpenFileDialog
	appExtrasOpenFileDialog = func(_ context.Context, options runtime.OpenDialogOptions) (string, error) {
		if captured != nil {
			*captured = options
		}
		return selected, nil
	}
	t.Cleanup(func() { appExtrasOpenFileDialog = prev })
}

// stubExtrasSaveFileDialog 替换保存文件对话框并记录收到的选项。
func stubExtrasSaveFileDialog(t *testing.T, selected string, captured *runtime.SaveDialogOptions) {
	t.Helper()
	prev := appExtrasSaveFileDialog
	appExtrasSaveFileDialog = func(_ context.Context, options runtime.SaveDialogOptions) (string, error) {
		if captured != nil {
			*captured = options
		}
		return selected, nil
	}
	t.Cleanup(func() { appExtrasSaveFileDialog = prev })
}

// extrasWorldDir 建一个带存档的实例，返回实例 id 与存档目录。
func extrasWorldDir(t *testing.T, gameDir, id, world string) string {
	t.Helper()
	makeInstance(t, gameDir, id)
	saves := filepath.Join(gameDir, "versions", id, "saves")
	worldDir := filepath.Join(saves, world)
	if err := os.MkdirAll(filepath.Join(worldDir, "region"), 0o755); err != nil {
		t.Fatalf("创建存档目录失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(worldDir, "level.dat"), []byte("level"), 0o644); err != nil {
		t.Fatalf("写 level.dat 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(worldDir, "region", "r.0.0.mca"), []byte("region"), 0o644); err != nil {
		t.Fatalf("写区域文件失败：%v", err)
	}
	// 版本描述文件：game.Scan 靠它识别实例（顺带让 ListInstances 能看到这个实例）。
	versionJSON := filepath.Join(gameDir, "versions", id, id+".json")
	if err := os.WriteFile(versionJSON, []byte(`{"id":"`+id+`","type":"release"}`), 0o644); err != nil {
		t.Fatalf("写版本 JSON 失败：%v", err)
	}
	return saves
}

// extrasTestPNG 生成一张 width×height 的 PNG。
func extrasTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 0x10, G: 0x20, B: uint8(x % 256), A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码 PNG 失败：%v", err)
	}
	return buf.Bytes()
}

// extrasTestJPEG 生成一张 width×height 的 JPEG。
func extrasTestJPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 0x30, G: 0x50, B: 0x70, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("编码 JPEG 失败：%v", err)
	}
	return buf.Bytes()
}

// extrasTestZip 造一个 zip 文件。
func extrasTestZip(t *testing.T, path string, entries map[string][]byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败：%v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 zip 失败：%v", err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("写 zip 条目失败：%v", err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("写 zip 内容失败：%v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败：%v", err)
	}
	return path
}

// TestCopyWorldAndRenameWorldBindings 断言复制与重命名世界的绑定转发正确。
func TestCopyWorldAndRenameWorldBindings(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	saves := extrasWorldDir(t, gameDir, "1.20.1", "新的世界")

	name, err := app.CopyWorld("1.20.1", "新的世界", "副本")
	if err != nil {
		t.Fatalf("CopyWorld 失败：%v", err)
	}
	if name != "副本" {
		t.Fatalf("返回的世界名 = %q，期望 %q", name, "副本")
	}
	if _, err := os.Stat(filepath.Join(saves, "副本", "level.dat")); err != nil {
		t.Fatalf("副本应存在：%v", err)
	}

	renamed, err := app.RenameWorld("1.20.1", "副本", "改过名的世界")
	if err != nil {
		t.Fatalf("RenameWorld 失败：%v", err)
	}
	if renamed != "改过名的世界" {
		t.Fatalf("返回的世界名 = %q", renamed)
	}
	if _, err := os.Stat(filepath.Join(saves, "改过名的世界", "region", "r.0.0.mca")); err != nil {
		t.Fatalf("改名后的世界应保留内容：%v", err)
	}

	if _, err := app.CopyWorld("1.20.1", "不存在", "x"); err == nil {
		t.Fatalf("存档不存在应报错")
	}
	if _, err := app.RenameWorld("1.20.1", "新的世界", "../逃逸"); err == nil {
		t.Fatalf("非法世界名应报错")
	}
}

// TestExportWorldBindingWritesZip 断言导出对话框与 zip 写入正确。
func TestExportWorldBindingWritesZip(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	extrasWorldDir(t, gameDir, "1.20.1", "新的世界")
	app.ctx = context.Background()

	target := filepath.Join(t.TempDir(), "导出.zip")
	var options runtime.SaveDialogOptions
	stubExtrasSaveFileDialog(t, target, &options)

	got, err := app.ExportWorld("1.20.1", "新的世界")
	if err != nil {
		t.Fatalf("ExportWorld 失败：%v", err)
	}
	if got != target {
		t.Fatalf("返回路径 = %q，期望 %q", got, target)
	}
	if options.DefaultFilename != "新的世界.zip" {
		t.Errorf("默认文件名 = %q，期望 %q", options.DefaultFilename, "新的世界.zip")
	}
	if len(options.Filters) == 0 || options.Filters[0].Pattern != "*.zip" {
		t.Errorf("过滤器应只允许 zip：%+v", options.Filters)
	}

	zr, err := zip.OpenReader(target)
	if err != nil {
		t.Fatalf("打开导出 zip 失败：%v", err)
	}
	defer zr.Close()
	names := map[string]bool{}
	for _, entry := range zr.File {
		names[entry.Name] = true
	}
	if !names["新的世界/level.dat"] || !names["新的世界/region/r.0.0.mca"] {
		t.Errorf("导出 zip 条目不对：%v", names)
	}
}

// TestExportWorldBindingCancelAndGuards 断言取消返回空串、窗口未就绪与非法参数报错。
func TestExportWorldBindingCancelAndGuards(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	extrasWorldDir(t, gameDir, "1.20.1", "新的世界")

	if _, err := app.ExportWorld("1.20.1", "新的世界"); err == nil {
		t.Fatalf("窗口未就绪应报错")
	}

	app.ctx = context.Background()
	stubExtrasSaveFileDialog(t, "", nil)
	got, err := app.ExportWorld("1.20.1", "新的世界")
	if err != nil {
		t.Fatalf("取消导出不该报错：%v", err)
	}
	if got != "" {
		t.Fatalf("取消时返回 %q，期望空串", got)
	}

	if _, err := app.ExportWorld("1.20.1", "  "); err == nil {
		t.Fatalf("未指定存档应报错")
	}
	if _, err := app.ExportWorld("不存在的实例", "新的世界"); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}

// TestImportWorldBindingImportsZip 断言选中的 zip 被导入，重名时自动加序号。
func TestImportWorldBindingImportsZip(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	saves := extrasWorldDir(t, gameDir, "1.20.1", "新的世界")
	app.ctx = context.Background()

	zipPath := extrasTestZip(t, filepath.Join(t.TempDir(), "外来世界.zip"), map[string][]byte{
		"外来世界/level.dat":        []byte("level"),
		"外来世界/region/r.0.0.mca": []byte("region"),
	})
	var options runtime.OpenDialogOptions
	stubExtrasOpenFileDialog(t, zipPath, &options)

	name, err := app.ImportWorld("1.20.1")
	if err != nil {
		t.Fatalf("ImportWorld 失败：%v", err)
	}
	if name != "外来世界" {
		t.Fatalf("导入后的世界名 = %q，期望 %q", name, "外来世界")
	}
	if _, err := os.Stat(filepath.Join(saves, "外来世界", "level.dat")); err != nil {
		t.Fatalf("导入的文件应存在：%v", err)
	}
	if len(options.Filters) == 0 || options.Filters[0].Pattern != "*.zip" {
		t.Errorf("过滤器应只允许 zip：%+v", options.Filters)
	}

	// 再导入一次同名世界，应自动加序号且不覆盖已有世界。
	again, err := app.ImportWorld("1.20.1")
	if err != nil {
		t.Fatalf("第二次 ImportWorld 失败：%v", err)
	}
	if again != "外来世界-2" {
		t.Fatalf("第二次导入后的世界名 = %q，期望 %q", again, "外来世界-2")
	}
}

// TestImportWorldBindingCancelAndGuards 断言取消返回空串、窗口未就绪与实例不存在报错。
func TestImportWorldBindingCancelAndGuards(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	extrasWorldDir(t, gameDir, "1.20.1", "新的世界")

	if _, err := app.ImportWorld("1.20.1"); err == nil {
		t.Fatalf("窗口未就绪应报错")
	}

	app.ctx = context.Background()
	stubExtrasOpenFileDialog(t, "", nil)
	got, err := app.ImportWorld("1.20.1")
	if err != nil {
		t.Fatalf("取消导入不该报错：%v", err)
	}
	if got != "" {
		t.Fatalf("取消时返回 %q，期望空串", got)
	}

	if _, err := app.ImportWorld("不存在的实例"); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}

// TestInstanceServersBindings 断言服务器列表绑定的读写与字段 JSON 形态。
func TestInstanceServersBindings(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	extrasWorldDir(t, gameDir, "1.20.1", "新的世界")

	// 没有 servers.dat 时返回空列表而不是错误。
	empty, err := app.ListInstanceServers("1.20.1")
	if err != nil {
		t.Fatalf("ListInstanceServers 失败：%v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("应是空列表：%v", empty)
	}

	want := []InstanceServer{
		{Name: "主服务器", Address: "mc.example.com:25565", Icon: "abc=", AcceptTextures: true},
		{Name: "副服务器", Address: "play.example.com", AcceptTextures: false},
	}
	if err := app.SaveInstanceServers("1.20.1", want); err != nil {
		t.Fatalf("SaveInstanceServers 失败：%v", err)
	}
	got, err := app.ListInstanceServers("1.20.1")
	if err != nil {
		t.Fatalf("ListInstanceServers 失败：%v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("服务器数量 = %d，期望 %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条 = %+v，期望 %+v", i, got[i], want[i])
		}
	}

	// JSON 字段名必须与前端契约一致。
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	text := string(data)
	for _, field := range []string{`"name"`, `"address"`, `"icon"`, `"accept_textures"`} {
		if !strings.Contains(text, field) {
			t.Errorf("JSON 里缺少字段 %s：%s", field, text)
		}
	}
	// 第二台没有图标，icon 字段应省略。
	var decoded []map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("反序列化失败：%v", err)
	}
	if _, ok := decoded[1]["icon"]; ok {
		t.Errorf("空图标应省略：%v", decoded[1])
	}

	// 非法地址被拒绝。
	if err := app.SaveInstanceServers("1.20.1", []InstanceServer{{Name: "x", Address: " "}}); err == nil {
		t.Fatalf("空地址应报错")
	}
	// 空列表是合法的。
	if err := app.SaveInstanceServers("1.20.1", []InstanceServer{}); err != nil {
		t.Fatalf("保存空列表失败：%v", err)
	}
	if again, err := app.ListInstanceServers("1.20.1"); err != nil || len(again) != 0 {
		t.Fatalf("空列表回读 = (%v, %v)", again, err)
	}
	// 实例不存在报错。
	if _, err := app.ListInstanceServers("不存在的实例"); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}

// TestGetScreenshotThumbnailBinding 断言缩略图绑定返回可解码的 data URI。
func TestGetScreenshotThumbnailBinding(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	extrasWorldDir(t, gameDir, "1.20.1", "新的世界")
	dir := filepath.Join(gameDir, "versions", "1.20.1", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建截图目录失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.png"), extrasTestPNG(t, 900, 450), 0o644); err != nil {
		t.Fatalf("写截图失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shot.jpg"), extrasTestJPEG(t, 400, 800), 0o644); err != nil {
		t.Fatalf("写截图失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.png"), []byte("not an image"), 0o644); err != nil {
		t.Fatalf("写坏截图失败：%v", err)
	}

	uri, err := app.GetScreenshotThumbnail("1.20.1", "big.png")
	if err != nil {
		t.Fatalf("GetScreenshotThumbnail 失败：%v", err)
	}
	prefix, encoded, ok := strings.Cut(uri, ",")
	if !ok || prefix != "data:image/jpeg;base64" {
		t.Fatalf("data URI 前缀不对：%q", uri[:minInt(len(uri), 32)])
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("base64 解码失败：%v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("解码缩略图失败：%v", err)
	}
	if bounds := img.Bounds(); bounds.Dx() != 320 || bounds.Dy() != 160 {
		t.Errorf("缩略图尺寸 = %d×%d，期望 320×160", bounds.Dx(), bounds.Dy())
	}

	// JPEG 截图同样支持（竖图按最长边缩放）。
	jpegURI, err := app.GetScreenshotThumbnail("1.20.1", "shot.jpg")
	if err != nil {
		t.Fatalf("JPEG 缩略图失败：%v", err)
	}
	if _, encoded, _ := strings.Cut(jpegURI, ","); encoded == "" {
		t.Errorf("JPEG 缩略图应是 data URI：%q", jpegURI)
	}

	cases := []struct {
		name string
		file string
	}{
		{"路径穿越", "../level.dat"},
		{"反斜杠", `a\b.png`},
		{"不存在", "nothing.png"},
		{"坏图片", "broken.png"},
		{"空名", "  "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := app.GetScreenshotThumbnail("1.20.1", tc.file); err == nil {
				t.Fatalf("GetScreenshotThumbnail(%q) 应该报错", tc.file)
			}
		})
	}
	if _, err := app.GetScreenshotThumbnail("不存在的实例", "big.png"); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}

// minInt 返回两个整数里较小的一个。
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestPickInstanceIconFileBinding 断言图标选择对话框使用 PNG 过滤器并能取消。
func TestPickInstanceIconFileBinding(t *testing.T) {
	app, _, _ := newTestApp(t)

	if _, err := app.PickInstanceIconFile(); err == nil {
		t.Fatalf("窗口未就绪应报错")
	}

	app.ctx = context.Background()
	var options runtime.OpenDialogOptions
	stubExtrasOpenFileDialog(t, "  /tmp/icon.png  ", &options)
	got, err := app.PickInstanceIconFile()
	if err != nil {
		t.Fatalf("PickInstanceIconFile 失败：%v", err)
	}
	if got != "/tmp/icon.png" {
		t.Errorf("返回路径 = %q", got)
	}
	if len(options.Filters) == 0 || options.Filters[0].Pattern != "*.png" {
		t.Errorf("过滤器应只允许 png：%+v", options.Filters)
	}

	stubExtrasOpenFileDialog(t, "", nil)
	if got, err := app.PickInstanceIconFile(); err != nil || got != "" {
		t.Fatalf("取消时 = (%q, %v)", got, err)
	}
}

// TestInstanceIconBindings 断言图标的设置、读取与清除。
func TestInstanceIconBindings(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	extrasWorldDir(t, gameDir, "1.20.1", "新的世界")

	// 没有自定义图标时返回空串。
	if uri, err := app.GetInstanceIcon("1.20.1"); err != nil || uri != "" {
		t.Fatalf("没有图标时 = (%q, %v)", uri, err)
	}

	iconData := extrasTestPNG(t, 64, 64)
	source := filepath.Join(t.TempDir(), "icon.png")
	if err := os.WriteFile(source, iconData, 0o644); err != nil {
		t.Fatalf("写图标源文件失败：%v", err)
	}
	if err := app.SetInstanceIcon("1.20.1", source); err != nil {
		t.Fatalf("SetInstanceIcon 失败：%v", err)
	}
	// 实例目录下应出现 icon.png（internal/game 会据此填 Instance.Icon）。
	if _, err := os.Stat(filepath.Join(gameDir, "versions", "1.20.1", "icon.png")); err != nil {
		t.Fatalf("icon.png 应存在：%v", err)
	}

	uri, err := app.GetInstanceIcon("1.20.1")
	if err != nil {
		t.Fatalf("GetInstanceIcon 失败：%v", err)
	}
	if !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Fatalf("图标应是 png data URI：%q", uri[:minInt(len(uri), 32)])
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, "data:image/png;base64,"))
	if err != nil {
		t.Fatalf("base64 解码失败：%v", err)
	}
	if !bytes.Equal(decoded, iconData) {
		t.Errorf("返回的图标数据与源文件不一致")
	}

	// 非 PNG 被拒绝。
	jpegPath := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(jpegPath, extrasTestJPEG(t, 32, 32), 0o644); err != nil {
		t.Fatalf("写 JPEG 失败：%v", err)
	}
	if err := app.SetInstanceIcon("1.20.1", jpegPath); err == nil {
		t.Fatalf("JPEG 图标应被拒绝")
	}

	if err := app.ClearInstanceIcon("1.20.1"); err != nil {
		t.Fatalf("ClearInstanceIcon 失败：%v", err)
	}
	if _, err := os.Stat(filepath.Join(gameDir, "versions", "1.20.1", "icon.png")); !os.IsNotExist(err) {
		t.Fatalf("icon.png 应被删除：%v", err)
	}
	if uri, err := app.GetInstanceIcon("1.20.1"); err != nil || uri != "" {
		t.Fatalf("清除后 = (%q, %v)", uri, err)
	}

	// 实例不存在时三个绑定都报错。
	if err := app.SetInstanceIcon("不存在的实例", source); err == nil {
		t.Errorf("SetInstanceIcon 应报错")
	}
	if err := app.ClearInstanceIcon("不存在的实例"); err == nil {
		t.Errorf("ClearInstanceIcon 应报错")
	}
	if _, err := app.GetInstanceIcon("不存在的实例"); err == nil {
		t.Errorf("GetInstanceIcon 应报错")
	}
}

// TestInstanceIconValueMatchesGameDetection 断言设置图标后 game 扫描能看到 Icon 标记。
func TestInstanceIconValueMatchesGameDetection(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	extrasWorldDir(t, gameDir, "1.20.1", "新的世界")
	source := filepath.Join(t.TempDir(), "icon.png")
	if err := os.WriteFile(source, extrasTestPNG(t, 32, 32), 0o644); err != nil {
		t.Fatalf("写图标失败：%v", err)
	}
	if err := app.SetInstanceIcon("1.20.1", source); err != nil {
		t.Fatalf("SetInstanceIcon 失败：%v", err)
	}

	instances, err := app.ListInstances()
	if err != nil {
		t.Fatalf("ListInstances 失败：%v", err)
	}
	found := false
	for _, inst := range instances {
		if inst.ID != "1.20.1" {
			continue
		}
		found = true
		if inst.Icon != "icon.png" {
			t.Errorf("Instance.Icon = %q，期望 icon.png", inst.Icon)
		}
	}
	if !found {
		t.Fatalf("实例列表里没有 1.20.1：%+v", instances)
	}
}

// TestInstanceServerTypeFields 断言 InstanceServer 的字段与 JSON 标签固定。
func TestInstanceServerTypeFields(t *testing.T) {
	// 用类型断言检查字段集合，避免前端契约被意外改掉。
	var server instance.InstanceServer = InstanceServer{
		Name:           "n",
		Address:        "a",
		Icon:           "i",
		AcceptTextures: true,
	}
	data, err := json.Marshal(server)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	want := `{"name":"n","address":"a","icon":"i","accept_textures":true}`
	if string(data) != want {
		t.Errorf("JSON = %s，期望 %s", data, want)
	}
}
