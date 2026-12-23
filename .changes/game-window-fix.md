---
type: fix
scope: launch
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: patch
---

修复游戏进程窗口不可见的问题：Windows 上不再对游戏进程使用 STARTUPINFO HideWindow，改为优先使用同目录的 javaw.exe（无控制台窗口且不影响游戏窗口显示），无 javaw.exe 时用 CREATE_NO_WINDOW 隐藏控制台。
