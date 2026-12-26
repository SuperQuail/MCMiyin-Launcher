package install

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxInheritDepth 是 inheritsFrom 继承链的深度上限，与 internal/launch 保持一致，
// 防止环形继承让补全流程挂起。
const maxInheritDepth = 16

// RepairVersion 检查已安装实例的本地文件并按需补全缺失或损坏的部分：
// 版本描述文件（缺失时从版本清单补）、客户端 jar、依赖库、natives 包、日志配置、
// 资源索引、资源对象（含旧版虚拟资源）。
//
// integrityCheck 为 false 时只检查文件存在与已知大小；为 true 时额外做 sha1 校验。
// 进度事件的 Stage / Message / Done / Total / BytesDone / BytesTotal / Speed 与
// InstallVersion 同构，Stage 依次可能为 manifest、version、client、libraries、
// natives、assets、done（仅实际发生补全的阶段才发）。
//
// natives 包只下载不解压，解压由启动流程负责。任意阶段 ctx 被取消都立即返回
// ctx.Err()；其它错误带中文上下文，已补全的文件会保留，再次调用即可续补。
func (i *Installer) RepairVersion(ctx context.Context, versionID string, integrityCheck bool, onProgress func(StageProgress)) error {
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

	// 一次补全一份计量器：聚合字节与速度不跨次复用。
	p := &progressEmitter{version: id, fn: onProgress, meter: newMeter()}
	stopTicker := p.startTicker()
	defer stopTicker()

	s := &repairSession{inst: i, p: p, integrityCheck: integrityCheck}

	chain, err := s.loadChain(ctx, id)
	if err != nil {
		return err
	}
	root := chain[len(chain)-1]

	if err := s.repairClientJar(ctx, id, root.id, chain); err != nil {
		return err
	}
	libraries := mergeRepairLibraries(chain)
	if err := s.repairLibraries(ctx, libraries); err != nil {
		return err
	}
	if err := s.repairNatives(ctx, libraries); err != nil {
		return err
	}
	if err := s.repairAssets(ctx, chain); err != nil {
		return err
	}

	// 先停掉速度采样（收尾后不再补发周期事件），再发最后一条。
	stopTicker()
	if s.repaired > 0 {
		p.finishWith(fmt.Sprintf("游戏文件已就绪（补全 %d 个文件）", s.repaired))
	} else {
		p.finishWith("游戏文件完整")
	}
	return nil
}

// repairSession 汇总一次补全的上下文：安装器、进度转发、校验强度与补全计数。
type repairSession struct {
	inst *Installer
	p    *progressEmitter
	// integrityCheck 为 true 时除存在性与大小外还校验 sha1。
	integrityCheck bool
	// repaired 是本次补全的文件个数，用于收尾文案。
	repaired int64
}

// addRepaired 累计补全的文件个数（只在主 goroutine 里调用）。
func (s *repairSession) addRepaired(n int64) {
	if n > 0 {
		s.repaired += n
	}
}

// repairChainEntry 是继承链上的一环：目录名（版本 id）与解析后的版本描述。
type repairChainEntry struct {
	id      string
	version versionJSON
}

// loadChain 沿 inheritsFrom 加载整条继承链，返回「子在前、根在后」的列表。
//
// 每一环的版本描述文件缺失时都尝试从版本清单补全（清单只拉取一次）；
// 环形继承、超过深度上限、JSON 解析失败都返回带中文说明的错误。
func (s *repairSession) loadChain(ctx context.Context, id string) ([]repairChainEntry, error) {
	versionsDir := filepath.Join(s.inst.GameDir, "versions")
	chain := make([]repairChainEntry, 0, 4)
	seen := make(map[string]bool, 4)
	var manifest *manifestFile

	cur := id
	for depth := 0; ; depth++ {
		if depth >= maxInheritDepth {
			return nil, fmt.Errorf("install: 版本 %q 的继承链超过 %d 层，可能存在环形继承，请检查版本描述文件", id, maxInheritDepth)
		}
		if seen[cur] {
			return nil, fmt.Errorf("install: 版本 %q 的 inheritsFrom 存在环形继承（重新指向 %q），请检查版本描述文件", id, cur)
		}
		seen[cur] = true

		v, err := s.readVersion(ctx, versionsDir, cur, &manifest)
		if err != nil {
			return nil, err
		}
		chain = append(chain, repairChainEntry{id: cur, version: v})

		parent := strings.TrimSpace(v.InheritsFrom)
		if parent == "" {
			break
		}
		cur = parent
	}
	return chain, nil
}

// readVersion 读取实例的版本描述文件；文件不存在时从版本清单补全。
func (s *repairSession) readVersion(ctx context.Context, versionsDir, id string, manifest **manifestFile) (versionJSON, error) {
	if path, ok := versionJSONPath(versionsDir, id); ok {
		return readVersionJSON(path)
	}
	path := filepath.Join(versionsDir, id, id+".json")
	if err := s.fetchVersionFile(ctx, id, path, manifest); err != nil {
		return versionJSON{}, err
	}
	return readVersionJSON(path)
}

// versionJSONPath 定位实例的版本描述文件：优先 <id>.json，否则取目录里唯一的
// *.json（与 internal/launch 的定位规则一致）。
func versionJSONPath(versionsDir, id string) (string, bool) {
	dir := filepath.Join(versionsDir, id)
	preferred := filepath.Join(dir, id+".json")
	if isRegularFile(preferred) {
		return preferred, true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	found := ""
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		if found != "" {
			// 有多个候选 JSON，无法确定版本描述文件是哪一个。
			return "", false
		}
		found = filepath.Join(dir, entry.Name())
	}
	return found, found != ""
}

// fetchVersionFile 从版本清单定位并下载版本描述文件到 dest。
func (s *repairSession) fetchVersionFile(ctx context.Context, id, dest string, manifest **manifestFile) error {
	if *manifest == nil {
		s.p.emit(StageManifest, "拉取版本清单", 0, 1)
		m, err := s.inst.fetchManifest(ctx)
		if err != nil {
			return err
		}
		s.p.emit(StageManifest, "版本清单已就绪", 1, 1)
		*manifest = &m
	}
	entry, ok := (*manifest).find(id)
	if !ok {
		return fmt.Errorf("install: 版本清单里找不到版本 %q，无法补全版本描述文件", id)
	}
	if entry.URL == "" {
		return fmt.Errorf("install: 版本清单里 %q 缺少描述文件下载地址", id)
	}
	s.p.emit(StageVersion, "补全版本描述文件", 0, 1)
	if err := s.inst.fetchWithFallback(ctx, entry.URL, dest, entry.SHA1, nil); err != nil {
		return fmt.Errorf("install: 自动补全版本 %q 的描述文件失败: %w", id, err)
	}
	s.p.emit(StageVersion, "版本描述文件已就绪", 1, 1)
	s.addRepaired(1)
	return nil
}

// mergeRepairLibraries 合并继承链上的 libraries：子在前、父在后，按
// group:artifact:classifier 去重（子优先，与 internal/launch 的合并语义一致）。
func mergeRepairLibraries(chain []repairChainEntry) []library {
	total := 0
	for _, entry := range chain {
		total += len(entry.version.Libraries)
	}
	if total == 0 {
		return nil
	}
	out := make([]library, 0, total)
	seen := make(map[string]bool, total)
	for _, entry := range chain {
		for _, lib := range entry.version.Libraries {
			key := libraryKey(lib)
			if key != "" {
				if seen[key] {
					continue
				}
				seen[key] = true
			}
			out = append(out, lib)
		}
	}
	return out
}

// libraryKey 取一条库的去重键：group:artifact[:classifier]（版本号不参与，
// 因此同一个库的多个版本只保留先出现的那条）。
func libraryKey(lib library) string {
	name := strings.TrimSpace(lib.Name)
	if name == "" {
		return ""
	}
	if at := strings.LastIndex(name, "@"); at >= 0 {
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return strings.TrimSpace(lib.Name)
	}
	key := parts[0] + ":" + parts[1]
	if len(parts) >= 4 && strings.TrimSpace(parts[3]) != "" {
		key += ":" + strings.TrimSpace(parts[3])
	}
	return key
}

// fileReady 判断本地文件是否已就位：必须是普通文件，声明了大小则大小一致，
// integrityCheck 为真且声明了 sha1 时还要求摘要一致。
func fileReady(path string, size int64, sha1Hex string, integrityCheck bool) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if size > 0 && info.Size() != size {
		return false
	}
	if !integrityCheck || sha1Hex == "" {
		return true
	}
	sum, err := fileSHA1(path)
	if err != nil {
		return false
	}
	return strings.EqualFold(sum, sha1Hex)
}

// jarReady 判断一个 jar 类文件（客户端 jar、依赖库 jar、natives 包）是否已就位。
//
// 在 fileReady 的基础上，integrityCheck 为真时额外校验 zip 结构：版本 JSON 里不少
// 老库没有声明 sha1，只比大小识别不出被截断或写坏的包。校验不通过就当作缺失，
// 由补全流程重新下载。
func jarReady(path string, size int64, sha1Hex string, integrityCheck bool) bool {
	if !fileReady(path, size, sha1Hex, integrityCheck) {
		return false
	}
	if !integrityCheck || !strings.EqualFold(filepath.Ext(path), ".jar") {
		return true
	}
	return zipIntact(path)
}

// maxZipVerifyBytes 是一次 zip 结构校验允许解压的总字节数。
//
// 校验只求「包结构完整、条目能读通」：中央目录与条目开头一定会检查，条目内容按
// 上面的预算顺序读满（读满即由 archive/zip 校验 CRC），预算用尽后只校验条目开头，
// 避免每次补全都把几十 MB 的客户端 jar 全量解压一遍。
const maxZipVerifyBytes = 4 << 20

// zipIntact 校验 zip 包结构完整：能打开（中央目录可解析）、每个条目都能读出内容。
func zipIntact(path string) bool {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer func() { _ = zr.Close() }()

	budget := int64(maxZipVerifyBytes)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !zipEntryReadable(f, &budget) {
			return false
		}
	}
	return true
}

// zipEntryReadable 读取一个条目：在预算内读满（顺带校验 CRC），超出预算时只读开头
// 若干字节，确认本地文件头与压缩流可用。budget 会按实际读出的字节数扣减。
func zipEntryReadable(f *zip.File, budget *int64) bool {
	rc, err := f.Open()
	if err != nil {
		return false
	}
	defer func() { _ = rc.Close() }()

	limit := int64(f.UncompressedSize64)
	if limit > *budget {
		limit = *budget
	}
	if limit < 1 {
		limit = 1
	}
	n, err := io.Copy(io.Discard, io.LimitReader(rc, limit))
	*budget -= n
	return err == nil
}

// isRegularFile 判断 path 是否是存在的普通文件。
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// clientCandidate 是客户端 jar 的一个候选：版本 id 与它的下载信息。
type clientCandidate struct {
	id   string
	info downloadInfo
}

// repairClientJar 检查客户端 jar 并按需补全。
//
// 候选顺序与启动时的解析一致：版本 JSON 的 jar 字段 → 实例自身的 <id>.jar →
// 继承链根版本的 <rootID>.jar；第一个已就位（或可下载）的候选即为启动时使用的那一个。
// 缺失、大小不符、或 integrityCheck 时 sha1 不符的客户端 jar 用 downloads.client 重新下载。
func (s *repairSession) repairClientJar(ctx context.Context, instanceID, rootID string, chain []repairChainEntry) error {
	instanceV := chain[0].version
	rootV := chain[len(chain)-1].version

	candidates := make([]clientCandidate, 0, 3)
	add := func(id string, info downloadInfo) {
		if !validVersionID(id) {
			return
		}
		for idx := range candidates {
			if candidates[idx].id == id {
				if candidates[idx].info.URL == "" {
					candidates[idx].info = info
				}
				return
			}
		}
		candidates = append(candidates, clientCandidate{id: id, info: info})
	}
	if jar := mergedJarField(chain); jar != "" {
		add(jar, downloadInfo{})
	}
	add(instanceID, instanceV.Downloads.Client)
	if rootID != instanceID {
		add(rootID, rootV.Downloads.Client)
	}

	for _, c := range candidates {
		dest := filepath.Join(s.inst.GameDir, "versions", c.id, c.id+".jar")
		exists := isRegularFile(dest)
		if exists && jarReady(dest, c.info.Size, c.info.SHA1, s.integrityCheck) {
			return nil
		}
		if c.info.URL == "" {
			if !exists {
				// 既没有文件也没有下载地址：交给下一个候选（与启动时的解析一致）。
				continue
			}
			return fmt.Errorf("install: 客户端 jar %q 已损坏，且版本描述文件里没有下载地址，请重新安装该版本", dest)
		}
		return s.downloadClientJar(ctx, c.id, dest, c.info)
	}
	return fmt.Errorf("install: 版本 %q 的描述文件里没有客户端下载地址，无法补全客户端 jar", instanceID)
}

// mergedJarField 取继承链上生效的 jar 字段（子版本优先，空值才用父版本）。
func mergedJarField(chain []repairChainEntry) string {
	for _, entry := range chain {
		if jar := strings.TrimSpace(entry.version.Jar); jar != "" {
			return jar
		}
	}
	return ""
}

// downloadClientJar 下载客户端 jar：字节进度透传给调用方并计入聚合字节。
func (s *repairSession) downloadClientJar(ctx context.Context, id, dest string, info downloadInfo) error {
	s.p.addTotal(dest, info.Size)
	s.p.emit(StageClient, "检查客户端 jar", 0, info.Size)
	var lastTotal int64
	err := s.inst.fetchWithFallback(ctx, info.URL, dest, info.SHA1, s.p.progress(func(done, total int64) {
		if total <= 0 {
			total = info.Size
		}
		lastTotal = total
		s.p.emit(StageClient, "补全客户端 jar", done, total)
	}))
	if err != nil {
		return fmt.Errorf("install: 自动补全客户端 jar 失败: %w", err)
	}
	// 收尾使用已知的文件大小：优先版本 JSON 里的 size，其次下载器报告的大小，
	// 都取不到时才退回 1/1。
	done, total := info.Size, info.Size
	if total <= 0 && lastTotal > 0 {
		done, total = lastTotal, lastTotal
	}
	if total <= 0 {
		done, total = 1, 1
	}
	s.p.emit(StageClient, "客户端 jar 已就绪", done, total)
	s.addRepaired(1)
	return nil
}

// repairLibraries 检查依赖库并按需并发补全缺失或损坏的 jar。
func (s *repairSession) repairLibraries(ctx context.Context, libraries []library) error {
	plan, err := s.inst.libraryPlan(versionJSON{Libraries: libraries})
	if err != nil {
		return err
	}
	missing := make([]libraryDownload, 0, len(plan))
	for _, item := range plan {
		if jarReady(item.dest, item.size, item.sha1, s.integrityCheck) {
			continue
		}
		missing = append(missing, item)
	}
	if len(missing) == 0 {
		return nil
	}
	total := int64(len(missing))
	for _, item := range missing {
		s.p.addTotal(item.dest, item.size)
	}
	s.p.emit(StageLibraries, "检查依赖库", 0, total)
	if err := downloadAll(ctx, missing, func(ctx context.Context, _ int, item libraryDownload) error {
		if err := s.inst.fetchWithFallback(ctx, item.url, item.dest, item.sha1, s.p.progress(nil)); err != nil {
			return fmt.Errorf("install: 自动补全依赖库 %s 失败: %w", item.lib.Name, err)
		}
		s.p.advance(StageLibraries, "补全依赖库", total)
		return nil
	}); err != nil {
		return err
	}
	s.p.emit(StageLibraries, fmt.Sprintf("补全依赖库 %d/%d", total, total), total, total)
	s.addRepaired(total)
	return nil
}

// repairNatives 检查当前平台的 natives 包并按需并发补全；解压交给启动流程。
func (s *repairSession) repairNatives(ctx context.Context, libraries []library) error {
	tasks, err := s.inst.nativesPlan(versionJSON{Libraries: libraries})
	if err != nil {
		return err
	}
	missing := make([]nativesTask, 0, len(tasks))
	for _, task := range tasks {
		if jarReady(task.dest, task.size, task.sha1, s.integrityCheck) {
			continue
		}
		missing = append(missing, task)
	}
	if len(missing) == 0 {
		return nil
	}
	total := int64(len(missing))
	for _, task := range missing {
		s.p.addTotal(task.dest, task.size)
	}
	s.p.emit(StageNatives, "检查本地库", 0, total)
	if err := downloadAll(ctx, missing, func(ctx context.Context, _ int, task nativesTask) error {
		if err := s.inst.fetchWithFallback(ctx, task.url, task.dest, task.sha1, s.p.progress(nil)); err != nil {
			return fmt.Errorf("install: 自动补全本地库 %s 失败: %w", task.lib.Name, err)
		}
		s.p.advance(StageNatives, "补全本地库", total)
		return nil
	}); err != nil {
		return err
	}
	s.p.emit(StageNatives, fmt.Sprintf("补全本地库 %d/%d", total, total), total, total)
	s.addRepaired(total)
	return nil
}

// repairAssets 检查日志配置、资源索引与资源对象并按需补全，老版本的虚拟资源一并重建。
//
// 资源索引 id 与下载信息取继承链上生效的 assetIndex（子版本优先，缺省用 assets 字段）；
// 日志配置取继承链上生效的 logging.client（子版本优先）。
func (s *repairSession) repairAssets(ctx context.Context, chain []repairChainEntry) error {
	if err := s.repairLogConfig(ctx, chain); err != nil {
		return err
	}
	idx, assetsField := mergedAssetIndex(chain)
	indexID := strings.TrimSpace(idx.ID)
	if indexID == "" {
		indexID = strings.TrimSpace(assetsField)
	}
	if indexID == "" {
		// 极早期版本或快照可能没有资源索引，此时跳过。
		return nil
	}
	indexPath, err := resolveUnder(filepath.Join(s.inst.GameDir, "assets", "indexes"), indexID+".json")
	if err != nil {
		return fmt.Errorf("install: 资源索引 %q 的路径非法: %w", indexID, err)
	}
	if !fileReady(indexPath, idx.Size, idx.SHA1, s.integrityCheck) {
		if idx.URL == "" {
			return fmt.Errorf("install: 资源索引 %q 缺失或已损坏，且版本描述文件里没有下载地址，请重新安装该版本", indexID)
		}
		s.p.emit(StageAssets, "补全资源索引", 0, 1)
		if err := s.inst.fetchWithFallback(ctx, idx.URL, indexPath, idx.SHA1, nil); err != nil {
			return fmt.Errorf("install: 自动补全资源索引 %q 失败: %w", indexID, err)
		}
		s.p.emit(StageAssets, "资源索引已就绪", 1, 1)
		s.addRepaired(1)
	}
	index, err := readAssetIndex(indexPath)
	if err != nil {
		return err
	}
	if err := s.repairAssetObjects(ctx, index); err != nil {
		return err
	}
	if index.Virtual || index.MapToResources {
		missing, err := s.virtualAssetsMissing(index, indexID)
		if err != nil {
			return err
		}
		if missing > 0 {
			if err := s.inst.rebuildVirtualAssets(ctx, s.p, index, indexID); err != nil {
				return err
			}
			s.addRepaired(int64(missing))
		}
	}
	return nil
}

// repairAssetObjects 检查资源对象并按需并发补全。
func (s *repairSession) repairAssetObjects(ctx context.Context, index assetIndexFile) error {
	// 同一个 hash 可能被多个资源名共用，去重后按 hash 排序，保证进度与顺序稳定。
	hashes := make([]string, 0, len(index.Objects))
	seen := make(map[string]struct{}, len(index.Objects))
	sizes := make(map[string]int64, len(index.Objects))
	for _, obj := range index.Objects {
		if _, ok := seen[obj.Hash]; ok {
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

	objectsRoot := filepath.Join(s.inst.GameDir, "assets", "objects")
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
		if fileReady(dest, sizes[hash], hash, s.integrityCheck) {
			continue
		}
		plan = append(plan, assetDownload{hash: hash, size: sizes[hash], url: DefaultAssetBase + rel, dest: dest})
	}
	if len(plan) == 0 {
		return nil
	}
	total := int64(len(plan))
	for _, item := range plan {
		s.p.addTotal(item.dest, item.size)
	}
	s.p.emit(StageAssets, "检查资源文件", 0, total)
	if err := downloadAll(ctx, plan, func(ctx context.Context, _ int, item assetDownload) error {
		if err := s.inst.fetchWithFallback(ctx, item.url, item.dest, item.hash, s.p.progress(nil)); err != nil {
			return fmt.Errorf("install: 自动补全资源文件 %s 失败: %w", item.hash, err)
		}
		s.p.advance(StageAssets, "补全资源文件", total)
		return nil
	}); err != nil {
		return err
	}
	s.p.emit(StageAssets, fmt.Sprintf("补全资源文件 %d/%d", total, total), total, total)
	s.addRepaired(total)
	return nil
}

// mergedAssetIndex 取继承链上生效的 assetIndex 与 assets 字段（子版本优先）。
func mergedAssetIndex(chain []repairChainEntry) (assetIndexInfo, string) {
	assets := ""
	for _, entry := range chain {
		if idx := entry.version.AssetIndex; strings.TrimSpace(idx.ID) != "" || strings.TrimSpace(idx.URL) != "" {
			return idx, entry.version.Assets
		}
		if assets == "" {
			assets = entry.version.Assets
		}
	}
	return assetIndexInfo{}, assets
}

// mergedLogConfig 取继承链上生效的日志配置（子版本优先）。
//
// 某个版本显式写了 logging 段就以它为准：LiteLoader 等加载器补丁会用空的 logging
// 段关闭官方日志配置（模组的日志格式会让 log4j 解析失败）。
func mergedLogConfig(chain []repairChainEntry) (loggingInfo, bool) {
	for _, entry := range chain {
		if entry.version.Logging == nil {
			continue
		}
		return clientLogConfig(entry.version)
	}
	return loggingInfo{}, false
}

// repairLogConfig 检查日志配置文件并按需补全。
//
// 与资源索引一样属于 assets/ 目录，进度归入 assets 阶段；没有 logging.client 的版本直接跳过。
// 日志配置缺失不影响游戏启动（游戏以默认 log4j 配置运行），因此下载失败不算补全失败：
// 离线时照常启动，等能联网时再补。
func (s *repairSession) repairLogConfig(ctx context.Context, chain []repairChainEntry) error {
	info, ok := mergedLogConfig(chain)
	if !ok {
		return nil
	}
	dest, err := logConfigDest(s.inst.GameDir, info)
	if err != nil {
		return err
	}
	if fileReady(dest, info.File.Size, info.File.SHA1, s.integrityCheck) {
		return nil
	}
	if info.File.URL == "" {
		return nil
	}
	s.p.addTotal(dest, info.File.Size)
	s.p.emit(StageAssets, "补全日志配置", 0, 1)
	if err := s.inst.fetchWithFallback(ctx, info.File.URL, dest, info.File.SHA1, s.p.progress(nil)); err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		s.p.emit(StageAssets, "日志配置未能补全", 1, 1)
		return nil
	}
	s.p.emit(StageAssets, "日志配置已就绪", 1, 1)
	s.addRepaired(1)
	return nil
}

// virtualAssetsMissing 统计老版本虚拟资源目录里还缺多少个目标文件（0 表示已齐全）。
func (s *repairSession) virtualAssetsMissing(index assetIndexFile, indexID string) (int, error) {
	if len(index.Objects) == 0 {
		return 0, nil
	}
	virtualRoot, err := resolveUnder(filepath.Join(s.inst.GameDir, "assets", "virtual"), indexID)
	if err != nil {
		return 0, fmt.Errorf("install: 虚拟资源目录 %q 的路径非法: %w", indexID, err)
	}
	resourcesRoot := filepath.Join(s.inst.GameDir, "resources")
	missing := 0
	for name := range index.Objects {
		dst, err := resolveUnder(virtualRoot, name)
		if err != nil {
			return 0, fmt.Errorf("install: 资源名 %q 非法: %w", name, err)
		}
		if !isRegularFile(dst) {
			missing++
			continue
		}
		if !index.MapToResources {
			continue
		}
		dst, err = resolveUnder(resourcesRoot, name)
		if err != nil {
			return 0, fmt.Errorf("install: 资源名 %q 非法: %w", name, err)
		}
		if !isRegularFile(dst) {
			missing++
		}
	}
	return missing, nil
}
