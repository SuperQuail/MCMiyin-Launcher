import { splitInstallError } from "../../api/installError";
import { Icon } from "../../app/icons";
import { Button, Sheet } from "../../ui";
import "./installError.css";

/**
 * 安装失败弹窗（对齐 HMCL `MessageDialogPane` 的错误弹窗）。
 *
 * 正文分两层：一行摘要（后端错误里「失败」之前那半句，去掉 `install: ` 前缀与
 * 后面的镜像 / 官方源细节），加上一块可折叠的等宽细节块 —— 原文照留、自己滚、
 * 长 URL 可靠断行，不会把卡片撑破。
 */
export function InstallErrorSheet({ error, onClose }: { error: string; onClose: () => void }) {
  const { summary, detail } = splitInstallError(error);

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
