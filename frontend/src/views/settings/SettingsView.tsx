import { useEffect, useMemo, useState, type ReactNode } from "react";

import { BACKGROUNDS, formatBytes, formatDate, MIYIN } from "../../api/art";
import { openExternal } from "../../api/bridge";
import type { NetworkSettings, ProxyMode } from "../../api/types";
import { useAppState } from "../../state/AppState";
import { Button, Checkbox, Choice, Disclosure, Field, Progress } from "../../ui";
import "./settings.css";

/** 仓库地址（关于分区里的链接）。 */
const REPO_URL = "https://github.com/SuperQuail/MCMiyin-Launcher";

/** 代理模式的三档（顺序就是界面上从左到右）。 */
const PROXY_OPTIONS: { value: ProxyMode; label: string; hint: string }[] = [
  { value: "auto", label: "自动", hint: "环境变量 → 系统代理 → 直连" },
  { value: "off", label: "不使用", hint: "一律直连" },
  { value: "manual", label: "手动指定", hint: "填一个代理地址" },
];

/** 一个分区卡片。 */
function Panel({
  title,
  extra,
  children,
}: {
  title: string;
  extra?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="panel card set-panel">
      <header className="panel__head">
        <h4 className="panel__title">{title}</h4>
        {extra}
      </header>
      {children}
    </section>
  );
}

/**
 * 启动器设置页。
 *
 * 四个分区：**更新**（检查 / 下载 / 安装 + 预发行开关 + 代理与镜像）、
 * **外观**（主题 / 自定义指针 / 背景）、**游戏**（目录 / Java / 内存）、**关于**。
 * 所有写入都走 `SaveSettings`；指针开关与主题是点了立刻生效，不等落盘。
 */
export function SettingsView() {
  const app = useAppState();
  const { check, staged, progress, logs, checking, downloading } = app.update;
  const latest = check?.latest ?? null;
  const notes = (latest?.notes ?? "").trim();

  // ---------- 网络与更新通道（草稿 + 显式保存） ----------
  const savedNetwork = app.settings.network;
  const [network, setNetwork] = useState<NetworkSettings>(savedNetwork);
  useEffect(() => {
    setNetwork(savedNetwork);
  }, [savedNetwork]);
  const networkDirty = useMemo(
    () => JSON.stringify(network) !== JSON.stringify(savedNetwork),
    [network, savedNetwork],
  );

  async function saveNetwork(): Promise<void> {
    await app.patchSettings({ network });
    app.notify("success", "更新与网络设置已保存");
  }

  async function checkNow(): Promise<void> {
    // 有未保存的改动先落盘：否则「接收预发行版本」刚勾上，检查用的还是旧值
    if (networkDirty) await saveNetwork();
    await app.checkUpdate();
  }

  // ---------- 游戏设置（草稿 + 显式保存） ----------
  const [gameDir, setGameDir] = useState(app.settings.game_dir);
  const [javaPath, setJavaPath] = useState(app.settings.java_path);
  const [memory, setMemory] = useState(String(app.settings.max_memory_mb));
  useEffect(() => {
    setGameDir(app.settings.game_dir);
    setJavaPath(app.settings.java_path);
    setMemory(String(app.settings.max_memory_mb));
  }, [app.settings.game_dir, app.settings.java_path, app.settings.max_memory_mb]);

  const memoryNumber = Number.parseInt(memory, 10);
  const memoryValid = Number.isFinite(memoryNumber) && memoryNumber >= 256 && memoryNumber <= 65536;
  const gameDirty =
    gameDir !== app.settings.game_dir ||
    javaPath !== app.settings.java_path ||
    memoryNumber !== app.settings.max_memory_mb;

  async function saveGame(): Promise<void> {
    if (!memoryValid) return;
    await app.patchSettings({
      game_dir: gameDir.trim(),
      java_path: javaPath.trim(),
      max_memory_mb: memoryNumber,
    });
    app.notify("success", "游戏设置已保存");
  }

  const percent = progress && progress.total > 0 ? Math.min(100, (progress.done / progress.total) * 100) : null;

  return (
    <div className="page settings">
      {/* ================= 更新 ================= */}
      <Panel title="更新" extra={<span className="set-version">当前版本 {app.version || "…"}</span>}>
        <p className="set-note">
          启动时会<strong>自动检查</strong>一次更新；发现新版本后首页会弹更新气泡。
          默认只接收正式版，预发行版本需要在下面手动打开。
        </p>

        <div className="set-row">
          <Button variant="tonal" loading={checking} onClick={() => void checkNow()}>
            {checking ? "检查中…" : "检查更新"}
          </Button>
          <Button onClick={() => openExternal(latest?.html_url || REPO_URL + "/releases")}>打开发行页面</Button>
          <span className="set-hint">
            {check?.via ? "通道：" + check.via : "还没检查过"}
          </span>
        </div>

        {check?.error && <p className="set-warn">检查失败：{check.error}</p>}
        {check && !check.error && !check.available && <p className="set-ok">已经是最新版本。</p>}

        {latest && check?.available && (
          <div className="release">
            <div className="release__head">
              <span className="release__version">{latest.version}</span>
              {latest.prerelease && <span className="tag tag--warn">预发行</span>}
              <span className="release__date">{formatDate(latest.published_at)}</span>
            </div>

            {notes && <p className="release__notes">{notes}</p>}

            {(downloading || progress) && (
              <Progress
                label={downloading ? "正在下载更新" : "下载进度"}
                detail={
                  progress && progress.total > 0
                    ? formatBytes(progress.done) + " / " + formatBytes(progress.total)
                    : "已连接"
                }
                value={percent}
              />
            )}

            <div className="set-row">
              <Button
                variant="primary"
                disabled={downloading}
                onClick={() => void app.downloadUpdate(latest.version)}
              >
                {downloading ? "下载中…" : staged ? "重新下载" : "下载更新"}
              </Button>
              <Button variant="primary" disabled={!staged} onClick={() => void app.applyUpdate()}>
                安装并重启
              </Button>
              {staged && <span className="set-hint">已就绪：{staged.version}</span>}
            </div>
          </div>
        )}

        {logs.length > 0 && (
          <Disclosure title={"更新日志（" + logs.length + " 行）"}>
            <div className="set-log">
              {logs.map((line, index) => (
                <p key={index} className="set-log__line">
                  {line}
                </p>
              ))}
            </div>
          </Disclosure>
        )}

        <hr className="set-divider" />

        <h5 className="set-sub">网络与更新通道</h5>

        <Choice
          label="代理"
          value={network.proxy_mode}
          options={PROXY_OPTIONS}
          onChange={(value) => setNetwork({ ...network, proxy_mode: value })}
        />

        {network.proxy_mode === "manual" && (
          <Field label="代理地址" hint="例：http://127.0.0.1:7897">
            <input
              type="text"
              placeholder="http://127.0.0.1:7897"
              value={network.proxy_url ?? ""}
              onChange={(event) => setNetwork({ ...network, proxy_url: event.target.value })}
            />
          </Field>
        )}

        <div className="set-switches">
          <Checkbox
            checked={network.use_mirrors}
            onChange={(checked) => setNetwork({ ...network, use_mirrors: checked })}
          >
            下载时自动尝试 GitHub 镜像加速（中国大陆网络推荐）
          </Checkbox>
          <Checkbox
            checked={network.receive_prerelease_updates}
            onChange={(checked) => setNetwork({ ...network, receive_prerelease_updates: checked })}
          >
            接收预发行版本（alpha / beta）
          </Checkbox>
        </div>

        <div className="set-row">
          <Button variant="primary" disabled={!networkDirty} onClick={() => void saveNetwork()}>
            保存更新设置
          </Button>
          {networkDirty && <span className="set-hint set-hint--dirty">有未保存的改动</span>}
        </div>
      </Panel>

      {/* ================= 外观 ================= */}
      <Panel title="外观">
        <Choice
          label="主题"
          value={app.theme.mode}
          options={[
            { value: "light", label: "浅色", hint: "日间配色" },
            { value: "dark", label: "深色", hint: "默认，夜间护眼" },
          ]}
          onChange={(value) => void app.setThemeMode(value)}
        />

        <div className="set-switches">
          <Checkbox
            checked={app.settings.custom_cursor}
            onChange={(checked) => void app.setCustomCursor(checked)}
          >
            启动器内使用自定义鼠标指针（弥音指针会立刻生效）
          </Checkbox>
        </div>

        <h5 className="set-sub">背景</h5>
        <div className="bgpick" role="group" aria-label="背景">
          {BACKGROUNDS.map((item) => (
            <button
              key={item.id}
              className={"bgpick__item" + (app.settings.background === item.id ? " bgpick__item--on" : "")}
              type="button"
              aria-pressed={app.settings.background === item.id}
              style={{ backgroundImage: "url(" + item.url + ")" }}
              title={item.label}
              onClick={() => void app.patchSettings({ background: item.id })}
            >
              <span className="bgpick__label">{item.label}</span>
            </button>
          ))}
        </div>
      </Panel>

      {/* ================= 游戏 ================= */}
      <Panel title="游戏">
        <Field label="游戏目录" hint="存放 versions / mods / saves 的 .minecraft 目录" wide>
          <input
            type="text"
            placeholder="C:\\Users\\you\\AppData\\Roaming\\.minecraft"
            value={gameDir}
            onChange={(event) => setGameDir(event.target.value)}
          />
        </Field>
        <Field label="Java 路径" hint="留空则由启动器自动探测可用 Java" wide>
          <input
            type="text"
            placeholder="C:\\Program Files\\Java\\jdk-21\\bin\\javaw.exe"
            value={javaPath}
            onChange={(event) => setJavaPath(event.target.value)}
          />
        </Field>
        <Field
          label="最大内存（MB）"
          hint={memoryValid ? "分配给游戏的最大堆内存，建议不超过物理内存的一半" : "填一个 256–65536 之间的整数"}
          invalid={!memoryValid}
          wide
        >
          <input
            type="number"
            min={256}
            max={65536}
            step={256}
            value={memory}
            onChange={(event) => setMemory(event.target.value)}
          />
        </Field>

        <div className="set-row">
          <Button variant="primary" disabled={!gameDirty || !memoryValid} onClick={() => void saveGame()}>
            保存游戏设置
          </Button>
          {gameDirty && <span className="set-hint set-hint--dirty">有未保存的改动</span>}
        </div>
      </Panel>

      {/* ================= 关于 ================= */}
      <Panel title="关于">
        <div className="about">
          <img className="about__art" src={MIYIN.portrait} alt="弥音" />
          <div className="about__text">
            <h5 className="about__name">弥音启动器</h5>
            <p className="about__line">版本号：{app.version || "…"}</p>
            <p className="about__line">
              后端：{app.desktop ? "Wails v2（Go）" : "浏览器演示模式（内置演示数据）"}
            </p>
            <p className="about__note">
              界面控件与设计令牌来自 HSCL，美术资产来自弥音与 HMCL 项目。
              本启动器与 Mojang / Microsoft 无关。
            </p>
            <div className="set-row">
              <Button variant="outline" onClick={() => openExternal(REPO_URL)}>
                打开仓库页面
              </Button>
            </div>
          </div>
        </div>
      </Panel>
    </div>
  );
}
