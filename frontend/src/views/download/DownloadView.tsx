import { useCallback, useEffect, useMemo, useState } from "react";

import { DECOR, formatBytes, formatDate } from "../../api/art";
import { api } from "../../api/bridge";
import type { GameVersion } from "../../api/types";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Choice, Progress, Select, Sheet } from "../../ui";
import { Icon, type IconName } from "../../app/icons";
import "./download.css";

interface Category {
  id: string;
  label: string;
  icon: IconName;
  art: string;
  hint: string;
}

/** 左侧分类（对齐 HMCL `DownloadPage` 的「游戏 / 内容」两组）。 */
const CATEGORIES: Category[] = [
  { id: "game", label: "游戏", icon: "game", art: DECOR.grass, hint: "原版与加载器" },
  { id: "pack", label: "整合包", icon: "pack", art: DECOR.chest, hint: "整合包文件" },
  { id: "mod", label: "模组", icon: "mod", art: DECOR.furnace, hint: "模组文件" },
  { id: "resourcepack", label: "资源包", icon: "pack", art: DECOR.unknownPack, hint: "资源包文件" },
  { id: "shader", label: "光影", icon: "shader", art: DECOR.command, hint: "光影包文件" },
  { id: "world", label: "世界", icon: "world", art: DECOR.unknownServer, hint: "地图存档" },
];

/** 版本筛选的三档 + 全部。 */
const FILTER_OPTIONS = [
  { value: "all", label: "全部" },
  { value: "release", label: "正式版" },
  { value: "snapshot", label: "快照" },
  { value: "old", label: "旧版" },
];

/** 版本类型的中文名。 */
const TYPE_LABEL: Record<string, string> = {
  release: "正式版",
  snapshot: "快照",
  old_beta: "旧版",
  old_alpha: "远古版",
};

/** 某个版本在不在筛选档里（「旧版」= old_beta 与 old_alpha）。 */
function matchesFilter(version: GameVersion, filter: string): boolean {
  if (filter === "all") return true;
  if (filter === "old") return version.type === "old_beta" || version.type === "old_alpha";
  return version.type === filter;
}

/**
 * 游戏 tab：原版版本清单 + 安装。
 *
 * 清单来自 `ListGameVersions`；点「安装」先确认，确认后走 `InstallVersion`，
 * 进度 / 完成 / 失败都由 `install:*` 事件推过来（监听在 AppState 里，
 * 所以关掉弹窗也不会丢）。
 */
function GamePanel({ category }: { category: Category }) {
  const app = useAppState();
  const { notify, install } = app;

  const [versions, setVersions] = useState<GameVersion[]>([]);
  const [filter, setFilter] = useState("all");
  const [loading, setLoading] = useState(false);
  /** 弹窗对的那个版本；`null` = 弹窗关着。 */
  const [sheetVersion, setSheetVersion] = useState<GameVersion | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const manifest = await api.listGameVersions();
      setVersions(manifest?.versions ?? []);
    } catch (error) {
      notify("error", "读取版本清单失败：" + errorText(error));
    } finally {
      setLoading(false);
    }
  }, [notify]);

  useEffect(() => {
    void load();
  }, [load]);

  // 装完了：把弹窗关掉并清掉记录（toast 与实例刷新在 AppState 里做）
  useEffect(() => {
    if (!sheetVersion) return;
    if (install && install.version === sheetVersion.id && install.status === "completed") {
      setSheetVersion(null);
      app.acknowledgeInstall();
    }
  }, [app, install, sheetVersion]);

  const visible = useMemo(
    () => versions.filter((version) => matchesFilter(version, filter)),
    [versions, filter],
  );

  // 同一时间只允许一个安装任务在跑：别的版本按钮禁用
  const installingId = install?.status === "running" ? install.version : null;
  const sheetInstall = sheetVersion && install?.version === sheetVersion.id ? install : null;

  function openInstall(version: GameVersion): void {
    // 上一次已经结束的记录清掉，免得一打开就是旧状态
    if (install && install.status !== "running") app.acknowledgeInstall();
    setSheetVersion(version);
  }

  function closeSheet(): void {
    setSheetVersion(null);
  }

  const sheetTitle =
    sheetInstall?.status === "running"
      ? "正在安装"
      : sheetInstall?.status === "failed"
        ? "安装失败"
        : "安装";

  const sheetActions =
    sheetInstall?.status === "running" || sheetInstall?.status === "failed" ? (
      <Button onClick={closeSheet}>关闭</Button>
    ) : (
      <>
        <Button onClick={closeSheet}>取消</Button>
        <Button
          variant="primary"
          disabled={installingId !== null}
          onClick={() => sheetVersion && void app.startInstall(sheetVersion.id)}
        >
          开始安装
        </Button>
      </>
    );

  return (
    <>
      <header className="dl-list__head">
        <h3 className="dl-list__title">{category.label}</h3>
        <span className="dl-list__hint">{category.hint}</span>
        <div className="dl-toolbar">
          <Select value={filter} options={FILTER_OPTIONS} ariaLabel="版本筛选" onChange={setFilter} />
          <Button variant="tonal" loading={loading} onClick={() => void load()}>
            刷新
          </Button>
        </div>
      </header>

      <div className="dl-list__columns dl-list__columns--game">
        <span>版本</span>
        <span>类型</span>
        <span>发布时间</span>
        <span />
      </div>

      {visible.length === 0 ? (
        !loading && (
          <div className="dl-list__empty">
            <img className="dl-list__art" src={category.art} alt="" aria-hidden="true" />
            <p className="dl-list__empty-title">暂无内容</p>
          </div>
        )
      ) : (
        <ul className="dl-vers">
          {visible.map((version) => (
            <li className="dl-ver" key={version.id}>
              <span className="dl-ver__id" title={version.id}>
                {version.id}
              </span>
              <span className="dl-ver__type">{TYPE_LABEL[version.type] ?? version.type}</span>
              <span className="dl-ver__date">{formatDate(version.release_time)}</span>
              <Button
                variant="primary"
                disabled={installingId !== null && installingId !== version.id}
                onClick={() => openInstall(version)}
              >
                {installingId === version.id ? "安装中" : "安装"}
              </Button>
            </li>
          ))}
        </ul>
      )}

      {sheetVersion && (
        <Sheet title={sheetTitle} onClose={closeSheet} actions={sheetActions}>
          {sheetInstall?.status === "failed" ? (
            <p className="sheet__note">{sheetInstall.error}</p>
          ) : sheetInstall ? (
            <>
              <p className="sheet__note">{sheetInstall.message || sheetInstall.version}</p>
              <Progress
                detail={
                  sheetInstall.total > 0
                    ? formatBytes(sheetInstall.done) + " / " + formatBytes(sheetInstall.total)
                    : undefined
                }
                value={
                  sheetInstall.total > 0
                    ? Math.min(100, (sheetInstall.done / sheetInstall.total) * 100)
                    : null
                }
              />
            </>
          ) : (
            <p className="sheet__note">{sheetVersion.id}</p>
          )}
        </Sheet>
      )}
    </>
  );
}

/**
 * 下载页（对齐 HMCL `DownloadPage`）：**左侧分类 tab + 右侧列表**。
 *
 * 左侧 tab 用控件层的 `Choice`（原生 radio）横竖重排成导航栏。
 * 「游戏」这一栏接了原版版本清单与安装，其余分类还没有远端下载源。
 */
export function DownloadView() {
  const app = useAppState();
  const [active, setActive] = useState(CATEGORIES[0].id);
  const category = CATEGORIES.find((item) => item.id === active) ?? CATEGORIES[0];

  return (
    <div className="page download">
      <header className="page-head">
        <div>
          <h2 className="page-head__title">下载</h2>
          <p className="page-head__sub">
            {app.selectedInstance ? "目标实例：" + app.selectedInstance.name : "未选择实例"}
          </p>
        </div>
      </header>

      <div className="download__body">
        {/* 左侧分类 tab（横排的 Choice 竖过来摆，带图标） */}
        <div className="dtabs">
          <Choice
            name="download-category"
            value={active}
            options={CATEGORIES.map((item) => ({
              value: item.id,
              label: (
                <span className="dtabs__label">
                  <Icon name={item.icon} />
                  {item.label}
                </span>
              ),
            }))}
            onChange={setActive}
          />
        </div>

        {/* 右侧列表 */}
        <section className="dl-list card">
          {active === "game" ? (
            <GamePanel category={category} />
          ) : (
            <>
              <header className="dl-list__head">
                <h3 className="dl-list__title">{category.label}</h3>
                <span className="dl-list__hint">{category.hint}</span>
              </header>

              <div className="dl-list__columns">
                <span>名称</span>
                <span>版本</span>
                <span>说明</span>
              </div>

              <div className="dl-list__empty">
                <img className="dl-list__art" src={category.art} alt="" aria-hidden="true" />
                <p className="dl-list__empty-title">暂无内容</p>
                <p className="dl-list__empty-text">远端下载源尚未接入。</p>
              </div>
            </>
          )}
        </section>
      </div>
    </div>
  );
}
