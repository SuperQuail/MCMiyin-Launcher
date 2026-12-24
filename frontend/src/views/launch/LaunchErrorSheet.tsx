import { useI18n } from "../../i18n";
import { useAppState } from "../../state/AppState";
import { Icon } from "../../app/icons";
import { Button, Sheet } from "../../ui";
import "./launch.css";

/**
 * 启动失败弹窗：后端 `LaunchInstance` / `TestGame` reject 或推 `launch:error` 时弹。
 *
 * 只放一行错误原文（缺账号 / 缺 Java / 缺文件 / 已在运行），不做多余解释。
 */
export function LaunchErrorSheet() {
  const app = useAppState();
  const { t } = useI18n();
  const data = app.launchError;
  if (!data) return null;

  const instance = app.instances.find((item) => item.id === data.instanceId) ?? null;

  return (
    <Sheet
      className="launch-err-sheet"
      title={t("launch.status.failed")}
      onClose={app.dismissLaunchError}
      actions={
        <Button variant="primary" onClick={app.dismissLaunchError}>
          {t("common.close")}
        </Button>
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
