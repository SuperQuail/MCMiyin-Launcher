import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { DECOR, formatDate } from "../../api/art";
import { api } from "../../api/bridge";
import { normalizeGameFilter, type ContentKindRemote, type GameVersion } from "../../api/types";
import {
  filterGameVersions,
  gameFilterOptions,
  gameKindIcon,
  gameKindLabel,
} from "../../api/versions";
import { useI18n, type MessageKey } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Choice, Field, Progress, Select } from "../../ui";
import { Icon, type IconName } from "../../app/icons";
import { ContentBrowser } from "./ContentBrowser";
import { useModpackImport } from "./ModpackImport";
import "./download.css";

interface Category {
  id: string;
  labelKey: MessageKey;
  icon: IconName;
  art: string;
  hintKey: MessageKey;
}

/** 左侧分类的分组（对齐 HMCL `DownloadPage` 的「新游戏 / 游戏内容」两组）。 */
const CATEGORY_GROUPS: { titleKey: MessageKey; items: Category[] }[] = [
  {
    titleKey: "download.group.newGame",
    items: [
      {
        id: "game",
        labelKey: "download.cat.game",
        icon: "game",
        art: DECOR.grass,
        hintKey: "download.cat.gameHint",
      },
      {
        id: "pack",
        labelKey: "download.cat.pack",
        icon: "pack",
        art: DECOR.chest,
        hintKey: "download.cat.packHint",
      },
    ],
  },
  {
    titleKey: "download.group.content",
    items: [
      {
        id: "mod",
        labelKey: "download.cat.mod",
        icon: "mod",
        art: DECOR.furnace,
        hintKey: "download.cat.modHint",
      },
      {
        id: "resourcepack",
        labelKey: "download.cat.resourcepack",
        icon: "pack",
        art: DECOR.unknownPack,
        hintKey: "download.cat.resourcepackHint",
      },
      {
        id: "shader",
        labelKey: "download.cat.shader",
        icon: "shader",
        art: DECOR.command,
        hintKey: "download.cat.shaderHint",
      },
      {
        id: "world",
        labelKey: "download.cat.world",
        icon: "world",
        art: DECOR.unknownServer,
        hintKey: "download.cat.worldHint",
      },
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
function GamePanel({ art }: { art: string }) {
  const app = useAppState();
  const { t } = useI18n();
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
      notify("error", t("download.manifestFailed", { error: message }));
    } finally {
      setLoading(false);
    }
  }, [notify, t]);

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

  // 同一时间只允许一个安装任务运行：其他版本的按钮禁用。
  // 事件里的 version 是实例 id，这里按发起安装的游戏版本号匹配列表行；
  // 整合包导入与更新的任务也会带版本号，只有游戏安装才标在版本行上。
  const installingId =
    install?.status === "running" && (install.origin ?? "game") === "game" ? install.versionId : null;
  const searching = query.trim().length > 0;

  function changeFilter(next: string): void {
    const value = normalizeGameFilter(next);
    if (value === filter) return;
    // 存回设置（失败时 AppState 会弹 toast，界面保持当前选择）
    void app.patchSettings({ download: { ...settings.download, game_filter: value } });
  }

  /** 打开安装弹窗（安装向导 / 进度 / 失败都在窗口级的 `InstallDialog` 里）。 */
  function openInstall(version: GameVersion): void {
    app.openInstallDialog(version.id, version.kind);
  }

  return (
    <>
      <div className="dl-search">
        <span className="dl-search__label">{t("download.searchLabel")}</span>
        <Field>
          <input
            type="text"
            placeholder={t("download.searchPlaceholder")}
            value={query}
            onChange={(event) => setQuery(event.target.value)}
          />
        </Field>
        <span className="dl-search__label">{t("download.filterLabel")}</span>
        <Select
          value={filter}
          options={gameFilterOptions()}
          ariaLabel={t("download.filterLabel")}
          onChange={changeFilter}
        />
        <Button variant="tonal" loading={loading} onClick={() => void load()}>
          {t("common.refresh")}
        </Button>
      </div>

      {loading && versions.length === 0 ? (
        <div className="dl-list__loading">
          <Progress value={null} />
        </div>
      ) : loadError && versions.length === 0 ? (
        <div className="dl-list__empty">
          <img className="dl-list__art" src={art} alt="" aria-hidden="true" />
          <p className="dl-list__empty-title">{t("common.loadDataFailed")}</p>
          <Button variant="primary" onClick={() => void load()}>
            {t("common.retry")}
          </Button>
        </div>
      ) : visible.length === 0 ? (
        <div className="dl-list__empty">
          <img className="dl-list__art" src={art} alt="" aria-hidden="true" />
          <p className="dl-list__empty-title">
            {searching ? t("common.searchEmpty") : t("common.empty")}
          </p>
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
                  title={t("common.install")}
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
 * 整合包分类：本地整合包导入（对齐 HMCL 的整合包安装流程）。
 *
 * 远程整合包浏览不在这一页提供，导入的预览与进度分别由预览弹窗与窗口级安装弹窗显示。
 */
function PackPanel({ onImport, busy }: { onImport: () => void; busy: boolean }) {
  const { t } = useI18n();
  return (
    <>
      <div className="dl-search">
        <Button variant="primary" loading={busy} onClick={onImport}>
          {t("download.importModpack")}
        </Button>
      </div>

      <div className="dl-list__empty">
        <p className="dl-list__empty-text">{t("download.importHint")}</p>
      </div>
    </>
  );
}

/** 分类 id → 远程内容的分类（整合包与游戏不走远程内容浏览）。 */
const CONTENT_KINDS: Record<string, ContentKindRemote> = {
  mod: "mod",
  resourcepack: "resourcepack",
  shader: "shader",
  world: "world",
};

/**
 * 下载页（对齐 HMCL `DownloadPage`）：**左侧分类 tab + 右侧列表**。
 *
 * 左侧 tab 复用控件层的 `Choice`（原生 radio），通过布局样式排列为纵向导航栏，
 * 两组（新游戏 / 游戏内容）共用同一个 radio 组名。右侧「游戏」栏是版本清单与安装，
 * 「整合包」栏是本地导入，其余四栏是远程内容浏览（模组 / 资源包 / 光影 / 世界）。
 */
export function DownloadView() {
  const app = useAppState();
  const { t } = useI18n();
  const [active, setActive] = useState(CATEGORIES[0].id);
  const category = CATEGORIES.find((item) => item.id === active) ?? CATEGORIES[0];
  const modpack = useModpackImport();
  const contentKind = CONTENT_KINDS[active] ?? null;

  return (
    <div className="page download">
      <header className="page-head">
        <div>
          <h2 className="page-head__title">{t("common.download")}</h2>
          <p className="page-head__sub">
            {app.selectedInstance
              ? t("download.targetInstance", { name: app.selectedInstance.name })
              : t("common.noInstance")}
          </p>
        </div>
      </header>

      <div className="download__body">
        {/* 左侧分类 tab（Choice 纵向排列，带图标；两组共用 radio 组名） */}
        <div className="dtabs">
          {CATEGORY_GROUPS.map((group) => (
            <Choice
              key={group.titleKey}
              name="download-category"
              label={t(group.titleKey)}
              value={active}
              options={group.items.map((item) => ({
                value: item.id,
                label: (
                  <span className="dtabs__label">
                    <Icon name={item.icon} />
                    {t(item.labelKey)}
                  </span>
                ),
              }))}
              onChange={setActive}
            />
          ))}
        </div>

        {/* 右侧列表 */}
        <section className="dl-list card">
          <header className="dl-list__head">
            <h3 className="dl-list__title">{t(category.labelKey)}</h3>
            <span className="dl-list__hint">{t(category.hintKey)}</span>
          </header>

          {active === "game" ? (
            <GamePanel art={category.art} />
          ) : active === "pack" ? (
            <PackPanel busy={modpack.busy} onImport={() => void modpack.start()} />
          ) : contentKind ? (
            <ContentBrowser key={active} kind={contentKind} icon={category.icon} art={category.art} />
          ) : null}
        </section>
      </div>

      {modpack.sheet}
    </div>
  );
}
