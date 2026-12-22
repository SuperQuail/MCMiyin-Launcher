package install

import (
	"context"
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

// TestInstallWithMirrors 镜像可用时所有下载都走 BMCLAPI，不再碰官方源。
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
