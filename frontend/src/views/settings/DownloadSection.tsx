import { useCallback, useEffect, useState } from "react";

import { formatBytes, formatSpeed } from "../../api/art";
import { api } from "../../api/bridge";
import { fileNameFromUrl, isHttpUrl } from "../../api/download";
import {
  DOWNLOAD_CHUNK_SIZES,
  DOWNLOAD_RETRIES_RANGE,
  DOWNLOAD_THREADS_RANGE,
  type DownloadCacheInfo,
  type DownloadStatus,
  type DownloadTask,
} from "../../api/types";
import { useI18n, type MessageKey } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Checkbox, Field, Progress, Select, Sheet } from "../../ui";
import { SettingGroup, SettingRow } from "./rows";

/** 任务状态的文案键。 */
const STATUS_KEYS: Record<DownloadStatus, MessageKey> = {
  pending: "settings.download.status.pending",
  running: "settings.download.status.running",
  paused: "settings.download.status.paused",
  completed: "settings.download.status.completed",
  failed: "settings.download.status.failed",
  canceled: "settings.download.status.canceled",
};

/** 分片大小的档位名：256 KB / 512 KB / 1 MB … 16 MB。 */
function chunkLabel(bytes: number): string {
  const kb = bytes / 1024;
  return kb < 1024 ? kb + " KB" : kb / 1024 + " MB";
}

/** 一条下载任务：文件名 + 目标路径 + 进度 + 状态 + 操作按钮。 */
function TaskRow({ task, speed }: { task: DownloadTask; speed: number }) {
  const app = useAppState();
  const { t } = useI18n();
  // total <= 0 表示总大小未知：进度走不确定态，不显示百分比
  const percent = task.total > 0 ? Math.min(100, (task.done / task.total) * 100) : null;
  const detail = task.total > 0 ? formatBytes(task.done) + " / " + formatBytes(task.total) : undefined;
  // 速度只在下载中有意义（暂停 / 完成 / 失败 / 取消后由 AppState 清零）
  const speedText = task.status === "running" && speed > 0 ? formatSpeed(speed) : "";

  return (
    <div className="dl-task">
      <div className="dl-task__head">
        <span className="dl-task__name" title={task.name}>
          {task.name}
        </span>
        <span className="dl-task__status">
          {t(STATUS_KEYS[task.status])}
          {speedText && <span className="dl-task__speed">{" · " + speedText}</span>}
        </span>
      </div>
      <span className="dl-task__dest" title={task.destination}>
        {task.destination}
      </span>

      <Progress value={percent} detail={detail} />

      <div className="dl-task__actions">
        {task.status === "running" && (
          <>
            <Button onClick={() => void app.pauseDownload(task.id)}>{t("common.pause")}</Button>
            <Button onClick={() => void app.cancelDownload(task.id)}>{t("common.cancel")}</Button>
          </>
        )}
        {task.status === "paused" && (
          <>
            <Button onClick={() => void app.resumeDownload(task.id)}>{t("common.resume")}</Button>
            <Button onClick={() => void app.cancelDownload(task.id)}>{t("common.cancel")}</Button>
          </>
        )}
        {task.status === "pending" && (
          <Button onClick={() => void app.cancelDownload(task.id)}>{t("common.cancel")}</Button>
        )}
        {(task.status === "failed" || task.status === "canceled") && (
          <Button variant="tonal" onClick={() => void app.redownloadDownload(task.id)}>
            {t("settings.update.redownload")}
          </Button>
        )}
        {task.status === "completed" && (
          <>
            <Button variant="tonal" onClick={() => void app.redownloadDownload(task.id)}>
              {t("settings.update.redownload")}
            </Button>
            <Button onClick={() => void app.removeDownload(task.id)}>{t("common.remove")}</Button>
          </>
        )}
      </div>
    </div>
  );
}

/**
 * 设置页的「下载」分区：多线程下载器配置 + 自定义链接下载 + 任务列表。
 *
 * 任务列表来自后端 `ListDownloads` 与 `download:update` 事件（状态在 AppState 中），
 * 所有操作都是「调用后端 → 后端推送事件 → 列表随之更新」。
 */
export function DownloadSection() {
  const app = useAppState();
  const { t } = useI18n();
  const download = app.settings.download;

  // 「线程数」「重试次数」：本地草稿，失焦 / 回车时提交
  const [threads, setThreads] = useState(String(download.threads));
  const [retries, setRetries] = useState(String(download.retries));

  // 自定义链接
  const [url, setUrl] = useState("");
  const [touched, setTouched] = useState(false);
  const [adding, setAdding] = useState(false);

  // 下载缓存信息与清除确认
  const [cache, setCache] = useState<DownloadCacheInfo | null>(null);
  const [cacheLoading, setCacheLoading] = useState(true);
  const [cacheFailed, setCacheFailed] = useState(false);
  const [confirmClear, setConfirmClear] = useState(false);
  const [clearing, setClearing] = useState(false);

  const loadCache = useCallback(async () => {
    setCacheLoading(true);
    setCacheFailed(false);
    try {
      setCache(await api.getDownloadCacheInfo());
    } catch {
      setCache(null);
      setCacheFailed(true);
    } finally {
      setCacheLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadCache();
  }, [loadCache]);

  async function clearCache(): Promise<void> {
    if (clearing) return;
    setClearing(true);
    try {
      await api.clearDownloadCache();
      app.notify("success", t("settings.download.cacheCleared"));
      setConfirmClear(false);
      await loadCache();
    } catch (cause) {
      app.notify("error", t("settings.download.cacheFailed") + ": " + errorText(cause));
    } finally {
      setClearing(false);
    }
  }

  const cacheSub = cacheFailed
    ? t("settings.download.cacheFailed")
    : cacheLoading
      ? t("common.loading")
      : cache && cache.files > 0
        ? t("settings.download.cacheInfo", {
            size: formatBytes(cache.size_bytes),
            files: cache.files,
          })
        : t("settings.download.cacheEmpty");

  // 后端设置变化（首次读取或在别处修改）时同步草稿
  useEffect(() => {
    setThreads(String(download.threads));
    setRetries(String(download.retries));
  }, [download.threads, download.retries]);

  const threadsNumber = Number.parseInt(threads, 10);
  const threadsValid =
    Number.isFinite(threadsNumber) &&
    threadsNumber >= DOWNLOAD_THREADS_RANGE.min &&
    threadsNumber <= DOWNLOAD_THREADS_RANGE.max;

  const retriesNumber = Number.parseInt(retries, 10);
  const retriesValid =
    Number.isFinite(retriesNumber) &&
    retriesNumber >= DOWNLOAD_RETRIES_RANGE.min &&
    retriesNumber <= DOWNLOAD_RETRIES_RANGE.max;

  function commitThreads(): void {
    if (!threadsValid || threadsNumber === download.threads) return;
    void app.patchSettings({ download: { ...download, threads: threadsNumber } });
  }

  function commitRetries(): void {
    if (!retriesValid || retriesNumber === download.retries) return;
    void app.patchSettings({ download: { ...download, retries: retriesNumber } });
  }

  async function submitCustom(): Promise<void> {
    const target = url.trim();
    if (!isHttpUrl(target)) {
      setTouched(true);
      app.notify("warning", t("settings.download.invalidUrl"));
      return;
    }
    setAdding(true);
    try {
      // 保存对话框：用户取消时返回空串，此时中止
      const dest = await app.pickDownloadFile(fileNameFromUrl(target));
      if (!dest) return;
      await app.addCustomDownload(target, dest);
      setUrl("");
      setTouched(false);
    } catch (error) {
      app.notify("error", t("settings.download.pickFailed", { error: errorText(error) }));
    } finally {
      setAdding(false);
    }
  }

  return (
    <SettingGroup title={t("settings.download.group")}>
      <div className="set-list card">
        <SettingRow title={t("settings.download.multithread")}>
          <Checkbox
            checked={download.enabled}
            onChange={(checked) =>
              void app.patchSettings({ download: { ...download, enabled: checked } })
            }
          >
            {t("common.enable")}
          </Checkbox>
        </SettingRow>

        <SettingRow
          title={t("settings.download.threads")}
          sub={threadsValid ? undefined : t("settings.download.threadsRange")}
        >
          <Field invalid={!threadsValid}>
            <input
              type="number"
              min={DOWNLOAD_THREADS_RANGE.min}
              max={DOWNLOAD_THREADS_RANGE.max}
              step={1}
              value={threads}
              onChange={(event) => setThreads(event.target.value)}
              onBlur={commitThreads}
              onKeyDown={(event) => {
                if (event.key === "Enter") commitThreads();
              }}
            />
          </Field>
        </SettingRow>

        <SettingRow title={t("settings.download.chunk")}>
          <Select
            value={String(download.chunk_size)}
            ariaLabel={t("settings.download.chunk")}
            options={DOWNLOAD_CHUNK_SIZES.map((bytes) => ({
              value: String(bytes),
              label: chunkLabel(bytes),
            }))}
            onChange={(value) =>
              void app.patchSettings({ download: { ...download, chunk_size: Number(value) } })
            }
          />
        </SettingRow>

        <SettingRow
          title={t("settings.download.retries")}
          sub={retriesValid ? undefined : t("settings.download.retriesRange")}
        >
          <Field invalid={!retriesValid}>
            <input
              type="number"
              min={DOWNLOAD_RETRIES_RANGE.min}
              max={DOWNLOAD_RETRIES_RANGE.max}
              step={1}
              value={retries}
              onChange={(event) => setRetries(event.target.value)}
              onBlur={commitRetries}
              onKeyDown={(event) => {
                if (event.key === "Enter") commitRetries();
              }}
            />
          </Field>
        </SettingRow>

        <SettingRow title={t("settings.download.cache")} sub={cacheSub}>
          <Button variant="tonal" onClick={() => setConfirmClear(true)}>
            {t("settings.download.clearCache")}
          </Button>
        </SettingRow>

        <div className="set-item set-item--stack">
          <div className="set-item__text">
            <span className="set-item__title">{t("settings.download.custom")}</span>
          </div>
          <div className="dl-add">
            <Field invalid={touched && !isHttpUrl(url)}>
              <input
                type="text"
                placeholder="https://example.com/file.zip"
                value={url}
                onChange={(event) => {
                  setUrl(event.target.value);
                  setTouched(false);
                }}
                onKeyDown={(event) => {
                  if (event.key === "Enter") void submitCustom();
                }}
              />
            </Field>
            <Button
              variant="primary"
              loading={adding}
              disabled={!url.trim()}
              onClick={() => void submitCustom()}
            >
              {t("common.download")}
            </Button>
          </div>
        </div>

        {app.downloads.length > 0 && (
          <div className="set-item set-item--stack">
            <div className="set-item__text">
              <span className="set-item__title">{t("settings.download.tasks")}</span>
            </div>
            <div className="dl-tasks">
              {app.downloads.map((task) => (
                <TaskRow key={task.id} task={task} speed={app.downloadSpeeds[task.id] ?? 0} />
              ))}
            </div>
          </div>
        )}
      </div>

      {confirmClear && (
        <Sheet
          title={t("settings.download.clearCacheTitle")}
          onClose={() => setConfirmClear(false)}
          actions={
            <>
              <Button onClick={() => setConfirmClear(false)}>{t("common.cancel")}</Button>
              <Button variant="danger" loading={clearing} onClick={() => void clearCache()}>
                {t("settings.download.clearCache")}
              </Button>
            </>
          }
        >
          <p className="sheet__note">{t("settings.download.clearCacheConfirm")}</p>
        </Sheet>
      )}
    </SettingGroup>
  );
}
