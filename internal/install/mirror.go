package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// 官方下载源根地址。
const (
	// DefaultLibraryBase 是 Maven 依赖库的官方根地址。
	DefaultLibraryBase = "https://libraries.minecraft.net/"
	// DefaultAssetBase 是资源对象（assets/objects）的官方根地址。
	DefaultAssetBase = "https://resources.download.minecraft.net/"
	// MirrorBase 是 BMCLAPI 镜像根地址（国内访问 Mojang 官方源很慢）。
	MirrorBase = "https://bmclapi2.bangbang93.com"
)

// mirrorRules 是「官方前缀 → BMCLAPI 前缀」的映射表。
//
// BMCLAPI 的路径约定与官方不完全相同：
//   - piston-meta / launchermeta / launcher / piston-data：同路径直通；
//   - libraries.minecraft.net 下的 Maven 仓库：镜像放在 /maven/ 下；
//   - resources.download.minecraft.net 下的资源对象：镜像放在 /assets/ 下。
//
// 前缀都带结尾的 '/'，避免 "https://piston-meta.mojang.com.evil.com/" 这类
// 前缀误导匹配。
var mirrorRules = []struct {
	official string
	mirror   string
}{
	{"https://piston-meta.mojang.com/", MirrorBase + "/"},
	{"https://launchermeta.mojang.com/", MirrorBase + "/"},
	{"https://launcher.mojang.com/", MirrorBase + "/"},
	{"https://piston-data.mojang.com/", MirrorBase + "/"},
	{"https://libraries.minecraft.net/", MirrorBase + "/maven/"},
	{"https://resources.download.minecraft.net/", MirrorBase + "/assets/"},
}

// MirrorURL 把官方下载地址改写成 BMCLAPI 镜像地址；没有匹配的前缀时原样返回。
//
// 只改写 scheme + host 部分，路径保持不动（libraries / resources 会额外插入
// 镜像自己的路径段）。
func MirrorURL(original string) string {
	lower := strings.ToLower(original)
	for _, r := range mirrorRules {
		if strings.HasPrefix(lower, r.official) {
			// 命中的前缀是纯 ASCII，lower 与原串在该区间长度一致，可直接切片。
			return r.mirror + original[len(r.official):]
		}
	}
	return original
}

// noProgress 是传给 Fetcher 的空进度回调。
//
// 本包对多文件阶段按「文件个数」汇报进度，单文件内部的字节进度只在客户端
// jar 阶段透传；这里统一传空实现而不是 nil，免得下载器侧还要判空。
func noProgress(int64, int64) {}

// fetchWithFallback 下载一个文件：UseMirrors 打开时先试镜像，失败再回退官方。
//
// 候选源顺序对齐 HMCL 的 DownloadCandidates：先试镜像（primary candidate），失败
// 再换官方源；每个候选源内部的「重试 + 退避 + 超时」由 Fetcher（下载引擎，对应
// HMCL 的 FetchTask）负责，这里只管「换下一个源」。
//
// 镜像失败会先删掉可能写了一半的目标文件，避免回退时被当成可续传的半成品
// （不同源的字节不一定一致）。任意阶段 ctx 被取消都直接返回 ctx.Err()。
func (i *Installer) fetchWithFallback(ctx context.Context, url, dest, sha1Hex string, onProgress func(done, total int64)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if onProgress == nil {
		onProgress = noProgress
	}
	if !i.Options.UseMirrors {
		return i.Fetcher.Fetch(ctx, url, dest, sha1Hex, onProgress)
	}
	mirror := MirrorURL(url)
	if mirror == url {
		// 不是 Mojang 的地址（加载器、整合包等），没什么可镜像的。
		return i.Fetcher.Fetch(ctx, url, dest, sha1Hex, onProgress)
	}
	errMirror := i.Fetcher.Fetch(ctx, mirror, dest, sha1Hex, onProgress)
	if errMirror == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = os.Remove(dest)
	if errOfficial := i.Fetcher.Fetch(ctx, url, dest, sha1Hex, onProgress); errOfficial != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return &fallbackError{mirror: errMirror, official: errOfficial}
	}
	return nil
}

// fallbackError 是「镜像与官方源都失败」的错误。
//
// 文案只保留两边的根因（如「HTTP 404 Not Found」），不再把两个完整长 URL 各重复
// 一遍（下载器返回的错误里已经带了 URL，前端提示框里那样会读不下去）；Unwrap
// 仍然暴露两边的原始错误，errors.Is / errors.As 照旧可以追溯。
type fallbackError struct {
	mirror   error
	official error
}

// Error 实现 error。
func (e *fallbackError) Error() string {
	return fmt.Sprintf("镜像与官方源均下载失败（镜像：%s；官方：%s）",
		briefError(e.mirror), briefError(e.official))
}

// Unwrap 同时暴露两边的原始错误（Go 1.20+ 支持多错误 Unwrap）。
func (e *fallbackError) Unwrap() []error {
	return []error{e.mirror, e.official}
}

// briefError 取错误链最内层的根因文本，用来把「镜像与官方都失败」的文案压短。
//
// 下载器（internal/download 的 Manager.Fetch）把「下载 <脱敏后的 URL> 失败: 」
// 包在最外层，根因才是真正有用的那一句（HTTP 404 Not Found / sha1 校验失败 …）。
func briefError(err error) string {
	if err == nil {
		return ""
	}
	deepest := err
	for {
		next := errors.Unwrap(deepest)
		if next == nil {
			break
		}
		deepest = next
	}
	if text := strings.TrimSpace(deepest.Error()); text != "" {
		return text
	}
	if text := strings.TrimSpace(err.Error()); text != "" {
		return text
	}
	return "未知错误"
}
