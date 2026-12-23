import { useCallback, useEffect, useRef, useState } from "react";

import { formatBytes, formatDate } from "../../api/art";
import {
  CONTENT_LOADER_OPTIONS,
  CONTENT_PAGE_SIZE,
  CONTENT_SORT_OPTIONS,
  buildContentSearch,
  contentKindLabel,
  contentProjectMeta,
  contentProjectTags,
  contentSourceOptions,
  contentVersionFile,
  contentVersionMeta,
} from "../../api/content";
import type {
  ContentKindRemote,
  ContentProject,
  ContentSource,
  ContentSort,
  ContentVersion,
} from "../../api/types";
import { errorText, useAppState, type ViewId } from "../../state/AppState";
import { Button, Field, Progress, Select, Sheet } from "../../ui";
import { Icon, type IconName } from "../../app/icons";

/** 搜索输入的防抖时长。 */
const SEARCH_DEBOUNCE_MS = 300;

/** 错误文案是否在说缺少 CurseForge 的 API Key。 */
function looksLikeMissingKey(message: string): boolean {
  return /api\s*key|密钥|令牌/i.test(message);
}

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
  const { listContentVersions, installContent, selectedInstance } = app;
  const [versions, setVersions] = useState<ContentVersion[]>([]);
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
      actions={<Button onClick={onClose}>关闭</Button>}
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

        {!selectedInstance && <p className="cb-detail__hint">未选择实例</p>}

        {loading && versions.length === 0 ? (
          <div className="cb-detail__loading">
            <Progress value={null} />
          </div>
        ) : error ? (
          <div className="cb-detail__error">
            <p className="cb-detail__error-text">{error}</p>
            <Button variant="tonal" onClick={() => void load()}>
              重试
            </Button>
          </div>
        ) : versions.length === 0 ? (
          <p className="cb-detail__empty">暂无内容</p>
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
                    title={selectedInstance ? "安装" : "未选择实例"}
                    onClick={() => void install(version)}
                  >
                    安装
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
 * 点行打开详情弹窗，在详情里选版本安装到当前选中实例。「世界」分类只有 CurseForge，
 * 未配置 API Key 时直接给出提示，不发请求。
 */
export function ContentBrowser({
  kind,
  icon,
  art,
  onNavigate,
}: {
  kind: ContentKindRemote;
  /** 空状态与缺省图标用的线性图标。 */
  icon: IconName;
  /** 空状态插图。 */
  art: string;
  onNavigate: (view: ViewId) => void;
}) {
  const app = useAppState();
  const { searchContent, settings, selectedInstance, notify } = app;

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

  const [items, setItems] = useState<ContentProject[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState("");
  const [detail, setDetail] = useState<ContentProject | null>(null);
  const list = useRef<HTMLUListElement | null>(null);

  /** CurseForge 的请求需要 API Key；「世界」分类在缺 Key 时不发请求。 */
  const keyMissing = source === "curseforge" && settings.curseforge_api_key.trim() === "";
  const blockedByKey = keyMissing && kind === "world";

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
          }),
        );
        setItems((current) => (append ? [...current, ...result.items] : result.items));
        setHasMore(result.has_more);
      } catch (failure) {
        if (append) {
          notify("error", "加载更多失败：" + errorText(failure));
        } else {
          setError(errorText(failure));
          setItems([]);
        }
      } finally {
        setLoading(false);
        setLoadingMore(false);
      }
    },
    [debounced, gameVersion, kind, loader, notify, searchContent, sort, source],
  );

  useEffect(() => {
    if (blockedByKey) return;
    void load(0, false);
  }, [blockedByKey, load]);

  // 条件变化后回到列表顶部
  useEffect(() => {
    if (list.current) list.current.scrollTop = 0;
  }, [source, sort, debounced, gameVersion, loader]);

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
              placeholder={"搜索" + kindLabel}
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
          </Field>
          <Button variant="tonal" loading={loading} onClick={() => void load(0, false)}>
            刷新
          </Button>
        </div>

        <div className="cb-toolbar__row cb-toolbar__row--filters">
          <span className="cb-label">来源</span>
          <Select
            value={source}
            options={sources}
            ariaLabel="内容源"
            onChange={(value) => setSource(value as ContentSource)}
          />

          <span className="cb-label">游戏版本</span>
          <Field>
            <input
              type="text"
              placeholder="不限制"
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
              <span className="cb-label">加载器</span>
              <Select
                value={loader}
                options={CONTENT_LOADER_OPTIONS}
                ariaLabel="加载器"
                onChange={(value) => {
                  setLoaderEdited(true);
                  setLoader(value);
                }}
              />
            </>
          )}

          <span className="cb-label">排序</span>
          <Select
            value={sort}
            options={CONTENT_SORT_OPTIONS}
            ariaLabel="排序"
            onChange={(value) => setSort(value as ContentSort)}
          />
        </div>
      </div>

      {blockedByKey ? (
        <div className="dl-list__empty">
          <img className="dl-list__art" src={art} alt="" aria-hidden="true" />
          <p className="dl-list__empty-title">未配置 CurseForge API Key</p>
          <Button variant="primary" onClick={() => onNavigate("settings")}>
            前往设置
          </Button>
        </div>
      ) : loading && items.length === 0 ? (
        <div className="dl-list__loading">
          <Progress value={null} />
        </div>
      ) : error ? (
        <div className="dl-list__empty">
          <img className="dl-list__art" src={art} alt="" aria-hidden="true" />
          <p className="dl-list__empty-title">加载数据失败</p>
          {looksLikeMissingKey(error) && (
            <Button variant="primary" onClick={() => onNavigate("settings")}>
              前往设置
            </Button>
          )}
          <Button variant="tonal" onClick={() => void load(0, false)}>
            重试
          </Button>
        </div>
      ) : items.length === 0 ? (
        <div className="dl-list__empty">
          <img className="dl-list__art" src={art} alt="" aria-hidden="true" />
          <p className="dl-list__empty-title">{debounced.trim() ? "搜索无结果" : "暂无内容"}</p>
        </div>
      ) : (
        <>
          <ul className="cb-list" ref={list}>
            {items.map((project) => {
              const tags = contentProjectTags(project);
              return (
                <li key={project.id} className="cb-row" onClick={() => setDetail(project)}>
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
                加载更多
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
