package main

import (
	"context"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/launch"
)

// TestShutdownCancelsPreparingLaunch 断言退出时取消还在补全 / 装配的启动。
func TestShutdownCancelsPreparingLaunch(t *testing.T) {
	a := NewApp()
	entry := a.launchSlot("1.20.1")
	ctx, cancel := context.WithCancel(context.Background())
	entry.mu.Lock()
	entry.starting = true
	entry.cancel = cancel
	entry.mu.Unlock()

	a.shutdown()

	if ctx.Err() == nil {
		t.Fatal("退出启动器应当取消正在准备的启动上下文")
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if !entry.stopRequested {
		t.Fatal("正在准备的启动应标记为已请求结束")
	}
}

// TestShutdownStopsUnloggedSession 断言退出时结束刚拉起、尚未进入运行状态的游戏进程。
func TestShutdownStopsUnloggedSession(t *testing.T) {
	a := NewApp()
	entry := a.launchSlot("1.20.1")
	session := &launch.Session{}
	entry.attach(session)

	a.shutdown()

	if !session.Stopped() {
		t.Fatal("尚未输出启动日志的会话在退出启动器时应被结束")
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if !entry.stopRequested {
		t.Fatal("启动中的会话应标记为已请求结束")
	}
}

// TestShutdownLeavesRunningSession 断言已经进入运行状态的游戏不会因为关闭启动器被结束。
func TestShutdownLeavesRunningSession(t *testing.T) {
	a := NewApp()
	entry := a.launchSlot("1.20.1")
	session := &launch.Session{}
	entry.attach(session)
	entry.markLogged()

	a.shutdown()

	if session.Stopped() {
		t.Fatal("已经进入运行状态的游戏不应被关闭启动器结束")
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.stopRequested {
		t.Fatal("运行中的游戏不应被标记为停止")
	}
}

// TestLaunchRejectedAfterShutdown 断言退出后不再接受新的启动请求。
func TestLaunchRejectedAfterShutdown(t *testing.T) {
	a := NewApp()
	a.shutdown()
	err := a.LaunchInstance("1.20.1")
	if err == nil || !strings.Contains(err.Error(), "正在退出") {
		t.Fatalf("退出后启动应被拒绝，实际: %v", err)
	}
}
