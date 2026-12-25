import { useEffect, useRef, useState } from "react";

import { api } from "../../api/bridge";
import {
  isLaunching,
  launchEmptyHint,
  launchPrepareView,
  launchStatusLabel,
  showLaunchPrepare,
} from "../../api/launch";
import { errorText, useAppState } from "../../state/AppState";
import { useI18n } from "../../i18n";
import { Button, Checkbox, Progress, Sheet } from "../../ui";
import "./launch.css";

/** 导出日志时用的换行符。 */
const NEXT_LINE = String.fromCharCode(10);

/**
 * 日志窗口（对齐 HMCL `LogWindow`）：单窗口里的大号 `Sheet`，挂在窗口级。
 *
 * 工具栏是「自动滚动 / 自动换行 / 状态 / 清除 / 结束游戏进程」（对齐 HMCL 的
 * `logwindow.autoscroll` / `logwindow.wrap_text` / `button.clear` / `logwindow.terminate_game`），
 * 下面是等宽日志区：默认不换行（长行横向滚动），打开自动换行后按卡片宽度断行。
 * 启动前补全游戏文件期间，日志区上方显示一行准备进度（`launch:progress`）。
 *
 * 启动仍在进行（补全 / 装配 / 进程运行）时，底部按钮是「取消」：点击先停止该
 * 实例的启动流程再关闭窗口；启动结束后按钮恢复为「关闭」，只关闭窗口。
 */
export function LaunchLogSheet() {
  const app = useAppState();
  const { t } = useI18n();
  const instanceId = app.logDialog;
  const launch = instanceId ? app.launches[instanceId] : undefined;
  const instance = app.instances.find((item) => item.id === instanceId) ?? null;
  const [autoScroll, setAutoScroll] = useState(true);
  const [wrap, setWrap] = useState(false);
  const [exporting, setExporting] = useState(false);
  const view = useRef<HTMLDivElement | null>(null);
  const lines = launch?.lines ?? [];
  const running = isLaunching(launch);
  const prepare = showLaunchPrepare(launch) ? launchPrepareView(launch?.progress) : null;

  // 新日志到达时滚到底（自动滚动关掉就不动）
  useEffect(() => {
    if (!autoScroll) return;
    const node = view.current;
    if (node) node.scrollTop = node.scrollHeight;
  }, [autoScroll, lines.length]);

  if (!instanceId) return null;

  /** 底部按钮 / Esc / 点遮罩：启动进行中先取消启动，再关闭窗口。 */
  async function closeOrCancel(): Promise<void> {
    if (running) {
      await app.stopLaunch(instanceId ?? "");
    }
    app.closeLogDialog();
  }

  /** 把当前日志导出到用户选择的文件（取消返回空串，不提示）。 */
  async function exportLog(): Promise<void> {
    if (exporting) return;
    setExporting(true);
    try {
      const path = await api.exportTextFile(lines.join(NEXT_LINE), "latest.log");
      if (path) app.notify("success", t("launch.log.exported", { path }));
    } catch (failure) {
      app.notify("error", t("launch.log.exportFailed", { error: errorText(failure) }));
    } finally {
      setExporting(false);
    }
  }

  return (
    <Sheet
      className="launch-log-sheet"
      title={t("launch.log.title", { name: instance?.name ?? instanceId })}
      onClose={() => void closeOrCancel()}
      actions={
        <Button onClick={() => void closeOrCancel()}>
          {running ? t("common.cancel") : t("common.close")}
        </Button>
      }
    >
      <div className="launch-log__bar">
        <Checkbox checked={autoScroll} onChange={setAutoScroll}>
          {t("launch.log.autoscroll")}
        </Checkbox>
        <Checkbox checked={wrap} onChange={setWrap}>
          {t("launch.log.wrap")}
        </Checkbox>
        <span className="launch-log__status">{launchStatusLabel(launch)}</span>
        <span className="launch-log__spacer" />
        <Button
          variant="tonal"
          disabled={lines.length === 0}
          onClick={() => app.clearLaunchLog(instanceId)}
        >
          {t("launch.log.clear")}
        </Button>
        <Button
          variant="tonal"
          loading={exporting}
          disabled={lines.length === 0}
          onClick={() => void exportLog()}
        >
          {t("launch.log.export")}
        </Button>
        <Button
          variant="tonal"
          disabled={!running}
          onClick={() => void app.stopLaunch(instanceId)}
        >
          {t("launch.log.terminate")}
        </Button>
      </div>

      {prepare && (
        <div className="launch-prep">
          <div className="launch-prep__head">
            <span className="launch-prep__message">{prepare.message}</span>
            {prepare.meta && <span className="launch-prep__meta">{prepare.meta}</span>}
          </div>
          <Progress value={prepare.percent} />
        </div>
      )}

      <div
        className={"launch-log__view" + (wrap ? " launch-log__view--wrap" : "")}
        ref={view}
        role="log"
        aria-label={t("launch.crash.log")}
      >
        {lines.length > 0
          ? lines.map((line, index) => (
              <div className="launch-log__line" key={index}>
                {line || " "}
              </div>
            ))
          : // 准备进度行已经交代当前状态，日志区不再重复提示
            !prepare && <p className="launch-log__empty">{launchEmptyHint(launch)}</p>}
      </div>
    </Sheet>
  );
}
