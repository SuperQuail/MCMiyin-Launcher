package install

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestListVersions 检查清单解析与磁盘缓存。
func TestListVersions(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})

	m, err := inst.ListVersions(context.Background())
	if err != nil {
		t.Fatalf("拉取版本清单失败: %v", err)
	}
	if m.Latest.Release != testVersionID {
		t.Fatalf("latest.release 不符：期望 %q，实际 %q", testVersionID, m.Latest.Release)
	}
	if m.Latest.Snapshot != "24w99a" {
		t.Fatalf("latest.snapshot 不符：实际 %q", m.Latest.Snapshot)
	}
	if len(m.Versions) != 3 {
		t.Fatalf("版本数量不符：期望 3，实际 %d", len(m.Versions))
	}
	first := m.Versions[0]
	if first.ID != testVersionID || first.Type != "release" || first.URL != urlVersionJSON {
		t.Fatalf("首条版本摘要不符: %+v", first)
	}
	if first.ReleaseTime != "2024-06-13T12:00:00+00:00" {
		t.Fatalf("release_time 应当来自清单的 releaseTime，实际 %q", first.ReleaseTime)
	}
	if m.Versions[2].Type != "snapshot" {
		t.Fatalf("快照类型不符: %+v", m.Versions[2])
	}

	// 缓存文件。
	assertFile(t, f.path("versions/.manifest.json"), f.manifestJSON)
	assertNoFile(t, f.path("versions/.manifest.json.tmp"))

	// Manifest.Find。
	if v, ok := m.Find(testVersionID); !ok || v.ID != testVersionID {
		t.Fatalf("Find 没找到 %q: %+v", testVersionID, v)
	}
	if _, ok := m.Find("9.9.9"); ok {
		t.Fatal("Find 不应当找到不存在的版本")
	}
}

// TestListVersionsUsesMirror 开启镜像时应当只走 BMCLAPI。
func TestListVersionsUsesMirror(t *testing.T) {
	f := newFixture(t)
	if added := f.fetcher.mirrorAll(); added == 0 {
		t.Fatal("测试数据里没有可镜像的地址")
	}
	inst := f.newInstaller(Options{UseMirrors: true})

	m, err := inst.ListVersions(context.Background())
	if err != nil {
		t.Fatalf("走镜像拉取版本清单失败: %v", err)
	}
	if len(m.Versions) != 3 {
		t.Fatalf("版本数量不符: %d", len(m.Versions))
	}
	want := MirrorURL(ManifestURL)
	if !f.fetcher.requested(want) {
		t.Fatalf("应当请求镜像地址 %s，实际请求了 %v", want, f.fetcher.urls())
	}
	if f.fetcher.requested(ManifestURL) {
		t.Fatal("镜像可用时不应再请求官方地址")
	}
}

// TestListVersionsMirrorFallback 镜像失败时回退官方地址。
func TestListVersionsMirrorFallback(t *testing.T) {
	f := newFixture(t)
	f.fetcher.failPrefix(MirrorBase)
	inst := f.newInstaller(Options{UseMirrors: true})

	if _, err := inst.ListVersions(context.Background()); err != nil {
		t.Fatalf("镜像失败后应当回退官方地址，实际报错: %v", err)
	}
	urls := f.fetcher.urls()
	if len(urls) != 2 || urls[0] != MirrorURL(ManifestURL) || urls[1] != ManifestURL {
		t.Fatalf("应当先镜像后官方，实际顺序: %v", urls)
	}
	assertFile(t, f.path("versions/.manifest.json"), f.manifestJSON)
}

// TestListVersionsErrors 错误路径。
func TestListVersionsErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("下载失败", func(t *testing.T) {
		f := newFixture(t)
		f.fetcher.failPrefix(ManifestURL)
		_, err := f.newInstaller(Options{}).ListVersions(ctx)
		if err == nil || !strings.Contains(err.Error(), "拉取版本清单失败") {
			t.Fatalf("应当报拉取失败，实际: %v", err)
		}
	})

	t.Run("解析失败且不覆盖旧缓存", func(t *testing.T) {
		f := newFixture(t)
		inst := f.newInstaller(Options{})
		if _, err := inst.ListVersions(ctx); err != nil {
			t.Fatalf("第一次拉取失败: %v", err)
		}
		f.fetcher.set(ManifestURL, []byte("{ 这不是 JSON"))
		_, err := inst.ListVersions(ctx)
		if err == nil || !strings.Contains(err.Error(), "解析版本清单失败") {
			t.Fatalf("应当报解析失败，实际: %v", err)
		}
		// 旧缓存不该被破坏，临时文件也要清掉。
		assertFile(t, f.path("versions/.manifest.json"), f.manifestJSON)
		assertNoFile(t, f.path("versions/.manifest.json.tmp"))
	})

	t.Run("清单为空", func(t *testing.T) {
		f := newFixture(t)
		f.fetcher.set(ManifestURL, []byte(`{"latest":{"release":"","snapshot":""},"versions":[]}`))
		_, err := f.newInstaller(Options{}).ListVersions(ctx)
		if err == nil || !strings.Contains(err.Error(), "没有任何版本") {
			t.Fatalf("应当报清单为空，实际: %v", err)
		}
	})

	t.Run("没有下载器", func(t *testing.T) {
		f := newFixture(t)
		if _, err := NewInstaller(f.gameDir, nil, Options{}).ListVersions(ctx); err == nil {
			t.Fatal("Fetcher 为空时应当报错")
		}
	})

	t.Run("上下文取消", func(t *testing.T) {
		f := newFixture(t)
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		_, err := f.newInstaller(Options{}).ListVersions(cctx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("应当返回 context.Canceled，实际: %v", err)
		}
	})
}

// TestParseManifest 检查清单解析本身。
func TestParseManifest(t *testing.T) {
	m, err := parseManifest([]byte(`{
		"latest": {"release": "1.20.1", "snapshot": "24w99a"},
		"versions": [
			{"id": "1.20.1", "type": "release", "url": "https://example.invalid/v.json",
			 "time": "2024-06-13T12:00:00+00:00", "releaseTime": "2024-06-13T12:00:00+00:00",
			 "sha1": "abc", "complianceLevel": 1}
		]
	}`))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(m.Versions) != 1 || m.Versions[0].SHA1 != "abc" {
		t.Fatalf("解析结果不符: %+v", m)
	}
	if _, err := parseManifest([]byte("null")); err == nil {
		t.Fatal("空清单应当报错")
	}
	if _, err := parseManifest([]byte("[]")); err == nil {
		t.Fatal("类型不对的清单应当报错")
	}
}

// TestListVersionsMirrorBadJSONFallsBack 镜像返回的内容解析失败时回退官方地址。
func TestListVersionsMirrorBadJSONFallsBack(t *testing.T) {
	f := newFixture(t)
	mirror := MirrorURL(ManifestURL)
	f.fetcher.set(ManifestURL, f.manifestJSON)
	f.fetcher.set(mirror, []byte("{ 截断的清单"))

	m, err := f.newInstaller(Options{UseMirrors: true}).ListVersions(context.Background())
	if err != nil {
		t.Fatalf("镜像内容损坏后应当回退官方地址，实际报错: %v", err)
	}
	if len(m.Versions) != 3 {
		t.Fatalf("版本数量不符: %d", len(m.Versions))
	}
	urls := f.fetcher.urls()
	if len(urls) != 2 || urls[0] != mirror || urls[1] != ManifestURL {
		t.Fatalf("应当先镜像后官方，实际顺序: %v", urls)
	}
	assertNoFile(t, f.path("versions/.manifest.json.tmp"))
}
