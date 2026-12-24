package launch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// log4jConfigArg 是日志配置参数的写法（${path} 由参数装配替换成配置文件路径）。
const log4jConfigArg = "-Dlog4j.configurationFile=${path}"

// log4jConfigName 是启动器写在实例目录里的日志配置文件名（对齐 HMCL 的 log4j2.xml）。
const log4jConfigName = "log4j2.xml"

// 日志布局版本：1.7–1.11 自带的 log4j 2.0 不支持 {nolookups} 占位符，1.12 起才支持。
const (
	log4jLayoutNone = ""
	log4jLayout17   = "1.7"
	log4jLayout112  = "1.12"
)

// log4jLayoutFor 按基础版本（继承链根版本号）决定用哪套日志布局。
//
// 对齐 HMCL DefaultLauncher.isUsingLog4j：1.7 及以上由启动器写自己的 log4j 配置，
// 1.6.4 及更早没有 log4j，沿用版本 JSON 的 logging 配置。快照与其它无法识别的版本号
// 按现代版本处理（它们的 log4j 都支持 {nolookups}）。
func log4jLayoutFor(rootID string) string {
	v := strings.TrimSpace(rootID)
	if !isReleaseVersion(v) {
		return log4jLayout112
	}
	if !java.GameVersionAtLeast(v, "1.12") {
		if !java.GameVersionAtLeast(v, "1.7") {
			return log4jLayoutNone
		}
		return log4jLayout17
	}
	return log4jLayout112
}

// isReleaseVersion 判断版本号是否是正式版写法（"1.x" 开头且带数字，允许加载器后缀）。
func isReleaseVersion(v string) bool {
	if !strings.HasPrefix(v, "1.") || len(v) < 3 {
		return false
	}
	return v[2] >= '0' && v[2] <= '9'
}

// log4jConfigXML 返回纯文本 layout 的 log4j2 配置。
//
// 同时写到标准输出与 logs/latest.log，根级别 info；1.12 起的配置带 {nolookups}
// 占位符与 NETWORK_PACKETS 过滤（这两项 1.7–1.11 的 log4j 不支持）。
func log4jConfigXML(layout string) string {
	pattern := "[%d{HH:mm:ss}] [%t/%level]: %msg%n"
	filters := ""
	if layout == log4jLayout112 {
		pattern = "[%d{HH:mm:ss}] [%t/%level]: %msg{nolookups}%n"
		filters = "\n            <filters>\n                <MarkerFilter marker=\"NETWORK_PACKETS\" onMatch=\"DENY\" onMismatch=\"NEUTRAL\"/>\n            </filters>"
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<Configuration status="WARN">
    <Appenders>
        <Console name="SysOut" target="SYSTEM_OUT">
            <PatternLayout pattern="%[1]s"/>
        </Console>
        <RollingRandomAccessFile name="LatestFile" fileName="logs/latest.log" filePattern="logs/%%d{yyyy-MM-dd}-%%i.log.gz">
            <PatternLayout pattern="%[1]s"/>
            <Policies>
                <OnStartupTriggeringPolicy/>
                <TimeBasedTriggeringPolicy/>
            </Policies>
        </RollingRandomAccessFile>
    </Appenders>
    <Loggers>
        <Root level="info">%[2]s
            <AppenderRef ref="SysOut"/>
            <AppenderRef ref="LatestFile"/>
        </Root>
    </Loggers>
</Configuration>
`, pattern, filters)
}

// writeLog4jConfig 把日志配置原子写入实例目录：先写同目录临时文件，再 rename 覆盖，
// 每次都重写（用户改坏的文件会被恢复）。
func writeLog4jConfig(path, layout string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, log4jConfigName+"-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(log4jConfigXML(layout)); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	_ = os.Chmod(tmpName, 0o644)
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// prepareLogConfig 决定这次启动使用的日志配置，返回参数写法、本地路径与不阻断启动的提示。
//
// 1.7 及以上的版本由启动器写一份纯文本 layout 的 log4j2 配置到实例目录
// （<versions>/<id>/log4j2.xml），与 HMCL 一致：官方版本 JSON 的 logging 配置用的是
// XML layout，日志窗口里会显示成 <log4j:Event …> 原始 XML。1.6.4 及更早的版本与写入
// 失败时退回版本 JSON 的 logging.client（assets/log_configs/<id>）。
func prepareLogConfig(gameDir, versionDir, rootID string, merged versionJSON) (arg, path, warning string, err error) {
	layout := log4jLayoutFor(rootID)
	if layout == log4jLayoutNone {
		arg, path, err = resolveLogConfig(gameDir, merged)
		return arg, path, "", err
	}
	target := filepath.Join(versionDir, log4jConfigName)
	if writeErr := writeLog4jConfig(target, layout); writeErr != nil {
		// 写入失败不阻断启动：改用版本 JSON 的日志配置，并给出提示。
		arg, path, err = resolveLogConfig(gameDir, merged)
		if err != nil {
			return "", "", "", err
		}
		return arg, path, fmt.Sprintf("写入日志配置 %s 失败（%v），本次改用版本自带的日志配置", target, writeErr), nil
	}
	return log4jConfigArg, target, "", nil
}
