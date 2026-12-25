import { MIYIN } from "../../api/art";
import { api } from "../../api/bridge";
import { instanceSubtitle } from "../../api/instances";
import { crashInfoRows } from "../../api/launch";
import { useState } from "react";

import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Sheet } from "../../ui";
import "./launch.css";

/** 导出崩溃信息时用的换行符。 */
const NEXT_LINE = String.fromCharCode(10);

/** 崩溃弹窗里最多带多少行日志（后面还有的话只留尾巴）。 */
const LOG_TAIL_LINES = 200;

/**
 * 崩溃窗口（对齐 HMCL `GameCrashWindow`）：仅在进程崩溃且非用户主动结束进程时弹出。
 *
 * 标题取 HMCL 的 `game.crash.title`（「游戏意外退出」）。结构：哭脸 + 崩溃原因
 * （`game.crash.reason`）、游戏信息键值对（`game.crash.info`），以及两块可折叠的
 * 等宽详块 —— 崩溃报告与游戏日志。
 */
export function CrashSheet() {
  const app = useAppState();
  const { t } = useI18n();
  const [exporting, setExporting] = useState(false);
  const data = app.crashDialog;
  if (!data) return null;

  const instance = app.instances.find((item) => item.id === data.instanceId) ?? null;
  const name = instance?.name ?? data.instanceId;
  const info = crashInfoRows(
    name,
    instance ? instanceSubtitle(instance) : "",
    data.done.exit_code,
    instance?.path,
  );
  const report = data.done.crash_report.trim();
  const logTail = data.lines.slice(-LOG_TAIL_LINES);

  /** 把崩溃原因、游戏信息、崩溃报告与日志导出成一个文本文件。 */
  async function exportCrash(): Promise<void> {
    if (exporting || !data) return;
    setExporting(true);
    const parts: string[] = [t("launch.crash.reason") + ": " + (data.done.reason || t("launch.crash.reasonUnknown"))];
    for (const row of info) parts.push(row.label + ": " + row.value);
    if (report) parts.push("", t("launch.crash.report"), report);
    if (logTail.length > 0) parts.push("", t("launch.crash.log"), logTail.join(NEXT_LINE));
    try {
      const path = await api.exportTextFile(parts.join(NEXT_LINE), "crash-report.txt");
      if (path) app.notify("success", t("launch.crash.exported", { path }));
    } catch (failure) {
      app.notify("error", t("launch.crash.exportFailed", { error: errorText(failure) }));
    } finally {
      setExporting(false);
    }
  }

  return (
    <Sheet
      className="launch-crash-sheet"
      title={t("launch.crash.title")}
      onClose={app.dismissCrash}
      actions={
        <>
          <Button loading={exporting} onClick={() => void exportCrash()}>
            {t("launch.crash.export")}
          </Button>
          <Button
            onClick={() => {
              app.dismissCrash();
              app.openLogDialog(data.instanceId);
            }}
          >
            {t("launch.crash.viewLog")}
          </Button>
          <Button variant="primary" onClick={app.dismissCrash}>
            {t("common.close")}
          </Button>
        </>
      }
    >
      <div className="launch-crash__head">
        <img className="launch-crash__art" src={MIYIN.cry} alt="" aria-hidden="true" />
        <div className="launch-crash__lead">
          <span className="launch-crash__label">{t("launch.crash.reason")}</span>
          <p className="launch-crash__reason">
            {data.done.reason || t("launch.crash.reasonUnknown")}
          </p>
        </div>
      </div>

      <section className="launch-crash__section">
        <h4 className="launch-crash__section-title">{t("launch.crash.info")}</h4>
        <dl className="launch-crash__info">
          {info.map((row) => (
            <div className="launch-crash__row" key={row.label}>
              <dt>{row.label}</dt>
              <dd>{row.value}</dd>
            </div>
          ))}
        </dl>
      </section>

      {report && (
        <details className="launch-crash__detail" open>
          <summary className="launch-crash__detail-title">{t("launch.crash.report")}</summary>
          <pre className="launch-crash__detail-text">{report}</pre>
        </details>
      )}

      {logTail.length > 0 && (
        <details className="launch-crash__detail">
          <summary className="launch-crash__detail-title">{t("launch.crash.log")}</summary>
          <pre className="launch-crash__detail-text">{logTail.join("\n")}</pre>
        </details>
      )}
    </Sheet>
  );
}
