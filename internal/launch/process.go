package launch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 日志与崩溃分析相关的常量。
const (
	// maxLogLineBytes 是单行日志的缓冲上限：超过时先把已有内容作为一行输出，
	// 避免单行过长（如超长堆栈）耗尽内存。
	maxLogLineBytes = 64 * 1024
	// crashReportLimit 是返回给前端的 crash-report 内容上限（512KB）。
	crashReportLimit = 512 * 1024
	// logTailSize 是保留给崩溃分析的日志尾部行数。
	logTailSize = 200
)

// Result 是一次启动结束后的结果，也就是 launch:done 事件的载荷。
type Result struct {
	InstanceID string `json:"instance_id"`
	// ExitCode 进程退出码（被信号杀死时为 -1）。
	ExitCode int `json:"exit_code"`
	// Launched 日志里是否出现过「游戏确实已启动」的标记。
	Launched bool `json:"launched"`
	// Crashed 是否属于异常退出：exit_code != 0 或生成了 crash-report，且不是用户主动结束。
	Crashed bool `json:"crashed"`
	// UserStopped 是否是用户点「结束游戏」结束的（此时不弹出崩溃窗口）。
	UserStopped bool `json:"user_stopped"`
	// CrashReportPath 本次启动新生成 / 更新的最新 crash-report 路径；没有则为空。
	CrashReportPath string `json:"crash_report_path"`
	// CrashReport crash-report 的内容（最多 512KB）。
	CrashReport string `json:"crash_report"`
	// Reason 崩溃原因的中文精简分析（crashed=false 时为空）。
	Reason string `json:"reason"`
}

// Sink 是启动过程的回调集合，两个回调都可以为 nil。
//
// OnLog 在每读到一行日志时调用（stdout 与 stderr 合并），OnDone 在进程退出、
// 结果算好之后调用一次。
type Sink struct {
	OnLog  func(line string)
	OnDone func(result Result)
}

// Session 是一次运行中的游戏进程。
type Session struct {
	// InstanceID 会话对应的实例 id。
	InstanceID string

	plan *Plan
	cmd  *exec.Cmd
	pid  int

	mu       sync.Mutex
	stopped  bool
	launched bool
	tail     []string
	result   Result
	done     chan struct{}
}

// PID 返回游戏进程的 pid（未启动时为 0）。
func (s *Session) PID() int { return s.pid }

// Done 返回一个在会话完全结束（结果已算好、OnDone 已回调）后关闭的 channel。
func (s *Session) Done() <-chan struct{} { return s.done }

// Result 返回会话结束后的结果；会话还没结束时返回零值。
func (s *Session) Result() Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.result
}

// Stop 结束这个会话的进程（用户主动点「结束游戏」）。
//
// 被 Stop 结束的会话在 launch:done 里带 user_stopped=true、crashed=false，
// 前端据此不弹出崩溃窗口。重复调用与进程已退出时都是安全的。
func (s *Session) Stop() {
	select {
	case <-s.done:
		return // 会话已结束，此时不改写为「用户结束」
	default:
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	s.mu.Unlock()

	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
}

// Stopped 返回会话是否已经被 Stop 标记为用户结束。
func (s *Session) Stopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

// launchExecutable 解析实际用于启动游戏的可执行文件。
//
// Windows 上若允许使用 javaw（设置里的「使用 javaw.exe」，缺省开启）且 java 路径
// 指向 java.exe 而同目录存在 javaw.exe，则改用 javaw.exe：GUI 子系统的进程不会
// 弹出控制台窗口，也不会影响游戏窗口显示（对齐 HMCL 的处理）。返回的第二个值表示
// 是否使用了 GUI 子系统可执行文件（false 时 Start 以 CREATE_NO_WINDOW 隐藏控制台）。
func launchExecutable(javaPath string, useJavaw bool) (string, bool) {
	if useJavaw && runtime.GOOS == "windows" {
		if exe, ok := resolveJavaw(javaPath); ok {
			return exe, true
		}
	}
	return javaPath, false
}

// resolveJavaw 在 javaPath 指向 java.exe 且同目录存在 javaw.exe 时返回后者。
func resolveJavaw(javaPath string) (string, bool) {
	if !strings.EqualFold(filepath.Base(javaPath), "java.exe") {
		return "", false
	}
	sibling := filepath.Join(filepath.Dir(javaPath), "javaw.exe")
	if info, err := os.Stat(sibling); err == nil && !info.IsDir() {
		return sibling, true
	}
	return "", false
}

// Start 启动游戏进程并立刻返回（进程的等待与日志读取在后台 goroutine 里做）。
//
// 流程：执行启动前命令（PreCommand，非零退出即视为启动失败）→ 以 nice 前缀（非
// Windows）或进程创建后设置优先级（Windows）创建游戏进程 → 写入游玩时间记录。
// stdout 与 stderr 合并成逐行日志交给 sink.OnLog；进程退出后执行退出后命令
// （PostCommand，失败只记日志），算出 Result 交给 sink.OnDone。ctx 被取消时进程
// 会被终止（启动器退出时的兜底）。
func Start(ctx context.Context, plan *Plan, sink Sink) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, errors.New("launch: 缺少启动方案")
	}
	if strings.TrimSpace(plan.Java.Path) == "" {
		return nil, errors.New("launch: 未指定 Java 可执行文件")
	}
	if plan.MainClass == "" {
		return nil, errors.New("launch: 缺少主类")
	}

	executable, guiBinary := executableOf(plan)
	cmd := exec.CommandContext(ctx, executable, plan.Arguments...)
	// 非 Windows 平台的进程优先级用 nice 前缀实现（对齐 HMCL 的 nice -n 包装）。
	if prefix := niceArgs(plan.ProcessPriority, plan.OS); len(prefix) > 0 {
		cmd = exec.CommandContext(ctx, prefix[0], append(append(prefix[1:], executable), plan.Arguments...)...)
	}
	cmd.Dir = plan.GameDir
	configureProcess(cmd, guiBinary)
	cmd.Env = mergeEnv(os.Environ(), plan.Env)

	s := &Session{
		InstanceID: plan.InstanceID,
		plan:       plan,
		cmd:        cmd,
		done:       make(chan struct{}),
	}

	writer := newLineWriter(func(line string) {
		s.addLog(line)
		if sink.OnLog != nil {
			sink.OnLog(line)
		}
	})
	cmd.Stdout = writer
	cmd.Stderr = writer

	if err := runPreCommandContext(ctx, plan); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// 启动前记下 crash-reports 的状态，退出后靠它找出「本次新生成」的报告。
	before := snapshotCrashReports(plan.GameDir)

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动进程失败：%v", err)
	}
	s.pid = cmd.Process.Pid
	_ = applyPriorityOf(s.pid, plan.ProcessPriority)
	recordLastPlayed(plan.VersionDir)

	go s.wait(writer, sink, before)
	return s, nil
}

// executableOf 返回启动用的可执行文件：优先用 Prepare 算好的结果，方案里没写时
// 按 Java 路径重新判定（保持对直接构造 Plan 的调用方兼容）。
func executableOf(plan *Plan) (string, bool) {
	exe := strings.TrimSpace(plan.Executable)
	if exe == "" {
		return launchExecutable(plan.Java.Path, true)
	}
	gui := !strings.EqualFold(filepath.Base(exe), "java.exe")
	return exe, gui
}

// mergeEnv 把额外环境变量合并进进程环境（同名项以 extra 为准，写在最后）。
func mergeEnv(base []string, extra map[string]string) []string {
	if len(extra) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(extra))
	out = append(out, base...)
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+extra[k])
	}
	return out
}

// shellCommand 返回在系统 shell 里执行一条命令的 argv 与需要清空的首个参数处理：
// Windows 用 cmd /c，其它平台用 /bin/sh -c（对齐 HMCL 用系统 shell 执行前后置命令）。
func shellCommand(osName, command string) (string, []string) {
	if osName == osWindows {
		return "cmd", []string{"/c", command}
	}
	return "/bin/sh", []string{"-c", command}
}

// runPreCommand 执行启动前命令：空命令直接跳过，非零退出时返回带输出的错误。
func runPreCommand(plan *Plan) error {
	return runPreCommandContext(context.Background(), plan)
}

func runPreCommandContext(ctx context.Context, plan *Plan) error {
	command := strings.TrimSpace(plan.PreCommand)
	if command == "" {
		return nil
	}
	shell, args := shellCommand(plan.OS, command)
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Dir = plan.GameDir
	cmd.Env = mergeEnv(os.Environ(), plan.Env)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("启动前命令执行失败：%v（输出：%s）", err, lastLines(string(output), 5))
	}
	return nil
}

// runPostCommand 执行退出后命令：空命令直接跳过；失败只返回错误由调用方记日志。
func runPostCommand(plan *Plan) error {
	command := strings.TrimSpace(plan.PostCommand)
	if command == "" {
		return nil
	}
	shell, args := shellCommand(plan.OS, command)
	cmd := exec.Command(shell, args...)
	cmd.Dir = plan.GameDir
	cmd.Env = mergeEnv(os.Environ(), plan.Env)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("退出后命令执行失败：%v（输出：%s）", err, lastLines(string(output), 5))
	}
	return nil
}

// lastLines 取输出的最后 n 行（用于错误提示）。
func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\r\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	return strings.Join(lines, " / ")
}

// recordLastPlayed 在实例目录写入游玩时间标记（Unix 毫秒时间戳文本）。
//
// 实例列表优先读这个文件作为「最后游玩时间」，读不到时退回目录修改时间。
// 写入失败不影响启动。
func recordLastPlayed(versionDir string) {
	if strings.TrimSpace(versionDir) == "" {
		return
	}
	stamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	_ = os.WriteFile(filepath.Join(versionDir, lastPlayedFileName), []byte(stamp), 0o644)
}

// lastPlayedFileName 是实例目录里记录最后游玩时间的文件名（内容为 Unix 毫秒）。
const lastPlayedFileName = ".lastplayed"

// niceArgs 返回非 Windows 平台的进程优先级包装（对齐 HMCL 的 nice -n 取值）；
// Windows 通过进程创建后的 SetPriorityClass 设置，normal 不包装。
func niceArgs(priority, osName string) []string {
	if osName == osWindows {
		return nil
	}
	switch normalizePriority(priority) {
	case priorityHigh:
		return []string{"nice", "-n", "-5"}
	case priorityBelowNormal:
		return []string{"nice", "-n", "1"}
	case priorityLow:
		return []string{"nice", "-n", "5"}
	default:
		return nil
	}
}

// wait 等进程退出，然后算结果、回调 sink.OnDone。
func (s *Session) wait(writer *lineWriter, sink Sink, before map[string]fileStamp) {
	defer close(s.done)
	// Linux / macOS 下为 natives 目录临时创建的 ASCII 符号链接随进程结束一并删除。
	defer removeNativesAlias(s.plan)

	_ = s.cmd.Wait()
	// 输出最后一行（无换行结尾）的内容。
	writer.Flush()

	// 退出后命令：失败只记进日志，不改变本次启动的退出状态。
	if err := runPostCommand(s.plan); err != nil {
		s.addLog(err.Error())
		if sink.OnLog != nil {
			sink.OnLog(err.Error())
		}
	}

	exitCode := 0
	if s.cmd.ProcessState != nil {
		exitCode = s.cmd.ProcessState.ExitCode()
	} else {
		exitCode = -1
	}

	s.mu.Lock()
	stopped := s.stopped
	launched := s.launched
	tail := strings.Join(s.tail, "\n")
	s.mu.Unlock()

	result := Result{
		InstanceID:  s.InstanceID,
		ExitCode:    exitCode,
		Launched:    launched,
		UserStopped: stopped,
	}

	reportPath, report := findCrashReport(s.plan.GameDir, before)
	result.CrashReportPath = reportPath
	result.CrashReport = report

	if stopped {
		// 用户主动结束：不算崩溃，也不给崩溃原因。
		result.Crashed = false
		result.Reason = ""
	} else {
		result.Crashed = exitCode != 0 || reportPath != ""
		if result.Crashed {
			result.Reason = AnalyzeCrash(report, tail, exitCode)
		}
	}

	s.mu.Lock()
	s.result = result
	s.mu.Unlock()

	if sink.OnDone != nil {
		sink.OnDone(result)
	}
}

// addLog 记录一行日志：判断是否「确实启动过」，并把最近若干行留在尾部供崩溃分析。
func (s *Session) addLog(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.launched && looksLaunched(line) {
		s.launched = true
	}
	s.tail = append(s.tail, line)
	if len(s.tail) > logTailSize {
		// 保留最近的 logTailSize 行。
		s.tail = append(s.tail[:0], s.tail[len(s.tail)-logTailSize:]...)
	}
}

// logTail 返回尾部日志（用于单测与调试）。
func (s *Session) logTail() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.tail, "\n")
}

// ---------- 日志按行切分 ----------

// lineWriter 把进程输出切成一行行文本。
//
// stdout 与 stderr 都写进同一个 lineWriter（os/exec 会各自起一个 goroutine 拷贝，
// 所以这里用互斥锁串行化），这样两路输出天然合并成一条日志流，对齐 HMCL
// 日志窗口「stdout/stderr 混在一起按时间排列」的效果。
type lineWriter struct {
	mu     sync.Mutex
	buf    []byte
	onLine func(string)
}

// newLineWriter 创建一个按行回调的 writer。
func newLineWriter(onLine func(string)) *lineWriter {
	return &lineWriter{onLine: onLine}
}

// Write 把 p 追加进缓冲，并按换行切成整行回调出去。
func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.buf = append(w.buf, p...)
	for {
		idx := bytes.IndexByte(w.buf, '\n')
		if idx < 0 {
			// 没有换行：若缓冲已达上限（超长行），则先作为一行输出。
			if len(w.buf) >= maxLogLineBytes {
				w.emit(string(w.buf))
				w.buf = w.buf[:0]
			}
			return len(p), nil
		}
		line := string(w.buf[:idx])
		w.buf = append(w.buf[:0], w.buf[idx+1:]...)
		w.emit(line)
	}
}

// Flush 输出缓冲中剩余的不完整行（进程退出后调用）。
func (w *lineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) == 0 {
		return
	}
	line := string(w.buf)
	w.buf = w.buf[:0]
	w.emit(line)
}

// emit 去掉行尾的 \r（Windows 换行）后回调；回调在持锁状态下进行，
// 保证日志顺序与读到的顺序一致。
func (w *lineWriter) emit(line string) {
	line = strings.TrimRight(line, "\r")
	if w.onLine != nil {
		w.onLine(line)
	}
}

// ---------- 是否确实启动过 ----------

// launchMarkers 是「游戏确实已启动」的日志标记（小写比较），对齐 HMCL 的日志判断思路：
// 现代版本看声音引擎 / 纹理图集，老版本看 LWJGL 版本与 Setting user。
var launchMarkers = []string{
	"sound engine started",
	"created: ",
	"lwjgl version",
	"setting user:",
	"started on ",
	"openal initialized",
}

// LooksLaunched 判断一行日志是否为「游戏确实已启动」的标记。
func LooksLaunched(line string) bool {
	lower := strings.ToLower(line)
	for _, marker := range launchMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// looksLaunched 是包内使用的旧名字。
func looksLaunched(line string) bool { return LooksLaunched(line) }

// ---------- crash-report 发现 ----------

// fileStamp 是文件的状态快照（修改时间 + 大小），用来判断文件是否被改写过。
type fileStamp struct {
	modTime time.Time
	size    int64
}

// snapshotCrashReports 记录 <gameDir>/crash-reports 下每个文件的状态。
func snapshotCrashReports(gameDir string) map[string]fileStamp {
	dir := filepath.Join(gameDir, "crash-reports")
	out := make(map[string]fileStamp)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out[entry.Name()] = fileStamp{modTime: info.ModTime(), size: info.Size()}
	}
	return out
}

// findCrashReport 找出本次启动新生成 / 更新过的最新 crash-report，并读出内容。
//
// 没有就返回空字符串（这是常态：正常退出，或游戏未运行到写出 crash-report 的阶段）。
func findCrashReport(gameDir string, before map[string]fileStamp) (path, content string) {
	dir := filepath.Join(gameDir, "crash-reports")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", ""
	}

	type candidate struct {
		path    string
		modTime time.Time
	}
	found := make([]candidate, 0, 2)
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".txt") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		stamp := fileStamp{modTime: info.ModTime(), size: info.Size()}
		if old, ok := before[entry.Name()]; ok && old == stamp {
			// 内容与启动前一致：非本次写出。
			continue
		}
		found = append(found, candidate{path: filepath.Join(dir, entry.Name()), modTime: info.ModTime()})
	}
	if len(found) == 0 {
		return "", ""
	}
	// 最新的排前面。
	sort.SliceStable(found, func(i, j int) bool { return found[i].modTime.After(found[j].modTime) })

	path = found[0].path
	data, err := os.ReadFile(path)
	if err != nil {
		return path, ""
	}
	if len(data) > crashReportLimit {
		data = data[:crashReportLimit]
	}
	return path, string(data)
}
