package update

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zipEntry 是造测试用 zip 的一条内容。
type zipEntry struct {
	name    string
	payload []byte
}

// buildTestZip 在内存里打一个 zip 出来。
func buildTestZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	buffer := &bytes.Buffer{}
	writer := zip.NewWriter(buffer)
	for _, entry := range entries {
		file, err := writer.Create(entry.name)
		if err != nil {
			t.Fatalf("建 zip 条目 %s: %v", entry.name, err)
		}
		if _, err := file.Write(entry.payload); err != nil {
			t.Fatalf("写 zip 条目 %s: %v", entry.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("收尾 zip: %v", err)
	}
	return buffer.Bytes()
}

// writeTestZip 把一个 zip 写到磁盘上。
func writeTestZip(t *testing.T, path string, entries []zipEntry) {
	t.Helper()
	if err := os.WriteFile(path, buildTestZip(t, entries), 0o644); err != nil {
		t.Fatalf("写 zip: %v", err)
	}
}

// TestUpdatesDir 确认暂存目录就在数据根的 temp/updates 下。
func TestUpdatesDir(t *testing.T) {
	want := filepath.Join("D:\\data", "temp", "updates")
	if got := UpdatesDir("D:\\data"); got != want {
		t.Errorf("UpdatesDir = %q，期望 %q", got, want)
	}
}

// 对应 apply.rs 的 payload_search_stays_on_the_top_level。
func TestFindPayloadStaysOnTheTopLevel(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, launcherExeName), []byte("MZ"), 0o644); err != nil {
		t.Fatalf("写 exe: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "data", "campaigns"), 0o755); err != nil {
		t.Fatalf("建目录: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "campaigns", "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写文件: %v", err)
	}

	executable, extras, err := findPayload(dir)
	if err != nil {
		t.Fatalf("只有 exe 也能更新：%v", err)
	}
	if filepath.Base(executable) != launcherExeName {
		t.Errorf("可执行文件 = %q", executable)
	}
	if len(extras) != 0 {
		t.Errorf("data/ 里的东西不该被当成要替换的负载：%v", extras)
	}

	if err := os.WriteFile(filepath.Join(dir, "使用说明.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("写文件: %v", err)
	}
	if _, extras, err = findPayload(dir); err != nil {
		t.Fatalf("兼容带说明的旧包：%v", err)
	}
	if len(extras) != 1 || filepath.Base(extras[0]) != "使用说明.txt" {
		t.Errorf("附带文件 = %v", extras)
	}

	if err := os.WriteFile(filepath.Join(dir, "metadata.md"), []byte("metadata"), 0o644); err != nil {
		t.Fatalf("写文件: %v", err)
	}
	if _, extras, err = findPayload(dir); err != nil {
		t.Fatalf("兼容新版附带的元数据约定：%v", err)
	}
	found := false
	for _, extra := range extras {
		if filepath.Base(extra) == "metadata.md" {
			found = true
		}
	}
	if !found {
		t.Errorf("metadata.md 应当进 extras：%v", extras)
	}
}

// 对应 apply.rs 的 missing_exe_is_rejected。
func TestFindPayloadRejectsMissingExe(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("写文件: %v", err)
	}
	if _, _, err := findPayload(dir); err == nil {
		t.Error("没有 exe 的包必须拒绝")
	}
}

// 对应 apply.rs 的 a_package_with_only_the_cli_is_rejected。
func TestFindPayloadRejectsCLIOnlyPackage(t *testing.T) {
	// 真事故：更新包里只有 CLI 时，它会被当成新启动器。
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "miyin-cli.exe"), []byte("stub"), 0o644); err != nil {
		t.Fatalf("写文件: %v", err)
	}
	if _, _, err := findPayload(dir); err == nil {
		t.Error("只有 CLI 的包必须拒绝，不能当成启动器")
	}
}

// 先认死名字 MCMiyin-Launcher.exe，再退回任意顶层 exe。
func TestFindPayloadPrefersTheLauncherName(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"aaa-helper.exe", launcherExeName} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("MZ"), 0o644); err != nil {
			t.Fatalf("写文件: %v", err)
		}
	}
	executable, extras, err := findPayload(dir)
	if err != nil {
		t.Fatalf("findPayload: %v", err)
	}
	if filepath.Base(executable) != launcherExeName {
		t.Errorf("应当优先认死名字，得到 %q", executable)
	}
	if len(extras) != 1 || filepath.Base(extras[0]) != "aaa-helper.exe" {
		t.Errorf("附带文件 = %v", extras)
	}

	// 名字被改过（用户机器上的启动器可能不叫这个）也照样能认出来
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, "renamed-launcher.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatalf("写文件: %v", err)
	}
	executable, _, err = findPayload(dir2)
	if err != nil {
		t.Fatalf("findPayload: %v", err)
	}
	if filepath.Base(executable) != "renamed-launcher.exe" {
		t.Errorf("可执行文件 = %q", executable)
	}
}

// 对应 apply.rs 的 rejects_zip_slip。
func TestExtractZipRejectsEscapingEntries(t *testing.T) {
	cases := [][]zipEntry{
		{{name: "../escaped.txt", payload: []byte("boom")}},
		{{name: "nested/../../escaped.txt", payload: []byte("boom")}},
		{{name: `/absolute.txt`, payload: []byte("boom")}},
		{{name: `C:\escaped.txt`, payload: []byte("boom")}},
		{{name: `..\escaped.txt`, payload: []byte("boom")}},
	}
	for _, entries := range cases {
		dir := t.TempDir()
		archive := filepath.Join(dir, "evil.zip")
		writeTestZip(t, archive, entries)

		out := filepath.Join(dir, "out")
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatalf("建目录: %v", err)
		}
		if err := extractZip(archive, out); err == nil {
			t.Errorf("越界条目必须整体拒绝：%v", entries)
		}
		if _, err := os.Stat(filepath.Join(dir, "escaped.txt")); err == nil {
			t.Errorf("越界条目居然落盘了：%v", entries)
		}
	}
}

func TestIsSafeZipName(t *testing.T) {
	safe := []string{"MCMiyin-Launcher.exe", "metadata.md", "data/campaigns/x.txt", "./a.txt"}
	for _, name := range safe {
		if !isSafeZipName(name) {
			t.Errorf("%q 应当算安全", name)
		}
	}
	unsafe := []string{"../a.txt", "a/../../b.txt", "/etc/passwd", `C:\a.txt`, `a\..\b.txt`}
	for _, name := range unsafe {
		if isSafeZipName(name) {
			t.Errorf("%q 必须拒绝", name)
		}
	}
}

// 对应 apply.rs 的 an_unfinished_staging_dir_is_removed。
func TestStageRemovesUnfinishedStagingDir(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer server.Close()

	dataDir := t.TempDir()
	asset := ReleaseAsset{Name: "MCMiyin-Launcher-0.2.0-win64.zip", Size: 1, DownloadURL: server.URL + "/a.zip"}

	_, err := Stage(asset, NetworkSettings{ProxyMode: "off"}, dataDir, "0.2.0", Reporter{})
	if err == nil {
		t.Fatal("下载失败时 Stage 应当报错")
	}
	staging := filepath.Join(UpdatesDir(dataDir), "staging")
	if _, statErr := os.Stat(staging); statErr == nil {
		t.Errorf("失败时要清掉半成品：%s 还在", staging)
	}
}

// 包能解开但里面没有 exe：同样要清掉半成品。
func TestStageRemovesStagingDirWhenPayloadIsUnusable(t *testing.T) {
	payload := buildTestZip(t, []zipEntry{{name: "readme.txt", payload: []byte("hi")}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	dataDir := t.TempDir()
	asset := ReleaseAsset{
		Name:        "MCMiyin-Launcher-0.2.0-win64.zip",
		Size:        int64(len(payload)),
		DownloadURL: server.URL + "/a.zip",
		SHA256:      sha256Hex(payload),
	}

	_, err := Stage(asset, NetworkSettings{ProxyMode: "off"}, dataDir, "0.2.0", Reporter{})
	if err == nil {
		t.Fatal("包里没有 exe 时 Stage 应当报错")
	}
	if !strings.Contains(err.Error(), "未找到可执行文件") {
		t.Errorf("错误信息 = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(UpdatesDir(dataDir), "staging")); statErr == nil {
		t.Error("失败时要清掉半成品")
	}
}

// 端到端：下载 -> 解包 -> 找到 exe 与附带文件。
func TestStageDownloadsAndUnpacksTheRelease(t *testing.T) {
	payload := buildTestZip(t, []zipEntry{
		{name: launcherExeName, payload: []byte("MZ-new-launcher")},
		{name: "metadata.md", payload: []byte("# 新版本元数据\n")},
		{name: "nested/ignored.txt", payload: []byte("深层目录不进 extras")},
	})
	digest := sha256Hex(payload)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/asset.zip" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	dataDir := t.TempDir()
	asset := ReleaseAsset{
		Name:        "MCMiyin-Launcher-0.2.0-win64.zip",
		Size:        int64(len(payload)),
		DownloadURL: server.URL + "/asset.zip",
		SHA256:      digest,
	}

	var logs []string
	staged, err := Stage(asset, NetworkSettings{ProxyMode: "off"}, dataDir, "0.2.0", Reporter{Log: func(line string) {
		logs = append(logs, line)
	}})
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}

	if staged.Version != "0.2.0" {
		t.Errorf("Version = %q", staged.Version)
	}
	if staged.URL != asset.DownloadURL {
		t.Errorf("URL = %q", staged.URL)
	}
	if staged.Bytes != int64(len(payload)) {
		t.Errorf("Bytes = %d", staged.Bytes)
	}
	if staged.Root != filepath.Join(UpdatesDir(dataDir), "staging") {
		t.Errorf("Root = %q", staged.Root)
	}
	if staged.Archive != filepath.Join(staged.Root, "package.zip") {
		t.Errorf("Archive = %q", staged.Archive)
	}

	unpacked := filepath.Join(staged.Root, "unpacked")
	if staged.Executable != filepath.Join(unpacked, launcherExeName) {
		t.Errorf("Executable = %q", staged.Executable)
	}
	if len(staged.Extras) != 1 || staged.Extras[0] != filepath.Join(unpacked, "metadata.md") {
		t.Errorf("Extras = %v", staged.Extras)
	}

	body, err := os.ReadFile(staged.Executable)
	if err != nil {
		t.Fatalf("读新 exe: %v", err)
	}
	if string(body) != "MZ-new-launcher" {
		t.Errorf("新 exe 内容 = %q", body)
	}
	notes, err := os.ReadFile(staged.Extras[0])
	if err != nil {
		t.Fatalf("读 metadata.md: %v", err)
	}
	if string(notes) != "# 新版本元数据\n" {
		t.Errorf("metadata.md 内容 = %q", notes)
	}

	joined := strings.Join(logs, "\n")
	for _, want := range []string{"解开更新包到", "准备就绪：" + staged.Executable, "包内还有 1 个附带文件会一起更新"} {
		if !strings.Contains(joined, want) {
			t.Errorf("日志缺少 %q：\n%s", want, joined)
		}
	}
}

// 对应 apply.rs 的 script_waits_retries_and_restarts。
func TestBuildScriptWaitsRetriesAndRestarts(t *testing.T) {
	staged := Staged{
		Version:    "0.2.0",
		Archive:    `C:\data\temp\updates\staging\package.zip`,
		Root:       `C:\data\temp\updates\staging`,
		Executable: `C:\data\temp\updates\staging\unpacked\MCMiyin-Launcher.exe`,
		Extras:     []string{`C:\data\temp\updates\staging\unpacked\使用说明.txt`},
		URL:        "https://github.com/x",
		Bytes:      1024,
	}
	currentExe := `C:\Game\Launcher\miyin-launcher.exe`

	script, err := buildScript(staged, currentExe)
	if err != nil {
		t.Fatalf("buildScript: %v", err)
	}

	// 必须重试——主程序退出前 exe 是锁着的
	for _, want := range []string{":retry", "copy /y", "goto retry", "timeout /t 1 /nobreak"} {
		if !strings.Contains(script, want) {
			t.Errorf("脚本缺少 %q：\n%s", want, script)
		}
	}
	// 换完要自己启动回来
	if !strings.Contains(script, `start ""`) || !strings.Contains(script, currentExe) {
		t.Errorf("脚本没有重启新版本：\n%s", script)
	}
	// 说明文档一起换
	if !strings.Contains(script, "使用说明.txt") {
		t.Errorf("脚本没有同步附带文件：\n%s", script)
	}
	// 收尾清理
	for _, want := range []string{`del "%~f0"`, `rmdir /s /q "` + staged.Root + `"`} {
		if !strings.Contains(script, want) {
			t.Errorf("脚本缺少 %q：\n%s", want, script)
		}
	}
	// 中文注释走 UTF-8，得先切代码页
	if !strings.Contains(script, "chcp 65001") {
		t.Errorf("脚本没有切 UTF-8 代码页：\n%s", script)
	}
	// 批处理要 CRLF
	if strings.Contains(strings.ReplaceAll(script, "\r\n", ""), "\n") {
		t.Error("脚本行尾必须是 CRLF")
	}
	if !strings.HasSuffix(script, "\r\n") {
		t.Error("脚本末尾要留换行")
	}
}

// 附带文件的同步要在 exe 换好之后、重启之前。
func TestBuildScriptCopiesExtrasBeforeRestart(t *testing.T) {
	staged := Staged{
		Version:    "0.2.0",
		Root:       `C:\data\temp\updates\staging`,
		Executable: `C:\data\temp\updates\staging\unpacked\MCMiyin-Launcher.exe`,
		Extras:     []string{`C:\data\temp\updates\staging\unpacked\metadata.md`},
	}
	currentExe := `C:\Game\Launcher\miyin-launcher.exe`

	script, err := buildScript(staged, currentExe)
	if err != nil {
		t.Fatalf("buildScript: %v", err)
	}

	copiedAt := strings.Index(script, ":copied\r\n")
	copyAt := strings.Index(script, `copy /y "C:\data\temp\updates\staging\unpacked\metadata.md" "C:\Game\Launcher\metadata.md" >nul 2>&1`)
	restartAt := strings.Index(script, `start ""`)
	if copiedAt < 0 || copyAt < 0 || restartAt < 0 {
		t.Fatalf("脚本内容不完整：\n%s", script)
	}
	if !(copiedAt < copyAt && copyAt < restartAt) {
		t.Errorf("附带文件要在 exe 换好之后、重启之前同步：\n%s", script)
	}
}

func TestBuildScriptNeedsTheInstallDirectory(t *testing.T) {
	staged := Staged{Root: `C:\staging`, Executable: `C:\staging\unpacked\MCMiyin-Launcher.exe`}
	if _, err := buildScript(staged, "  "); err == nil {
		t.Error("拿不到程序所在目录时应当报错")
	}
}

// 造一份已经暂存好的更新（文件真的在磁盘上）。
func makeStaged(t *testing.T, dataDir string) Staged {
	t.Helper()
	root := filepath.Join(UpdatesDir(dataDir), "staging")
	unpacked := filepath.Join(root, "unpacked")
	if err := os.MkdirAll(unpacked, 0o755); err != nil {
		t.Fatalf("建目录: %v", err)
	}
	executable := filepath.Join(unpacked, launcherExeName)
	extras := []string{filepath.Join(unpacked, "metadata.md")}
	archive := filepath.Join(root, "package.zip")

	for path, payload := range map[string]string{
		executable: "MZ-new",
		archive:    "PK-zip",
		extras[0]:  "# metadata\n",
	} {
		if err := os.WriteFile(path, []byte(payload), 0o644); err != nil {
			t.Fatalf("写文件 %s: %v", path, err)
		}
	}
	return Staged{
		Version:    "0.2.0",
		Archive:    archive,
		Root:       root,
		Executable: executable,
		Extras:     extras,
		URL:        "https://github.com/SuperQuail/MCMiyin-Launcher/...",
		Bytes:      1024,
	}
}

func TestApplyWritesAndLaunchesTheReplacementScript(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	staged := makeStaged(t, dataDir)
	currentExe := filepath.Join(t.TempDir(), "游戏 目录", "弥音启动器.exe")

	var launchedScript, launchedDir string
	original := startUpdateScript
	startUpdateScript = func(script, dir string) error {
		launchedScript, launchedDir = script, dir
		return nil
	}
	t.Cleanup(func() { startUpdateScript = original })

	var logs []string
	if err := Apply(staged, currentExe, dataDir, Reporter{Log: func(line string) {
		logs = append(logs, line)
	}}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	wantScript := filepath.Join(UpdatesDir(dataDir), "apply-update.cmd")
	if launchedScript != wantScript {
		t.Errorf("启动的脚本 = %q，期望 %q", launchedScript, wantScript)
	}
	if launchedDir != UpdatesDir(dataDir) {
		t.Errorf("脚本工作目录 = %q", launchedDir)
	}

	content, err := os.ReadFile(wantScript)
	if err != nil {
		t.Fatalf("读脚本: %v", err)
	}
	script := string(content)
	for _, want := range []string{
		`set "SRC=` + staged.Executable + `"`,
		`set "DST=` + currentExe + `"`,
		`start "" "` + currentExe + `"`,
		// 脚本始终按 Windows 分隔符生成，期望值也用同一套规则拼。
		winJoin(winDir(currentExe), "metadata.md"),
		`del "%~f0"`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("脚本缺少 %q：\n%s", want, script)
		}
	}

	joined := strings.Join(logs, "\n")
	for _, want := range []string{"已生成替换脚本", "启动器即将退出"} {
		if !strings.Contains(joined, want) {
			t.Errorf("日志缺少 %q：\n%s", want, joined)
		}
	}
}

func TestApplyRejectsMissingStagedFiles(t *testing.T) {
	original := startUpdateScript
	startUpdateScript = func(_, _ string) error {
		t.Error("校验没过就不该去启动脚本")
		return nil
	}
	t.Cleanup(func() { startUpdateScript = original })

	cases := map[string]func(dataDir string) Staged{
		"没下载过更新": func(string) Staged { return Staged{} },
		"新 exe 不存在": func(dataDir string) Staged {
			staged := makeStaged(t, dataDir)
			staged.Executable = filepath.Join(staged.Root, "unpacked", "missing.exe")
			return staged
		},
		"暂存目录没了": func(dataDir string) Staged {
			staged := makeStaged(t, dataDir)
			staged.Root = filepath.Join(UpdatesDir(dataDir), "gone")
			return staged
		},
		"更新包没了": func(dataDir string) Staged {
			staged := makeStaged(t, dataDir)
			staged.Archive = filepath.Join(staged.Root, "missing.zip")
			return staged
		},
	}
	for name, build := range cases {
		dataDir := filepath.Join(t.TempDir(), "data")
		if err := Apply(build(dataDir), filepath.Join(t.TempDir(), "launcher.exe"), dataDir, Reporter{}); err == nil {
			t.Errorf("%s：应当拒绝", name)
		}
	}
}

func TestApplyReportsLaunchFailures(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	staged := makeStaged(t, dataDir)

	original := startUpdateScript
	startUpdateScript = func(_, _ string) error {
		return os.ErrPermission
	}
	t.Cleanup(func() { startUpdateScript = original })

	err := Apply(staged, filepath.Join(t.TempDir(), "launcher.exe"), dataDir, Reporter{})
	if err == nil {
		t.Fatal("启动脚本失败时应当报错")
	}
	if !strings.Contains(err.Error(), "启动替换脚本失败") {
		t.Errorf("错误信息 = %v", err)
	}
}
