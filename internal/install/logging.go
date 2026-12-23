package install

import (
	"fmt"
	"path/filepath"
	"strings"
)

// logConfigDir 是日志配置文件在游戏目录里的相对目录。
//
// 布局对齐 HMCL DefaultGameRepositoryLayout.getLoggingObject：日志配置存放在
// assets/log_configs/ 下（所有版本共用），文件名取版本 JSON 的 logging.client.file.id。
const logConfigDir = "assets/log_configs"

// clientLogConfig 取出 logging.client 这一项；没有配置或缺少文件名时第二个返回值为 false。
//
// 官方清单从 1.7 起在版本 JSON 里带 logging.client：file 描述要下载的日志配置文件，
// argument 是启动时追加的 JVM 参数（形如 -Dlog4j.configurationFile=${path}）。
func clientLogConfig(v versionJSON) (loggingInfo, bool) {
	if len(v.Logging) == 0 {
		return loggingInfo{}, false
	}
	info, ok := v.Logging["client"]
	if !ok {
		return loggingInfo{}, false
	}
	info.File.ID = strings.TrimSpace(info.File.ID)
	info.File.URL = strings.TrimSpace(info.File.URL)
	if info.File.ID == "" {
		return loggingInfo{}, false
	}
	return info, true
}

// logConfigDest 算出日志配置文件在游戏目录里的本地路径。
//
// 文件名来自版本 JSON，同样走 resolveUnder 拒绝绝对路径与「..」穿越。
func logConfigDest(gameDir string, info loggingInfo) (string, error) {
	root := filepath.Join(gameDir, filepath.FromSlash(logConfigDir))
	dest, err := resolveUnder(root, info.File.ID)
	if err != nil {
		return "", fmt.Errorf("install: 日志配置 %q 的路径非法: %w", info.File.ID, err)
	}
	return dest, nil
}
