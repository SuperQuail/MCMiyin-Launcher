package update

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// 落地更新：下载 -> 解开 -> 生成替换脚本 -> 由调用方退出程序。
//
// # 为什么需要脚本
//
// Windows 上不能覆盖正在运行的 exe。因此流程是：先放好新 exe，
// 写一个 `.cmd`，它等主程序退出后重试拷贝、启动新版本，最后删除自身。
// 这是绿色版软件的常规做法，也避免向系统安装任何组件。

// Staged 是下载并解开好的更新，等用户点头就能换上去。
type Staged struct {
	// Version 是新版本号。
	Version string `json:"version"`
	// Archive 是更新包本体（留在数据根 `temp/` 下；启动时清空）。
	Archive string `json:"archive"`
	// Root 是解开后的目录。
	Root string `json:"root"`
	// Executable 是解出来的新 exe。
	Executable string `json:"executable"`
	// Extras 是包里的其它文件（说明文档之类）。
	Extras []string `json:"extras"`
	// URL 是实际用的下载地址（镜像还是直连）。
	URL   string `json:"url"`
	Bytes int64  `json:"bytes"`
}

// startUpdateScript 启动独立进程执行替换脚本。
//
// 定义为变量以便测试替换：真实启动 cmd 进程无法在测试中收尾。
var startUpdateScript = launchScript

// UpdatesDir 是更新暂存目录：`<dataDir>/temp/updates`。
func UpdatesDir(dataDir string) string {
	return filepath.Join(dataDir, "temp", "updates")
}

// Stage 下载一个发行包并解开，返回待安装的东西。
//
// version 只用于目录命名；解压后从包中找出真正的 exe，
// 因为用户机器上的启动器可能使用任意名称（甚至被改名），不能写死。
func Stage(asset ReleaseAsset, settings NetworkSettings, dataDir, version string, reporter Reporter) (Staged, error) {
	root := filepath.Join(UpdatesDir(dataDir), "staging")
	if err := os.RemoveAll(root); err != nil {
		return Staged{}, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Staged{}, err
	}

	// 下载 / 解包任何一步失败都删掉半成品；成功才让它留到安装。
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(root)
		}
	}()

	archive := filepath.Join(root, "package.zip")
	outcome, err := Download(asset, settings, archive, reporter)
	if err != nil {
		return Staged{}, err
	}

	reporter.say("解开更新包到 " + root)
	executable, extras, err := unpackPayload(archive, filepath.Join(root, "unpacked"))
	if err != nil {
		return Staged{}, err
	}
	reporter.say("准备就绪：" + executable)
	reporter.say(fmt.Sprintf("包内还有 %d 个附带文件会一起更新", len(extras)))

	keep = true
	return Staged{
		Version:    version,
		Archive:    archive,
		Root:       root,
		Executable: executable,
		Extras:     extras,
		URL:        outcome.URL,
		Bytes:      outcome.Bytes,
	}, nil
}

// unpackPayload 解开更新包并找出要换上去的文件。
func unpackPayload(archive, unpacked string) (string, []string, error) {
	if err := os.MkdirAll(unpacked, 0o755); err != nil {
		return "", nil, err
	}
	if err := extractZip(archive, unpacked); err != nil {
		return "", nil, err
	}
	return findPayload(unpacked)
}

// extractZip 把 zip 整包解开到 destination。
//
// 先遍历条目清单：越界条目（`..`、绝对路径、盘符）在此整体拒绝，
// 而不依赖解压过程拦截。
func extractZip(archive, destination string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("更新包无法打开：%w", err)
	}
	defer reader.Close()

	for _, entry := range reader.File {
		if !isSafeZipName(entry.Name) {
			return fmt.Errorf("压缩包内存在越界路径条目，已拒绝安装：%s", entry.Name)
		}
	}

	for _, entry := range reader.File {
		target := filepath.Join(destination, filepath.FromSlash(strings.ReplaceAll(entry.Name, `\`, "/")))
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := writeZipEntry(entry, target); err != nil {
			return err
		}
	}
	return nil
}

// isSafeZipName 判断包内条目名是否安全（对齐 HSCL archive.rs 的 is_safe_name）。
func isSafeZipName(name string) bool {
	normalized := strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(normalized, "/") {
		return false
	}
	if len(normalized) > 1 && normalized[1] == ':' {
		return false
	}
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return false
		}
	}
	return true
}

// writeZipEntry 把一条 zip 条目写到磁盘。
func writeZipEntry(entry *zip.File, target string) error {
	source, err := entry.Open()
	if err != nil {
		return fmt.Errorf("解压 %s 失败：%w", entry.Name, err)
	}
	defer source.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, source)
	closeErr := out.Close()
	if copyErr != nil {
		return fmt.Errorf("解压 %s 失败：%w", entry.Name, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("解压 %s 失败：%w", entry.Name, closeErr)
	}
	return nil
}

// findPayload 在解开的目录里找 exe 与其它要一起换掉的文件。
//
// 只在顶层查找，兼容仅含 exe 或附带文档的平铺更新包。
func findPayload(root string) (string, []string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", nil, err
	}

	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		files = append(files, filepath.Join(root, entry.Name()))
	}

	executable := pickExecutable(files)
	if executable == "" {
		return "", nil, errors.New("更新包中未找到可执行文件，可能下载了错误的包")
	}

	extras := make([]string, 0, len(files))
	for _, path := range files {
		if path != executable {
			extras = append(extras, path)
		}
	}
	return executable, extras, nil
}

// pickExecutable 优先匹配固定名字 `MCMiyin-Launcher.exe`，否则退回任意顶层 exe。
//
// CLI 不是启动器：用它顶替会把启动器换成一个命令行工具（参见 HSCL a9 的同类缺陷），
// 因此名字中带 `cli` 的 exe 一律不作为候选。
func pickExecutable(files []string) string {
	var fallback string
	for _, path := range files {
		name := filepath.Base(path)
		extension := filepath.Ext(name)
		if !strings.EqualFold(extension, ".exe") {
			continue
		}
		if strings.Contains(strings.ToLower(strings.TrimSuffix(name, extension)), "cli") {
			continue
		}
		if strings.EqualFold(name, launcherExeName) {
			return path
		}
		if fallback == "" {
			fallback = path
		}
	}
	return fallback
}

// Apply 生成并启动替换脚本。
//
// 调用方拿到返回后应当立即退出程序——脚本在等待本进程释放 exe 的文件锁。
func Apply(staged Staged, currentExe, dataDir string, reporter Reporter) error {
	if err := validateStaged(staged); err != nil {
		return err
	}

	script, err := buildScript(staged, currentExe)
	if err != nil {
		return err
	}

	dir := UpdatesDir(dataDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, "apply-update.cmd")
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		return err
	}
	reporter.say("已生成替换脚本 " + path)
	reporter.say("启动器即将退出，由脚本完成替换并重启")

	if err := startUpdateScript(path, dir); err != nil {
		return fmt.Errorf("启动替换脚本失败：%w", err)
	}
	return nil
}

// validateStaged 在写脚本之前确认待替换的文件确实存在。
func validateStaged(staged Staged) error {
	if strings.TrimSpace(staged.Executable) == "" {
		return errors.New("尚未下载更新：缺少新版可执行文件")
	}
	if _, err := os.Stat(staged.Executable); err != nil {
		return fmt.Errorf("新版可执行文件不存在：%s", staged.Executable)
	}
	if staged.Root != "" {
		info, err := os.Stat(staged.Root)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("暂存目录不存在：%s", staged.Root)
		}
	}
	if staged.Archive != "" {
		if _, err := os.Stat(staged.Archive); err != nil {
			return fmt.Errorf("更新包不存在：%s", staged.Archive)
		}
	}
	return nil
}

// winDir 返回 Windows 路径的目录部分。
//
// 不使用 filepath.Dir：脚本始终按 Windows 规则生成，在 Linux 上跑测试时
// 同样要把 `\` 视为分隔符（否则 `C:\Game\Launcher\x.exe` 会被判为没有目录）。
func winDir(path string) string {
	index := strings.LastIndexAny(path, `\/`)
	if index < 0 {
		return "."
	}
	if index == 0 {
		return path[:1]
	}
	return path[:index]
}

// winBase 返回 Windows 路径的文件名部分（同样不依赖宿主系统的分隔符）。
func winBase(path string) string {
	index := strings.LastIndexAny(path, `\/`)
	if index < 0 {
		return path
	}
	return path[index+1:]
}

// winJoin 用 Windows 分隔符拼目录与文件名。
func winJoin(dir, name string) string {
	if dir == "" || dir == "." {
		return name
	}
	if strings.HasSuffix(dir, `\`) || strings.HasSuffix(dir, "/") {
		return dir + name
	}
	return dir + `\` + name
}

// buildScript 生成替换脚本的内容。
func buildScript(staged Staged, currentExe string) (string, error) {
	if strings.TrimSpace(currentExe) == "" {
		return "", errors.New("无法获取程序所在目录")
	}
	installDir := winDir(currentExe)

	lines := []string{
		"@echo off",
		"chcp 65001 >nul",
		"rem 由 MCMiyin Launcher 的自动更新生成；执行完毕后自行删除",
		"",
		fmt.Sprintf(`set "SRC=%s"`, staged.Executable),
		fmt.Sprintf(`set "DST=%s"`, currentExe),
		"",
		"rem 等待主程序释放 exe 的文件锁；最多重试 30 次",
		"set /a tries=0",
		":retry",
		`copy /y "%SRC%" "%DST%" >nul 2>&1`,
		"if not errorlevel 1 goto copied",
		"set /a tries+=1",
		"if %tries% geq 30 goto failed",
		"timeout /t 1 /nobreak >nul",
		"goto retry",
		"",
		":copied",
	}

	// 同步更新包附带的文档等文件。
	for _, extra := range staged.Extras {
		name := winBase(extra)
		if name == "" || name == "." {
			continue
		}
		lines = append(lines, fmt.Sprintf(`copy /y "%s" "%s" >nul 2>&1`, extra, winJoin(installDir, name)))
	}

	lines = append(lines,
		fmt.Sprintf(`start "" "%s"`, currentExe),
		":failed",
		"rem 清理：更新包与脚本自己",
		fmt.Sprintf(`rmdir /s /q "%s" >nul 2>&1`, staged.Root),
		`del "%~f0"`,
		"",
	)

	return strings.Join(lines, "\r\n"), nil
}
