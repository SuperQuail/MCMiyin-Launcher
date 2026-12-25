package launch

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// 这一组是 macOS / Linux 上的平台细节（对齐 HMCL DefaultLauncher）：
//   - macOS 的 dock 图标（-Xdock:icon）取资源索引里的 icons/minecraft.icns；
//   - Linux / macOS 下 natives 目录含非 ASCII 字符且游戏版本低于 1.19 时，
//     lwjgl 会把路径按 ASCII 编码而找不到 natives，需要一个纯 ASCII 的符号链接。

// dockIconObject 是资源索引里 macOS dock 图标的对象名。
const dockIconObject = "icons/minecraft.icns"

// dockIconPath 在资源索引里找 macOS dock 图标对应的对象文件。
//
// 返回 <assetsDir>/objects/<hash 前两位>/<hash> 的绝对路径；资源索引缺失、
// 没有该对象或对象文件不存在时返回空串。
func dockIconPath(assetsDir, assetsIndex string) string {
	assetsIndex = strings.TrimSpace(assetsIndex)
	if assetsDir == "" || assetsIndex == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(assetsDir, "indexes", assetsIndex+".json"))
	if err != nil {
		return ""
	}
	var index struct {
		Objects map[string]struct {
			Hash string `json:"hash"`
		} `json:"objects"`
	}
	if err := json.Unmarshal(data, &index); err != nil {
		return ""
	}
	object, ok := index.Objects[dockIconObject]
	if !ok {
		return ""
	}
	hash := strings.TrimSpace(object.Hash)
	if len(hash) < 2 || strings.ContainsAny(hash, `/\`) {
		return ""
	}
	path := filepath.Join(assetsDir, "objects", hash[:2], hash)
	if !isRegularFile(path) {
		return ""
	}
	return path
}

// needsASCIINativesAlias 判断是否需要为 natives 目录建一个纯 ASCII 的符号链接。
//
// 条件与 HMCL 一致：Linux / macOS、natives 目录路径含非 ASCII 字符、游戏版本低于 1.19。
func needsASCIINativesAlias(osName, nativesDir, gameVersion string) bool {
	if osName != osLinux && osName != osOSX {
		return false
	}
	if strings.TrimSpace(nativesDir) == "" || isASCII(nativesDir) {
		return false
	}
	// 1.19 起 lwjgl 已经能处理非 ASCII 路径。
	return !java.GameVersionAtLeast(gameVersion, "1.19")
}

// isASCII 判断字符串是否全部是 ASCII 字符。
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// nativesAliasPath 生成一个临时符号链接路径（放在系统临时目录下）。
func nativesAliasPath() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return filepath.Join(os.TempDir(), "miyin-natives")
	}
	return filepath.Join(os.TempDir(), "miyin-natives-"+hex.EncodeToString(buf[:]))
}

// createNativesAlias 为 natives 目录建一个纯 ASCII 的符号链接，返回链接路径。
//
// 只在启动器本身运行在 Linux / macOS 且目标平台就是本机时尝试（单测里把 OS 覆盖成
// osx / linux 时不会去动本机文件系统），此时返回空路径与 nil 错误。
func createNativesAlias(osName, nativesDir string) (string, error) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return "", nil
	}
	if normalizeOS(runtime.GOOS) != osName {
		return "", nil
	}
	alias := nativesAliasPath()
	if err := os.Symlink(nativesDir, alias); err != nil {
		return "", err
	}
	return alias, nil
}

// removeNativesAlias 删除启动时创建的 natives 符号链接。
func removeNativesAlias(plan *Plan) {
	if plan == nil || strings.TrimSpace(plan.NativesAlias) == "" {
		return
	}
	_ = os.Remove(plan.NativesAlias)
}
