package install

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// TestMirrorURL 覆盖各个官方前缀的镜像改写与未匹配时的原样返回。
func TestMirrorURL(t *testing.T) {
	cases := []struct {
		name     string
		original string
		want     string
	}{
		{
			name:     "版本清单",
			original: "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json",
			want:     "https://bmclapi2.bangbang93.com/mc/game/version_manifest_v2.json",
		},
		{
			name:     "piston-meta 下的版本 JSON",
			original: "https://piston-meta.mojang.com/v1/packages/abc/1.20.1.json",
			want:     "https://bmclapi2.bangbang93.com/v1/packages/abc/1.20.1.json",
		},
		{
			name:     "launchermeta",
			original: "https://launchermeta.mojang.com/v1/packages/abc/5.json",
			want:     "https://bmclapi2.bangbang93.com/v1/packages/abc/5.json",
		},
		{
			name:     "launcher",
			original: "https://launcher.mojang.com/v1/objects/abc/client.jar",
			want:     "https://bmclapi2.bangbang93.com/v1/objects/abc/client.jar",
		},
		{
			name:     "piston-data",
			original: "https://piston-data.mojang.com/v1/objects/abc/client.jar",
			want:     "https://bmclapi2.bangbang93.com/v1/objects/abc/client.jar",
		},
		{
			name:     "Maven 依赖库",
			original: "https://libraries.minecraft.net/com/example/lib/1.0/lib-1.0.jar",
			want:     "https://bmclapi2.bangbang93.com/maven/com/example/lib/1.0/lib-1.0.jar",
		},
		{
			name:     "资源对象",
			original: "https://resources.download.minecraft.net/ab/abcdef",
			want:     "https://bmclapi2.bangbang93.com/assets/ab/abcdef",
		},
		{
			name:     "大写 scheme 也能认",
			original: "HTTPS://PISTON-META.MOJANG.COM/mc/game/version_manifest_v2.json",
			want:     "https://bmclapi2.bangbang93.com/mc/game/version_manifest_v2.json",
		},
		{
			name:     "未匹配前缀原样返回（Mojang 首页）",
			original: "https://www.minecraft.net/content",
			want:     "https://www.minecraft.net/content",
		},
		{
			name:     "未匹配前缀原样返回（Fabric 元数据）",
			original: "https://meta.fabricmc.net/v2/versions/loader",
			want:     "https://meta.fabricmc.net/v2/versions/loader",
		},
		{
			name:     "前缀相近的域名不应被误改",
			original: "https://piston-meta.mojang.com.evil.example/v1/x.json",
			want:     "https://piston-meta.mojang.com.evil.example/v1/x.json",
		},
		{
			name:     "已经是镜像地址时保持不动",
			original: "https://bmclapi2.bangbang93.com/maven/com/example/lib/1.0/lib-1.0.jar",
			want:     "https://bmclapi2.bangbang93.com/maven/com/example/lib/1.0/lib-1.0.jar",
		},
		{
			name:     "空串",
			original: "",
			want:     "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := MirrorURL(c.original); got != c.want {
				t.Fatalf("MirrorURL(%q) = %q，期望 %q", c.original, got, c.want)
			}
		})
	}
}

// TestInstallWithMirrors 镜像可用时所有下载都走 BMCLAPI，不访问官方源。
func TestInstallWithMirrors(t *testing.T) {
	f := newFixture(t)
	if added := f.fetcher.mirrorAll(); added == 0 {
		t.Fatal("测试数据里没有可镜像的地址")
	}
	inst := f.newInstaller(Options{UseMirrors: true})
	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("走镜像安装失败: %v", err)
	}
	for _, url := range f.fetcher.urls() {
		if strings.Contains(url, "mojang.com") || strings.Contains(url, "minecraft.net") {
			t.Fatalf("镜像可用时不应请求官方地址，实际请求: %s", url)
		}
	}
	// 文件树依然正确。
	assertFile(t, f.path("versions/1.20.1/1.20.1.jar"), f.clientJar)
	assertFile(t, f.path("libraries/"+libPathCommon), f.commonLib)
}

// TestInstallMirrorFallback 镜像全部失败时逐个回退官方地址，安装仍能完成。
func TestInstallMirrorFallback(t *testing.T) {
	f := newFixture(t)
	f.fetcher.failPrefix(MirrorBase)
	inst := f.newInstaller(Options{UseMirrors: true})
	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("镜像失败后应当回退官方地址，实际报错: %v", err)
	}

	urls := f.fetcher.urls()
	if len(urls) < 8 {
		t.Fatalf("请求次数过少，似乎没有走镜像+回退: %v", urls)
	}
	// 客户端 jar：先镜像、后官方。
	var clientSeq []string
	for _, url := range urls {
		if strings.Contains(url, "client.jar") {
			clientSeq = append(clientSeq, url)
		}
	}
	if len(clientSeq) != 2 || clientSeq[0] != MirrorURL(urlClientJar) || clientSeq[1] != urlClientJar {
		t.Fatalf("客户端 jar 应当先镜像后官方，实际顺序: %v", clientSeq)
	}

	// 回退后目标文件是官方内容（镜像留下的半成品已被覆盖）。
	assertFile(t, f.path("versions/1.20.1/1.20.1.jar"), f.clientJar)
	assertFile(t, f.path("libraries/"+libPathCommon), f.commonLib)
	for _, hash := range f.assetHashes {
		assertFile(t, f.path("assets/objects/"+hash[:2]+"/"+hash), f.assetContents[hash])
	}
}

// TestInstallMirrorAndOfficialBothFail 镜像与官方都失败时给出中文错误。
func TestInstallMirrorAndOfficialBothFail(t *testing.T) {
	f := newFixture(t)
	f.fetcher.failPrefix(MirrorBase)
	f.fetcher.failPrefix(urlClientJar)
	inst := f.newInstaller(Options{UseMirrors: true})
	err := inst.InstallVersion(context.Background(), testVersionID, nil)
	if err == nil {
		t.Fatal("镜像与官方都失败时应当报错")
	}
	if !strings.Contains(err.Error(), "下载客户端 jar 失败") {
		t.Fatalf("错误信息应当指出是哪一步失败，实际: %v", err)
	}
}

// TestInstallMirrorAndOfficialBothFailMessage 两个源都失败时，错误文案应简短且易于理解：
// 带「镜像与官方源均下载失败」，只保留两边的根因（不重复长 URL），并且仍能用
// errors.Is / errors.As 追溯原始错误。
func TestInstallMirrorAndOfficialBothFailMessage(t *testing.T) {
	// 用一个「和真实下载器同形状」的假下载器：外层文案带 URL，根因在内层
	// （internal/download 的 Manager.Fetch 就是这么包的）。
	inner := errors.New("HTTP 404 Not Found")
	fetcher := &shapedFailFetcher{inner: inner}
	inst := NewInstaller(t.TempDir(), fetcher, Options{UseMirrors: true})

	err := inst.fetchWithFallback(context.Background(), urlClientJar, filepath.Join(t.TempDir(), "client.jar"), "", nil)
	if err == nil {
		t.Fatal("镜像与官方都失败时应当报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "镜像与官方源均下载失败") {
		t.Fatalf("错误信息应当说明两个源都失败，实际: %s", msg)
	}
	if !strings.Contains(msg, "镜像：HTTP 404 Not Found") || !strings.Contains(msg, "官方：HTTP 404 Not Found") {
		t.Fatalf("错误信息应当分别给出两边的根因，实际: %s", msg)
	}
	// 两边完整的长 URL 不该再各重复一遍。
	if strings.Contains(msg, MirrorBase) || strings.Contains(msg, "piston-data.mojang.com") {
		t.Fatalf("错误信息不应重复完整 URL，实际: %s", msg)
	}
	// 原始错误仍然可追溯（errors.Is / As 照旧可用）。
	if !errors.Is(err, inner) {
		t.Fatalf("错误链应当保留原始错误，实际: %v", err)
	}
}

// shapedFailFetcher 模拟真实下载器的错误形状：外层「下载 <URL> 失败: 」，根因在内层。
type shapedFailFetcher struct {
	inner error
}

// Fetch 实现 Fetcher 接口。
func (f *shapedFailFetcher) Fetch(_ context.Context, url, _, _ string, _ func(int64, int64)) error {
	return fmt.Errorf("下载 %s 失败: %w", url, f.inner)
}

// TestBriefError 检查「取根因」的助手：多层包装只留最内层，空错误有兜底文案。
func TestBriefError(t *testing.T) {
	inner := errors.New("HTTP 404 Not Found")
	wrapped := fmt.Errorf("下载 %s 失败: %w", "https://example.com/a.jar", inner)
	if got := briefError(wrapped); got != "HTTP 404 Not Found" {
		t.Fatalf("briefError 应当取最内层原因，实际 %q", got)
	}
	if got := briefError(nil); got != "" {
		t.Fatalf("briefError(nil) 应当返回空串，实际 %q", got)
	}
	if got := briefError(errors.New("   ")); got == "" {
		t.Fatal("文案为空时应当有兜底")
	}
	// 多错误（errors.Join）不继续向下拆分，但也不能崩溃。
	joined := errors.Join(inner, errors.New("另一个错误"))
	if got := briefError(joined); got == "" {
		t.Fatal("多错误也要给出非空文案")
	}
}

// TestInstallWithoutMirrors 关闭镜像时只请求官方地址。
func TestInstallWithoutMirrors(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{UseMirrors: false})
	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	for _, url := range f.fetcher.urls() {
		if strings.Contains(url, "bmclapi2") {
			t.Fatalf("关闭镜像时不应请求镜像地址，实际请求: %s", url)
		}
	}
}

// TestFetchWithFallbackUnmatchedURL 无法镜像的地址直接走原地址。
func TestFetchWithFallbackUnmatchedURL(t *testing.T) {
	f := newFixture(t)
	const raw = "https://meta.fabricmc.net/v2/versions/loader"
	f.fetcher.set(raw, []byte("fabric-meta"))
	inst := f.newInstaller(Options{UseMirrors: true})
	dest := f.path("tmp/fabric.json")
	if err := inst.fetchWithFallback(context.Background(), raw, dest, "", nil); err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if urls := f.fetcher.urls(); len(urls) != 1 || urls[0] != raw {
		t.Fatalf("未匹配镜像的地址应当原样请求，实际: %v", urls)
	}
	assertFile(t, dest, []byte("fabric-meta"))
}
