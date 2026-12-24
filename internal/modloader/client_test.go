package modloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeMeta 是一个假元数据服务：按路径返回预设内容，未登记的路径返回 404。
//
// ListLoaders 会并发请求各加载器，因此命中计数要加锁。
type fakeMeta struct {
	server *httptest.Server
	paths  map[string]string

	mu   sync.Mutex
	hits map[string]int
}

// hit 返回某个路径被请求的次数。
func (f *fakeMeta) hit(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[path]
}

func newFakeMeta(t *testing.T, paths map[string]string) *fakeMeta {
	t.Helper()
	fm := &fakeMeta{paths: paths, hits: map[string]int{}}
	fm.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fm.mu.Lock()
		fm.hits[r.URL.Path]++
		fm.mu.Unlock()
		body, ok := fm.paths[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(fm.server.Close)
	return fm
}

// clientFor 构造一个指向假服务的客户端。
func (f *fakeMeta) client() *Client {
	c := NewClient(f.server.Client())
	base := f.server.URL
	c.Endpoints = Endpoints{
		FabricMeta:             base + "/fabric",
		QuiltMeta:              base + "/quilt",
		LegacyFabricMeta:       base + "/legacyfabric",
		ForgePromotions:        base + "/forge/promotions_slim.json",
		ForgeMetadata:          base + "/forge/maven-metadata.xml",
		ForgeMaven:             base + "/forge/maven",
		NeoForgeMetadata:       base + "/neoforge/maven-metadata.xml",
		NeoForgeMaven:          base + "/neoforge/maven",
		NeoForgeLegacyMetadata: base + "/neoforge-legacy/maven-metadata.xml",
		NeoForgeLegacyMaven:    base + "/neoforge-legacy/maven",
		OptiFineBMCL:           base,
	}
	return c
}

// standardPaths 是 1.20.1 各加载器的正常响应。
func standardPaths() map[string]string {
	return map[string]string{
		"/fabric/v2/versions/loader/1.20.1":                      fabricLoaderListFixture,
		"/quilt/v3/versions/loader/1.20.1":                       fabricLoaderListFixture,
		"/legacyfabric/v2/versions/loader/1.20.1":                fabricLoaderListFixture,
		"/forge/promotions_slim.json":                            forgePromotionsFixture,
		"/forge/maven-metadata.xml":                              forgeMetadataFixture,
		"/neoforge/maven-metadata.xml":                           neoforgeMetadataFixture,
		"/neoforge-legacy/maven-metadata.xml":                    neoforgeLegacyMetadataFixture,
		"/fabric/v2/versions/loader/1.20.1/0.15.11/profile/json": fabricProfileFixture,
		"/optifine/1.20.1":                                       optiFineListFixture,
	}
}

func TestListLoaders(t *testing.T) {
	meta := newFakeMeta(t, standardPaths())
	c := meta.client()

	options, err := c.ListLoaders(context.Background(), "1.20.1")
	if err != nil {
		t.Fatalf("ListLoaders 失败: %v", err)
	}
	byKind := map[string]LoaderOption{}
	for _, opt := range options {
		byKind[opt.Kind] = opt
	}
	if len(options) != len(Kinds) {
		t.Fatalf("选项数量 = %d，期望 %d", len(options), len(Kinds))
	}

	vanilla := byKind[KindVanilla]
	if !vanilla.Available || len(vanilla.Versions) != 0 || vanilla.Versions == nil {
		t.Errorf("vanilla 应永远可用且版本列表为空切片: %+v", vanilla)
	}
	for _, kind := range []string{KindFabric, KindQuilt, KindLegacyFabric} {
		opt := byKind[kind]
		if !opt.Available || len(opt.Versions) != 3 || opt.Versions[0] != "0.20.1" {
			t.Errorf("%s 选项不对: %+v", kind, opt)
		}
	}
	forge := byKind[KindForge]
	if !forge.Available || len(forge.Versions) != 4 || forge.Versions[0] != "47.10.0" {
		t.Errorf("forge 选项不对: %+v", forge)
	}
	// 1.20.1 的 NeoForge 走 net.neoforged:forge 仓库，版本号去掉游戏版本前缀。
	neoforge := byKind[KindNeoForge]
	if !neoforge.Available || len(neoforge.Versions) != 3 || neoforge.Versions[0] != "47.1.106" {
		t.Errorf("1.20.1 的 NeoForge 选项不对: %+v", neoforge)
	}
	// OptiFine 的版本号是 type_patch，最新在前。
	optifine := byKind[KindOptiFine]
	if !optifine.Available || len(optifine.Versions) == 0 || optifine.Versions[0] != "HD_U_I6" {
		t.Errorf("optifine 选项不对: %+v", optifine)
	}
}

// TestListLoadersPartialFailure 断言单个加载器失败不影响其它加载器，也不返回错误。
func TestListLoadersPartialFailure(t *testing.T) {
	paths := standardPaths()
	delete(paths, "/forge/maven-metadata.xml")
	delete(paths, "/forge/promotions_slim.json")
	meta := newFakeMeta(t, paths)

	options, err := meta.client().ListLoaders(context.Background(), "1.20.1")
	if err != nil {
		t.Fatalf("ListLoaders 失败: %v", err)
	}
	byKind := map[string]LoaderOption{}
	for _, opt := range options {
		byKind[opt.Kind] = opt
	}
	if byKind[KindForge].Available {
		t.Errorf("Forge 元数据都拿不到时应不可用: %+v", byKind[KindForge])
	}
	if !byKind[KindFabric].Available {
		t.Errorf("Fabric 不该受 Forge 失败影响: %+v", byKind[KindFabric])
	}
	if !byKind[KindVanilla].Available {
		t.Errorf("vanilla 应永远可用")
	}
}

func TestListLoadersRequiresGameVersion(t *testing.T) {
	meta := newFakeMeta(t, standardPaths())
	if _, err := meta.client().ListLoaders(context.Background(), "  "); err == nil {
		t.Errorf("游戏版本为空时应报错")
	}
}

// TestListLoadersCapsVersions 断言版本列表最多 30 个。
func TestListLoadersCapsVersions(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("[")
	for i := 0; i < 40; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(`{"loader":{"version":"0.` + strings.Repeat("1", 1) + itoa(40-i) + `"}}`)
	}
	sb.WriteString("]")
	paths := map[string]string{"/fabric/v2/versions/loader/1.20.1": sb.String()}
	meta := newFakeMeta(t, paths)

	options, err := meta.client().ListLoaders(context.Background(), "1.20.1")
	if err != nil {
		t.Fatalf("ListLoaders 失败: %v", err)
	}
	fabric := options[1]
	if fabric.Kind != KindFabric {
		t.Fatalf("第二个选项应是 fabric: %+v", fabric)
	}
	if len(fabric.Versions) != MaxLoaderVersions {
		t.Errorf("版本数量 = %d，期望 %d", len(fabric.Versions), MaxLoaderVersions)
	}
}

// itoa 是测试里用的小整数转字符串。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

// TestListLoadersNeoForgeNewScheme 断言 1.21.1 的 NeoForge 走新仓库并按版本号映射游戏版本。
func TestListLoadersNeoForgeNewScheme(t *testing.T) {
	meta := newFakeMeta(t, standardPaths())
	options, err := meta.client().ListLoaders(context.Background(), "1.21.1")
	if err != nil {
		t.Fatalf("ListLoaders 失败: %v", err)
	}
	for _, opt := range options {
		if opt.Kind != KindNeoForge {
			continue
		}
		if !opt.Available || len(opt.Versions) != 2 || opt.Versions[0] != "21.1.72" {
			t.Errorf("1.21.1 的 NeoForge 版本 = %+v", opt)
		}
		return
	}
	t.Fatalf("没有找到 NeoForge 选项")
}

func TestFetchProfile(t *testing.T) {
	meta := newFakeMeta(t, standardPaths())
	c := meta.client()

	data, err := c.FetchProfile(context.Background(), KindFabric, "1.20.1", "0.15.11")
	if err != nil {
		t.Fatalf("FetchProfile 失败: %v", err)
	}
	profile, err := ParseProfile(data)
	if err != nil {
		t.Fatalf("解析 profile 失败: %v", err)
	}
	if profile.ID != "fabric-loader-0.15.11-1.20.1" {
		t.Errorf("profile id = %q", profile.ID)
	}

	// 404：返回错误。
	if _, err := c.FetchProfile(context.Background(), KindFabric, "1.20.1", "9.9.9"); err == nil {
		t.Errorf("接口 404 时应报错")
	}
	// Forge / NeoForge 没有 profile 接口。
	if _, err := c.FetchProfile(context.Background(), KindForge, "1.20.1", "47.4.32"); err == nil {
		t.Errorf("Forge 没有 profile 接口，应报错")
	}
	if _, err := c.FetchProfile(context.Background(), KindFabric, "", "0.15.11"); err == nil {
		t.Errorf("缺参数时应报错")
	}
}

// TestFetchProfileRejectsBadJSON 断言接口返回的不是 profile 时报错。
func TestFetchProfileRejectsBadJSON(t *testing.T) {
	meta := newFakeMeta(t, map[string]string{
		"/fabric/v2/versions/loader/1.20.1/0.15.11/profile/json": `{"foo": 1}`,
	})
	if _, err := meta.client().FetchProfile(context.Background(), KindFabric, "1.20.1", "0.15.11"); err == nil {
		t.Errorf("内容不完整的 profile 应报错")
	}
}

func TestInstallerURL(t *testing.T) {
	c := NewClient(nil)

	forge, err := c.InstallerURL(KindForge, "1.20.1", "47.4.32")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	wantForge := "https://maven.minecraftforge.net/net/minecraftforge/forge/1.20.1-47.4.32/forge-1.20.1-47.4.32-installer.jar"
	if forge != wantForge {
		t.Errorf("Forge 安装器地址 = %q，期望 %q", forge, wantForge)
	}

	neo, err := c.InstallerURL(KindNeoForge, "1.21.1", "21.1.72")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	wantNeo := "https://maven.neoforged.net/releases/net/neoforged/neoforge/21.1.72/neoforge-21.1.72-installer.jar"
	if neo != wantNeo {
		t.Errorf("NeoForge 安装器地址 = %q，期望 %q", neo, wantNeo)
	}

	neoLegacy, err := c.InstallerURL(KindNeoForge, "1.20.1", "47.1.106")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	wantLegacy := "https://maven.neoforged.net/releases/net/neoforged/forge/1.20.1-47.1.106/forge-1.20.1-47.1.106-installer.jar"
	if neoLegacy != wantLegacy {
		t.Errorf("1.20.1 的 NeoForge 安装器地址 = %q，期望 %q", neoLegacy, wantLegacy)
	}

	if _, err := c.InstallerURL(KindFabric, "1.20.1", "0.15.11"); err == nil {
		t.Errorf("Fabric 没有安装器，应报错")
	}
}

// TestMetaCache 断言元数据会被缓存（同一地址只请求一次）。
func TestMetaCache(t *testing.T) {
	meta := newFakeMeta(t, standardPaths())
	c := meta.client()

	if _, err := c.ListLoaders(context.Background(), "1.20.1"); err != nil {
		t.Fatalf("ListLoaders 失败: %v", err)
	}
	first := meta.hit("/forge/maven-metadata.xml")
	if first != 1 {
		t.Fatalf("首次请求次数 = %d，期望 1", first)
	}
	if _, err := c.ListLoaders(context.Background(), "1.20.1"); err != nil {
		t.Fatalf("ListLoaders 失败: %v", err)
	}
	if got := meta.hit("/forge/maven-metadata.xml"); got != 1 {
		t.Errorf("第二次调用应命中缓存，实际请求 %d 次", got)
	}
}
