package modloader

import (
	"encoding/json"
	"strings"
	"testing"
)

// fabricLoaderListFixture 是 Fabric meta 的加载器版本列表（取自真实接口的结构）。
const fabricLoaderListFixture = `[
  {"loader":{"separator":".","build":1,"maven":"net.fabricmc:fabric-loader:0.20.1","version":"0.20.1","stable":true},
   "intermediary":{"maven":"net.fabricmc:intermediary:1.20.1","version":"1.20.1","stable":true}},
  {"loader":{"separator":".","build":3,"maven":"net.fabricmc:fabric-loader:0.16.10","version":"0.16.10","stable":true}},
  {"loader":{"separator":".","build":2,"maven":"net.fabricmc:fabric-loader:0.16.9","version":"0.16.9","stable":true}},
  {"loader":{"separator":".","build":2,"maven":"net.fabricmc:fabric-loader:0.16.9","version":"0.16.9","stable":true}},
  {"loader":{"separator":".","build":0,"maven":"net.fabricmc:fabric-loader:","version":"","stable":false}}
]`

func TestParseFabricLoaderVersions(t *testing.T) {
	got, err := parseFabricLoaderVersions(fabricLoaderListFixture)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	want := []string{"0.20.1", "0.16.10", "0.16.9"}
	if len(got) != len(want) {
		t.Fatalf("版本列表 = %v，期望 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("版本[%d] = %q，期望 %q", i, got[i], want[i])
		}
	}
	if _, err := parseFabricLoaderVersions("not json"); err == nil {
		t.Errorf("非法 JSON 应报错")
	}
}

// forgeMetadataFixture 是 Forge 的 maven 元数据（真实结构，截取了几个版本）。
const forgeMetadataFixture = `<?xml version="1.0" encoding="UTF-8"?>
<metadata>
  <groupId>net.minecraftforge</groupId>
  <artifactId>forge</artifactId>
  <versioning>
    <latest>1.20.1-47.4.32</latest>
    <release>1.20.1-47.4.32</release>
    <versions>
      <version>1.20.1-47.2.0</version>
      <version>1.20.1-47.4.32</version>
      <version>1.20.1-47.3.0</version>
      <version>1.20.2-48.1.0</version>
      <version>1.7.10-10.13.4.1614-1.7.10</version>
      <version>1.20.1-47.10.0</version>
    </versions>
  </versioning>
</metadata>`

func TestParseForgeMetadata(t *testing.T) {
	got, err := parseForgeMetadata(forgeMetadataFixture, "1.20.1")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	want := []string{"47.10.0", "47.4.32", "47.3.0", "47.2.0"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("Forge 版本 = %v，期望 %v", got, want)
	}

	// 1.7.10 的版本号带后缀，前缀筛选后原样保留。
	old, err := parseForgeMetadata(forgeMetadataFixture, "1.7.10")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(old) != 1 || old[0] != "10.13.4.1614-1.7.10" {
		t.Errorf("1.7.10 的 Forge 版本 = %v", old)
	}

	// 没有对应版本时返回空列表而不是错误。
	none, err := parseForgeMetadata(forgeMetadataFixture, "1.19.2")
	if err != nil || len(none) != 0 {
		t.Errorf("没有对应版本时应返回空列表: %v %v", none, err)
	}

	if _, err := parseForgeMetadata("<metadata", "1.20.1"); err == nil {
		t.Errorf("非法 XML 应报错")
	}
}

const forgePromotionsFixture = `{
  "homepage": "https://files.minecraftforge.net/net/minecraftforge/forge/",
  "promos": {
    "1.20.1-latest": "47.4.32",
    "1.20.1-recommended": "47.3.0",
    "1.19.2-latest": "43.4.0"
  }
}`

func TestParseForgePromotions(t *testing.T) {
	got, err := parseForgePromotions(forgePromotionsFixture, "1.20.1")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(got) != 2 || got[0] != "47.4.32" || got[1] != "47.3.0" {
		t.Errorf("推荐版本 = %v，期望 [47.4.32 47.3.0]", got)
	}
	if none, err := parseForgePromotions(forgePromotionsFixture, "1.16.5"); err != nil || len(none) != 0 {
		t.Errorf("没有对应版本时应返回空列表: %v %v", none, err)
	}
	if _, err := parseForgePromotions("{", "1.20.1"); err == nil {
		t.Errorf("非法 JSON 应报错")
	}
}

// neoforgeMetadataFixture 是 NeoForge 的 maven 元数据（真实结构）。
const neoforgeMetadataFixture = `<?xml version="1.0" encoding="UTF-8"?>
<metadata>
  <groupId>net.neoforged</groupId>
  <artifactId>neoforge</artifactId>
  <versioning>
    <versions>
      <version>20.2.88</version>
      <version>20.4.237</version>
      <version>21.0.167</version>
      <version>21.1.72</version>
      <version>21.1.0-beta</version>
      <version>0.25w14.3-beta</version>
      <version>26.1.2</version>
      <version>26.1.0</version>
    </versions>
  </versioning>
</metadata>`

func TestNeoForgeGameVersion(t *testing.T) {
	cases := []struct {
		version string
		want    string
		ok      bool
	}{
		{"20.2.88", "1.20.2", true},
		{"20.4.237", "1.20.4", true},
		{"21.0.167", "1.21", true},
		{"21.1.72", "1.21.1", true},
		{"21.1.0-beta", "1.21.1", true},
		{"0.25w14.3-beta", "25w14", true},
		{"26.1.2.1", "26.1.2", true},
		{"26.1.0.1", "26.1", true},
		{"26.1.2", "", false},
		{"not-a-version", "", false},
		{"21", "", false},
	}
	for _, c := range cases {
		got, ok := neoforgeGameVersion(c.version)
		if ok != c.ok || got != c.want {
			t.Errorf("neoforgeGameVersion(%q) = %q, %v；期望 %q, %v", c.version, got, ok, c.want, c.ok)
		}
	}
}

func TestParseNeoForgeMetadata(t *testing.T) {
	cases := []struct {
		mc   string
		want []string
	}{
		{"1.20.2", []string{"20.2.88"}},
		{"1.20.4", []string{"20.4.237"}},
		{"1.21", []string{"21.0.167"}},
		{"1.21.1", []string{"21.1.72", "21.1.0-beta"}},
		{"1.21.9", nil},
	}
	for _, c := range cases {
		got, err := parseNeoForgeMetadata(neoforgeMetadataFixture, c.mc)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", c.mc, err)
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("NeoForge(%s) = %v，期望 %v", c.mc, got, c.want)
		}
	}
}

// neoforgeLegacyMetadataFixture 是 1.20.1 的 NeoForge（net.neoforged:forge）元数据。
const neoforgeLegacyMetadataFixture = `<?xml version="1.0" encoding="UTF-8"?>
<metadata>
  <versioning>
    <versions>
      <version>1.20.1-47.1.106</version>
      <version>1.20.1-47.1.76</version>
      <version>1.20.1-47.1.0-beta</version>
    </versions>
  </versioning>
</metadata>`

func TestParseNeoForgeLegacyMetadata(t *testing.T) {
	got, err := parseNeoForgeLegacyMetadata(neoforgeLegacyMetadataFixture, "1.20.1")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	want := []string{"47.1.106", "47.1.76", "47.1.0-beta"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("1.20.1 的 NeoForge = %v，期望 %v", got, want)
	}
}

func TestMergeVersions(t *testing.T) {
	got := mergeVersions([]string{"47.4.32", "47.3.0"}, []string{"47.4.32", "47.2.0", "", "47.2.0"})
	want := []string{"47.4.32", "47.3.0", "47.2.0"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("mergeVersions = %v，期望 %v", got, want)
	}
}

// fabricProfileFixture 是 Fabric profile 接口返回的版本 JSON（真实结构，截短）。
const fabricProfileFixture = `{
  "id": "fabric-loader-0.15.11-1.20.1",
  "inheritsFrom": "1.20.1",
  "releaseTime": "2026-12-22T20:13:32+0000",
  "time": "2026-12-22T20:13:32+0000",
  "type": "release",
  "mainClass": "net.fabricmc.loader.impl.launch.knot.KnotClient",
  "arguments": {"game": [], "jvm": ["-XX:+UnlockDiagnosticVMOptions", "-DFabricMcEmu= net.minecraft.client.main.Main "]},
  "libraries": [
    {"name": "org.ow2.asm:asm:9.6", "url": "https://maven.fabricmc.net/", "sha1": "aa205cf0a06dbd8e04ece91c0b37c3f5d567546a", "size": 123598},
    {"name": "net.fabricmc:fabric-loader:0.15.11", "url": "https://maven.fabricmc.net/", "sha1": "9c1b0b2a1a4c6c3f5a4f0e8b1a2c3d4e5f607182", "size": 2000000}
  ]
}`

func TestParseProfile(t *testing.T) {
	profile, err := ParseProfile([]byte(fabricProfileFixture))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if profile.ID != "fabric-loader-0.15.11-1.20.1" {
		t.Errorf("ID = %q", profile.ID)
	}
	if profile.MainClass != "net.fabricmc.loader.impl.launch.knot.KnotClient" {
		t.Errorf("MainClass = %q", profile.MainClass)
	}
	if len(profile.Libraries) != 2 {
		t.Fatalf("库数量 = %d，期望 2", len(profile.Libraries))
	}
	first := profile.Libraries[0]
	if first.Name != "org.ow2.asm:asm:9.6" || first.URL != "https://maven.fabricmc.net/" ||
		first.SHA1 != "aa205cf0a06dbd8e04ece91c0b37c3f5d567546a" || first.Size != 123598 {
		t.Errorf("第一条库解析不对: %+v", first)
	}

	for _, bad := range []string{"", "[]", `{"mainClass":"x"}`, `{"id":"x"}`, "not json"} {
		if _, err := ParseProfile([]byte(bad)); err == nil {
			t.Errorf("应拒绝不合法的 profile: %q", bad)
		}
	}
}

func TestProfileInstanceJSON(t *testing.T) {
	profile, err := ParseProfile([]byte(fabricProfileFixture))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	data, err := profile.InstanceJSON("我的Fabric", "1.20.1")
	if err != nil {
		t.Fatalf("生成实例 JSON 失败: %v", err)
	}

	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("生成的内容不是合法 JSON: %v", err)
	}
	if doc["id"] != "我的Fabric" {
		t.Errorf("id = %v，期望 我的Fabric", doc["id"])
	}
	if doc["inheritsFrom"] != "1.20.1" {
		t.Errorf("inheritsFrom = %v，期望 1.20.1", doc["inheritsFrom"])
	}
	if doc["mainClass"] != "net.fabricmc.loader.impl.launch.knot.KnotClient" {
		t.Errorf("mainClass 应保留: %v", doc["mainClass"])
	}
	if _, ok := doc["arguments"]; !ok {
		t.Errorf("arguments 应保留")
	}
	libs, ok := doc["libraries"].([]any)
	if !ok || len(libs) != 2 {
		t.Errorf("libraries 应保留 2 条: %v", doc["libraries"])
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Errorf("生成的 JSON 应以换行结尾")
	}
}
