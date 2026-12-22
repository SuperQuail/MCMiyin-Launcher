import { useEffect, useState } from "react";

import { formatBytes, formatSpeed } from "../../api/art";
import { fileNameFromUrl, isHttpUrl } from "../../api/download";
import {
  DOWNLOAD_CHUNK_SIZES,
  DOWNLOAD_RETRIES_RANGE,
  DOWNLOAD_THREADS_RANGE,
  type DownloadStatus,
  type DownloadTask,
} from "../../api/types";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Checkbox, Field, Progress, Select } from "../../ui";
import { SettingGroup, SettingRow } from "./rows";

/** 任务状态的中文名。 */
const STATUS_LABEL: Record<DownloadStatus, string> = {
  pending: "等待中",
  running: "下载中",
  paused: "已暂停",
  completed: "已完成",
  failed: "失败",
  canceled: "已取消",
};

/** 分片大小的档位名：256 KB / 512 KB / 1 MB … 16 MB。 */
function chunkLabel(bytes: number): string {
  const kb = bytes / 1024;
  return kb < 1024 ? kb + " KB" : kb / 1024 + " MB";
}

/** 一条下载任务：文件名 + 目标路径 + 进度 + 状态 + 操作按钮。 */
function TaskRow({ task, speed }: { task: DownloadTask; speed: number }) {
  const app = useAppState();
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
          {STATUS_LABEL[task.status] ?? task.status}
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
            <Button onClick={() => void app.pauseDownload(task.id)}>暂停</Button>
            <Button onClick={() => void app.cancelDownload(task.id)}>取消</Button>
          </>
        )}
        {task.status === "paused" && (
          <>
            <Button onClick={() => void app.resumeDownload(task.id)}>继续</Button>
            <Button onClick={() => void app.cancelDownload(task.id)}>取消</Button>
          </>
        )}
        {task.status === "pending" && (
          <Button onClick={() => void app.cancelDownload(task.id)}>取消</Button>
        )}
        {(task.status === "failed" || task.status === "canceled") && (
          <Button variant="tonal" onClick={() => void app.redownloadDownload(task.id)}>
            重新下载
          </Button>
        )}
        {task.status === "completed" && (
          <>
            <Button variant="tonal" onClick={() => void app.redownloadDownload(task.id)}>
              重新下载
            </Button>
            <Button onClick={() => void app.removeDownload(task.id)}>移除</Button>
          </>
        )}
      </div>
    </div>
  );
}

/**
 * 设置页的「下载」分区：多线程下载器配置 + 自定义链接下载 + 任务列表。
 *
 * 任务列表来自后端 `ListDownloads` 与 `download:update` 事件（状态在 AppState 里），
 * 所有操作都是「调后端 → 后端推事件 → 列表跟着更新」。
 */
export function DownloadSection() {
  const app = useAppState();
  const download = app.settings.download;

  // 「线程数」「重试次数」：本地草稿，失焦 / 回车时提交
  const [threads, setThreads] = useState(String(download.threads));
  const [retries, setRetries] = useState(String(download.retries));

  // 自定义链接
  const [url, setUrl] = useState("");
  const [touched, setTouched] = useState(false);
  const [adding, setAdding] = useState(false);

  // 后端存的设置变了（刚拉回来 / 别处改了），草稿跟着走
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
      app.notify("warning", "请输入 http 或 https 链接");
      return;
    }
    setAdding(true);
    try {
      // 保存对话框：用户取消（空串）就到此为止
      const dest = await app.pickDownloadFile(fileNameFromUrl(target));
      if (!dest) return;
      await app.addCustomDownload(target, dest);
      setUrl("");
      setTouched(false);
    } catch (error) {
      app.notify("error", "选择保存位置失败：" + errorText(error));
    } finally {
      setAdding(false);
    }
  }

  return (
    <SettingGroup title="下载">
      <div className="set-list card">
        <SettingRow title="多线程下载">
          <Checkbox
            checked={download.enabled}
            onChange={(checked) =>
              void app.patchSettings({ download: { ...download, enabled: checked } })
            }
          >
            启用
          </Checkbox>
        </SettingRow>

        <SettingRow
          title="线程数"
          sub={threadsValid ? undefined : "取值范围 1–32"}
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

        <SettingRow title="分片大小">
          <Select
            value={String(download.chunk_size)}
            ariaLabel="分片大小"
            options={DOWNLOAD_CHUNK_SIZES.map((bytes) => ({
              value: String(bytes),
              label: chunkLabel(bytes),
            }))}
            onChange={(value) =>
              void app.patchSettings({ download: { ...download, chunk_size: Number(value) } })
            }
          />
        </SettingRow>

        <SettingRow title="重试次数" sub={retriesValid ? undefined : "取值范围 0–10"}>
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

        <div className="set-item set-item--stack">
          <div className="set-item__text">
            <span className="set-item__title">自定义链接下载</span>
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
              下载
            </Button>
          </div>
        </div>

        {app.downloads.length > 0 && (
          <div className="set-item set-item--stack">
            <div className="set-item__text">
              <span className="set-item__title">下载任务</span>
            </div>
            <div className="dl-tasks">
              {app.downloads.map((task) => (
                <TaskRow key={task.id} task={task} speed={app.downloadSpeeds[task.id] ?? 0} />
              ))}
            </div>
          </div>
        )}
      </div>
    </SettingGroup>
  );
}
