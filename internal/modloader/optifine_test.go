package modloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// optiFineListFixture 是 BMCLAPI 返回的 OptiFine 列表（1.20.1）：含正式版、
// 预发布版、patch 为 null 的条目与其它游戏版本的条目。
const optiFineListFixture = `[
  {"mcversion":"1.20.1","patch":"I5","type":"HD_U","filename":"OptiFine_1.20.1_HD_U_I5.jar","forge":"Forge 47.0.35"},
  {"mcversion":"1.20.1","patch":"I6","type":"HD_U","filename":"OptiFine_1.20.1_HD_U_I6.jar","forge":"Forge 47.2.18"},
  {"mcversion":"1.20.1","patch":"pre4","type":"HD_U_I5","filename":"preview_OptiFine_1.20.1_HD_U_I5_pre4.jar","forge":"Forge 47.0.3"},
  {"mcversion":"1.20.1","patch":null,"type":"HD_U","filename":"broken.jar"},
  {"mcversion":"1.19.4","patch":"H9","type":"HD_U","filename":"other.jar"},
  {"mcversion":"1.20.1","patch":"I6","type":"HD_U","filename":"duplicate.jar","forge":"Forge 47.2.18"}
]`

// TestParseOptiFineVersions 断言 OptiFine 列表的过滤、拼接与排序。
func TestParseOptiFineVersions(t *testing.T) {
	entries, err := parseOptiFineVersions(optiFineListFixture, "1.20.1")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	want := []string{"HD_U_I6", "HD_U_I5_pre4", "HD_U_I5"}
	if len(entries) != len(want) {
		t.Fatalf("条目 = %+v，期望 %v", entries, want)
	}
	for i, self := range want {
		if entries[i].SelfVersion != self {
			t.Errorf("第 %d 条 = %q，期望 %q", i, entries[i].SelfVersion, self)
		}
	}
	if entries[0].Forge != "Forge 47.2.18" {
		t.Errorf("forge 字段 = %q", entries[0].Forge)
	}
	if !entries[0].SupportsForge() {
		t.Errorf("Forge 47.2.18 应支持与 Forge 组合")
	}
}

// TestParseOptiFineVersionsRejectsBroken 断言非 JSON 返回解析错误。
func TestParseOptiFineVersionsRejectsBroken(t *testing.T) {
	if _, err := parseOptiFineVersions("not json", "1.20.1"); err == nil {
		t.Fatal("应返回解析错误")
	}
}

// TestOptiFineSupportsForge 断言标注 Forge N/A 的版本不支持与 Forge 组合。
func TestOptiFineSupportsForge(t *testing.T) {
	cases := []struct {
		forge string
		want  bool
	}{
		{"", true},
		{"Forge #2847", true},
		{"Forge N/A", false},
		{"forge n/a", false},
	}
	for _, c := range cases {
		if got := (OptiFineVersion{Forge: c.forge}).SupportsForge(); got != c.want {
			t.Errorf("Forge=%q: SupportsForge() = %v，期望 %v", c.forge, got, c.want)
		}
	}
}

// TestOptiFineLookupVersion 断言 1.8 / 1.9 的查询版本映射。
func TestOptiFineLookupVersion(t *testing.T) {
	cases := map[string]string{
		"1.8":    "1.8.0",
		"1.9":    "1.9.0",
		"1.8.9":  "1.8.9",
		"1.12.2": "1.12.2",
		" 1.8 ":  "1.8.0",
	}
	for in, want := range cases {
		if got := optiFineLookupVersion(in); got != want {
			t.Errorf("optiFineLookupVersion(%q) = %q，期望 %q", in, got, want)
		}
	}
}

// TestParseOptiFineVersionsLookupVersion 断言 1.8 的查询版本下 mcversion 为 1.8.0
// 的条目会被接受。
func TestParseOptiFineVersionsLookupVersion(t *testing.T) {
	text := `[{"mcversion":"1.8.0","patch":"H7","type":"HD_U","forge":"Forge #1577"},
	          {"mcversion":"1.8.0","patch":"I7","type":"HD_U","forge":"Forge #1577"}]`
	entries, err := parseOptiFineVersions(text, "1.8")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(entries) != 2 || entries[0].SelfVersion != "HD_U_I7" || entries[1].SelfVersion != "HD_U_H7" {
		t.Fatalf("条目 = %+v", entries)
	}
}

// TestCompareOptiFineVersions 断言自然比较：G5 > E7、I6 > H9、数字段按数值比。
func TestCompareOptiFineVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"HD_U_G5", "HD_U_E7", 1},
		{"HD_U_I6", "HD_U_H9", 1},
		{"HD_U_G5", "HD_U_G5", 0},
		{"HD_U_G6_pre1", "HD_U_G5", 1},
		{"HD_U_G5_pre1", "HD_U_G5", 1},
		{"HD_U_G10", "HD_U_G5", 1},
		{"HD_U_E7", "HD_U_G5", -1},
	}
	for _, c := range cases {
		if got := compareOptiFineVersions(c.a, c.b); got != c.want {
			t.Errorf("compare(%q, %q) = %d，期望 %d", c.a, c.b, got, c.want)
		}
	}
}

// TestSplitOptiFineVersion 断言版本号拆成 BMCLAPI 的 type 与 patch。
func TestSplitOptiFineVersion(t *testing.T) {
	cases := []struct {
		in         string
		kind, pat  string
		shouldWork bool
	}{
		{"HD_U_G5", "HD_U", "G5", true},
		{"HD_U_I5_pre1", "HD_U_I5", "pre1", true},
		{"HD_U_G5_pre1", "HD_U_G5", "pre1", true},
		{"G5", "", "", false},
		{"HD_U_", "", "", false},
		{"", "", "", false},
	}
	for _, c := range cases {
		kind, patch, ok := splitOptiFineVersion(c.in)
		if ok != c.shouldWork || kind != c.kind || patch != c.pat {
			t.Errorf("split(%q) = (%q, %q, %v)，期望 (%q, %q, %v)", c.in, kind, patch, ok, c.kind, c.pat, c.shouldWork)
		}
	}
}

// TestOptiFineInstallerURL 断言安装器地址按 BMCLAPI 的路径规则拼接。
func TestOptiFineInstallerURL(t *testing.T) {
	c := NewClient(nil)
	cases := []struct {
		mc, self string
		want     string
	}{
		{"1.12.2", "HD_U_G5", "https://bmclapi2.bangbang93.com/optifine/1.12.2/HD_U/G5"},
		{"1.20.1", "HD_U_I5_pre4", "https://bmclapi2.bangbang93.com/optifine/1.20.1/HD_U_I5/pre4"},
		{"1.8", "HD_U_H7", "https://bmclapi2.bangbang93.com/optifine/1.8.0/HD_U/H7"},
	}
	for _, c2 := range cases {
		got, err := c.OptiFineInstallerURL(c2.mc, c2.self)
		if err != nil {
			t.Fatalf("OptiFineInstallerURL(%q, %q) 失败: %v", c2.mc, c2.self, err)
		}
		if got != c2.want {
			t.Errorf("OptiFineInstallerURL(%q, %q) = %q，期望 %q", c2.mc, c2.self, got, c2.want)
		}
	}
	if _, err := c.OptiFineInstallerURL("", "HD_U_G5"); err == nil {
		t.Errorf("缺少游戏版本时应报错")
	}
	if _, err := c.OptiFineInstallerURL("1.12.2", ""); err == nil {
		t.Errorf("缺少 OptiFine 版本时应报错")
	}
}

// TestFindOptiFineVersion 断言按游戏版本与版本号查找 OptiFine 版本。
func TestFindOptiFineVersion(t *testing.T) {
	meta := newFakeMeta(t, standardPaths())
	c := meta.client()

	info, ok, err := c.FindOptiFineVersion(context.Background(), "1.20.1", "HD_U_I6")
	if err != nil || !ok {
		t.Fatalf("查找 HD_U_I6 失败: ok=%v err=%v", ok, err)
	}
	if info.SelfVersion != "HD_U_I6" || !info.SupportsForge() {
		t.Errorf("条目 = %+v", info)
	}
	if _, ok, err := c.FindOptiFineVersion(context.Background(), "1.20.1", "HD_U_Z9"); err != nil || ok {
		t.Errorf("不存在的版本应返回 ok=false: ok=%v err=%v", ok, err)
	}
}

// TestListLoadersOptiFineUnavailable 断言 OptiFine 列表拉不到时只把它标为不可用。
func TestListLoadersOptiFineUnavailable(t *testing.T) {
	paths := standardPaths()
	delete(paths, "/optifine/1.20.1")
	meta := newFakeMeta(t, paths)

	options, err := meta.client().ListLoaders(context.Background(), "1.20.1")
	if err != nil {
		t.Fatalf("ListLoaders 失败: %v", err)
	}
	byKind := map[string]LoaderOption{}
	for _, opt := range options {
		byKind[opt.Kind] = opt
	}
	if byKind[KindOptiFine].Available || byKind[KindOptiFine].Versions == nil {
		t.Errorf("OptiFine 列表拿不到时应不可用且版本列表为空切片: %+v", byKind[KindOptiFine])
	}
	if !byKind[KindFabric].Available {
		t.Errorf("Fabric 不该受 OptiFine 失败影响")
	}
}

// TestListLoadersOptiFineLookupPath 断言 1.8 走 /optifine/1.8.0。
func TestListLoadersOptiFineLookupPath(t *testing.T) {
	meta := newFakeMeta(t, map[string]string{
		"/optifine/1.8.0": `[{"mcversion":"1.8.0","patch":"H7","type":"HD_U"}]`,
	})
	options, err := meta.client().ListLoaders(context.Background(), "1.8")
	if err != nil {
		t.Fatalf("ListLoaders 失败: %v", err)
	}
	var got LoaderOption
	for _, opt := range options {
		if opt.Kind == KindOptiFine {
			got = opt
		}
	}
	if !got.Available || len(got.Versions) != 1 || got.Versions[0] != "HD_U_H7" {
		t.Fatalf("optifine 选项 = %+v", got)
	}
	if meta.hit("/optifine/1.8.0") == 0 {
		t.Errorf("应请求 /optifine/1.8.0")
	}
}

// TestOptiFineInstallerURLError 断言未配置下载源时报错。
func TestOptiFineInstallerURLError(t *testing.T) {
	c := NewClient(nil)
	c.Endpoints.OptiFineBMCL = ""
	c.Endpoints.OptiFineMetadata = ""
	if _, err := c.OptiFineInstallerURL("1.12.2", "HD_U_G5"); err == nil || !strings.Contains(err.Error(), "未配置") {
		t.Errorf("错误 = %v", err)
	}
	if _, _, err := c.FindOptiFineVersion(context.Background(), "1.12.2", "HD_U_G5"); err == nil {
		t.Errorf("未配置下载源时应报错")
	}
}

// TestOptiFineMetadataFallback 断言元数据服务作为首选来源，并给出镜像下载地址。
func TestOptiFineMetadataFallback(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/metadata/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"download":["https://mirror.example/file/"],"file":[` +
			`{"name":"HD_U_G5","mcversion":"1.12.2","filename":"OptiFine_1.12.2_HD_U_G5.jar","forge":"Forge #2847"},` +
			`{"name":"HD_U_G6_pre1","mcversion":"1.12.2","filename":"preview_OptiFine_1.12.2_HD_U_G6_pre1.jar","forge":"Forge #2847"}]}`))
	})
	mux.HandleFunc("/bmcl/optifine/1.12.2", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "blocked", http.StatusForbidden)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	c := NewClient(server.Client())
	c.Endpoints.OptiFineBMCL = server.URL + "/bmcl"
	c.Endpoints.OptiFineMetadata = server.URL + "/metadata/"

	entries, err := c.optiFineEntries(context.Background(), "1.12.2")
	if err != nil {
		t.Fatalf("元数据列表失败: %v", err)
	}
	if len(entries) != 2 || entries[0].SelfVersion != "HD_U_G6_pre1" || entries[0].Filename == "" {
		t.Fatalf("元数据条目不对: %+v", entries)
	}
	// 同名版本出现在其它游戏版本下时不应被选中。
	mux2 := http.NewServeMux()
	mux2.HandleFunc("/metadata/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"download":["https://mirror.example/file/"],"file":[` +
			`{"name":"HD_U_G5","mcversion":"1.8.9","filename":"OptiFine_1.8.9_HD_U_G5.jar"},` +
			`{"name":"HD_U_G5","mcversion":"1.12.2","filename":"OptiFine_1.12.2_HD_U_G5.jar"}]}`))
	})
	s2 := httptest.NewServer(mux2)
	defer s2.Close()
	c2 := NewClient(s2.Client())
	c2.Endpoints.OptiFineMetadata = s2.URL + "/metadata/"
	c2.Endpoints.OptiFineBMCL = ""
	matched, err := c2.OptiFineInstallerURLs(context.Background(), "1.12.2", "HD_U_G5")
	if err != nil || len(matched) != 1 || !strings.HasSuffix(matched[0], "OptiFine_1.12.2_HD_U_G5.jar") {
		t.Fatalf("应按游戏版本匹配安装器文件名，实际: %v %v", matched, err)
	}

	urls, err := c.OptiFineInstallerURLs(context.Background(), "1.12.2", "HD_U_G5")
	if err != nil {
		t.Fatalf("候选地址失败: %v", err)
	}
	if len(urls) < 2 || urls[0] != "https://mirror.example/file/OptiFine_1.12.2_HD_U_G5.jar" {
		t.Fatalf("候选地址不对: %v", urls)
	}
	last := urls[len(urls)-1]
	if !strings.Contains(last, "/bmcl/optifine/1.12.2/HD_U/G5") {
		t.Fatalf("应保留 BMCLAPI 回退地址: %v", urls)
	}
}

// TestForgeLegacyCoordinate 断言 1.8.9 及更早版本使用带游戏版本后缀的 Forge 坐标。
func TestForgeLegacyCoordinate(t *testing.T) {
	c := NewClient(nil)
	c.Endpoints.ForgeMaven = "https://maven.example/forge"
	legacy, err := c.InstallerURL(KindForge, "1.7.10", "10.13.4.1614")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	if !strings.HasSuffix(legacy, "/1.7.10-10.13.4.1614-1.7.10/forge-1.7.10-10.13.4.1614-1.7.10-installer.jar") {
		t.Fatalf("1.7.10 地址不对: %s", legacy)
	}
	modern, err := c.InstallerURL(KindForge, "1.12.2", "14.23.5.2860")
	if err != nil {
		t.Fatalf("InstallerURL 失败: %v", err)
	}
	if !strings.HasSuffix(modern, "/1.12.2-14.23.5.2860/forge-1.12.2-14.23.5.2860-installer.jar") {
		t.Fatalf("1.12.2 地址不对: %s", modern)
	}
}

// TestSortVersionList 断言加载器版本按版本号从新到旧排序。
func TestSortVersionList(t *testing.T) {
	got := sortVersionList([]string{"0.20.0-beta.9", "0.24.0", "0.31.0-beta.9", "0.30.2", "0.19.5"})
	want := []string{"0.31.0-beta.9", "0.30.2", "0.24.0", "0.20.0-beta.9", "0.19.5"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("排序结果 = %v，期望 %v", got, want)
		}
	}
}
