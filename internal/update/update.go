// Package update 实现启动器的自动更新：从 GitHub Release 检查、下载并替换自身。
//
// 分工：
//
//   - version.go：版本号比较（无法识别时视为没有更新）
//   - mirror.go：GitHub 镜像前缀与 URL 改写
//   - net.go：代理自动选择与并发竞速下载
//   - check.go：查询 Releases、挑选最新版本、校验摘要
//   - apply.go：解开更新包、生成替换脚本
//
// 设计上的两条原则：
//
//  1. 网络问题不算错误：检查失败的原因包进 UpdateCheck.Error 原样返回，
//     界面显示「检查失败」即可，不应弹出大量错误信息。
//  2. 不确定就不改动：版本号无法识别、摘要不匹配、包内没有 exe、条目越界等情况
//     一律拒绝，由用户手动下载。
package update

import "strconv"

// Reporter 是更新过程的实时反馈：把当前进展报告给界面。
//
// 界面据此渲染内嵌终端与进度条。两个回调都可以为 nil，
// 不关心反馈的调用方（启动时的静默检查）传零值即可。
type Reporter struct {
	// Log 写一行日志。
	Log func(string)
	// Progress 报下载进度（已下载字节, 总字节或 <=0 表示未知）。
	Progress func(done, total int64)
}

// say 写一行日志。
func (r Reporter) say(message string) {
	if r.Log != nil {
		r.Log(message)
	}
}

// tell 报一次下载进度。
func (r Reporter) tell(done, total int64) {
	if r.Progress != nil {
		r.Progress(done, total)
	}
}

// humanSize 把字节数格式化为易读的容量文本。
func humanSize(bytes int64) string {
	units := [4]string{"B", "KB", "MB", "GB"}
	value := float64(bytes)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return strconv.FormatInt(bytes, 10) + " B"
	}
	return strconv.FormatFloat(value, 'f', 2, 64) + " " + units[unit]
}
