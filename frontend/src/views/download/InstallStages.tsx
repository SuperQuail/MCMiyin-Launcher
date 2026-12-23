import type { InstallStageRow, InstallStageStatus } from "../../api/installProgress";
import { Icon, type IconName } from "../../app/icons";
import "./installProgress.css";

/**
 * 安装阶段列表（对齐 HMCL `TaskListPane` 的 `StageNode`）。
 *
 * 7 行固定顺序的紧凑竖列：左侧状态图标 + 阶段标题（带 ` - n/total`）。
 * 图标对齐 HMCL 的四种状态：待处理 `more` / 进行中 `arrow` / 完成 `check` / 失败 `close`。
 */
const STATUS_ICON: Record<InstallStageStatus, IconName> = {
  waiting: "more",
  running: "arrow",
  success: "check",
  failed: "close",
};

export function InstallStages({ rows }: { rows: InstallStageRow[] }) {
  return (
    <ul className="install-stages">
      {rows.map((row) => (
        <li key={row.stage} className={"install-stage install-stage--" + row.status}>
          <span className="install-stage__icon" aria-hidden="true">
            <Icon name={STATUS_ICON[row.status]} />
          </span>
          <span className="install-stage__title">
            {row.title}
            {row.detail && <span className="install-stage__detail">{" - " + row.detail}</span>}
          </span>
        </li>
      ))}
    </ul>
  );
}
