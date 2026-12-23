import { useEffect, useRef, useState } from "react";

import { isLaunching, launchStatusLabel } from "../../api/launch";
import { useAppState } from "../../state/AppState";
import { Button, Checkbox, Sheet } from "../../ui";
import "./launch.css";

/**
 * 日志窗口（对齐 HMCL `LogWindow`）：单窗口里的大号 `Sheet`，挂在窗口级。
 *
 * 工具栏是「自动滚动 / 自动换行 / 状态 / 结束游戏进程」（对齐 HMCL 的
 * `logwindow.autoscroll` / `logwindow.wrap_text` / `logwindow.terminate_game`），
 * 下面是等宽日志区：默认不换行（长行横向滚动），打开自动换行后按卡片宽度断行。
 * 关掉窗口不会结束进程（后端照常推事件，`launch:done` 仍会更新状态）。
 */
export function LaunchLogSheet() {
  const app = useAppState();
  const instanceId = app.logDialog;
  const launch = instanceId ? app.launches[instanceId] : undefined;
  const instance = app.instances.find((item) => item.id === instanceId) ?? null;
  const [autoScroll, setAutoScroll] = useState(true);
  const [wrap, setWrap] = useState(false);
  const view = useRef<HTMLDivElement | null>(null);
  const lines = launch?.lines ?? [];
  const running = isLaunching(launch);

  // 新日志到达时滚到底（自动滚动关掉就不动）
  useEffect(() => {
    if (!autoScroll) return;
    const node = view.current;
    if (node) node.scrollTop = node.scrollHeight;
  }, [autoScroll, lines.length]);

  if (!instanceId) return null;

  return (
    <Sheet
      className="launch-log-sheet"
      title={"日志 - " + (instance?.name ?? instanceId)}
      onClose={app.closeLogDialog}
      actions={<Button onClick={app.closeLogDialog}>关闭</Button>}
    >
      <div className="launch-log__bar">
        <Checkbox checked={autoScroll} onChange={setAutoScroll}>
          自动滚动
        </Checkbox>
        <Checkbox checked={wrap} onChange={setWrap}>
          自动换行
        </Checkbox>
        <span className="launch-log__status">{launchStatusLabel(launch)}</span>
        <span className="launch-log__spacer" />
        <Button
          variant="tonal"
          disabled={!running}
          onClick={() => void app.stopLaunch(instanceId)}
        >
          结束游戏进程
        </Button>
      </div>

      <div
        className={"launch-log__view" + (wrap ? " launch-log__view--wrap" : "")}
        ref={view}
        role="log"
        aria-label="游戏日志"
      >
        {lines.length === 0 ? (
          <p className="launch-log__empty">正在启动…</p>
        ) : (
          lines.map((line, index) => (
            <div className="launch-log__line" key={index}>
              {line || " "}
            </div>
          ))
        )}
      </div>
    </Sheet>
  );
}
