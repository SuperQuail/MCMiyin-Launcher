import { installProgressView, type InstallState } from "../../api/installProgress";
import { Progress } from "../../ui";
import { InstallStages } from "./InstallStages";
import "./installProgress.css";

/**
 * 安装进度（对齐 HMCL `TaskDialogPane`）：当前阶段一句状态 + 进度条 + 阶段列表 +
 * 底部状态行（聚合速度与已下载量）。按钮仍由外层 `Sheet` 的 actions 提供。
 */
export function InstallProgress({ task }: { task: InstallState }) {
  const view = installProgressView(task);

  return (
    <div className="install-progress">
      <p className="install-progress__head">{view.headline}</p>
      <Progress value={view.percent} detail={view.detail || undefined} />
      <InstallStages rows={view.rows} />
      <div className="install-progress__foot">
        {view.speed && <span className="install-progress__speed">{view.speed}</span>}
        <span className="install-progress__bytes">{view.bytes}</span>
      </div>
    </div>
  );
}
