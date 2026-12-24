import { splitInstallError } from "../../api/installError";
import { deriveInstallStages, type InstallState } from "../../api/installProgress";
import { Icon } from "../../app/icons";
import { useI18n } from "../../i18n";
import { Button, Sheet } from "../../ui";
import { InstallStages } from "./InstallStages";
import "./installError.css";

/**
 * 安装失败弹窗（对齐 HMCL `MessageDialogPane` 的错误弹窗）。
 *
 * 正文分两层：一行摘要（后端错误中「失败」之前的部分，去掉 `install: ` 前缀与
 * 后续的镜像 / 官方源细节），以及一块可折叠的等宽细节块 —— 保留原文、内部滚动、
 * 长 URL 可靠断行，不会撑破卡片。失败发生在某个阶段时，上方补充阶段列表，
 * 标明停在哪个阶段（已完成的打勾、失败的打叉）。
 */
export function InstallErrorSheet({
  error,
  task,
  onClose,
}: {
  error: string;
  /** 失败的那次安装记录；拿得到阶段时用来画阶段列表。 */
  task?: InstallState | null;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const { summary, detail } = splitInstallError(error);
  const rows = task ? deriveInstallStages(task) : [];
  const failed = rows.some((row) => row.status === "failed");

  return (
    <Sheet
      className="err-sheet"
      title={t("installError.title")}
      onClose={onClose}
      actions={
        <Button variant="primary" onClick={onClose}>
          {t("common.close")}
        </Button>
      }
    >
      {failed && (
        <div className="err__stages">
          <InstallStages rows={rows} />
        </div>
      )}

      <p className="err__summary">
        <Icon name="warn" />
        <span>{summary || t("common.unknownError")}</span>
      </p>

      {detail && (
        <details className="err__detail" open>
          <summary className="err__detail-title">{t("launch.detail")}</summary>
          <pre className="err__detail-text">{detail}</pre>
        </details>
      )}
    </Sheet>
  );
}
