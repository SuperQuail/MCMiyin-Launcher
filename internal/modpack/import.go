package modpack

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/install"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/instance"
)

// downloadWorkers 是下载整合包文件时的并发数上限。
const downloadWorkers = 8

// GameInstaller 安装整合包要求的原版与加载器，由 internal/install 的 Installer 实现。
type GameInstaller interface {
	CheckInstallGame(req install.InstallGameRequest) (string, error)
	InstallGame(ctx context.Context, req install.InstallGameRequest, onProgress func(install.StageProgress)) error
}

// Options 是导入整合包所需的依赖与路径。
type Options struct {
	// GameDir 游戏根目录（.minecraft）。
	GameDir string
	// DataDir 启动器数据目录（.miyin）。
	DataDir string
	// Installer 安装原版与加载器。
	Installer GameInstaller
	// Fetcher 下载整合包列出的文件。
	Fetcher install.Fetcher
	// CurseForge 查询 CurseForge 文件的下载地址；CurseForge 整合包必须提供。
	CurseForge CurseForgeResolver
}

// Target 是校验通过后的导入目标。
type Target struct {
	// Preview 整合包预览信息。
	Preview Preview
	// InstanceID 新实例的 id。
	InstanceID string
	// Request 传给 install.InstallGame 的安装请求。
	Request install.InstallGameRequest
	// ContentDir 覆盖文件与整合包文件落到的目录（版本隔离开启时是实例目录）。
	ContentDir string
}

// Check 校验整合包与实例名，返回导入目标。
//
// 校验内容：文件存在且格式可识别、实例名合法且不与已有实例或游戏版本冲突、
// 加载器与版本能安装、CurseForge 整合包有可用的 CurseForge 接口。失败时返回中文原因。
func Check(zipPath, instanceName string, opts Options) (Target, error) {
	if strings.TrimSpace(opts.GameDir) == "" {
		return Target{}, errors.New("未设置游戏目录，请先在设置里选择游戏目录")
	}
	if opts.Installer == nil {
		return Target{}, errors.New("启动器尚未就绪")
	}
	if opts.Fetcher == nil {
		return Target{}, errors.New("下载器尚未就绪")
	}

	parsed, err := parseFile(zipPath)
	if err != nil {
		return Target{}, err
	}
	preview := parsed.preview

	id := strings.TrimSpace(instanceName)
	if id == "" {
		id = sanitizeInstanceName(preview.Name)
	}
	if !game.ValidInstanceID(id) {
		return Target{}, fmt.Errorf("实例名 %q 含非法字符，不能包含 / \\ : 或 ..", instanceName)
	}
	if id == preview.MinecraftVersion {
		return Target{}, errors.New("实例名不能与游戏版本相同，请换一个名称")
	}
	if _, err := os.Stat(filepath.Join(opts.GameDir, "versions", id)); err == nil {
		return Target{}, fmt.Errorf("实例 %s 已存在", id)
	}

	loader := preview.Loader
	if strings.TrimSpace(loader) == "" {
		loader = "vanilla"
	}
	req := install.InstallGameRequest{
		Version:       preview.MinecraftVersion,
		Loader:        loader,
		LoaderVersion: preview.LoaderVersion,
		InstanceName:  id,
	}
	if _, err := opts.Installer.CheckInstallGame(req); err != nil {
		return Target{}, err
	}
	if preview.Format == FormatCurseForge && opts.CurseForge == nil {
		return Target{}, errors.New("CurseForge 接口不可用，无法导入 CurseForge 整合包")
	}

	return Target{
		Preview:    preview,
		InstanceID: id,
		Request:    req,
		ContentDir: filepath.Join(opts.GameDir, "versions", id),
	}, nil
}

// Import 导入整合包：先安装原版与加载器，再把覆盖文件与整合包列出的文件放进实例。
//
// 进度通过 onProgress 上报（Version 字段是实例 id），阶段沿用 install 的固定阶段：
// 原版与加载器安装沿用 install.InstallGame 的阶段，整合包文件归入 assets 阶段。
// 失败时删除半成品的实例目录，基础版本保持完好。
func Import(ctx context.Context, zipPath, instanceName string, opts Options, onProgress func(install.StageProgress)) error {
	target, err := Check(zipPath, instanceName, opts)
	if err != nil {
		return err
	}
	parsed, err := parseFile(zipPath)
	if err != nil {
		return err
	}

	instanceID := target.InstanceID
	report := func(stage, message string, done, total int64) {
		if onProgress == nil {
			return
		}
		onProgress(install.StageProgress{
			Version: instanceID,
			Stage:   stage,
			Message: message,
			Done:    done,
			Total:   total,
		})
	}

	// 1. 原版与加载器（复用 install 流水线）。
	err = opts.Installer.InstallGame(ctx, target.Request, func(p install.StageProgress) {
		if onProgress == nil || p.Stage == install.StageDone {
			return
		}
		p.Version = instanceID
		onProgress(p)
	})
	if err != nil {
		return err
	}

	success := false
	defer func() {
		if success {
			return
		}
		// 只清理实例目录：基础版本与加载器依赖库不属于半成品。
		_ = os.RemoveAll(filepath.Join(opts.GameDir, "versions", instanceID))
	}()

	// 2. 原版整合包：给实例写一份只继承基础版本的版本描述文件。
	if strings.TrimSpace(target.Request.Loader) == "vanilla" {
		dir := filepath.Join(opts.GameDir, "versions", instanceID)
		if err := writeInheritedVersion(dir, instanceID, target.Preview.MinecraftVersion); err != nil {
			return err
		}
	}

	// 3. 实例内容目录（版本隔离决定）。
	contentDir := contentDirFor(opts.GameDir, opts.DataDir, instanceID)

	// 4. 按格式安装内容，并记下由整合包管理的文件（更新时据此清理多余文件）。
	managed, err := applyPackContent(ctx, zipPath, parsed, opts, contentDir, report)
	if err != nil {
		return err
	}

	// 5. 在实例目录写整合包标记（实例扫描据此把实例识别为整合包实例）。
	if err := writeMarker(opts.GameDir, instanceID, parsed.preview, zipPath); err != nil {
		report(install.StageAssets, "整合包标记保存失败，界面可能无法识别这是整合包实例", 1, 1)
	}

	// 6. 记录本次导入，供「更新整合包」使用。
	if strings.TrimSpace(opts.DataDir) != "" {
		record := Record{
			InstanceID:   instanceID,
			Format:       parsed.preview.Format,
			SourcePath:   zipPath,
			Name:         parsed.preview.Name,
			Version:      parsed.preview.Version,
			UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
			ManagedFiles: managed,
		}
		if err := SaveRecord(opts.DataDir, record); err != nil {
			// 记录写不进去不影响导入结果：实例内容已经装好，只是无法按整合包更新。
			report(install.StageAssets, "整合包记录保存失败，之后无法按整合包更新", 1, 1)
		}
	}

	success = true
	report(install.StageDone, "安装完成", 1, 1)
	return nil
}

// applyPackContent 按整合包格式把内容放进实例内容目录，返回由整合包管理的相对路径。
func applyPackContent(ctx context.Context, zipPath string, parsed *pack, opts Options, contentDir string, report func(stage, message string, done, total int64)) ([]string, error) {
	switch parsed.preview.Format {
	case FormatMRPack:
		return importMRPack(ctx, zipPath, parsed.mr, opts, contentDir, report)
	case FormatCurseForge:
		return importCurseForge(ctx, zipPath, parsed.curse, opts, contentDir, report)
	case FormatMultiMC:
		return importMultiMC(zipPath, parsed.multimc, contentDir, report)
	default:
		return nil, errors.New("无法识别的整合包格式")
	}
}

// contentDirFor 返回实例内容目录：版本隔离开启时是实例目录，关闭时是游戏根目录。
func contentDirFor(gameDir, dataDir, instanceID string) string {
	instanceDir := filepath.Join(gameDir, "versions", instanceID)
	settings, err := instance.NewManager(gameDir, dataDir).Settings(instanceID)
	if err == nil && !settings.VersionIsolation {
		return gameDir
	}
	return instanceDir
}

// writeInheritedVersion 给实例写一份只含 inheritsFrom 的版本描述文件。
func writeInheritedVersion(dir, instanceID, parent string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建实例目录失败：%w", err)
	}
	payload := struct {
		ID           string `json:"id"`
		InheritsFrom string `json:"inheritsFrom"`
	}{ID: instanceID, InheritsFrom: parent}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(dir, instanceID+".json"), data, 0o644); err != nil {
		return fmt.Errorf("写入版本描述文件失败：%w", err)
	}
	return nil
}

// importMRPack 安装 Modrinth 整合包：解压覆盖文件，再下载清单列出的文件。
// 返回由整合包管理的相对路径（清单文件与覆盖文件）。
func importMRPack(ctx context.Context, zipPath string, index *mrpackIndex, opts Options, contentDir string, report func(stage, message string, done, total int64)) ([]string, error) {
	// 覆盖文件：先 overrides，再 client-overrides（后者覆盖前者）。
	report(install.StageAssets, "解压整合包覆盖文件", 0, 1)
	for _, dir := range []string{mrpackOverridesDir, mrpackClientOverridesDir} {
		if err := extractZipPrefix(zipPath, dir+"/", contentDir); err != nil {
			return nil, err
		}
	}
	report(install.StageAssets, "整合包覆盖文件已解压", 1, 1)

	managed := make([]string, 0, len(index.Files))
	tasks := make([]fileTask, 0, len(index.Files))
	for _, file := range index.Files {
		if strings.EqualFold(strings.TrimSpace(file.Env["client"]), "unsupported") {
			// 只在服务端使用的文件不装进客户端。
			continue
		}
		dest := joinUnder(contentDir, file.Path)
		if dest == "" {
			return nil, fmt.Errorf("整合包文件路径 %q 非法", file.Path)
		}
		tasks = append(tasks, fileTask{
			url:   file.Downloads[0],
			dest:  dest,
			sha1:  file.sha1Of(),
			label: file.Path,
		})
		managed = append(managed, normalizeRelPath(file.Path))
	}
	if err := downloadFiles(ctx, opts.Fetcher, tasks, report); err != nil {
		return nil, err
	}
	managed = append(managed, zipPrefixEntries(zipPath, mrpackOverridesDir+"/")...)
	managed = append(managed, zipPrefixEntries(zipPath, mrpackClientOverridesDir+"/")...)
	return managed, nil
}

// importCurseForge 安装 CurseForge 整合包：解压覆盖目录，再按 projectID / fileID 下载文件。
// 返回由整合包管理的相对路径（mods 下的文件与覆盖文件）。
func importCurseForge(ctx context.Context, zipPath string, manifest *curseManifest, opts Options, contentDir string, report func(stage, message string, done, total int64)) ([]string, error) {
	overrides := strings.TrimSpace(manifest.Overrides)
	if overrides == "" {
		overrides = "overrides"
	}
	report(install.StageAssets, "解压整合包覆盖文件", 0, 1)
	if err := extractZipPrefix(zipPath, strings.TrimRight(overrides, "/")+"/", contentDir); err != nil {
		return nil, err
	}
	report(install.StageAssets, "整合包覆盖文件已解压", 1, 1)

	// CurseForge 清单没有文件路径：全部下载到 mods/ 目录。
	modsDir := filepath.Join(contentDir, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建 mods 目录失败：%w", err)
	}

	managed := make([]string, 0, len(manifest.Files))
	tasks := make([]fileTask, 0, len(manifest.Files))
	for i, entry := range manifest.Files {
		projectID := formatInt(entry.ProjectID)
		fileID := formatInt(entry.FileID)
		file, err := opts.CurseForge.File(ctx, projectID, fileID)
		if err != nil {
			return nil, err
		}
		name := safeFileName(file.FileName)
		if name == "" {
			return nil, fmt.Errorf("整合包第 %d 个文件（%s）的文件名不合法", i+1, fileID)
		}
		tasks = append(tasks, fileTask{
			url:   file.URL,
			dest:  joinUnder(modsDir, name),
			sha1:  strings.ToLower(strings.TrimSpace(file.SHA1)),
			label: name,
		})
		managed = append(managed, "mods/"+name)
	}
	if err := downloadFiles(ctx, opts.Fetcher, tasks, report); err != nil {
		return nil, err
	}
	managed = append(managed, zipPrefixEntries(zipPath, strings.TrimRight(overrides, "/")+"/")...)
	return managed, nil
}

// importMultiMC 安装 MultiMC 实例导出：把 minecraft/ 下的文件复制到实例内容目录。
// 返回由整合包管理的相对路径（压缩包里 minecraft/ 下的文件）。
func importMultiMC(zipPath string, config *multimcConfig, contentDir string, report func(stage, message string, done, total int64)) ([]string, error) {
	report(install.StageAssets, "解压整合包文件", 0, 1)
	if err := extractZipPrefix(zipPath, config.minecraftDir, contentDir); err != nil {
		return nil, err
	}
	report(install.StageAssets, "整合包文件已解压", 1, 1)
	return zipPrefixEntries(zipPath, config.minecraftDir), nil
}

// fileTask 是一个待下载的整合包文件。
type fileTask struct {
	url   string
	dest  string
	sha1  string
	label string
}

// downloadFiles 并发下载整合包列出的文件：任一文件失败即取消其余并返回该错误。
func downloadFiles(ctx context.Context, fetcher install.Fetcher, tasks []fileTask, report func(stage, message string, done, total int64)) error {
	if len(tasks) == 0 {
		report(install.StageAssets, "无需下载整合包文件", 0, 0)
		return nil
	}

	total := int64(len(tasks))
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		done     atomic.Int64
	)
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
		cancel()
	}

	workers := min(downloadWorkers, len(tasks))
	jobs := make(chan int)
	go func() {
		defer close(jobs)
		for i := range tasks {
			select {
			case jobs <- i:
			case <-runCtx.Done():
				return
			}
		}
	}()

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				task := tasks[i]
				if err := fetcher.Fetch(runCtx, task.url, task.dest, task.sha1, nil); err != nil {
					fail(fmt.Errorf("下载 %s 失败：%w", task.label, err))
					return
				}
				finished := done.Add(1)
				report(install.StageAssets, fmt.Sprintf("安装整合包文件 %d/%d", finished, total), finished, total)
			}
		}()
	}

	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

// extractZipPrefix 把压缩包里指定目录前缀下的文件解压到 dest（拒绝目录穿越）。
func extractZipPrefix(zipPath, prefix, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开整合包失败：%w", err)
	}
	defer zr.Close()

	cleanDest := filepath.Clean(dest)
	lowerPrefix := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(prefix, "\\", "/"), "/"))

	for _, entry := range zr.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		name := strings.TrimPrefix(strings.ReplaceAll(entry.Name, "\\", "/"), "/")
		if !strings.HasPrefix(strings.ToLower(name), lowerPrefix) {
			continue
		}
		rel := name[len(lowerPrefix):]
		target := joinUnder(cleanDest, rel)
		if target == "" {
			return fmt.Errorf("整合包包含不安全的路径：%s", entry.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("创建目录失败：%w", err)
		}
		if err := writeZipEntry(entry, target); err != nil {
			return err
		}
	}
	return nil
}

// safeFileName 取一个可用的文件名：去掉路径部分并拒绝「..」与控制字符。
func safeFileName(name string) string {
	candidate := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	candidate = path.Base(candidate)
	if candidate == "." || candidate == ".." || candidate == "/" || candidate == "" {
		return ""
	}
	if strings.ContainsAny(candidate, `/\:`) {
		return ""
	}
	for _, r := range candidate {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return candidate
}

// formatInt 把整数转成十进制字符串。
func formatInt(value int) string {
	return strconv.Itoa(value)
}

// writeZipEntry 把一个 zip 条目解压到 target。
func writeZipEntry(entry *zip.File, target string) error {
	rc, err := entry.Open()
	if err != nil {
		return fmt.Errorf("读取压缩包条目 %s 失败：%w", entry.Name, err)
	}
	defer rc.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("写入 %s 失败：%w", filepath.Base(target), err)
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return fmt.Errorf("写入 %s 失败：%w", filepath.Base(target), err)
	}
	return out.Close()
}
