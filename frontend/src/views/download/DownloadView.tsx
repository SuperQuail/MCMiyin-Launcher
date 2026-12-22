import { useCallback, useEffect, useMemo, useState } from "react";

import { DECOR, formatBytes, formatDate } from "../../api/art";
import { api } from "../../api/bridge";
import { normalizeGameFilter, type GameVersion } from "../../api/types";
import {
  GAME_FILTER_OPTIONS,
  filterGameVersions,
  gameKindIcon,
  gameKindLabel,
} from "../../api/versions";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Choice, Field, Progress, Select, Sheet } from "../../ui";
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

/**
 * 游戏 tab：版本清单 + 安装（对齐 HMCL `VersionsPage`）。
 *
 * 顶部是「名称搜索 + 版本类型 + 刷新」一行；下面是一行一个版本的两行式列表
 * （图标 / 版本号 + 日期 / 类型标签 / 尾部箭头）。清单来自 `ListGameVersions`，
 * 点行或箭头都先确认，确认后走 `InstallVersion`，进度 / 完成 / 失败由 `install:*`
 * 事件推过来（监听在 AppState 里，所以关掉弹窗也不会丢）。
 */
function GamePanel({ category }: { category: Category }) {
  const app = useAppState();
  const { notify, install, settings } = app;

  const [versions, setVersions] = useState<GameVersion[]>([]);
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(false);
  /** 弹窗对的那个版本；`null` = 弹窗关着。 */
  const [sheetVersion, setSheetVersion] = useState<GameVersion | null>(null);

  /** 版本类型筛选存在设置里（默认正式版）；设置没拉到 / 值非法都按 `release`。 */
  const filter = normalizeGameFilter(settings.download.game_filter);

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
    () => filterGameVersions(versions, filter, query),
    [versions, filter, query],
  );

  // 同一时间只允许一个安装任务在跑：别的版本按钮禁用
  const installingId = install?.status === "running" ? install.version : null;
  const sheetInstall = sheetVersion && install?.version === sheetVersion.id ? install : null;

  function changeFilter(next: string): void {
    const value = normalizeGameFilter(next);
    if (value === filter) return;
    // 存回设置（失败时 AppState 会弹 toast，界面保持当前选择）
    void app.patchSettings({ download: { ...settings.download, game_filter: value } });
  }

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
      </header>

      <div className="dl-search">
        <span className="dl-search__label">名称</span>
        <Field>
          <input
            type="text"
            placeholder="输入版本名称进行搜索"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
          />
        </Field>
        <span className="dl-search__label">版本类型</span>
        <Select
          value={filter}
          options={GAME_FILTER_OPTIONS}
          ariaLabel="版本类型"
          onChange={changeFilter}
        />
        <Button variant="tonal" loading={loading} onClick={() => void load()}>
          刷新
        </Button>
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
          {visible.map((version) => {
            const busy = installingId === version.id;
            return (
              <li
                key={version.id}
                className={"dl-ver" + (busy ? " dl-ver--busy" : "")}
                onClick={() => openInstall(version)}
              >
                <img
                  className="dl-ver__icon"
                  src={gameKindIcon(version.kind)}
                  alt=""
                  aria-hidden="true"
                />
                <div className="dl-ver__text">
                  <span className="dl-ver__id" title={version.id}>
                    {version.id}
                  </span>
                  <span className="dl-ver__date">{formatDate(version.release_time)}</span>
                </div>
                <span className="dl-tag">{gameKindLabel(version.kind)}</span>
                <Button
                  variant="text"
                  title="安装"
                  loading={busy}
                  disabled={installingId !== null && !busy}
                  onClick={(event) => {
                    event.stopPropagation();
                    openInstall(version);
                  }}
                >
                  {busy ? null : <Icon name="arrow" />}
                </Button>
              </li>
            );
          })}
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
