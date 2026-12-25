package main

// shutdown 在窗口关闭 / 应用退出时清理正在进行的后台工作。
//
// 重点是启动流程：取消还在检查补全、装配或令牌刷新的启动上下文；对于已经拉起
// 进程但还没收到第一行日志（仍处于启动中）的会话，先按用户结束停止进程再取消
// 上下文。已经输出日志进入运行状态的游戏不在这里结束，保留关闭启动器后继续
// 运行的行为。重复调用只执行一次。
func (a *App) shutdown() {
	a.shutdownOnce.Do(func() {
		a.shuttingDown.Store(true)
		a.appLog.Info("启动器正在退出，终止进行中的启动流程")

		// 取消正在进行的安装与微软登录。
		a.installingMu.Lock()
		installCancel := a.installCancel
		a.installingMu.Unlock()
		if installCancel != nil {
			installCancel()
		}
		a.CancelMicrosoftLogin()

		a.launchesMu.Lock()
		entries := make([]*launchEntry, 0, len(a.launches))
		for _, entry := range a.launches {
			entries = append(entries, entry)
		}
		a.launchesMu.Unlock()

		for _, entry := range entries {
			entry.mu.Lock()
			session := entry.session
			starting := entry.starting
			logged := entry.logged
			cancel := entry.cancel
			stopSession := session != nil && !logged
			cancelCtx := starting || stopSession
			if cancelCtx {
				entry.stopRequested = true
			}
			entry.mu.Unlock()

			if stopSession {
				session.Stop()
			}
			if cancelCtx && cancel != nil {
				cancel()
			}
		}
	})
}
