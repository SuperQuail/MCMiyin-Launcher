import { useEffect, useState } from "react";

import { formatBytes, formatDate, MIYIN, plainNotes } from "../../api/art";
import { openExternal } from "../../api/bridge";
import {
  LANGUAGE_OPTIONS,
  joinJvmArgs,
  splitJvmArgs,
  type Language,
  type ProxyMode,
} from "../../api/types";
import { useI18n, type MessageKey } from "../../i18n";
import { useAppState } from "../../state/AppState";
import { Button, Checkbox, Disclosure, Field, Progress, Select } from "../../ui";
import { BackgroundPicker } from "./BackgroundPicker";
import { DownloadSection } from "./DownloadSection";
import { JavaSection } from "./JavaSection";
import { LaunchSection } from "./LaunchSection";
import { SettingGroup, SettingRow } from "./rows";
import "./settings.css";

/** 仓库地址（关于分区里的链接）。 */
const REPO_URL = "https://github.com/SuperQuail/MCMiyin-Launcher";

/** 代理模式的三档。 */
const PROXY_OPTIONS: { value: ProxyMode; label: MessageKey; hint: MessageKey }[] = [
  { value: "auto", label: "settings.update.proxy.auto", hint: "settings.update.proxy.autoHint" },
  { value: "off", label: "settings.update.proxy.off", hint: "settings.update.proxy.offHint" },
  {
    value: "manual",
    label: "settings.update.proxy.manual",
    hint: "settings.update.proxy.manualHint",
  },
];

/**
 * 启动器设置页（对齐 HMCL `SettingsPage`）：**纵向分组列表** ——
 * 分组小标题 + 每行左侧标题/副标题、右侧控件或开关。
 *
 * 分组：更新（检查 / 下载 / 安装 + 预发行开关 + 代理与镜像）、
 * 下载（多线程下载器 + 自定义链接 + 任务列表）、外观（语言 / 自定义指针 / 背景缩略图网格）、
 * 账号（微软登录客户端 ID）、游戏（目录 / Java / 内存 / 虚拟机参数）、
 * 启动（调优 / 内存上下限 / 前后置命令 / 优先级 / javaw）、Java 管理、关于。
 * 界面**固定夜间调色**，因此不提供主题选项。所有改动都提交到 `SaveSettings`，
 * 文本输入在失焦或回车时提交。
 */
export function SettingsView() {
  const app = useAppState();
  const { t } = useI18n();
  const { check, staged, progress, logs, checking, downloading } = app.update;
  const latest = check?.latest ?? null;
  const notes = plainNotes(latest?.notes);
  const percent = progress && progress.total > 0 ? Math.min(100, (progress.done / progress.total) * 100) : null;

  // 文本输入的本地草稿：失焦或回车时提交
  const [proxyUrl, setProxyUrl] = useState(app.settings.network.proxy_url ?? "");
  const [gameDir, setGameDir] = useState(app.settings.game_dir);
  const [javaPath, setJavaPath] = useState(app.settings.java_path);
  const [memory, setMemory] = useState(String(app.settings.max_memory_mb));
  const [jvmArgs, setJvmArgs] = useState(joinJvmArgs(app.settings.jvm_args));
  const [clientId, setClientId] = useState(app.settings.microsoft_client_id);

  useEffect(() => {
    setProxyUrl(app.settings.network.proxy_url ?? "");
    setGameDir(app.settings.game_dir);
    setJavaPath(app.settings.java_path);
    setMemory(String(app.settings.max_memory_mb));
    setJvmArgs(joinJvmArgs(app.settings.jvm_args));
    setClientId(app.settings.microsoft_client_id);
  }, [
    app.settings.network.proxy_url,
    app.settings.game_dir,
    app.settings.java_path,
    app.settings.max_memory_mb,
    app.settings.jvm_args,
    app.settings.microsoft_client_id,
  ]);

  const memoryNumber = Number.parseInt(memory, 10);
  const memoryValid = Number.isFinite(memoryNumber) && memoryNumber >= 256 && memoryNumber <= 65536;

  function commitProxyUrl(): void {
    if (proxyUrl === (app.settings.network.proxy_url ?? "")) return;
    void app.patchSettings({ network: { ...app.settings.network, proxy_url: proxyUrl.trim() } });
  }

  function commitGameDir(): void {
    if (gameDir.trim() === app.settings.game_dir) return;
    void app.patchSettings({ game_dir: gameDir.trim() });
  }

  function commitJavaPath(): void {
    if (javaPath.trim() === app.settings.java_path) return;
    void app.patchSettings({ java_path: javaPath.trim() });
  }

  function commitMemory(): void {
    if (!memoryValid || memoryNumber === app.settings.max_memory_mb) return;
    void app.patchSettings({ max_memory_mb: memoryNumber });
  }

  function commitJvmArgs(): void {
    const next = splitJvmArgs(jvmArgs);
    if (joinJvmArgs(next) === joinJvmArgs(app.settings.jvm_args)) return;
    void app.patchSettings({ jvm_args: next });
  }

  function commitClientId(): void {
    if (clientId.trim() === app.settings.microsoft_client_id) return;
    void app.patchSettings({ microsoft_client_id: clientId.trim() });
  }

  return (
    <div className="page settings">
      <SettingGroup title={t("settings.group.update")}>
        {latest && check?.available && (
          <section className="release card">
            <header className="release__head">
              <span className="release__version">{latest.version}</span>
              {latest.prerelease && <span className="tag tag--warn">{t("app.update.prerelease")}</span>}
              <span className="release__date">{formatDate(latest.published_at)}</span>
            </header>
            {notes && <p className="release__notes">{notes}</p>}

            {(downloading || progress) && (
              <Progress
                label={downloading ? t("app.update.progressLabel") : t("settings.update.progress")}
                detail={
                  progress && progress.total > 0
                    ? formatBytes(progress.done) + " / " + formatBytes(progress.total)
                    : t("settings.update.downloadingShort")
                }
                value={percent}
              />
            )}

            <div className="row-actions">
              <Button
                variant="primary"
                disabled={downloading}
                onClick={() => void app.downloadUpdate(latest.version)}
              >
                {downloading
                  ? t("app.update.downloading")
                  : staged
                    ? t("settings.update.redownload")
                    : t("app.update.download")}
              </Button>
              <Button variant="primary" disabled={!staged} onClick={() => void app.applyUpdate()}>
                {t("app.update.restart")}
              </Button>
              {staged && <span className="set-hint">{t("settings.update.ready", { version: staged.version })}</span>}
            </div>
          </section>
        )}

        <div className="set-list card">
          <SettingRow
            title={t("settings.update.current")}
            sub={
              check?.error
                ? t("settings.update.checkFailed", { error: check.error })
                : check && !check.available
                  ? t("settings.update.upToDate")
                  : undefined
            }
          >
            <span className="set-version">{app.version ? "v" + app.version : "…"}</span>
            <Button variant="tonal" loading={checking} onClick={() => void app.checkUpdate()}>
              {checking ? t("settings.update.checking") : t("settings.update.check")}
            </Button>
            <Button onClick={() => openExternal(latest?.html_url || REPO_URL + "/releases")}>
              {t("settings.update.releases")}
            </Button>
          </SettingRow>

          <SettingRow
            title={t("settings.update.receivePrerelease")}
            sub={t("settings.update.receivePrereleaseHint")}
          >
            <Checkbox
              checked={app.settings.network.receive_prerelease_updates}
              onChange={(checked) =>
                void app.patchSettings({
                  network: { ...app.settings.network, receive_prerelease_updates: checked },
                })
              }
            >
              {t("common.enable")}
            </Checkbox>
          </SettingRow>

          <SettingRow title={t("settings.update.proxy")}>
            <Select
              value={app.settings.network.proxy_mode}
              options={PROXY_OPTIONS.map((item) => ({
                value: item.value,
                label: t(item.label),
                hint: t(item.hint),
              }))}
              ariaLabel={t("settings.update.proxyMode")}
              onChange={(value) =>
                void app.patchSettings({
                  network: { ...app.settings.network, proxy_mode: value as ProxyMode },
                })
              }
            />
          </SettingRow>

          {app.settings.network.proxy_mode === "manual" && (
            <SettingRow title={t("settings.update.proxyAddress")}>
              <Field>
                <input
                  type="text"
                  placeholder="http://127.0.0.1:7897"
                  value={proxyUrl}
                  onChange={(event) => setProxyUrl(event.target.value)}
                  onBlur={commitProxyUrl}
                  onKeyDown={(event) => {
                    if (event.key === "Enter") commitProxyUrl();
                  }}
                />
              </Field>
            </SettingRow>
          )}

          <SettingRow title={t("settings.update.mirror")} sub={t("settings.update.mirrorHint")}>
            <Checkbox
              checked={app.settings.network.use_mirrors}
              onChange={(checked) =>
                void app.patchSettings({ network: { ...app.settings.network, use_mirrors: checked } })
              }
            >
              {t("common.enable")}
            </Checkbox>
          </SettingRow>

          {logs.length > 0 && (
            <div className="set-item set-item--stack">
              <Disclosure title={t("settings.update.log")}>
                <div className="set-log">
                  {logs.map((line, index) => (
                    <p key={index} className="set-log__line">
                      {line}
                    </p>
                  ))}
                </div>
              </Disclosure>
            </div>
          )}
        </div>
      </SettingGroup>

      <DownloadSection />

      <SettingGroup title={t("settings.group.appearance")}>
        <div className="set-list card">
          <SettingRow title={t("settings.appearance.language")} sub={t("settings.appearance.languageHint")}>
            <Select
              value={app.settings.language}
              options={LANGUAGE_OPTIONS}
              ariaLabel={t("settings.appearance.language")}
              onChange={(value) => void app.patchSettings({ language: value as Language })}
            />
          </SettingRow>

          <SettingRow title={t("settings.appearance.cursor")} sub={t("settings.appearance.cursorHint")}>
            <Checkbox
              checked={app.settings.custom_cursor}
              onChange={(checked) => void app.setCustomCursor(checked)}
            >
              {t("common.enable")}
            </Checkbox>
          </SettingRow>

          <div className="set-item set-item--stack">
            <div className="set-item__text">
              <span className="set-item__title">{t("settings.appearance.background")}</span>
            </div>
            <BackgroundPicker />
          </div>
        </div>
      </SettingGroup>

      <SettingGroup title={t("settings.group.accounts")}>
        <div className="set-list card">
          <SettingRow title={t("settings.accounts.clientId")} sub={t("settings.accounts.clientIdHint")}>
            <Field>
              <input
                type="text"
                placeholder="00000000-0000-0000-0000-000000000000"
                value={clientId}
                onChange={(event) => setClientId(event.target.value)}
                onBlur={commitClientId}
                onKeyDown={(event) => {
                  if (event.key === "Enter") commitClientId();
                }}
              />
            </Field>
          </SettingRow>
        </div>
      </SettingGroup>

      <SettingGroup title={t("settings.group.games")}>
        <div className="set-list card">
          <SettingRow title={t("settings.games.dir")}>
            <Field>
              <input
                type="text"
                placeholder="C:\\Users\\you\\AppData\\Roaming\\.minecraft"
                value={gameDir}
                onChange={(event) => setGameDir(event.target.value)}
                onBlur={commitGameDir}
                onKeyDown={(event) => {
                  if (event.key === "Enter") commitGameDir();
                }}
              />
            </Field>
            <Button variant="tonal" onClick={() => void app.openGameDir()}>
              {t("common.open")}
            </Button>
          </SettingRow>

          <SettingRow title={t("settings.games.javaPath")} sub={t("settings.games.javaPathHint")}>
            <Field>
              <input
                type="text"
                placeholder="C:\\Program Files\\Java\\jdk-21\\bin\\javaw.exe"
                value={javaPath}
                onChange={(event) => setJavaPath(event.target.value)}
                onBlur={commitJavaPath}
                onKeyDown={(event) => {
                  if (event.key === "Enter") commitJavaPath();
                }}
              />
            </Field>
          </SettingRow>

          <SettingRow
            title={t("settings.games.maxMemory")}
            sub={memoryValid ? t("settings.games.maxMemoryHint") : t("settings.games.maxMemoryRange")}
          >
            <Field invalid={!memoryValid}>
              <input
                type="number"
                min={256}
                max={65536}
                step={256}
                value={memory}
                onChange={(event) => setMemory(event.target.value)}
                onBlur={commitMemory}
                onKeyDown={(event) => {
                  if (event.key === "Enter") commitMemory();
                }}
              />
            </Field>
          </SettingRow>

          <SettingRow title={t("settings.games.jvmArgs")} sub={t("settings.games.jvmArgsHint")}>
            <Field>
              <input
                type="text"
                placeholder="-XX:+UseG1GC"
                value={jvmArgs}
                onChange={(event) => setJvmArgs(event.target.value)}
                onBlur={commitJvmArgs}
                onKeyDown={(event) => {
                  if (event.key === "Enter") commitJvmArgs();
                }}
              />
            </Field>
          </SettingRow>
        </div>
      </SettingGroup>

      <LaunchSection />

      <JavaSection />

      <SettingGroup title={t("settings.group.about")}>
        <section className="about card">
          <img className="about__art" src={MIYIN.portrait} alt={t("settings.about.artAlt")} />
          <div className="about__text">
            <h4 className="about__name">{t("app.title")}</h4>
            <p className="about__line">{t("settings.about.version", { version: app.version || "…" })}</p>
            <p className="about__line">
              {t("settings.about.backend", { name: app.desktop ? "Wails v2" : t("settings.about.demo") })}
            </p>
            <p className="about__note">{t("settings.about.note")}</p>
            <div className="row-actions">
              <Button variant="outline" onClick={() => openExternal(REPO_URL)}>
                {t("settings.about.repo")}
              </Button>
            </div>
          </div>
        </section>
      </SettingGroup>
    </div>
  );
}
