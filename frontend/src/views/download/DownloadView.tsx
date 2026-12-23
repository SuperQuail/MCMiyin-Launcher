import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { DECOR, formatDate } from "../../api/art";
import { api } from "../../api/bridge";
import { normalizeGameFilter, type GameVersion } from "../../api/types";
import {
  GAME_FILTER_OPTIONS,
  filterGameVersions,
  gameKindIcon,
  gameKindLabel,
} from "../../api/versions";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Choice, Field, Progress, Select } from "../../ui";
import { Icon, type IconName } from "../../app/icons";
import "./download.css";

interface Category {
  id: string;
  label: string;
  icon: IconName;
  art: string;
  hint: string;
}

/** 左侧分类的分组（对齐 HMCL `DownloadPage` 的「新游戏 / 游戏内容」两组）。 */
const CATEGORY_GROUPS: { title: string; items: Category[] }[] = [
  {
    title: "新游戏",
    items: [
      { id: "game", label: "游戏", icon: "game", art: DECOR.grass, hint: "原版与加载器" },
      { id: "pack", label: "整合包", icon: "pack", art: DECOR.chest, hint: "整合包文件" },
    ],
  },
  {
    title: "游戏内容",
    items: [
      { id: "mod", label: "模组", icon: "mod", art: DECOR.furnace, hint: "模组文件" },
      { id: "resourcepack", label: "资源包", icon: "pack", art: DECOR.unknownPack, hint: "资源包文件" },
      { id: "shader", label: "光影", icon: "shader", art: DECOR.command, hint: "光影包文件" },
      { id: "world", label: "世界", icon: "world", art: DECOR.unknownServer, hint: "地图存档" },
    ],
  },
];

/** 全部分类（分组展开后的顺序）。 */
const CATEGORIES: Category[] = CATEGORY_GROUPS.flatMap((group) => group.items);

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
  /** 最近一次读取版本清单的失败原因；读取成功即清空。 */
  const [loadError, setLoadError] = useState("");
  const list = useRef<HTMLUListElement | null>(null);

  /** 版本类型筛选保存在设置中（默认正式版）；设置未加载或取值非法时按 `release` 处理。 */
  const filter = normalizeGameFilter(settings.download.game_filter);

  const load = useCallback(async () => {
    setLoading(true);
    setLoadError("");
    try {
      const manifest = await api.listGameVersions();
      setVersions(manifest?.versions ?? []);
    } catch (error) {
      const message = errorText(error);
      setLoadError(message);
      notify("error", "读取版本清单失败：" + message);
    } finally {
      setLoading(false);
    }
  }, [notify]);

  useEffect(() => {
    void load();
  }, [load]);

  const visible = useMemo(
    () => filterGameVersions(versions, filter, query),
    [versions, filter, query],
  );

  // 筛选或搜索词变化后回到列表顶部（对齐 HMCL `VersionsPageSkin.updateList` 的 scrollTo(0)）
  useEffect(() => {
    if (list.current) list.current.scrollTop = 0;
  }, [filter, query]);

  // 同一时间只允许一个安装任务运行：其他版本的按钮禁用
  const installingId = install?.status === "running" ? install.version : null;
  const searching = query.trim().length > 0;

  function changeFilter(next: string): void {
    const value = normalizeGameFilter(next);
    if (value === filter) return;
    // 存回设置（失败时 AppState 会弹 toast，界面保持当前选择）
    void app.patchSettings({ download: { ...settings.download, game_filter: value } });
  }

  /** 打开安装弹窗（确认 / 进度 / 失败都在窗口级的 `InstallDialog` 里）。 */
  function openInstall(version: GameVersion): void {
    app.openInstallDialog(version.id);
  }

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

      {loading && versions.length === 0 ? (
        <div className="dl-list__loading">
          <Progress value={null} />
        </div>
      ) : loadError && versions.length === 0 ? (
        <div className="dl-list__empty">
          <img className="dl-list__art" src={category.art} alt="" aria-hidden="true" />
          <p className="dl-list__empty-title">加载数据失败</p>
          <Button variant="primary" onClick={() => void load()}>
            重试
          </Button>
        </div>
      ) : visible.length === 0 ? (
        <div className="dl-list__empty">
          <img className="dl-list__art" src={category.art} alt="" aria-hidden="true" />
          <p className="dl-list__empty-title">{searching ? "搜索无结果" : "暂无内容"}</p>
        </div>
      ) : (
        <ul className="dl-vers" ref={list}>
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
    </>
  );
}

/**
 * 下载页（对齐 HMCL `DownloadPage`）：**左侧分类 tab + 右侧列表**。
 *
 * 左侧 tab 复用控件层的 `Choice`（原生 radio），通过布局样式排列为纵向导航栏，
 * 两组（新游戏 / 游戏内容）共用同一个 radio 组名。右侧「游戏」栏接入原版版本清单
 * 与安装，其余分类暂无远端下载源。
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
        {/* 左侧分类 tab（Choice 纵向排列，带图标；两组共用 radio 组名） */}
        <div className="dtabs">
          {CATEGORY_GROUPS.map((group) => (
            <Choice
              key={group.title}
              name="download-category"
              label={group.title}
              value={active}
              options={group.items.map((item) => ({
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
          ))}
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
