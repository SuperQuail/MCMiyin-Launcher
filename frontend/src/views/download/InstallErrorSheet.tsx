import { splitInstallError } from "../../api/installError";
import { deriveInstallStages, type InstallState } from "../../api/installProgress";
import { Icon } from "../../app/icons";
import { Button, Sheet } from "../../ui";
import { InstallStages } from "./InstallStages";
import "./installError.css";

/**
 * 安装失败弹窗（对齐 HMCL `MessageDialogPane` 的错误弹窗）。
 *
 * 正文分两层：一行摘要（后端错误里「失败」之前那半句，去掉 `install: ` 前缀与
 * 后面的镜像 / 官方源细节），加上一块可折叠的等宽细节块 —— 原文照留、自己滚、
 * 长 URL 可靠断行，不会把卡片撑破。失败发生在某个阶段时，上面再补一份阶段列表，
 * 交代卡在哪一步（已完成的打勾、失败的打叉）。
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
  const { summary, detail } = splitInstallError(error);
  const rows = task ? deriveInstallStages(task) : [];
  const failed = rows.some((row) => row.status === "failed");

  return (
    <Sheet
      className="err-sheet"
      title="安装失败"
      onClose={onClose}
      actions={
        <Button variant="primary" onClick={onClose}>
          关闭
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
        <span>{summary || "未知错误"}</span>
      </p>

      {detail && (
        <details className="err__detail" open>
          <summary className="err__detail-title">详细信息</summary>
          <pre className="err__detail-text">{detail}</pre>
        </details>
      )}
    </Sheet>
  );
}
