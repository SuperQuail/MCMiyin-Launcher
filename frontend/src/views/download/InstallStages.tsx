import type { InstallStageRow, InstallStageStatus } from "../../api/installProgress";
import { Icon, type IconName } from "../../app/icons";
import "./installProgress.css";

/**
 * 安装阶段列表（对齐 HMCL `TaskListPane` 的 `StageNode`）。
 *
 * 7 行固定顺序的紧凑竖列：左侧状态图标 + 阶段标题（带 ` - n/total`）。
 * 图标照 HMCL 的四态：待处理 `more` / 进行中 `arrow` / 完成 `check` / 失败 `close`。
 */
const STATUS_ICON: Record<InstallStageStatus, IconName> = {
  waiting: "more",
  running: "arrow",
  success: "check",
  failed: "close",
};

export function InstallStages({ rows }: { rows: InstallStageRow[] }) {
  return (
    <ul className="inst-stages">
      {rows.map((row) => (
        <li key={row.stage} className={"inst-stage inst-stage--" + row.status}>
          <span className="inst-stage__icon" aria-hidden="true">
            <Icon name={STATUS_ICON[row.status]} />
          </span>
          <span className="inst-stage__title">
            {row.title}
            {row.detail && <span className="inst-stage__detail">{" - " + row.detail}</span>}
          </span>
        </li>
      ))}
    </ul>
  );
}
