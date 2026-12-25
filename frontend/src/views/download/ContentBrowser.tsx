import { useCallback, useEffect, useRef, useState } from "react";

import { formatBytes, formatDate, loaderLabel } from "../../api/art";
import { api } from "../../api/bridge";
import {
  contentCategoryOptions,
  contentLoaderOptions,
  CONTENT_PAGE_SIZE,
  contentSortOptions,
  buildContentSearch,
  contentKindLabel,
  contentProjectMeta,
  contentProjectTags,
  contentSourceOptions,
  contentVersionFile,
  contentVersionMeta,
} from "../../api/content";
import type {
  ContentCategory,
  ContentKindRemote,
  ContentProject,
  ContentProjectDetail,
  ContentSource,
  ContentSort,
  ContentVersion,
} from "../../api/types";
import { errorText, useAppState } from "../../state/AppState";
import { useI18n } from "../../i18n";
import { Button, Field, Progress, Select, Sheet } from "../../ui";
import { Icon, type IconName } from "../../app/icons";

/** 搜索输入的防抖时长。 */
const SEARCH_DEBOUNCE_MS = 300;

/** 详情弹窗：项目信息 + 版本列表 + 安装。 */
function ContentDetailSheet({
  project,
  kind,
  gameVersion,
  loader,
  onClose,
}: {
  project: ContentProject;
  kind: ContentKindRemote;
  gameVersion: string;
  loader: string;
  onClose: () => void;
}) {
  const app = useAppState();
  const { t } = useI18n();
  const { listContentVersions, installContent, selectedInstance } = app;
  const [versions, setVersions] = useState<ContentVersion[]>([]);
  const [detail, setDetail] = useState<ContentProjectDetail | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [busyId, setBusyId] = useState("");
  const [installError, setInstallError] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const list = await listContentVersions({
        source: project.source as ContentSource,
        kind,
        project_id: project.id,
        game_version: gameVersion,
        loader,
      });
      setVersions(list ?? []);
    } catch (failure) {
      setError(errorText(failure));
    } finally {
      setLoading(false);
    }
  }, [gameVersion, kind, listContentVersions, loader, project.id, project.source]);

  useEffect(() => {
    void load();
  }, [load]);

  // 项目详情（正文与支持的版本 / 加载器）：取不到就不显示正文块
  useEffect(() => {
    let alive = true;
    void api
      .getContentProject(project.source, kind, project.id)
      .then((value) => {
        if (alive) setDetail(value);
      })
      .catch(() => {
        if (alive) setDetail(null);
      });
    return () => {
      alive = false;
    };
  }, [kind, project.id, project.source]);

  async function install(version: ContentVersion): Promise<void> {
    if (!selectedInstance || busyId) return;
    setBusyId(version.id);
    setInstallError("");
    try {
      await installContent(
        {
          source: project.source as ContentSource,
          kind,
          project_id: project.id,
          version_id: version.id,
          instance_id: selectedInstance.id,
        },
        project.title,
      );
    } catch (failure) {
      setInstallError(errorText(failure));
    } finally {
      setBusyId("");
    }
  }

  const tags = contentProjectTags(project);

  return (
    <Sheet
      className="cb-detail-sheet"
      title={project.title}
      onClose={onClose}
      actions={<Button onClick={onClose}>{t("common.close")}</Button>}
    >
      <div className="cb-detail">
        <div className="cb-detail__head">
          <span className="cb-detail__icon">
            {project.icon_url ? (
              <img src={project.icon_url} alt="" aria-hidden="true" />
            ) : (
              <Icon name="pack" />
            )}
          </span>
          <div className="cb-detail__text">
            <span className="cb-detail__meta">{contentProjectMeta(project)}</span>
            <p className="cb-detail__desc">{project.description}</p>
            {tags.length > 0 && (
              <span className="cb-detail__tags">
                {tags.map((tag) => (
                  <span className="dl-tag" key={tag}>
                    {tag}
                  </span>
                ))}
              </span>
            )}
          </div>
        </div>

        {detail && (detail.game_versions.length > 0 || detail.loaders.length > 0) && (
          <p className="cb-detail__support">
            {[
              detail.game_versions.slice(0, 6).join(" / "),
              detail.loaders.map((item) => loaderLabel(item)).join(" / "),
            ]
              .filter(Boolean)
              .join(" · ")}
          </p>
        )}

        {detail?.body && <div className="cb-detail__body">{detail.body}</div>}

        {!selectedInstance && <p className="cb-detail__hint">{t("common.noInstance")}</p>}

        {loading && versions.length === 0 ? (
          <div className="cb-detail__loading">
            <Progress value={null} />
          </div>
        ) : error ? (
          <div className="cb-detail__error">
            <p className="cb-detail__error-text">{error}</p>
            <Button variant="tonal" onClick={() => void load()}>
              {t("common.retry")}
            </Button>
          </div>
        ) : versions.length === 0 ? (
          <p className="cb-detail__empty">{t("common.empty")}</p>
        ) : (
          <ul className="cb-vers">
            {versions.map((version) => {
              const file = contentVersionFile(version);
              const busy = busyId === version.id;
              return (
                <li className="cb-ver" key={version.id}>
                  <div className="cb-ver__text">
                    <span className="cb-ver__name" title={version.name}>
                      {version.name || version.version_number}
                    </span>
                    <span className="cb-ver__meta">{contentVersionMeta(version)}</span>
                    <span className="cb-ver__sub">
                      {formatDate(version.date_published)}
                      {file && file.size > 0 ? " · " + formatBytes(file.size) : ""}
                    </span>
                  </div>
                  <Button
                    variant="primary"
                    loading={busy}
                    disabled={!selectedInstance || Boolean(busyId && !busy)}
                    title={selectedInstance ? t("common.install") : t("common.noInstance")}
                    onClick={() => void install(version)}
                  >
                    {t("common.install")}
                  </Button>
                </li>
              );
            })}
          </ul>
        )}

        {installError && <p className="cb-detail__error-text">{installError}</p>}
      </div>
    </Sheet>
  );
}

/**
 * 远程内容浏览器（模组 / 资源包 / 光影 / 世界）。
 *
 * 工具栏是「搜索 + 来源 / 游戏版本 / 加载器 / 排序 + 刷新」；下面是一行一个项目的列表，
 * 点行打开详情弹窗，在详情里选版本安装到当前选中实例。「世界」分类只有 CurseForge。
 */
export function ContentBrowser({
  kind,
  icon,
  art,
}: {
  kind: ContentKindRemote;
  /** 空状态与缺省图标用的线性图标。 */
  icon: IconName;
  /** 空状态插图。 */
  art: string;
}) {
  const app = useAppState();
  const { t } = useI18n();
  const { searchContent, selectedInstance, notify } = app;

  const sources = contentSourceOptions(kind);
  const [source, setSource] = useState<ContentSource>(sources[0]?.value as ContentSource);
  const [sort, setSort] = useState<ContentSort>("relevance");
  const [query, setQuery] = useState("");
  const [debounced, setDebounced] = useState("");
  /** 已经提交给搜索的游戏版本（输入框里的草稿在失焦或回车时提交）。 */
  const [gameVersion, setGameVersion] = useState(selectedInstance?.version ?? "");
  const [versionDraft, setVersionDraft] = useState(selectedInstance?.version ?? "");
  const [loader, setLoader] = useState(
    selectedInstance && selectedInstance.loader !== "vanilla" ? selectedInstance.loader : "",
  );
  /** 用户手动改过游戏版本 / 加载器后，切换实例不覆盖该选择。 */
  const [versionEdited, setVersionEdited] = useState(false);
  const [loaderEdited, setLoaderEdited] = useState(false);

  const [categories, setCategories] = useState<ContentCategory[]>([]);
  const [category, setCategory] = useState("");
  const [items, setItems] = useState<ContentProject[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState("");
  const [detail, setDetail] = useState<ContentProject | null>(null);
  const list = useRef<HTMLUListElement | null>(null);

  // 选中实例变化时同步默认筛选（用户手动改过则不覆盖）
  useEffect(() => {
    if (versionEdited) return;
    const next = selectedInstance?.version ?? "";
    setGameVersion(next);
    setVersionDraft(next);
  }, [selectedInstance?.version, versionEdited]);

  useEffect(() => {
    if (loaderEdited) return;
    const next = selectedInstance && selectedInstance.loader !== "vanilla" ? selectedInstance.loader : "";
    setLoader(next);
  }, [selectedInstance?.loader, loaderEdited]);

  // 输入停止 300ms 后再搜索
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(query), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [query]);

  // 分类列表跟随来源与内容类型；换来源后回到「全部分类」
  useEffect(() => {
    let alive = true;
    setCategory("");
    setCategories([]);
    void api
      .listContentCategories({ source, kind })
      .then((list) => {
        if (alive) setCategories(list);
      })
      .catch(() => {
        if (alive) setCategories([]);
      });
    return () => {
      alive = false;
    };
  }, [kind, source]);

  const load = useCallback(
    async (offset: number, append: boolean) => {
      if (append) setLoadingMore(true);
      else setLoading(true);
      setError("");
      try {
        const result = await searchContent(
          buildContentSearch({
            source,
            kind,
            query: debounced,
            game_version: gameVersion,
            loader: kind === "mod" ? loader : "",
            offset,
            limit: CONTENT_PAGE_SIZE,
            sort,
            category,
          }),
        );
        setItems((current) => (append ? [...current, ...result.items] : result.items));
        setHasMore(result.has_more);
      } catch (failure) {
        if (append) {
          notify("error", t("content.loadMoreFailed", { error: errorText(failure) }));
        } else {
          setError(errorText(failure));
          setItems([]);
        }
      } finally {
        setLoading(false);
        setLoadingMore(false);
      }
    },
    [category, debounced, gameVersion, kind, loader, notify, searchContent, sort, source, t],
  );

  useEffect(() => {
    void load(0, false);
  }, [load]);

  // 条件变化后回到列表顶部
  useEffect(() => {
    if (list.current) list.current.scrollTop = 0;
  }, [category, source, sort, debounced, gameVersion, loader]);

  function commitVersion(): void {
    const next = versionDraft.trim();
    setVersionEdited(true);
    setGameVersion(next);
  }

  const kindLabel = contentKindLabel(kind);

  return (
    <>
      <div className="cb-toolbar">
        <div className="cb-toolbar__row">
          <Field>
            <input
              type="text"
              placeholder={t("content.searchPlaceholder", { kind: kindLabel })}
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
          </Field>
          <Button variant="tonal" loading={loading} onClick={() => void load(0, false)}>
            {t("common.refresh")}
          </Button>
        </div>

        <div className="cb-toolbar__row cb-toolbar__row--filters">
          <span className="cb-label">{t("content.source")}</span>
          <Select
            value={source}
            options={sources}
            ariaLabel={t("content.sourceLabel")}
            onChange={(value) => setSource(value as ContentSource)}
          />

          <span className="cb-label">{t("content.gameVersion")}</span>
          <Field>
            <input
              type="text"
              placeholder={t("content.loader.any")}
              value={versionDraft}
              onChange={(event) => setVersionDraft(event.target.value)}
              onBlur={commitVersion}
              onKeyDown={(event) => {
                if (event.key === "Enter") commitVersion();
              }}
            />
          </Field>

          {kind === "mod" && (
            <>
              <span className="cb-label">{t("content.loader")}</span>
              <Select
                value={loader}
                options={contentLoaderOptions()}
                ariaLabel={t("content.loader")}
                onChange={(value) => {
                  setLoaderEdited(true);
                  setLoader(value);
                }}
              />
            </>
          )}

          <span className="cb-label">{t("content.category")}</span>
          <Select
            value={category}
            options={contentCategoryOptions(categories)}
            ariaLabel={t("content.category")}
            onChange={setCategory}
          />

          <span className="cb-label">{t("content.sort")}</span>
          <Select
            value={sort}
            options={contentSortOptions()}
            ariaLabel={t("content.sort")}
            onChange={(value) => setSort(value as ContentSort)}
          />
        </div>
      </div>

      {loading && items.length === 0 ? (
        <div className="dl-list__loading">
          <Progress value={null} />
        </div>
      ) : error ? (
        <div className="dl-list__empty">
          <img className="dl-list__art" src={art} alt="" aria-hidden="true" />
          <p className="dl-list__empty-title">{t("common.loadDataFailed")}</p>
          <Button variant="tonal" onClick={() => void load(0, false)}>
            {t("common.retry")}
          </Button>
        </div>
      ) : items.length === 0 ? (
        <div className="dl-list__empty">
          <img className="dl-list__art" src={art} alt="" aria-hidden="true" />
          <p className="dl-list__empty-title">
            {debounced.trim() ? t("common.searchEmpty") : t("common.empty")}
          </p>
        </div>
      ) : (
        <>
          <ul className="cb-list" ref={list}>
            {items.map((project) => {
              const tags = contentProjectTags(project);
              return (
                <li key={project.id} className="cb-row">
                  <Button variant="text" onClick={() => setDetail(project)}>
                    <span className="cb-row__icon">
                      {project.icon_url ? (
                        <img src={project.icon_url} alt="" aria-hidden="true" />
                      ) : (
                        <Icon name={icon} />
                      )}
                    </span>
                    <span className="cb-row__text">
                      <span className="cb-row__title" title={project.title}>
                        {project.title}
                      </span>
                      <span className="cb-row__desc" title={project.description}>
                        {project.description}
                      </span>
                      <span className="cb-row__meta">{contentProjectMeta(project)}</span>
                    </span>
                    {tags.length > 0 && (
                      <span className="cb-row__tags">
                        {tags.map((tag) => (
                          <span className="dl-tag" key={tag}>
                            {tag}
                          </span>
                        ))}
                      </span>
                    )}
                  </Button>
                </li>
              );
            })}
          </ul>

          {hasMore && (
            <div className="cb-more">
              <Button
                variant="tonal"
                loading={loadingMore}
                onClick={() => void load(items.length, true)}
              >
                {t("common.loadMore")}
              </Button>
            </div>
          )}
        </>
      )}

      {detail && (
        <ContentDetailSheet
          key={detail.id}
          project={detail}
          kind={kind}
          gameVersion={gameVersion}
          loader={kind === "mod" ? loader : ""}
          onClose={() => setDetail(null)}
        />
      )}
    </>
  );
}
