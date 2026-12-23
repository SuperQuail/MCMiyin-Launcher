import { useEffect, useState } from "react";

import { formatBytes, formatDate, MIYIN, plainNotes } from "../../api/art";
import { openExternal } from "../../api/bridge";
import { joinJvmArgs, splitJvmArgs, type ProxyMode } from "../../api/types";
import { useAppState } from "../../state/AppState";
import { Button, Checkbox, Disclosure, Field, Progress, Select } from "../../ui";
import { BackgroundPicker } from "./BackgroundPicker";
import { DownloadSection } from "./DownloadSection";
import { SettingGroup, SettingRow } from "./rows";
import "./settings.css";

/** 仓库地址（关于分区里的链接）。 */
const REPO_URL = "https://github.com/SuperQuail/MCMiyin-Launcher";

/** 代理模式的三档。 */
const PROXY_OPTIONS: { value: ProxyMode; label: string; hint: string }[] = [
  { value: "auto", label: "自动", hint: "系统代理优先" },
  { value: "off", label: "不使用", hint: "直接连接" },
  { value: "manual", label: "手动指定", hint: "手动填写地址" },
];

/**
 * 启动器设置页（对齐 HMCL `SettingsPage`）：**纵向分组列表** ——
 * 分组小标题 + 每行左侧标题/副标题、右侧控件或开关。
 *
 * 六个分组：更新（检查 / 下载 / 安装 + 预发行开关 + 代理与镜像）、
 * 下载（多线程下载器 + 自定义链接 + 任务列表）、外观（自定义指针 + 背景缩略图网格）、
 * 账号（微软登录客户端 ID / CurseForge API Key）、游戏（目录 / Java / 内存 / 虚拟机参数）、关于。
 * 界面**固定夜间调色**，因此不提供主题选项。所有改动都提交到 `SaveSettings`，
 * 文本输入在失焦或回车时提交。
 */
export function SettingsView() {
  const app = useAppState();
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
  const [curseKey, setCurseKey] = useState(app.settings.curseforge_api_key);

  useEffect(() => {
    setProxyUrl(app.settings.network.proxy_url ?? "");
    setGameDir(app.settings.game_dir);
    setJavaPath(app.settings.java_path);
    setMemory(String(app.settings.max_memory_mb));
    setJvmArgs(joinJvmArgs(app.settings.jvm_args));
    setClientId(app.settings.microsoft_client_id);
    setCurseKey(app.settings.curseforge_api_key);
  }, [
    app.settings.network.proxy_url,
    app.settings.game_dir,
    app.settings.java_path,
    app.settings.max_memory_mb,
    app.settings.jvm_args,
    app.settings.microsoft_client_id,
    app.settings.curseforge_api_key,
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

  function commitCurseKey(): void {
    if (curseKey.trim() === app.settings.curseforge_api_key) return;
    void app.patchSettings({ curseforge_api_key: curseKey.trim() });
  }

  return (
    <div className="page settings">
      <SettingGroup title="更新">
        {latest && check?.available && (
          <section className="release card">
            <header className="release__head">
              <span className="release__version">{latest.version}</span>
              {latest.prerelease && <span className="tag tag--warn">预发行</span>}
              <span className="release__date">{formatDate(latest.published_at)}</span>
            </header>
            {notes && <p className="release__notes">{notes}</p>}

            {(downloading || progress) && (
              <Progress
                label={downloading ? "正在下载更新" : "下载进度"}
                detail={
                  progress && progress.total > 0
                    ? formatBytes(progress.done) + " / " + formatBytes(progress.total)
                    : "下载中"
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
                {downloading ? "下载中…" : staged ? "重新下载" : "下载更新"}
              </Button>
              <Button variant="primary" disabled={!staged} onClick={() => void app.applyUpdate()}>
                重启安装
              </Button>
              {staged && <span className="set-hint">已就绪：{staged.version}</span>}
            </div>
          </section>
        )}

        <div className="set-list card">
          <SettingRow
            title="当前版本"
            sub={
              check?.error
                ? "检查失败：" + check.error
                : check && !check.available
                  ? "已是最新版本"
                  : undefined
            }
          >
            <span className="set-version">{app.version ? "v" + app.version : "…"}</span>
            <Button variant="tonal" loading={checking} onClick={() => void app.checkUpdate()}>
              {checking ? "检查中…" : "检查更新"}
            </Button>
            <Button onClick={() => openExternal(latest?.html_url || REPO_URL + "/releases")}>
              发行页面
            </Button>
          </SettingRow>

          <SettingRow title="接收预发行版本" sub="将预发行版本纳入更新检查">
            <Checkbox
              checked={app.settings.network.receive_prerelease_updates}
              onChange={(checked) =>
                void app.patchSettings({
                  network: { ...app.settings.network, receive_prerelease_updates: checked },
                })
              }
            >
              启用
            </Checkbox>
          </SettingRow>

          <SettingRow title="代理">
            <Select
              value={app.settings.network.proxy_mode}
              options={PROXY_OPTIONS}
              ariaLabel="代理模式"
              onChange={(value) =>
                void app.patchSettings({
                  network: { ...app.settings.network, proxy_mode: value as ProxyMode },
                })
              }
            />
          </SettingRow>

          {app.settings.network.proxy_mode === "manual" && (
            <SettingRow title="代理地址">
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

          <SettingRow title="GitHub 镜像加速" sub="下载更新时使用镜像源">
            <Checkbox
              checked={app.settings.network.use_mirrors}
              onChange={(checked) =>
                void app.patchSettings({ network: { ...app.settings.network, use_mirrors: checked } })
              }
            >
              启用
            </Checkbox>
          </SettingRow>

          {logs.length > 0 && (
            <div className="set-item set-item--stack">
              <Disclosure title="更新日志">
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

      <SettingGroup title="外观">
        <div className="set-list card">
          <SettingRow title="自定义鼠标指针" sub="关闭后恢复系统指针">
            <Checkbox
              checked={app.settings.custom_cursor}
              onChange={(checked) => void app.setCustomCursor(checked)}
            >
              启用
            </Checkbox>
          </SettingRow>

          <div className="set-item set-item--stack">
            <div className="set-item__text">
              <span className="set-item__title">背景</span>
            </div>
            <BackgroundPicker />
          </div>
        </div>
      </SettingGroup>

      <SettingGroup title="账号">
        <div className="set-list card">
          <SettingRow title="微软登录客户端 ID" sub="微软账号登录所用的 Azure 应用 ID">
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

          <SettingRow title="CurseForge API Key" sub="浏览 CurseForge 远程内容时使用">
            <Field>
              <input
                type="text"
                value={curseKey}
                onChange={(event) => setCurseKey(event.target.value)}
                onBlur={commitCurseKey}
                onKeyDown={(event) => {
                  if (event.key === "Enter") commitCurseKey();
                }}
              />
            </Field>
          </SettingRow>
        </div>
      </SettingGroup>

      <SettingGroup title="游戏">
        <div className="set-list card">
          <SettingRow title="游戏目录">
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
              打开
            </Button>
          </SettingRow>

          <SettingRow title="Java 路径" sub="留空则自动探测">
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
            title="最大内存"
            sub={memoryValid ? "单位：MB" : "取值范围 256–65536"}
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

          <SettingRow title="Java 虚拟机参数" sub="以空格分隔">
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

      <SettingGroup title="关于">
        <section className="about card">
          <img className="about__art" src={MIYIN.portrait} alt="弥音" />
          <div className="about__text">
            <h4 className="about__name">弥音启动器</h4>
            <p className="about__line">版本号：{app.version || "…"}</p>
            <p className="about__line">后端：{app.desktop ? "Wails v2" : "浏览器演示模式"}</p>
            <p className="about__note">本启动器与 Mojang / Microsoft 无关。</p>
            <div className="row-actions">
              <Button variant="outline" onClick={() => openExternal(REPO_URL)}>
                打开仓库
              </Button>
            </div>
          </div>
        </section>
      </SettingGroup>
    </div>
  );
}
