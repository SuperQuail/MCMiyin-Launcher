import { useState } from "react";

import { downloadableJavaMajor } from "../../api/launch";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Icon } from "../../app/icons";
import { Button, Sheet } from "../../ui";
import "./launch.css";

/**
 * 启动失败弹窗：后端 `LaunchInstance` / `TestGame` reject 或推 `launch:error` 时弹。
 *
 * 错误原文按后端给的多行文案展示；文案里写明缺哪个 Java 主版本时，给出「下载 Java N」
 * 入口（复用 Java 管理里的下载流程，可在设置页查看进度）。
 */
export function LaunchErrorSheet() {
  const app = useAppState();
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const data = app.launchError;
  if (!data) return null;

  const instance = app.instances.find((item) => item.id === data.instanceId) ?? null;
  const javaMajor = downloadableJavaMajor(data.error);

  async function downloadJava(major: number): Promise<void> {
    if (busy) return;
    setBusy(true);
    try {
      await app.installJava(major, "jre");
      app.notify("info", t("launch.error.javaStart", { major }));
    } catch (failure) {
      app.notify("error", t("launch.error.javaFailed", { error: errorText(failure) }));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Sheet
      className="launch-err-sheet"
      title={t("launch.status.failed")}
      onClose={app.dismissLaunchError}
      actions={
        <>
          {javaMajor > 0 && (
            <Button variant="tonal" loading={busy} onClick={() => void downloadJava(javaMajor)}>
              {t("launch.error.downloadJava", { major: javaMajor })}
            </Button>
          )}
          <Button variant="primary" onClick={app.dismissLaunchError}>
            {t("common.close")}
          </Button>
        </>
      }
    >
      <p className="launch-err__summary">
        <Icon name="warn" />
        <span>{data.error || t("common.unknownError")}</span>
      </p>
      <p className="sheet__note">
        {t("launch.error.instance", { name: instance?.name ?? data.instanceId })}
      </p>
    </Sheet>
  );
}
