// Package install 实现「原版 Minecraft 安装流水线」：拉取版本清单、下载并解析
// 版本描述文件（version JSON）、下载客户端 jar 与依赖库、下载资源索引与资源对象、
// 下载并解压 natives，最终在游戏目录里拼出与官方启动器 / HMCL 一致的
// .minecraft 目录布局。
//
// 本包不含下载实现：所有文件下载都委托给 Fetcher 接口（由 internal/download 的
// 多线程下载器实现），因此便于用假 Fetcher 做单元测试。开启 Options.UseMirrors 时
// 优先走 BMCLAPI 镜像，镜像失败自动回退官方 URL。
//
// 加载器安装（InstallGame）在同一个流水线上接着装加载器：Fabric / Quilt /
// LegacyFabric 走 meta 的 profile JSON 接口（internal/modloader），Forge / NeoForge
// 下载安装器 jar 并调用 Java 执行 --installClient。
//
// 目录布局（GameDir 即 .minecraft）：
//
//	versions/<id>/<id>.json      版本描述文件
//	versions/<id>/<id>.jar       客户端 jar
//	versions/<id>/natives/       natives 解压目录
//	versions/.manifest.json      版本清单缓存
//	libraries/<maven path>       依赖库（含 natives 分类器包）
//	assets/indexes/<id>.json     资源索引
//	assets/objects/<xx>/<hash>   资源对象
//	assets/log_configs/<id>      日志配置（版本 JSON 的 logging.client.file）
//	assets/virtual/<id>/<name>   虚拟资源（仅 virtual / map_to_resources 索引）
//	resources/<name>             旧版资源目录（仅 map_to_resources 索引）
package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/modloader"
)

// 阶段名常量，取值即 StageProgress.Stage。
//
// 一次成功的原版安装会依次经过：manifest → version → client → libraries →
// natives → assets → done；安装加载器时在 done 之前多一段 loader。
const (
	StageManifest  = "manifest"  // 拉取版本清单并定位目标版本
	StageVersion   = "version"   // 下载并解析版本描述文件
	StageClient    = "client"    // 下载客户端 jar
	StageLibraries = "libraries" // 下载依赖库
	StageNatives   = "natives"   // 下载并解压 natives
	StageAssets    = "assets"    // 下载资源索引与资源对象
	StageLoader    = "loader"    // 下载并安装加载器（Fabric / Forge 等）
	StageDone      = "done"      // 安装完成
)

// Fetcher 是下载器接口，由 internal/download 的下载管理器实现。
//
// Fetch 把 url 下载到本地文件 dest，sha1Hex 非空时校验文件 sha1（不匹配应返回
// 错误），onProgress 会收到字节级进度（done/total）。本包不关心下载器内部是
// 单线程还是多线程、是否断点续传，只依赖这三个契约：写进 dest、校验 sha1、
// 响应 ctx 取消。
type Fetcher interface {
	Fetch(ctx context.Context, url, dest, sha1Hex string, onProgress func(done, total int64)) error
}

// Options 控制安装行为。
type Options struct {
	// UseMirrors 为 true 时优先使用 BMCLAPI 镜像下载，失败回退官方 URL。
	UseMirrors bool
	// Loader 是加载器元数据客户端；nil 时使用直连官方源的默认客户端。
	Loader *modloader.Client
	// JavaPath 是用户指定的 java 可执行文件，运行 Forge / NeoForge / OptiFine 安装器时
	// 使用；空表示按版本要求自动探测。
	JavaPath string
	// JavaDirs 是自动探测 Java 时额外扫描的目录（启动器托管的 Java 目录与游戏目录下的
	// runtime）；JavaPath 非空时不使用。
	JavaDirs []string
	// JavaFor 选择运行安装器所需的 Java；nil 时按版本要求自动探测。
	JavaFor func(requiredMajor int) (string, error)
	// RunInstaller 运行 Forge / NeoForge 安装器；nil 时执行
	// `java -jar <安装器> --installClient <游戏目录>`。
	RunInstaller InstallerRunner
	// RunPatcher 运行旧版 OptiFine 安装器的 Patcher；nil 时执行
	// `java -cp <安装器> optifine.Patcher <基础版本客户端 jar> <安装器> <输出 jar>`。
	RunPatcher PatcherRunner
}

// StageProgress 是一次安装进度事件。
//
// Done / Total 表示「当前阶段已完成 / 计划完成的单位数」，单位随阶段而定：
//   - manifest、version：单文件阶段，0/1 → 1/1；
//   - client：单位是字节（Total 为 0 表示文件长度未知）；
//   - libraries、natives、assets：单位是文件个数（库、natives 包、资源对象）。
//
// Message 会带上序号（如「下载依赖库 3/12」）表示正在处理第几个，
// 而 Done 表示已经完成了几个。
//
// BytesDone / BytesTotal / Speed 是整次安装的聚合量（跨阶段累加，不随阶段
// 归零），对齐 HMCL 任务列表底部的「已下载 / 总量 + 聚合速度」：
//   - BytesDone 本次安装已完成的计划下载字节数（只增不减，重试与换源不重复计入）；
//   - BytesTotal 已知需要下载的总字节数（0 表示未知 / 暂无）；
//   - Speed 聚合下载速度（字节/秒），1 秒采样窗口，按实际收到的字节计（含重试），
//     见 meter.go。
//
// 安装期间每秒还会主动补发一条「当前阶段」的事件（阶段、文案、Done/Total 不变，
// 只刷新这三个聚合量），对齐 HMCL FetchTask.SPEED_EVENT 的每秒一次。
type StageProgress struct {
	Version string `json:"version"`
	Stage   string `json:"stage"`
	Message string `json:"message"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	// BytesDone 是本次安装已完成的计划下载字节数（重试与换源不重复计入）。
	BytesDone int64 `json:"bytes_done"`
	// BytesTotal 是已知需要下载的总字节数（0 表示未知 / 暂无）。
	BytesTotal int64 `json:"bytes_total"`
	// Speed 是聚合下载速度（字节/秒），1 秒采样窗口。
	Speed int64 `json:"speed"`
}

// Installer 是原版安装器：把 GameDir 指向 .minecraft，用 Fetcher 完成全部下载。
type Installer struct {
	// GameDir 游戏根目录（.minecraft）。
	GameDir string
	// Fetcher 下载器，不能为空。
	Fetcher Fetcher
	// Options 安装选项（目前只有镜像开关）。
	Options Options
}

// NewInstaller 创建安装器。fetcher 由调用方注入（生产环境是 internal/download
// 的下载管理器，测试里是假 Fetcher）。
func NewInstaller(gameDir string, fetcher Fetcher, opts Options) *Installer {
	return &Installer{GameDir: gameDir, Fetcher: fetcher, Options: opts}
}

// InstallVersion 安装指定版本的原版 Minecraft。
//
// 每一步都会调用 onProgress（onProgress 可以为 nil）。任意阶段 ctx 被取消
// 都会立刻返回 ctx.Err()；其它错误带中文上下文，且已经下载完的文件会保留，
// 再次调用即可续装。
func (i *Installer) InstallVersion(ctx context.Context, versionID string, onProgress func(StageProgress)) error {
	if err := i.check(); err != nil {
		return err
	}
	id := strings.TrimSpace(versionID)
	if id == "" {
		return errors.New("install: 版本 id 不能为空")
	}
	if !validVersionID(id) {
		return fmt.Errorf("install: 版本 id %q 含非法字符", versionID)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// 一次安装一份计量器：聚合字节与速度不跨次复用。
	p := &progressEmitter{version: id, fn: onProgress, meter: newMeter()}
	// 速度采样 goroutine：安装期间每秒补发一条当前阶段的事件。无论成功、失败还是
	// 取消，返回前都必须停掉它（返回后不会再有 emit，也不遗留 goroutine）。
	stopTicker := p.startTicker()
	defer stopTicker()

	if err := i.installVanilla(ctx, p, id); err != nil {
		return err
	}
	// 先停掉速度采样（收尾后不该再补发周期事件），再发最后一条。
	stopTicker()
	p.finish()
	return nil
}

// installVanilla 执行原版安装的全部阶段（不含收尾的 done 事件）。
//
// 单独拆出来是为了让 InstallGame 在同一个进度序列里先装原版、再装加载器，
// 最后只发一条 done。
func (i *Installer) installVanilla(ctx context.Context, p *progressEmitter, id string) error {
	// 阶段 1：版本清单 —— 定位目标版本，并取到版本 JSON 的 sha1。
	p.emit(StageManifest, "拉取版本清单", 0, 1)
	manifest, err := i.fetchManifest(ctx)
	if err != nil {
		return err
	}
	entry, ok := manifest.find(id)
	if !ok {
		return fmt.Errorf("install: 版本清单里找不到版本 %q，请检查版本号是否正确", id)
	}
	if entry.URL == "" {
		return fmt.Errorf("install: 版本清单里 %q 缺少描述文件下载地址", id)
	}
	p.emit(StageManifest, "版本清单已就绪", 1, 1)

	// 阶段 2：版本描述文件 —— 下载到 versions/<id>/<id>.json 再解析。
	versionDir := filepath.Join(i.GameDir, "versions", entry.ID)
	versionPath := filepath.Join(versionDir, entry.ID+".json")
	p.emit(StageVersion, "下载版本描述文件", 0, 1)
	if err := i.fetchWithFallback(ctx, entry.URL, versionPath, entry.SHA1, nil); err != nil {
		return fmt.Errorf("install: 下载版本 %q 的描述文件失败: %w", entry.ID, err)
	}
	version, err := readVersionJSON(versionPath)
	if err != nil {
		return err
	}
	p.emit(StageVersion, "版本描述文件已就绪", 1, 1)

	// 阶段 3：客户端 jar。
	if err := i.downloadClient(ctx, p, entry.ID, version); err != nil {
		return err
	}
	// 阶段 4：依赖库（按 rules 过滤）。
	if err := i.downloadLibraries(ctx, p, version); err != nil {
		return err
	}
	// 阶段 5：natives（下载分类器包并解压）。
	if err := i.installNatives(ctx, p, entry.ID, version); err != nil {
		return err
	}
	// 阶段 6：资源索引与资源对象。
	return i.downloadAssets(ctx, p, version)
}

// check 校验安装器的基本前提。
func (i *Installer) check() error {
	if i == nil {
		return errors.New("install: 安装器为空")
	}
	if strings.TrimSpace(i.GameDir) == "" {
		return errors.New("install: 未设置游戏目录")
	}
	if i.Fetcher == nil {
		return errors.New("install: 未设置下载器（Fetcher 为空）")
	}
	return nil
}

// downloadClient 下载 <GameDir>/versions/<id>/<id>.jar。
//
// 客户端 jar 是单个大文件，因此这一阶段的 Done/Total 用字节数，
// Fetcher 的字节进度会直接透传给调用方（同时计入聚合字节与速度，见 meter.go）。
func (i *Installer) downloadClient(ctx context.Context, p *progressEmitter, id string, v versionJSON) error {
	dl := v.Downloads.Client
	if dl.URL == "" {
		return fmt.Errorf("install: 版本 %q 的描述文件里没有客户端下载地址", id)
	}
	dest := filepath.Join(i.GameDir, "versions", id, id+".jar")
	p.addTotal(dest, dl.Size)
	p.emit(StageClient, "下载客户端 jar", 0, dl.Size)
	var lastTotal int64
	err := i.fetchWithFallback(ctx, dl.URL, dest, dl.SHA1, p.progress(func(done, total int64) {
		if total <= 0 {
			total = dl.Size
		}
		lastTotal = total
		p.emit(StageClient, "下载客户端 jar", done, total)
	}))
	if err != nil {
		return fmt.Errorf("install: 下载客户端 jar 失败: %w", err)
	}
	// 收尾使用已知的文件大小：优先版本 JSON 里的 size，其次下载器报告的大小，
	// 都取不到时才退回 1/1，避免进度条停在 0/0。
	done, total := dl.Size, dl.Size
	if total <= 0 && lastTotal > 0 {
		done, total = lastTotal, lastTotal
	}
	if total <= 0 {
		done, total = 1, 1
	}
	p.emit(StageClient, "客户端 jar 已就绪", done, total)
	return nil
}

// downloadLibraries 按 rules 过滤后并发下载每个 downloads.artifact。
//
// 文件之间并发（worker 数对齐 HMCL FetchTask.DEFAULT_CONCURRENCY），文件内部的分片
// 并发归下载引擎；任一文件失败就取消其余任务并返回第一个错误。
func (i *Installer) downloadLibraries(ctx context.Context, p *progressEmitter, v versionJSON) error {
	plan, err := i.libraryPlan(v)
	if err != nil {
		return err
	}
	total := int64(len(plan))
	if total == 0 {
		p.emit(StageLibraries, "无需下载依赖库", 0, 0)
		return nil
	}
	// 计划内的库都是要下的：先按 artifact 的 size 累计聚合总量（按目标路径去重，
	// 见 meter.addTotal）。
	for _, item := range plan {
		p.addTotal(item.dest, item.size)
	}
	if err := downloadAll(ctx, plan, func(ctx context.Context, _ int, item libraryDownload) error {
		if err := i.fetchWithFallback(ctx, item.url, item.dest, item.sha1, p.progress(nil)); err != nil {
			return fmt.Errorf("install: 下载依赖库 %s 失败: %w", item.lib.Name, err)
		}
		p.advance(StageLibraries, "下载依赖库", total)
		return nil
	}); err != nil {
		return err
	}
	p.emit(StageLibraries, fmt.Sprintf("下载依赖库 %d/%d", total, total), total, total)
	return nil
}

// libraryDownload 是一个待下载的依赖库。
type libraryDownload struct {
	lib library
	// size 是 downloads.artifact 声明的文件大小（0 表示版本 JSON 没给），
	// 用来累计聚合下载总量 BytesTotal（见 meter.go）。
	size int64
	url  string
	sha1 string
	dest string
}

// libraryPlan 计算要下载的依赖库清单：先按 rules 过滤，再解析下载地址与本地路径。
//
// 三种写法（对齐 HMCL 的 Library.getRawDownloadInfo() / isNative()）：
//  1. 有 downloads.artifact → 下载 artifact（现代 1.19+ 的原生库也走这条：它的
//     artifact 分类器本身就是 natives-<平台>）；
//  2. 没有 artifact、但带 natives 映射或 downloads.classifiers → 「纯 natives 库」
//     （例如 1.7.10 的 org.lwjgl.lwjgl:lwjgl-platform:2.9.1），它根本没有 artifact
//     这个文件，按 Maven 坐标推断只会得到 404；这里跳过，交给 natives 阶段按当前平台的
//     分类器下载；
//  3. downloads 信息完全为空的老式库（legacy 只写了 name）→ 按 Maven 坐标推导，
//     走 libraries.minecraft.net（官方启动器也是这样做的）。
func (i *Installer) libraryPlan(v versionJSON) ([]libraryDownload, error) {
	root := filepath.Join(i.GameDir, "libraries")
	plan := make([]libraryDownload, 0, len(v.Libraries))
	for _, lib := range v.Libraries {
		if !rulesAllow(lib.Rules) {
			continue
		}
		var rel, url, sha1 string
		var size int64
		if art := lib.Downloads.Artifact; art != nil {
			rel, url, sha1, size = art.Path, art.URL, art.SHA1, art.Size
		} else if isPureNativesLibrary(lib) {
			continue
		}
		// OptiFine 相关库（optifine:OptiFine、optifine:launchwrapper-of 等）由 OptiFine
		// 安装流程生成，没有可下载的来源：本地缺失时不尝试去官方仓库下载（对齐 HMCL），
		// 由启动前的文件校验报出来。
		if url == "" && strings.TrimSpace(lib.URL) == "" && isOptiFineGroup(lib.Name) {
			continue
		}
		if rel == "" {
			rel = mavenPath(lib.Name)
		}
		if rel == "" {
			// 既没有 artifact.path 也没有可用的 Maven 坐标：没有可下载的内容。
			continue
		}
		// 没有 downloads.artifact 的库（Fabric / Quilt 的 profile）：摘要与大小写在
		// 库条目上，有就用来校验下载结果。
		if sha1 == "" {
			sha1 = strings.TrimSpace(lib.SHA1)
		}
		if size == 0 {
			size = lib.Size
		}
		url = libraryURL(lib, url, rel)
		dest, err := resolveUnder(root, rel)
		if err != nil {
			return nil, fmt.Errorf("install: 依赖库 %q 的路径 %q 非法: %w", lib.Name, rel, err)
		}
		plan = append(plan, libraryDownload{lib: lib, size: size, url: url, sha1: sha1, dest: dest})
	}
	return plan, nil
}

// isPureNativesLibrary 判断一条库是不是「纯 natives 库」：没有 downloads.artifact，
// 但带 natives 映射或 downloads.classifiers（对齐 HMCL Library.isNative()）。
//
// 这类库没有普通依赖库的 jar，只有当前平台分类器下的 natives 包，由 natives 阶段
// 负责下载与解压，libraries 阶段必须跳过它。
func isPureNativesLibrary(lib library) bool {
	if lib.Downloads.Artifact != nil {
		return false
	}
	return len(lib.Natives) > 0 || len(lib.Downloads.Classifiers) > 0
}

// libraryURL 决定一条库的下载地址：优先用下载信息里的 url，其次用库条目自身的
// url 基址拼 Maven 相对路径，都没有时退回官方 Maven 仓库。
func libraryURL(lib library, dlURL, rel string) string {
	if dlURL != "" {
		return dlURL
	}
	if base := strings.TrimSpace(lib.URL); base != "" {
		return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(rel, "/")
	}
	return DefaultLibraryBase + rel
}

// assetDownload 是一个待下载的资源对象。
type assetDownload struct {
	hash string
	// size 是资源索引里声明的对象大小（0 表示索引没给），用来累计 BytesTotal。
	size int64
	url  string
	dest string
}

// downloadAssets 下载日志配置与资源索引，再并发下载索引里的资源对象。
//
// 日志配置（版本 JSON 的 logging.client）与资源索引同属 assets/ 目录，因此合并在
// assets 阶段内完成，不额外增加阶段。
func (i *Installer) downloadAssets(ctx context.Context, p *progressEmitter, v versionJSON) error {
	if err := i.downloadLogConfig(ctx, p, v); err != nil {
		return err
	}
	idx := v.AssetIndex
	if idx.ID == "" || idx.URL == "" {
		// 极早期的版本或快照可能没有资源索引，此时跳过而非失败。
		p.emit(StageAssets, "该版本没有资源索引，跳过", 0, 0)
		return nil
	}
	indexPath, err := resolveUnder(filepath.Join(i.GameDir, "assets", "indexes"), idx.ID+".json")
	if err != nil {
		return fmt.Errorf("install: 资源索引 %q 的路径非法: %w", idx.ID, err)
	}
	p.emit(StageAssets, "下载资源索引", 0, 1)
	if err := i.fetchWithFallback(ctx, idx.URL, indexPath, idx.SHA1, nil); err != nil {
		return fmt.Errorf("install: 下载资源索引 %q 失败: %w", idx.ID, err)
	}
	index, err := readAssetIndex(indexPath)
	if err != nil {
		return err
	}

	// 同一个 hash 可能被多个资源名共用，去重后按 hash 排序，保证进度与顺序稳定。
	hashes := make([]string, 0, len(index.Objects))
	seen := make(map[string]struct{}, len(index.Objects))
	sizes := make(map[string]int64, len(index.Objects))
	for _, obj := range index.Objects {
		if _, ok := seen[obj.Hash]; ok {
			// 同一个 hash 的多条记录：size 取第一个非零值。
			if sizes[obj.Hash] == 0 {
				sizes[obj.Hash] = obj.Size
			}
			continue
		}
		seen[obj.Hash] = struct{}{}
		sizes[obj.Hash] = obj.Size
		hashes = append(hashes, obj.Hash)
	}
	sort.Strings(hashes)

	total := int64(len(hashes))
	if total == 0 {
		p.emit(StageAssets, "资源索引里没有资源对象", 1, 1)
		return nil
	}
	objectsRoot := filepath.Join(i.GameDir, "assets", "objects")
	// 先计算每个对象的本地路径：hash 与路径非法时整批报错，避免下载到一半才发现。
	plan := make([]assetDownload, 0, len(hashes))
	for _, hash := range hashes {
		if !validAssetHash(hash) {
			return fmt.Errorf("install: 资源对象的 hash %q 非法", hash)
		}
		rel := hash[:2] + "/" + hash
		dest, err := resolveUnder(objectsRoot, rel)
		if err != nil {
			return fmt.Errorf("install: 资源对象 %s 的路径非法: %w", hash, err)
		}
		plan = append(plan, assetDownload{hash: hash, size: sizes[hash], url: DefaultAssetBase + rel, dest: dest})
	}
	// 去重后的对象 size 之和计入聚合下载总量（虚拟资源重建是本地复制，不算）。
	for _, item := range plan {
		p.addTotal(item.dest, item.size)
	}
	// 资源对象通常有数千个且体积很小，串行下载时网络往返无法充分利用带宽；
	// 因此按去重后的 hash 并发（对齐 HMCL GameAssetDownloadTask 的 runAll）。
	if err := downloadAll(ctx, plan, func(ctx context.Context, _ int, item assetDownload) error {
		if err := i.fetchWithFallback(ctx, item.url, item.dest, item.hash, p.progress(nil)); err != nil {
			return fmt.Errorf("install: 下载资源文件 %s 失败: %w", item.hash, err)
		}
		p.advance(StageAssets, "下载资源文件", total)
		return nil
	}); err != nil {
		return err
	}
	p.emit(StageAssets, fmt.Sprintf("下载资源文件 %d/%d", total, total), total, total)

	// 老版本（1.6 及更早）还要把资源按原文件名摊开成虚拟资源目录。
	if index.Virtual || index.MapToResources {
		if err := i.rebuildVirtualAssets(ctx, p, index, idx.ID); err != nil {
			return err
		}
	}
	return nil
}

// downloadLogConfig 下载版本 JSON 的 logging.client 指定的日志配置文件。
//
// 配置文件落到 assets/log_configs/<file.id>；没有 logging 段的版本（1.6 及更早）直接跳过。
func (i *Installer) downloadLogConfig(ctx context.Context, p *progressEmitter, v versionJSON) error {
	info, ok := clientLogConfig(v)
	if !ok {
		return nil
	}
	if info.File.URL == "" {
		return fmt.Errorf("install: 版本描述文件里的日志配置 %q 缺少下载地址", info.File.ID)
	}
	dest, err := logConfigDest(i.GameDir, info)
	if err != nil {
		return err
	}
	p.addTotal(dest, info.File.Size)
	p.emit(StageAssets, "下载日志配置", 0, 1)
	if err := i.fetchWithFallback(ctx, info.File.URL, dest, info.File.SHA1, p.progress(nil)); err != nil {
		return fmt.Errorf("install: 下载日志配置 %s 失败: %w", info.File.ID, err)
	}
	p.emit(StageAssets, "日志配置已就绪", 1, 1)
	return nil
}

// rebuildVirtualAssets 重建老版本（1.6 及更早）需要的虚拟资源目录。
//
// 索引里 virtual 或 map_to_resources 为真时，资源对象要从
// assets/objects/<xx>/<hash> 按资源名（索引里的 name，原样当相对路径）复制到：
//
//	<GameDir>/assets/virtual/<assetIndex.id>/<资源名>
//	<GameDir>/resources/<资源名>            （仅 map_to_resources 为真时）
//
// 目标已是普通文件时跳过（对齐 HMCL），重复安装不会反复覆盖；非 virtual
// 索引不会创建 virtual 目录。资源名同样走 resolveUnder，防止索引里的 name 穿越。
func (i *Installer) rebuildVirtualAssets(ctx context.Context, p *progressEmitter, index assetIndexFile, indexID string) error {
	if len(index.Objects) == 0 {
		return nil
	}
	names := make([]string, 0, len(index.Objects))
	for name := range index.Objects {
		names = append(names, name)
	}
	sort.Strings(names)

	objectsRoot := filepath.Join(i.GameDir, "assets", "objects")
	virtualRoot, err := resolveUnder(filepath.Join(i.GameDir, "assets", "virtual"), indexID)
	if err != nil {
		return fmt.Errorf("install: 虚拟资源目录 %q 的路径非法: %w", indexID, err)
	}
	resourcesRoot := filepath.Join(i.GameDir, "resources")

	total := int64(len(names))
	// 进度已到 total/total，此处仅更新文案，不回退进度。
	p.emit(StageAssets, "重建虚拟资源", total, total)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		obj := index.Objects[name]
		if !validAssetHash(obj.Hash) {
			return fmt.Errorf("install: 资源对象的 hash %q 非法", obj.Hash)
		}
		src, err := resolveUnder(objectsRoot, obj.Hash[:2]+"/"+obj.Hash)
		if err != nil {
			return fmt.Errorf("install: 资源对象 %s 的路径非法: %w", obj.Hash, err)
		}
		dst, err := resolveUnder(virtualRoot, name)
		if err != nil {
			return fmt.Errorf("install: 资源名 %q 非法: %w", name, err)
		}
		if err := copyFileIfMissing(src, dst); err != nil {
			return fmt.Errorf("install: 重建虚拟资源 %s 失败: %w", name, err)
		}
		if !index.MapToResources {
			continue
		}
		dst, err = resolveUnder(resourcesRoot, name)
		if err != nil {
			return fmt.Errorf("install: 资源名 %q 非法: %w", name, err)
		}
		if err := copyFileIfMissing(src, dst); err != nil {
			return fmt.Errorf("install: 重建虚拟资源 %s 失败: %w", name, err)
		}
	}
	p.emit(StageAssets, fmt.Sprintf("重建虚拟资源 %d/%d", total, total), total, total)
	return nil
}

// copyFileIfMissing 把 src 复制到 dst；dst 已是普通文件时跳过（对齐 HMCL）。
func copyFileIfMissing(src, dst string) error {
	if info, err := os.Stat(dst); err == nil && info.Mode().IsRegular() {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// progressEmitter 把阶段进度转发给调用方；onProgress 为 nil 时全部丢弃。
//
// 多文件阶段（库、natives、资源）会从多个 worker goroutine 并发上报，速度采样
// goroutine 也会并发补发周期事件，所以这里加锁：既保证转发串行（onProgress 不必
// 自己保证并发安全），也保证「已完成数」的递增顺序与事件顺序一致（前端进度条不会
// 往回跳）。
//
// 每条事件都会带上 meter 当前的聚合字节与速度（BytesDone / BytesTotal / Speed），
// 因此调用方始终看到「此刻」的累计值。
type progressEmitter struct {
	version string
	fn      func(StageProgress)
	meter   *meter

	mu    sync.Mutex
	stage string // 多文件阶段当前所在的阶段：换阶段时把 done 归零
	done  int64  // 多文件阶段的已完成数（只增不减）

	// 最近一次上报的阶段与数值：周期采样事件复用它（速度刷新时阶段与 Done/Total
	// 不变，前端看到的还是「当前阶段」）。
	lastStage   string
	lastMessage string
	lastDone    int64
	lastTotal   int64
}

// emit 上报一次进度。
func (e *progressEmitter) emit(stage, message string, done, total int64) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.forward(stage, message, done, total)
}

// advance 上报多文件阶段的「又完成一个」：序号在锁内自增，所以并发 worker 报出的
// 序号严格递增，文案形如「下载依赖库 3/12」。
func (e *progressEmitter) advance(stage, label string, total int64) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stage != stage {
		e.stage = stage
		e.done = 0
	}
	if e.done < total {
		e.done++
	}
	e.forward(stage, fmt.Sprintf("%s %d/%d", label, e.done, total), e.done, total)
}

// finish 上报安装完成：先清零速度窗口（收尾后已无下载，速度归零），再发送最后一条。
func (e *progressEmitter) finish() {
	e.finishWith("安装完成")
}

// finishWith 用给定文案上报收尾事件（StageDone）。
func (e *progressEmitter) finishWith(message string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.meter != nil {
		e.meter.clearSpeed()
	}
	e.forward(StageDone, message, 1, 1)
}

// addTotal 累计计划内下载文件的字节数（BytesTotal），见 meter.addTotal。
func (e *progressEmitter) addTotal(dest string, size int64) {
	if e == nil || e.meter == nil {
		return
	}
	e.meter.addTotal(dest, size)
}

// progress 返回「计量 + 转发」用的字节进度回调：每次 Fetch 都要拿一个新的包装
// （按文件记录上一次 done 才能算出增量），所以这里是方法而不是一次性字段。
//
// onProgress 为 nil 时只计量、不上报（多文件阶段按文件个数汇报进度）。
func (e *progressEmitter) progress(onProgress func(done, total int64)) func(done, total int64) {
	if e == nil || e.meter == nil {
		if onProgress == nil {
			return noProgress
		}
		return onProgress
	}
	return e.meter.wrap(onProgress)
}

// tick 采样一次 1 秒窗口的速度，并主动补发一条「当前阶段」的事件。
//
// 对齐 HMCL FetchTask.SPEED_EVENT：下载速度是每秒 fire 一次的独立事件，与文件
// 是否完成无关。前端因此即使没有新文件完成，也能看到速度刷新；没有新字节的窗口
// speed 就是 0。
func (e *progressEmitter) tick() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.meter != nil {
		e.meter.sample()
	}
	if e.fn == nil || e.lastStage == "" {
		return
	}
	e.forward(e.lastStage, e.lastMessage, e.lastDone, e.lastTotal)
}

// startTicker 起一个每 speedSampleInterval 采样速度并补发周期事件的 goroutine。
//
// 返回的 stop 会等 goroutine 真正退出（幂等，可重复调用）：安装结束 / 失败 /
// 取消都必须停掉它，保证 InstallVersion 返回后不会再有 emit，也不遗留 goroutine。
func (e *progressEmitter) startTicker() (stop func()) {
	quit := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		ticker := time.NewTicker(speedSampleInterval)
		defer ticker.Stop()
		for {
			select {
			case <-quit:
				return
			case <-ticker.C:
				e.tick()
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(quit)
			<-exited
		})
	}
}

// forward 在持锁状态下把事件交给调用方，并自动带上当前的聚合字节与速度。
func (e *progressEmitter) forward(stage, message string, done, total int64) {
	e.lastStage, e.lastMessage, e.lastDone, e.lastTotal = stage, message, done, total
	if e.fn == nil {
		return
	}
	var bytesDone, bytesTotal, speed int64
	if e.meter != nil {
		bytesDone, bytesTotal, speed = e.meter.snapshot()
	}
	e.fn(StageProgress{
		Version:    e.version,
		Stage:      stage,
		Message:    message,
		Done:       done,
		Total:      total,
		BytesDone:  bytesDone,
		BytesTotal: bytesTotal,
		Speed:      speed,
	})
}
