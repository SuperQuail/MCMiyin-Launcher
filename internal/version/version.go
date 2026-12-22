// Package version 提供启动器自身的版本号。
//
// 单一事实来源是这里的 Version；发布构建时可用
// `-ldflags "-X github.com/SuperQuail/MCMiyin-Launcher/internal/version.Version=0.2.0"`
// 覆盖，日常源码里与 tag（v0.2.0）保持一致。
package version

// Version 是启动器当前版本（普通 semver，预发行写 `0.2.0-alpha.1`）。
var Version = "0.1.0"

// Current 返回对外展示的版本号。
func Current() string {
	return Version
}
