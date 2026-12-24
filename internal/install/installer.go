package install

import (
	"context"
	"sync"
	"time"
)

// tailBufferLimit 是保留的安装器输出上限（字节）：失败时只需要最后几行。
const tailBufferLimit = 16 << 10

// runInstallerProcess 执行 `java -jar <安装器> --installClient <游戏目录>`，
// 工作目录为游戏目录，stdout 与 stderr 合并捕获。
//
// 返回安装器输出的最后几行（tail），便于失败时在错误信息里展示；ctx 被取消时
// 返回 ctx.Err()。
func runInstallerProcess(ctx context.Context, javaPath, installerJar, gameDir string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, installerTimeout)
	defer cancel()

	cmd := hiddenCmd(runCtx, javaPath, "-jar", installerJar, "--installClient", gameDir)
	cmd.Dir = gameDir
	out := &tailBuffer{limit: tailBufferLimit}
	cmd.Stdout = out
	cmd.Stderr = out
	// WaitDelay 保证 ctx 取消后不会因管道未关闭而无限等待。
	cmd.WaitDelay = 2 * time.Second

	err := cmd.Run()
	tail := lastLines(out.String(), 5)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return tail, cerr
		}
		return tail, err
	}
	return tail, nil
}

// runPatcherProcess 执行 `java -cp <安装器> optifine.Patcher <基础版本客户端 jar> <安装器> <输出 jar>`，
// 用于旧版 OptiFine 安装器给客户端 jar 打补丁。
//
// 返回进程输出的最后几行（tail），便于失败时在错误信息里展示；ctx 被取消时
// 返回 ctx.Err()。
func runPatcherProcess(ctx context.Context, javaPath, installerJar, baseJar, destJar string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, installerTimeout)
	defer cancel()

	cmd := hiddenCmd(runCtx, javaPath, "-cp", installerJar, "optifine.Patcher", baseJar, installerJar, destJar)
	out := &tailBuffer{limit: tailBufferLimit}
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.WaitDelay = 2 * time.Second

	err := cmd.Run()
	tail := lastLines(out.String(), 5)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return tail, cerr
		}
		return tail, err
	}
	return tail, nil
}

// tailBuffer 是一个只保留最后 limit 字节的输出缓冲。
//
// 安装器的 stdout 与 stderr 由两个 goroutine 并发写入，因此这里加锁。
type tailBuffer struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

// Write 追加输出，超出上限时丢掉最早的内容。
func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.limit {
		b.data = b.data[len(b.data)-b.limit:]
	}
	return len(p), nil
}

// String 返回当前保留的输出。
func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}
