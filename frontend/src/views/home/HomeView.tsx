import { DECOR, formatBytes, formatDate, MIYIN } from "../../api/art";
import { useAppState, type ViewId } from "../../state/AppState";
import { Button, Progress } from "../../ui";
import { Icon, type IconName } from "../../app/icons";
import "./home.css";

/** 按钟点问个好（中文界面）。 */
function greeting(): string {
  const hour = new Date().getHours();
  if (hour < 6) return "夜深了";
  if (hour < 11) return "早上好";
  if (hour < 14) return "中午好";
  if (hour < 18) return "下午好";
  return "晚上好";
}

/** 快捷入口卡片。 */
function QuickCard({
  icon,
  title,
  hint,
  onClick,
}: {
  icon: IconName;
  title: string;
  hint: string;
  onClick: () => void;
}) {
  return (
    <button className="quick" type="button" onClick={onClick}>
      <span className="quick__icon">
        <Icon name={icon} />
      </span>
      <span className="quick__text">
        <span className="quick__title">{title}</span>
        <span className="quick__hint">{hint}</span>
      </span>
    </button>
  );
}

/**
 * 首页（对齐 HMCL `MainPage`）。
 *
 * 顶部是更新气泡：发现新版本→下载→进度条（进度由后端 `update:progress` 推过来）→
 * 下载完成后由外壳弹「重启并安装」。中间是弥音看板娘与快捷入口。
 */
export function HomeView({ onNavigate }: { onNavigate: (view: ViewId) => void }) {
  const app = useAppState();
  const { check, staged, progress, downloading, checking } = app.update;
  const latest = check?.latest ?? null;
  const showBubble = Boolean(check?.available && latest);
  const percent = progress && progress.total > 0 ? Math.min(100, (progress.done / progress.total) * 100) : null;
  const notes = (latest?.notes ?? "").trim();

  return (
    <div className="page home">
      {/* ---------- 更新气泡 ---------- */}
      {showBubble && latest && (
        <section className="bubble card">
          <img className="bubble__art" src={DECOR.grass} alt="" aria-hidden="true" />
          <div className="bubble__body">
            <h3 className="bubble__title">
              发现新版本 {latest.version}
              {latest.prerelease && <span className="tag tag--warn">预发行</span>}
            </h3>
            <p className="bubble__meta">
              发布于 {formatDate(latest.published_at)} · 当前版本 {check?.current || app.version}
            </p>
            {notes && <p className="bubble__notes">{notes}</p>}

            {downloading ? (
              <Progress
                label="正在下载更新"
                detail={
                  progress && progress.total > 0
                    ? formatBytes(progress.done) + " / " + formatBytes(progress.total)
                    : "已连接"
                }
                value={percent}
              />
            ) : (
              <div className="bubble__actions">
                <Button variant="primary" disabled={downloading} onClick={() => void app.downloadUpdate(latest.version)}>
                  {staged ? "重新下载" : "下载更新"}
                </Button>
                {staged && (
                  <Button variant="tonal" onClick={() => void app.applyUpdate()}>
                    重启并安装
                  </Button>
                )}
                <Button onClick={() => onNavigate("settings")}>更新设置</Button>
              </div>
            )}
          </div>
        </section>
      )}

      {check?.error && (
        <section className="bubble bubble--warn card">
          <div className="bubble__body">
            <h3 className="bubble__title">检查更新失败</h3>
            <p className="bubble__meta">{check.error}</p>
            <div className="bubble__actions">
              <Button variant="tonal" disabled={checking} onClick={() => void app.checkUpdate()}>
                {checking ? "检查中…" : "重试"}
              </Button>
            </div>
          </div>
        </section>
      )}

      {/* ---------- 欢迎区 ---------- */}
      <section className="hero card">
        <img className="hero__art" src={MIYIN.wink} alt="弥音" />
        <div className="hero__body">
          <p className="hero__eyebrow">弥音版 Minecraft 启动器</p>
          <h1 className="hero__title">
            {greeting()}
            {app.selectedAccount ? "，" + app.selectedAccount.name : ""}
          </h1>
          <p className="hero__text">
            {app.selectedInstance
              ? "准备就绪，选中实例是「" + app.selectedInstance.name + "」。"
              : "还没有选中实例 —— 去实例管理里新建一个，或者导入整合包。"}
          </p>

          <div className="hero__quick">
            <QuickCard
              icon="plus"
              title="安装新游戏"
              hint="原版与加载器"
              onClick={() => app.notify("info", "安装向导将在下一批接入")}
            />
            <QuickCard
              icon="instances"
              title="实例管理"
              hint={app.instances.length + " 个实例"}
              onClick={() => onNavigate("instances")}
            />
            <QuickCard
              icon="download"
              title="下载"
              hint="游戏 / 整合包 / 模组"
              onClick={() => onNavigate("download")}
            />
          </div>
        </div>
      </section>

      {/* ---------- 更新通道说明 ---------- */}
      <p className="home__footnote">
        默认只接收正式版更新（预发行版本需要在「启动器设置 → 更新」里手动打开）。
      </p>
    </div>
  );
}
