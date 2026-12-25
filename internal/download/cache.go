package download

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 缓存仓库的文件布局（对齐 HMCL CacheRepository）：
//
//	<cache 根>/etag.json            按 URL 记录的校验器与对象索引
//	<cache 根>/SHA1/<前两位>/<sha1>  按内容寻址的对象文件（BMCLAPI 的 x-bmclapi-hash 复用同一份）
const (
	cacheIndexName   = "etag.json"
	cacheIndexVer    = 1
	cacheObjectAlg   = "SHA1"
	cacheShardLen    = 2
	cacheDirPerm     = 0o755
	cacheFilePerm    = 0o644
	maxCacheBodySize = 8 << 20
	// cacheControlNoCache 匹配 Cache-Control 里表示「必须重新校验」的指令。
	cacheControlNoCache = "no-cache"
)

// CacheEntry 是缓存索引里的一条记录：某个 URL 的响应校验器与内容对象。
//
// 同一条记录同时承载两件事：
//   - 该 URL 上次响应的 ETag / Last-Modified，用于发条件请求；
//   - 该 URL 上次响应体的缓存对象（按 sha1 存放的文件），304 时直接复用。
type CacheEntry struct {
	// URL 是缓存键：原始地址去掉片段（#...），保留查询串。
	URL string `json:"url"`
	// ETag 是上次响应给出的 ETag 原值（含引号）。
	ETag string `json:"etag,omitempty"`
	// Hash 是内容对象的 sha1（小写十六进制）。
	Hash string `json:"hash,omitempty"`
	// LastModified 是上次响应给出的 Last-Modified 原值。
	LastModified string `json:"last_modified,omitempty"`
	// ContentType 是上次响应的 Content-Type。
	ContentType string `json:"content_type,omitempty"`
	// Expires 是「无需重新校验即可直接使用」的到期时刻（unix 毫秒），0 表示每次都要校验。
	Expires int64 `json:"expires,omitempty"`
}

// fresh 判断这条缓存是否还在新鲜期内（可以直接使用而不必重新校验）。
func (e CacheEntry) fresh(now time.Time) bool {
	return e.Expires > 0 && now.UnixMilli() < e.Expires
}

// cacheIndex 是 etag.json 的内容。
type cacheIndex struct {
	Version int          `json:"version"`
	Entries []CacheEntry `json:"entries"`
}

// CacheRepository 是持久化的 HTTP 缓存：按 URL 记录响应校验器与内容对象，
// 支持条件请求（If-None-Match / If-Modified-Since）与按 sha1 复用对象文件。
//
// 同一目录在进程内只对应一个实例（见 NewCacheRepository），因此下载管理器、
// 加载器元数据客户端与内容接口共用同一份索引，不会互相覆盖。
type CacheRepository struct {
	dir string

	mu      sync.Mutex
	entries map[string]CacheEntry
	// indexMod 是最近一次加载或写入 etag.json 时的修改时间（unix 毫秒），
	// 用于发现其它进程写入的索引变更。
	indexMod int64
	loaded   bool
}

// 进程内的仓库表：同一目录只建一个实例。
var (
	cacheReposMu sync.Mutex
	cacheRepos   = map[string]*CacheRepository{}
)

// 缺省缓存仓库：modloader 等未被显式注入仓库的客户端使用它。
var (
	defaultCacheMu sync.RWMutex
	defaultCache   *CacheRepository
)

// NewCacheRepository 返回指向 dir 的缓存仓库。
//
// dir 是缓存根目录（索引与对象文件都放在它下面），通常取 <dataDir>/cache。
// 同一目录在进程内共享同一个实例；dir 为空时返回 nil（不缓存）。
func NewCacheRepository(dir string) *CacheRepository {
	d := strings.TrimSpace(dir)
	if d == "" {
		return nil
	}
	abs, err := filepath.Abs(d)
	if err != nil {
		abs = d
	}
	key := filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}

	cacheReposMu.Lock()
	defer cacheReposMu.Unlock()
	if repo, ok := cacheRepos[key]; ok {
		return repo
	}
	repo := &CacheRepository{dir: filepath.Clean(abs), entries: map[string]CacheEntry{}}
	cacheRepos[key] = repo
	return repo
}

// SetDefaultCache 设置缺省缓存仓库（nil 表示取消缺省缓存）。
func SetDefaultCache(repo *CacheRepository) {
	defaultCacheMu.Lock()
	defaultCache = repo
	defaultCacheMu.Unlock()
}

// DefaultCache 返回缺省缓存仓库；未设置时为 nil。
func DefaultCache() *CacheRepository {
	defaultCacheMu.RLock()
	repo := defaultCache
	defaultCacheMu.RUnlock()
	return repo
}

// ConfigureCache 以 dir 为缓存根目录建立（或复用）仓库并设为缺省缓存，
// 供未显式注入仓库的元数据客户端使用。
func ConfigureCache(dir string) *CacheRepository {
	repo := NewCacheRepository(dir)
	SetDefaultCache(repo)
	return repo
}

// Dir 返回缓存根目录。
func (r *CacheRepository) Dir() string {
	if r == nil {
		return ""
	}
	return r.dir
}

// indexFile 返回索引文件路径。
func (r *CacheRepository) indexFile() string {
	return filepath.Join(r.dir, cacheIndexName)
}

// objectPath 返回某个 sha1 对应的对象文件路径。
func (r *CacheRepository) objectPath(hash string) string {
	h := strings.ToLower(strings.TrimSpace(hash))
	return filepath.Join(r.dir, cacheObjectAlg, h[:cacheShardLen], h)
}

// isSHA1Hex 判断字符串是不是 40 位十六进制摘要。
func isSHA1Hex(value string) bool {
	if len(value) != 40 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// cacheKeyOf 返回 URL 的缓存键：去掉片段，保留查询串。
//
// 查询串参与缓存键，因此「搜索词不同」「筛选条件不同」的请求天然是不同的缓存项。
func cacheKeyOf(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return ""
	}
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

// copyFileAtomic 把 src 复制成 dst（同目录临时文件 + rename），目标已存在时覆盖。
func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, cacheDirPerm); err != nil {
		return fmt.Errorf("创建目录 %s 失败: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(dst)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("复制文件失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("刷盘临时文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Chmod(tmpName, cacheFilePerm); err != nil {
		return fmt.Errorf("设置文件权限失败: %w", err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return fmt.Errorf("替换文件 %s 失败: %w", dst, err)
	}
	return nil
}

// load 读取索引文件；文件缺失或内容损坏都当作空索引。
func (r *CacheRepository) load() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadLocked()
}

// loadLocked 在找不到索引时读取磁盘上的索引。调用方必须持有 r.mu。
func (r *CacheRepository) loadLocked() {
	if r.loaded {
		return
	}
	r.loaded = true
	r.entries = map[string]CacheEntry{}

	path := r.indexFile()
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	r.indexMod = info.ModTime().UnixMilli()
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return
	}
	var idx cacheIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return
	}
	for _, entry := range idx.Entries {
		if entry.URL == "" {
			continue
		}
		r.entries[entry.URL] = entry
	}
}

// sync 在磁盘上的索引被其它进程改写后重新加载。调用方必须持有 r.mu。
func (r *CacheRepository) syncLocked() {
	r.loadLocked()
	info, err := os.Stat(r.indexFile())
	if err != nil {
		return
	}
	mod := info.ModTime().UnixMilli()
	if mod == r.indexMod {
		return
	}
	r.indexMod = mod
	data, rerr := os.ReadFile(r.indexFile())
	if rerr != nil || len(data) == 0 {
		return
	}
	var idx cacheIndex
	if json.Unmarshal(data, &idx) != nil {
		return
	}
	merged := make(map[string]CacheEntry, len(idx.Entries))
	for _, entry := range idx.Entries {
		if entry.URL == "" {
			continue
		}
		merged[entry.URL] = entry
	}
	for key, entry := range r.entries {
		if cur, ok := merged[key]; !ok || cur.Hash == "" {
			merged[key] = entry
		}
	}
	r.entries = merged
}

// saveLocked 把索引原子写回磁盘。调用方必须持有 r.mu。
func (r *CacheRepository) saveLocked() {
	idx := cacheIndex{Version: cacheIndexVer, Entries: make([]CacheEntry, 0, len(r.entries))}
	for _, entry := range r.entries {
		idx.Entries = append(idx.Entries, entry)
	}
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return
	}
	if err := writeFileAtomic(r.indexFile(), data); err != nil {
		return
	}
	if info, err := os.Stat(r.indexFile()); err == nil {
		r.indexMod = info.ModTime().UnixMilli()
	}
}

// Lookup 返回某个 URL 的缓存记录；记录缺失或对应对象文件已不在时返回 ok=false。
func (r *CacheRepository) Lookup(rawURL string) (CacheEntry, bool) {
	if r == nil {
		return CacheEntry{}, false
	}
	key := cacheKeyOf(rawURL)
	if key == "" {
		return CacheEntry{}, false
	}
	r.mu.Lock()
	r.syncLocked()
	entry, ok := r.entries[key]
	r.mu.Unlock()
	if !ok || !isSHA1Hex(entry.Hash) {
		return CacheEntry{}, false
	}
	if _, err := os.Stat(r.objectPath(entry.Hash)); err != nil {
		return CacheEntry{}, false
	}
	return entry, true
}

// Object 返回内容与 hash 一致的对象文件路径；文件不存在或内容被改写时返回 ok=false。
func (r *CacheRepository) Object(hash string) (string, bool) {
	if r == nil || !isSHA1Hex(hash) {
		return "", false
	}
	path := r.objectPath(hash)
	sum, _, err := hashFileSHA1(path)
	if err != nil || !strings.EqualFold(sum, hash) {
		return "", false
	}
	return path, true
}

// PutObject 写入一份缓存对象（按内容 sha1 存放）；对象已存在时直接返回。
func (r *CacheRepository) PutObject(data []byte) (string, string, error) {
	if r == nil {
		return "", "", errors.New("缓存仓库不可用")
	}
	sum := sha1.Sum(data)
	hash := hex.EncodeToString(sum[:])
	path := r.objectPath(hash)
	if _, err := os.Stat(path); err == nil {
		return hash, path, nil
	}
	if err := writeFileAtomic(path, data); err != nil {
		return "", "", err
	}
	return hash, path, nil
}

// PutObjectFile 把已有文件按 sha1 存成缓存对象；hash 为空时现算。
func (r *CacheRepository) PutObjectFile(src, hash string) (string, error) {
	if r == nil {
		return "", errors.New("缓存仓库不可用")
	}
	h := strings.ToLower(strings.TrimSpace(hash))
	if !isSHA1Hex(h) {
		sum, _, err := hashFileSHA1(src)
		if err != nil {
			return "", err
		}
		h = sum
	}
	path := r.objectPath(h)
	if _, err := os.Stat(path); err == nil {
		return h, nil
	}
	if err := copyFileAtomic(src, path); err != nil {
		return "", err
	}
	return h, nil
}

// Invalidate 删除某个 URL 的索引记录（对象文件保留，可能被别的 URL 共用）。
func (r *CacheRepository) Invalidate(rawURL string) {
	if r == nil {
		return
	}
	key := cacheKeyOf(rawURL)
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.syncLocked()
	if _, ok := r.entries[key]; !ok {
		return
	}
	delete(r.entries, key)
	r.saveLocked()
}

// Clean 清空缓存：删掉缓存目录下的索引与对象文件，目录本身保留。
//
// 对齐 HMCL 下载设置页的「清除缓存目录」（FileUtils.cleanDirectoryQuietly 作用于
// <gameDir>/cache）。清空后需要重新建立索引（entries 清成空 map），不影响正在
// 进行的下载：它们只持有自己的暂存文件与 HTTP 连接，不再读这个索引。
func (r *CacheRepository) Clean() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	dir := r.Dir()
	if dir == "" {
		return nil
	}
	r.entries = map[string]CacheEntry{}
	r.indexMod = 0
	r.loaded = true

	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("读取缓存目录 %q 失败: %w", dir, err)
	}
	var firstErr error
	for _, entry := range entries {
		target := filepath.Join(dir, entry.Name())
		if err := os.RemoveAll(target); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return fmt.Errorf("清空缓存目录 %q 失败: %w", dir, firstErr)
	}
	return nil
}

// ConditionalHeaders 返回某个 URL 的条件请求头：有 ETag 时用 If-None-Match，
// 否则用 If-Modified-Since。没有可用的校验器时返回 nil。
func (r *CacheRepository) ConditionalHeaders(rawURL string) http.Header {
	entry, ok := r.Lookup(rawURL)
	if !ok {
		return nil
	}
	header := http.Header{}
	switch {
	case strings.TrimSpace(entry.ETag) != "":
		header.Set("If-None-Match", entry.ETag)
	case strings.TrimSpace(entry.LastModified) != "":
		header.Set("If-Modified-Since", entry.LastModified)
	default:
		return nil
	}
	return header
}

// Store 记录一次成功响应的校验器与响应体。响应体超过 maxCacheBodySize、
// Cache-Control 声明 no-store，或既没有校验器也没有新鲜期时不做缓存。
func (r *CacheRepository) Store(rawURL string, header http.Header, data []byte) {
	if r == nil || len(data) > maxCacheBodySize {
		return
	}
	key := cacheKeyOf(rawURL)
	if key == "" || header == nil {
		return
	}
	control := strings.ToLower(strings.Join(header.Values("Cache-Control"), ","))
	if strings.Contains(control, "no-store") {
		return
	}
	etag := strings.TrimSpace(header.Get("ETag"))
	lastModified := strings.TrimSpace(header.Get("Last-Modified"))
	expires, fresh := cacheExpiry(header, control)
	if !fresh && etag == "" && lastModified == "" {
		return
	}

	hash, _, err := r.PutObject(data)
	if err != nil {
		return
	}

	entry := CacheEntry{
		URL:          key,
		ETag:         etag,
		Hash:         hash,
		LastModified: lastModified,
		ContentType:  header.Get("Content-Type"),
		Expires:      expires,
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.syncLocked()
	old, hadOld := r.entries[key]
	r.entries[key] = entry
	r.saveLocked()
	// 内容变了就清掉不再被任何 URL 引用的旧对象，避免缓存目录无限增长。
	if hadOld && !strings.EqualFold(old.Hash, hash) {
		r.removeUnreferencedLocked(old.Hash)
	}
}

// removeUnreferencedLocked 在没有任何索引记录引用该摘要时删除对象文件。
// 调用方必须持有 r.mu。
func (r *CacheRepository) removeUnreferencedLocked(hash string) {
	if !isSHA1Hex(hash) {
		return
	}
	for _, entry := range r.entries {
		if strings.EqualFold(entry.Hash, hash) {
			return
		}
	}
	_ = os.Remove(r.objectPath(hash))
}

// cacheExpiry 按 Cache-Control / Expires 计算缓存的新鲜期截止时刻。
//
// 第二个返回值为 true 表示响应给出了明确的正数 max-age。no-cache 与无法解析的
// 取值都按「每次重新校验」处理（截止时刻为 0）。
func cacheExpiry(header http.Header, control string) (int64, bool) {
	if strings.Contains(control, cacheControlNoCache) {
		return 0, false
	}
	for _, part := range strings.Split(control, ",") {
		directive := strings.TrimSpace(part)
		value, found := strings.CutPrefix(directive, "max-age=")
		if !found {
			continue
		}
		seconds, err := strconv.Atoi(strings.Trim(strings.TrimSpace(value), `"`))
		if err != nil || seconds <= 0 {
			return 0, false
		}
		return time.Now().Add(time.Duration(seconds) * time.Second).UnixMilli(), true
	}
	if raw := strings.TrimSpace(header.Get("Expires")); raw != "" {
		if when, err := http.ParseTime(raw); err == nil && when.After(time.Now()) {
			return when.UnixMilli(), false
		}
	}
	return 0, false
}

// Do 发出 GET 请求并在有缓存时做条件请求。
//
// 行为对齐 HMCL FetchTask 的缓存路径：
//   - 缓存仍在新鲜期内且有对象文件时，直接返回缓存内容（不发请求）；
//   - 否则带上 If-None-Match / If-Modified-Since，收到 304 时返回缓存内容；
//   - 缓存对象不可用时去掉条件头重发一次，避免拿到空的 304；
//   - 2xx 响应写入缓存（仅 GET，且响应体不超过 maxCacheBodySize）。
//
// 返回的响应状态码是调用方视角的状态（命中缓存时合成 200），响应体是已读入内存
// 的完整内容，调用方可以正常 Close。
func (r *CacheRepository) Do(client *http.Client, req *http.Request) (*http.Response, error) {
	if client == nil {
		client = &http.Client{}
	}
	if r == nil || req == nil || req.URL == nil || req.Method != http.MethodGet {
		return client.Do(req)
	}

	key := cacheKeyOf(req.URL.String())
	if entry, ok := r.Lookup(key); ok && entry.fresh(time.Now()) {
		if data, err := os.ReadFile(r.objectPath(entry.Hash)); err == nil {
			return syntheticResponse(req, entry, data), nil
		}
	}

	conditional := false
	if header := r.ConditionalHeaders(key); len(header) > 0 {
		conditional = true
		cloned := req.Clone(req.Context())
		for name, values := range header {
			for _, value := range values {
				cloned.Header.Set(name, value)
			}
		}
		req = cloned
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusNotModified && conditional {
		_ = resp.Body.Close()
		if entry, ok := r.Lookup(key); ok {
			if data, rerr := os.ReadFile(r.objectPath(entry.Hash)); rerr == nil {
				return syntheticResponse(req, entry, data), nil
			}
		}
		// 缓存对象不可用：304 的响应体为空，必须去掉条件头重新请求。
		r.Invalidate(key)
		retry := req.Clone(req.Context())
		retry.Header.Del("If-None-Match")
		retry.Header.Del("If-Modified-Since")
		return client.Do(retry)
	}

	if resp.StatusCode != http.StatusOK || len(resp.Header.Get("Content-Encoding")) > 0 ||
		(resp.ContentLength > maxCacheBodySize) {
		return resp, nil
	}

	// 读入完整响应体：请求方本来也要整体解析，这里只是顺带写入缓存。
	body := resp.Body
	data, rerr := io.ReadAll(io.LimitReader(body, maxCacheBodySize+1))
	if rerr != nil {
		_ = body.Close()
		return nil, fmt.Errorf("读取响应失败：%w", rerr)
	}
	if len(data) > maxCacheBodySize {
		// 超出缓存上限：把已读内容与剩余流拼回去，交给调用方自己读完。
		resp.Body = &prefixReadCloser{prefix: bytes.NewReader(data), rest: body}
		return resp, nil
	}
	_ = body.Close()
	r.Store(key, resp.Header, data)
	resp.Body = io.NopCloser(bytes.NewReader(data))
	resp.ContentLength = int64(len(data))
	return resp, nil
}

// prefixReadCloser 把「已读出的前缀」与「尚未读完的原始响应体」拼成一个读取器，
// 用于超过缓存上限、但仍要把完整响应交给调用方的场景。
type prefixReadCloser struct {
	prefix *bytes.Reader
	rest   io.ReadCloser
}

// Read 先读前缀，读完后接着读原始响应体。
func (b *prefixReadCloser) Read(p []byte) (int, error) {
	if b.prefix.Len() > 0 {
		return b.prefix.Read(p)
	}
	return b.rest.Read(p)
}

// Close 关闭原始响应体。
func (b *prefixReadCloser) Close() error { return b.rest.Close() }

// syntheticResponse 用缓存对象合成一份 200 响应，供调用方按正常响应处理。
func syntheticResponse(req *http.Request, entry CacheEntry, data []byte) *http.Response {
	header := http.Header{}
	if entry.ETag != "" {
		header.Set("ETag", entry.ETag)
	}
	if entry.LastModified != "" {
		header.Set("Last-Modified", entry.LastModified)
	}
	if entry.ContentType != "" {
		header.Set("Content-Type", entry.ContentType)
	}
	header.Set("Content-Length", strconv.Itoa(len(data)))
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", http.StatusOK, http.StatusText(http.StatusOK)),
		StatusCode:    http.StatusOK,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        header,
		Body:          io.NopCloser(bytes.NewReader(data)),
		ContentLength: int64(len(data)),
		Request:       req,
	}
}

// DoWithCache 用 repo 做条件请求；repo 为 nil 时等价于 client.Do。
//
// 供 internal/modloader、internal/content 等只读元数据的调用点使用，
// 它们未必持有缓存仓库（未设置时退回普通请求）。
func DoWithCache(repo *CacheRepository, client *http.Client, req *http.Request) (*http.Response, error) {
	if repo == nil {
		if client == nil {
			return http.DefaultClient.Do(req)
		}
		return client.Do(req)
	}
	return repo.Do(client, req)
}
