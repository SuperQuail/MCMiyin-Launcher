package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// stubOpenFileDialog 替换文件选择对话框并记录收到的选项。
func stubOpenFileDialog(t *testing.T, selected string, captured *runtime.OpenDialogOptions) {
	t.Helper()
	prev := appSupportOpenFileDialog
	appSupportOpenFileDialog = func(_ context.Context, options runtime.OpenDialogOptions) (string, error) {
		if captured != nil {
			*captured = options
		}
		return selected, nil
	}
	t.Cleanup(func() { appSupportOpenFileDialog = prev })
}

// stubSaveFileDialog 替换保存文件对话框并记录收到的选项。
func stubSaveFileDialog(t *testing.T, selected string, captured *runtime.SaveDialogOptions) {
	t.Helper()
	prev := appSupportSaveFileDialog
	appSupportSaveFileDialog = func(_ context.Context, options runtime.SaveDialogOptions) (string, error) {
		if captured != nil {
			*captured = options
		}
		return selected, nil
	}
	t.Cleanup(func() { appSupportSaveFileDialog = prev })
}

// stubOpenPath 替换打开目录的调用，返回一个记录打开路径的钩子。
func stubOpenPath(t *testing.T) *[]string {
	t.Helper()
	prev := appSupportOpenPath
	opened := &[]string{}
	appSupportOpenPath = func(path string) error {
		*opened = append(*opened, path)
		return nil
	}
	t.Cleanup(func() { appSupportOpenPath = prev })
	return opened
}

// TestPickSkinFileReturnsSelectedPath 断言选择皮肤文件时使用 PNG 过滤器并返回选中路径。
func TestPickSkinFileReturnsSelectedPath(t *testing.T) {
	app, _, _ := newTestApp(t)
	app.ctx = context.Background()

	var captured runtime.OpenDialogOptions
	stubOpenFileDialog(t, "/tmp/skin.png", &captured)

	got, err := app.PickSkinFile()
	if err != nil {
		t.Fatalf("PickSkinFile 失败: %v", err)
	}
	if got != "/tmp/skin.png" {
		t.Errorf("PickSkinFile = %q，期望选中路径", got)
	}
	if len(captured.Filters) == 0 || captured.Filters[0].Pattern != "*.png" {
		t.Errorf("过滤器应只接受 PNG: %+v", captured.Filters)
	}
	if !strings.Contains(captured.Filters[0].DisplayName, "png") {
		t.Errorf("过滤器显示名应包含 png: %q", captured.Filters[0].DisplayName)
	}

	// 用户取消：返回空串与 nil 错误。
	stubOpenFileDialog(t, "", nil)
	got, err = app.PickSkinFile()
	if err != nil || got != "" {
		t.Errorf("取消选择应返回空串（得到 %q, %v）", got, err)
	}
}

// TestPickSkinFileRequiresWindow 断言窗口尚未就绪时报错。
func TestPickSkinFileRequiresWindow(t *testing.T) {
	app, _, _ := newTestApp(t)
	if _, err := app.PickSkinFile(); err == nil || !strings.Contains(err.Error(), "窗口尚未就绪") {
		t.Errorf("窗口未就绪应报错，实际: %v", err)
	}
}

// TestOpenDataDirAndLogsDir 断言打开数据目录与日志目录时路径正确且目录被创建。
func TestOpenDataDirAndLogsDir(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	opened := stubOpenPath(t)

	if err := app.OpenDataDir(); err != nil {
		t.Fatalf("OpenDataDir 失败: %v", err)
	}
	if err := app.OpenLogsDir(); err != nil {
		t.Fatalf("OpenLogsDir 失败: %v", err)
	}
	wantLogs := filepath.Join(dataDir, "logs")
	if len(*opened) != 2 || (*opened)[0] != dataDir || (*opened)[1] != wantLogs {
		t.Fatalf("打开的路径 = %v，期望 [%s %s]", *opened, dataDir, wantLogs)
	}
	if info, err := os.Stat(wantLogs); err != nil || !info.IsDir() {
		t.Errorf("日志目录应被创建: %v", err)
	}

	// 数据目录未知时两个绑定都报错。
	app.dataDir = ""
	if err := app.OpenDataDir(); err == nil || !strings.Contains(err.Error(), "数据目录尚未就绪") {
		t.Errorf("OpenDataDir 应报数据目录未就绪，实际: %v", err)
	}
	if err := app.OpenLogsDir(); err == nil || !strings.Contains(err.Error(), "数据目录尚未就绪") {
		t.Errorf("OpenLogsDir 应报数据目录未就绪，实际: %v", err)
	}
}

// writeLauncherLog 在 <dataDir>/logs 下写入一个日志文件。
func writeLauncherLog(t *testing.T, dataDir, name, content string) string {
	t.Helper()
	dir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建日志目录失败: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写日志文件失败: %v", err)
	}
	return path
}

// TestExportLauncherLogCopiesLogFile 断言导出启动器日志把日志文件内容复制到目标路径。
func TestExportLauncherLogCopiesLogFile(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	app.ctx = context.Background()
	writeLauncherLog(t, dataDir, launcherLogFileName, "启动器日志内容\n")

	target := filepath.Join(t.TempDir(), "exported.log")
	var captured runtime.SaveDialogOptions
	stubSaveFileDialog(t, target, &captured)

	got, err := app.ExportLauncherLog()
	if err != nil {
		t.Fatalf("ExportLauncherLog 失败: %v", err)
	}
	if got != target {
		t.Errorf("返回路径 = %q，期望 %q", got, target)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "启动器日志内容\n" {
		t.Errorf("导出的日志内容 = %q（%v）", data, err)
	}
	if !strings.HasSuffix(captured.DefaultFilename, ".log") {
		t.Errorf("默认文件名应以 .log 结尾: %q", captured.DefaultFilename)
	}
	if len(captured.Filters) == 0 || !strings.Contains(captured.Filters[0].Pattern, "*.log") {
		t.Errorf("保存过滤器应包含 *.log: %+v", captured.Filters)
	}
}

// TestExportLauncherLogFallsBackToNewestLog 断言没有 launcher.log 时取最新的 *.log。
func TestExportLauncherLogFallsBackToNewestLog(t *testing.T) {
	app, _, _ := newAppWithLogs(t)

	target := filepath.Join(t.TempDir(), "exported.log")
	stubSaveFileDialog(t, target, nil)

	got, err := app.ExportLauncherLog()
	if err != nil || got != target {
		t.Fatalf("ExportLauncherLog = %q（%v），期望 %q", got, err, target)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "newer" {
		t.Errorf("应导出最新的日志，得到 %q（%v）", data, err)
	}
}

// newAppWithLogs 构造一个日志目录里有两个 *.log（没有 launcher.log）的 App。
func newAppWithLogs(t *testing.T) (*App, string, string) {
	t.Helper()
	app, dataDir, gameDir := newTestApp(t)
	app.ctx = context.Background()

	older := writeLauncherLog(t, dataDir, "older.log", "older")
	newer := writeLauncherLog(t, dataDir, "newer.log", "newer")
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, oldTime, oldTime); err != nil {
		t.Fatalf("设置旧日志时间失败: %v", err)
	}
	if err := os.Chtimes(newer, time.Now(), time.Now()); err != nil {
		t.Fatalf("设置新日志时间失败: %v", err)
	}
	return app, dataDir, gameDir
}

// TestExportLauncherLogMissingFile 断言没有日志文件时给出明确错误且不弹保存对话框。
func TestExportLauncherLogMissingFile(t *testing.T) {
	app, _, _ := newTestApp(t)
	app.ctx = context.Background()

	called := false
	prev := appSupportSaveFileDialog
	appSupportSaveFileDialog = func(_ context.Context, _ runtime.SaveDialogOptions) (string, error) {
		called = true
		return "", nil
	}
	t.Cleanup(func() { appSupportSaveFileDialog = prev })

	if _, err := app.ExportLauncherLog(); err == nil || !strings.Contains(err.Error(), "还没有启动器日志文件") {
		t.Errorf("没有日志文件应报错，实际: %v", err)
	}
	if called {
		t.Error("没有日志文件时不应弹保存对话框")
	}
}

// TestExportLauncherLogCanceled 断言用户取消保存对话框时返回空串且不写文件。
func TestExportLauncherLogCanceled(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	app.ctx = context.Background()
	writeLauncherLog(t, dataDir, launcherLogFileName, "内容")
	stubSaveFileDialog(t, "", nil)

	got, err := app.ExportLauncherLog()
	if err != nil || got != "" {
		t.Errorf("取消导出应返回空串，实际 %q（%v）", got, err)
	}
}

// TestExportTextFileWritesContent 断言导出文本把内容写入用户选定的文件。
func TestExportTextFileWritesContent(t *testing.T) {
	app, _, _ := newTestApp(t)
	app.ctx = context.Background()

	target := filepath.Join(t.TempDir(), "笔记.txt")
	var captured runtime.SaveDialogOptions
	stubSaveFileDialog(t, target, &captured)

	got, err := app.ExportTextFile("第一行\n第二行\n", "我的笔记.txt")
	if err != nil {
		t.Fatalf("ExportTextFile 失败: %v", err)
	}
	if got != target {
		t.Errorf("返回路径 = %q，期望 %q", got, target)
	}
	if captured.DefaultFilename != "我的笔记.txt" {
		t.Errorf("默认文件名 = %q，期望「我的笔记.txt」", captured.DefaultFilename)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "第一行\n第二行\n" {
		t.Errorf("写入内容 = %q（%v）", data, err)
	}

	// 建议文件名为空时退回 log.txt。
	stubSaveFileDialog(t, "", &captured)
	if got, err := app.ExportTextFile("x", ""); err != nil || got != "" {
		t.Errorf("取消应返回空串，实际 %q（%v）", got, err)
	}
	if captured.DefaultFilename != "log.txt" {
		t.Errorf("空建议文件名时默认文件名 = %q，期望 log.txt", captured.DefaultFilename)
	}

	// 窗口未就绪报错。
	app.ctx = nil
	if _, err := app.ExportTextFile("x", "a.txt"); err == nil || !strings.Contains(err.Error(), "窗口尚未就绪") {
		t.Errorf("窗口未就绪应报错，实际: %v", err)
	}
}

// TestRefreshAccountErrors 断言账号刷新对空 id、找不到账号与离线账号给出明确错误。
func TestRefreshAccountErrors(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	offline := auth.Account{ID: auth.OfflineUUID("Steve"), Type: auth.TypeOffline, Name: "Steve", UUID: auth.OfflineUUID("Steve")}
	writeAccountsFile(t, dataDir, []auth.Account{offline})

	if _, err := app.RefreshAccount("  "); err == nil || !strings.Contains(err.Error(), "未指定账号") {
		t.Errorf("空账号 id 应报错，实际: %v", err)
	}
	if _, err := app.RefreshAccount("missing"); err == nil || !strings.Contains(err.Error(), "未找到账号") {
		t.Errorf("找不到账号应报错，实际: %v", err)
	}
	if _, err := app.RefreshAccount(offline.ID); err == nil || !strings.Contains(err.Error(), "离线账号无需刷新") {
		t.Errorf("离线账号应报无需刷新，实际: %v", err)
	}
}

// TestRefreshAccountMicrosoft 断言微软账号无条件用 refresh_token 换新令牌并保存。
func TestRefreshAccountMicrosoft(t *testing.T) {
	app, _, _ := microsoftTestApp(t)
	id := "ms-account-1"
	account := auth.Account{
		ID:           id,
		Type:         auth.TypeMicrosoft,
		Name:         "旧名字",
		UUID:         "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		Selected:     true,
		AccessToken:  "old-token",
		RefreshToken: "old-refresh",
		ExpiresAt:    1,
	}
	writeAccountsFile(t, app.dataDir, []auth.Account{account})

	got, err := app.RefreshAccount(id)
	if err != nil {
		t.Fatalf("RefreshAccount 失败: %v", err)
	}
	if got.ID != id {
		t.Errorf("账号 id 应保持不变: %q", got.ID)
	}
	if got.AccessToken != "mc-token" {
		t.Errorf("AccessToken = %q，期望 mc-token", got.AccessToken)
	}
	if got.RefreshToken != "ms-refresh" {
		t.Errorf("RefreshToken = %q，期望 ms-refresh", got.RefreshToken)
	}
	if got.Name != "Alex" {
		t.Errorf("Name = %q，期望 Alex", got.Name)
	}
	if got.UUID != "069a79f444e94726a5befca90e38aaf5" {
		t.Errorf("UUID = %q，期望刷新后的档案 id", got.UUID)
	}
	if got.ExpiresAt <= time.Now().UnixMilli() {
		t.Errorf("ExpiresAt = %d，期望在未来", got.ExpiresAt)
	}
	if !got.Selected {
		t.Error("刷新不应改变选中状态")
	}

	accounts, err := auth.List(app.dataDir)
	if err != nil || len(accounts) != 1 {
		t.Fatalf("账号文件应只有 1 个账号: %+v（%v）", accounts, err)
	}
	if accounts[0].AccessToken != "mc-token" || accounts[0].RefreshToken != "ms-refresh" {
		t.Errorf("刷新结果未写回账号文件: %+v", accounts[0])
	}
}

// TestRefreshAccountMicrosoftExpired 断言没有 refresh_token 时返回可操作的过期提示。
func TestRefreshAccountMicrosoftExpired(t *testing.T) {
	app, _, _ := microsoftTestApp(t)
	id := "ms-account-2"
	writeAccountsFile(t, app.dataDir, []auth.Account{{
		ID:          id,
		Type:        auth.TypeMicrosoft,
		Name:        "Alex",
		UUID:        "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		AccessToken: "old-token",
	}})

	if _, err := app.RefreshAccount(id); err == nil || !strings.Contains(err.Error(), "微软账号登录已过期，请重新登录") {
		t.Errorf("缺少 refresh_token 应报登录过期，实际: %v", err)
	}
}

// authlibRefreshAccount 写入一个外置账号，供刷新相关测试共用。
func authlibRefreshAccount(t *testing.T, dataDir, serverURL string) auth.Account {
	t.Helper()
	account := auth.Account{
		ID:             "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		Type:           auth.TypeAuthlib,
		Name:           "Alex",
		UUID:           "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		Selected:       true,
		AccessToken:    "ygg-token",
		AuthServer:     serverURL + "/",
		ClientToken:    "client-token",
		LoginName:      "user@example.test",
		UserProperties: map[string]string{"preferredLanguage": "zh_CN"},
	}
	writeAccountsFile(t, dataDir, []auth.Account{account})
	return account
}

// TestRefreshAccountAuthlibValidToken 断言外置账号令牌有效时保持原样且不触发刷新。
func TestRefreshAccountAuthlibValidToken(t *testing.T) {
	app, stub, dataDir := authlibTestApp(t)
	stub.tokenValid = true
	account := authlibRefreshAccount(t, dataDir, stub.server.URL)

	got, err := app.RefreshAccount(account.ID)
	if err != nil {
		t.Fatalf("RefreshAccount 失败: %v", err)
	}
	if got.AccessToken != "ygg-token" || got.LoginName != "user@example.test" {
		t.Errorf("有效令牌不应改变账号: %+v", got)
	}
	if calls := stub.refreshCalls.Load(); calls != 0 {
		t.Errorf("有效令牌不应调用 refresh，实际 %d 次", calls)
	}
}

// TestRefreshAccountAuthlibRefreshesInvalidToken 断言外置账号令牌失效时刷新并保存。
func TestRefreshAccountAuthlibRefreshesInvalidToken(t *testing.T) {
	app, stub, dataDir := authlibTestApp(t)
	stub.tokenValid = false
	account := authlibRefreshAccount(t, dataDir, stub.server.URL)

	got, err := app.RefreshAccount(account.ID)
	if err != nil {
		t.Fatalf("RefreshAccount 失败: %v", err)
	}
	if calls := stub.refreshCalls.Load(); calls != 1 {
		t.Errorf("应调用 1 次 refresh，实际 %d 次", calls)
	}
	if got.AccessToken != "new-token" {
		t.Errorf("AccessToken = %q，期望 new-token", got.AccessToken)
	}
	if got.ClientToken != "client-token" {
		t.Errorf("ClientToken = %q，期望保留 client-token", got.ClientToken)
	}
	if got.LoginName != "user@example.test" {
		t.Errorf("刷新应保留登录名: %q", got.LoginName)
	}
	if got.UserProperties["preferredLanguage"] != "zh_CN" {
		t.Errorf("用户属性不符: %+v", got.UserProperties)
	}
	if got.AuthServer != stub.server.URL+"/" || got.Type != auth.TypeAuthlib {
		t.Errorf("服务器或类型不符: %+v", got)
	}

	accounts, err := auth.List(dataDir)
	if err != nil || len(accounts) != 1 || accounts[0].AccessToken != "new-token" {
		t.Fatalf("刷新结果未写回账号文件: %+v（%v）", accounts, err)
	}
	if !accounts[0].Selected {
		t.Error("刷新不应改变选中状态")
	}
}

// TestRefreshAccountAuthlibValidateError 断言校验请求本身失败时返回错误而不是静默刷新。
func TestRefreshAccountAuthlibValidateError(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	account := authlibRefreshAccount(t, dataDir, deadURL)
	if _, err := app.RefreshAccount(account.ID); err == nil ||
		!strings.Contains(err.Error(), "校验外置账号登录状态失败") {
		t.Errorf("校验网络失败应返回错误，实际: %v", err)
	}
}

// writeVersionJSON 在 versions/<id>/<id>.json 写入版本描述文件。
func writeVersionJSON(t *testing.T, gameDir, id, body string) {
	t.Helper()
	dir := filepath.Join(gameDir, "versions", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建版本目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(body), 0o644); err != nil {
		t.Fatalf("写版本 JSON 失败: %v", err)
	}
}

// TestListInstancesCarriesLoaderVersionAndModpack 断言实例列表与详情返回的 JSON
// 带上主加载器版本号、OptiFine 版本与整合包标记。
func TestListInstancesCarriesLoaderVersionAndModpack(t *testing.T) {
	root := t.TempDir()
	app := newInstanceTestApp(t, root)
	gameDir := filepath.Join(root, ".minecraft")

	writeVersionJSON(t, gameDir, "1.12.2", `{"id":"1.12.2","type":"release"}`)
	writeVersionJSON(t, gameDir, "组合实例", `{
		"id": "组合实例",
		"inheritsFrom": "1.12.2",
		"libraries": [
			{"name": "net.minecraftforge:forge:1.12.2-14.23.5.2860"},
			{"name": "optifine:OptiFine:1.12.2_HD_U_G5"}
		]
	}`)
	markerDir := filepath.Join(gameDir, "versions", "组合实例")
	if err := os.WriteFile(filepath.Join(markerDir, game.ModpackMarkerFile), []byte(`{"name":"整合包"}`), 0o644); err != nil {
		t.Fatalf("写入整合包标记失败: %v", err)
	}

	instances, err := app.ListInstances()
	if err != nil {
		t.Fatalf("ListInstances 失败: %v", err)
	}
	var combo *game.Instance
	for i := range instances {
		if instances[i].ID == "组合实例" {
			combo = &instances[i]
		}
	}
	if combo == nil {
		t.Fatalf("列表里找不到组合实例: %+v", instances)
	}
	if combo.Loader != "forge" || combo.LoaderVersion != "14.23.5.2860" {
		t.Errorf("加载器或版本不符: %+v", combo)
	}
	if combo.OptiFine != "HD_U_G5" {
		t.Errorf("OptiFine = %q，期望 HD_U_G5", combo.OptiFine)
	}
	if !combo.Modpack {
		t.Errorf("整合包标记应让 Modpack 为 true: %+v", combo)
	}

	// 序列化结果里的字段名与前端契约一致。
	data, err := json.Marshal(combo)
	if err != nil {
		t.Fatalf("序列化实例失败: %v", err)
	}
	text := string(data)
	for _, want := range []string{`"loader_version":"14.23.5.2860"`, `"optifine":"HD_U_G5"`, `"modpack":true`} {
		if !strings.Contains(text, want) {
			t.Errorf("JSON 里缺少 %s: %s", want, text)
		}
	}

	detail, err := app.GetInstanceDetail("组合实例")
	if err != nil {
		t.Fatalf("GetInstanceDetail 失败: %v", err)
	}
	if detail.Instance.LoaderVersion != "14.23.5.2860" || detail.Instance.OptiFine != "HD_U_G5" ||
		!detail.Instance.Modpack {
		t.Errorf("详情里的实例元信息不符: %+v", detail.Instance)
	}
}
