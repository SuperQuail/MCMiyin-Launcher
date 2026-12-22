// Package update 实现启动器的自动更新：从 GitHub Release 检查、下载并替换自身。
//
// 分工：
//
//   - version.go：版本号比较（认不出来就当没有更新）
//   - mirror.go：GitHub 镜像前缀与 URL 改写
//   - net.go：代理自动选择 + **并发竞速**下载
//   - check.go：查 Releases、挑最新、校验摘要
//   - apply.go：解开更新包、生成替换脚本
//
// 设计上的两条底线：
//
//  1. **网络问题不算错误**：检查失败会包进 UpdateCheck.Error 原样返回，
//     界面显示"检查失败"就行，不该弹一堆红字吓人。
//  2. **不确定就不动**：版本号认不出来、摘要对不上、包里没有 exe、条目越界 ——
//     一律拒绝，宁可让用户手动下载。
package update

import "strconv"

// Reporter 是更新过程的实时反馈：**把"正在做什么"报给界面**。
//
// 界面靠它渲染内嵌终端与进度条。两个回调都可以留 nil ——
// 不关心反馈的调用方（启动时的静默检查）传零值就行。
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

// humanSize 把字节数说成人话。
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
