import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";

import { backgroundUrl, pickRandomBackgroundId } from "../api/art";
import { api, isDesktop } from "../api/bridge";
import { setCustomCursorEnabled } from "../api/customCursor";
import { nextSpeedState, type SpeedState } from "../api/downloadSpeed";
import { installErrorText } from "../api/installError";
import type { InstallState } from "../api/installProgress";
import { findInstalledInstance } from "../api/instances";
import {
  appendLaunchLine,
  isLaunching,
  launchScriptToast,
  mergeLaunchLog,
  shouldOpenCrash,
  type LaunchState,
} from "../api/launch";
import {
  BACKGROUND_CUSTOM,
  BACKGROUND_MIYIN,
  BACKGROUND_RANDOM,
  FIXED_THEME,
  defaultSettings,
  type Account,
  type DownloadTask,
  type Instance,
  type LaunchDone,
  type Settings,
  type Staged,
  type UpdateCheck,
  type UpdateProgress,
} from "../api/types";
import { useNotify, type Notify, type NotifyApi } from "./useNotify";

/** 页面标识。 */
export type ViewId = "home" | "instance" | "instances" | "download" | "accounts" | "settings";

/** 更新相关的状态与动作。 */
export interface UpdateState {
  check: UpdateCheck | null;
  staged: Staged | null;
  progress: UpdateProgress | null;
  logs: string[];
  checking: boolean;
  downloading: boolean;
}

/** 一次原版安装任务的状态（同一时间只允许一个运行）；字段见 `api/installProgress.ts`。 */
export type InstallTask = InstallState;

/** 崩溃弹窗的数据（一次崩溃快照）。 */
export interface CrashDialogData {
  instanceId: string;
  done: LaunchDone;
  /** 崩溃时的日志行（弹窗里的「游戏日志」详块用）。 */
  lines: string[];
}

/** 启动失败弹窗的数据。 */
export interface LaunchErrorData {
  instanceId: string;
  error: string;
}

/** 当前要画的背景（由设置 + 随机结果 + 自定义图片一起决定）。 */
export interface BackgroundState {
  /** 设置里选的值：`random` / 具体项 id / `miyin` / `custom`。 */
  setting: string;
  /** 实际显示的那一张：`random` 时是随机选出的池内 id。 */
  shown: string;
  /** 显示用的图片地址；`null` 表示画「弥音渐变 + 立绘」。 */
  url: string | null;
  /** 自定义背景的 data URL（选择过自定义图片后才有），设置页的「自定义」缩略图使用。 */
  custom: string | null;
}

export interface AppStateValue {
  /** 后端数据是否已就绪（首屏拉取完成）。 */
  ready: boolean;
  /** 运行在 Wails 窗口内（false = 浏览器演示模式）。 */
  desktop: boolean;
  /** 启动器版本号。 */
  version: string;

  settings: Settings;
  /** 合并式修改设置：先落界面，再存后端；失败弹 toast。 */
  patchSettings: (patch: Partial<Settings>) => Promise<void>;
  setCustomCursor: (enabled: boolean) => Promise<void>;

  /** 当前背景（`random` 的情况下是本次启动随机到的那一张）。 */
  background: BackgroundState;
  /** 「换一张」：从背景池里随机换一张，**只当次生效**，不写配置。 */
  rerollBackground: () => void;
  /** 选择一张自定义背景（调用后端文件选择框）；用户取消时不做任何修改。 */
  pickCustomBackground: () => Promise<void>;

  instances: Instance[];
  accounts: Account[];
  selectedInstance: Instance | null;
  selectedAccount: Account | null;
  selectInstance: (id: string) => Promise<void>;
  selectAccount: (id: string) => Promise<void>;
  addOfflineAccount: (name: string) => Promise<void>;
  removeAccount: (id: string) => Promise<void>;
  refresh: () => Promise<void>;

  /** 下载任务（多线程下载器），后端推 `download:update` 时逐条更新。 */
  downloads: DownloadTask[];
  /** 各任务当前速度（字节 / 秒），按 `download:update` 的增量 / 时间差估算。 */
  downloadSpeeds: Record<string, number>;
  /** 打开保存对话框选择保存路径；取消返回空串。 */
  pickDownloadFile: (defaultName: string) => Promise<string>;
  addCustomDownload: (url: string, dest: string) => Promise<void>;
  pauseDownload: (id: string) => Promise<void>;
  resumeDownload: (id: string) => Promise<void>;
  redownloadDownload: (id: string) => Promise<void>;
  cancelDownload: (id: string) => Promise<void>;
  removeDownload: (id: string) => Promise<void>;

  /** 原版安装任务；没有装过时是 `null`。 */
  install: InstallTask | null;
  /**
   * 开始安装某个版本（已有任务运行时不做任何操作）。
   *
   * `options.select` 为真时，装完自动选中新实例（启动区「开始游戏」的自动安装用）。
   */
  startInstall: (versionId: string, options?: { select?: boolean }) => Promise<void>;
  /** 取消正在进行的安装（后端会推 `install:canceled`）。 */
  cancelInstall: () => Promise<void>;
  /** 关掉已经结束（完成 / 失败 / 取消）的安装记录。 */
  acknowledgeInstall: () => void;
  /** 安装弹窗对的那个版本（`null` = 没开）；弹窗挂在窗口级，切页不丢。 */
  installDialog: string | null;
  /** 打开安装弹窗（确认 / 进度 / 失败都走它）。 */
  openInstallDialog: (versionId: string) => void;
  /** 关闭安装弹窗（安装本身不会被中断）。 */
  closeInstallDialog: () => void;

  /** 各实例的启动会话（按 instanceId 记）。 */
  launches: Record<string, LaunchState>;
  /** 打开的日志窗口（实例 id）；`null` = 没开。 */
  logDialog: string | null;
  /** 崩溃弹窗；`null` = 没开。 */
  crashDialog: CrashDialogData | null;
  /** 启动失败弹窗；`null` = 没开。 */
  launchError: LaunchErrorData | null;
  /** 启动实例（先开日志窗口，再调后端）。 */
  launchInstance: (instanceId: string) => Promise<void>;
  /** 测试模式启动（游戏参数带 `--demo`）。 */
  testGame: (instanceId: string) => Promise<void>;
  /** 结束正在运行的实例进程。 */
  stopLaunch: (instanceId: string) => Promise<void>;
  /** 关掉日志窗口（不会结束进程）。 */
  closeLogDialog: () => void;
  /** 清空该实例的日志缓冲（对齐 HMCL `LogWindow` 的「清除」）。 */
  clearLaunchLog: (instanceId: string) => void;
  /** 关掉启动失败弹窗。 */
  dismissLaunchError: () => void;
  /** 关掉崩溃弹窗。 */
  dismissCrash: () => void;
  /** 生成启动脚本：成功弹路径提示，取消不提示。 */
  generateLaunchScript: (instanceId: string) => Promise<void>;

  update: UpdateState;
  checkUpdate: (silent?: boolean) => Promise<void>;
  downloadUpdate: (version?: string) => Promise<void>;
  applyUpdate: () => Promise<void>;
  /** 更新提示弹窗是否显示（启动时自动弹一次 / 下载完成后弹一次）。 */
  updatePrompt: boolean;
  /** 打开更新提示弹窗。 */
  openUpdatePrompt: () => void;
  /** 关闭更新提示弹窗（「稍后」/ 点遮罩）。 */
  closeUpdatePrompt: () => void;

  notify: Notify;
  toasts: NotifyApi["toasts"];
  dismissToast: NotifyApi["dismiss"];
  pauseToasts: NotifyApi["pause"];
  resumeToasts: NotifyApi["resume"];
}

const AppStateContext = createContext<AppStateValue | null>(null);

/** 把异常转成能放进 toast 的一句话。 */
export function errorText(error: unknown): string {
  if (error instanceof Error) return error.message || String(error);
  return String(error);
}

/** 更新日志保留的最大行数，避免长时间运行时内存增长。 */
const LOG_LIMIT = 300;

/** 上一次的安装记录属于同一个版本时沿用（累计字节、各阶段计数用）；否则当新任务。 */
function sameInstall(prev: InstallTask | null, version: string): InstallTask | null {
  return prev && prev.version === version ? prev : null;
}

/**
 * 启动器的全局状态：设置 / 实例 / 账号 / 更新 / 提示。
 *
 * 不引状态库，一层 Context 就够：外壳与视图都从 `useAppState()` 取，
 * 换后端的成本只落在 `api/bridge.ts` 里。
 */
export function AppStateProvider({ children }: { children: ReactNode }) {
  const notifyApi = useNotify();
  const { notify } = notifyApi;

  const [ready, setReady] = useState(false);
  const [version, setVersion] = useState("");
  const [settings, setSettingsState] = useState<Settings>(defaultSettings);
  const [instances, setInstances] = useState<Instance[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);

  /**
   * `background === "random"` 时本次启动随机到的那一张。
   *
   * 用 `useState` 的惰性初值而不是 `useMemo`：随机只发生一次，
   * 之后无论如何重渲染（切页、改设置、来提示）都不会再换 —— 除非用户按「换一张」。
   */
  const [randomBackground, setRandomBackground] = useState<string>(() => pickRandomBackgroundId());
  /** 自定义背景的 data URL（后端 `LoadCustomBackground` / `PickCustomBackground` 给的）。 */
  const [customImage, setCustomImage] = useState<string | null>(null);

  const [check, setCheck] = useState<UpdateCheck | null>(null);
  const [staged, setStaged] = useState<Staged | null>(null);
  const [progress, setProgress] = useState<UpdateProgress | null>(null);
  const [logs, setLogs] = useState<string[]>([]);
  const [checking, setChecking] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const [updatePrompt, setUpdatePrompt] = useState(false);
  /** 本次运行是否已经自动弹过更新提示：弹过就不再自动弹第二次。 */
  const promptedRef = useRef(false);

  /** 多线程下载器的任务表（`download:update` 推过来时替换同 id / 追加新 id）。 */
  const [downloads, setDownloads] = useState<DownloadTask[]>([]);
  /** 各任务当前速度（字节 / 秒）；不在下载中的任务不在这里。 */
  const [downloadSpeeds, setDownloadSpeeds] = useState<Record<string, number>>({});
  /** 速度估算的采样点（按任务 id 记，不参与渲染）。 */
  const speedRef = useRef<Map<string, SpeedState>>(new Map());
  /** 原版安装任务；同一时间只允许一个运行。 */
  const [install, setInstall] = useState<InstallTask | null>(null);
  const installRef = useRef<InstallTask | null>(null);
  const applyInstall = useCallback((next: InstallTask | null) => {
    installRef.current = next;
    setInstall(next);
  }, []);
  /** 安装弹窗对着的那个版本；`null` 表示弹窗关着。 */
  const [installDialog, setInstallDialog] = useState<string | null>(null);
  /** 这次安装完成后要自动选中的版本（启动区「开始游戏」发起的安装）。 */
  const autoSelectRef = useRef("");

  /** 各实例的启动会话（按 instanceId 记）；ref 是为了事件回调里读到最新值。 */
  const [launches, setLaunchesState] = useState<Record<string, LaunchState>>({});
  const launchesRef = useRef<Record<string, LaunchState>>({});
  const setLaunch = useCallback((instanceId: string, next: LaunchState | null) => {
    const updated = { ...launchesRef.current };
    if (next) updated[instanceId] = next;
    else delete updated[instanceId];
    launchesRef.current = updated;
    setLaunchesState(updated);
  }, []);
  /** 打开的日志窗口（实例 id）。 */
  const [logDialog, setLogDialog] = useState<string | null>(null);
  const [crashDialog, setCrashDialog] = useState<CrashDialogData | null>(null);
  const [launchError, setLaunchError] = useState<LaunchErrorData | null>(null);

  /** 设置的最新值：连续两次 patch 之间不能依赖过期的闭包值。 */
  const settingsRef = useRef(settings);
  const applySettings = useCallback((next: Settings) => {
    settingsRef.current = next;
    setSettingsState(next);
  }, []);

  /** 合并式保存（网络设置那一块是嵌套对象，单独合并）。 */
  const saveSettings = useCallback(
    async (next: Settings) => {
      applySettings(next);
      try {
        await api.saveSettings(next);
      } catch (error) {
        notify("error", "保存设置失败：" + errorText(error));
      }
    },
    [applySettings, notify],
  );

  const patchSettings = useCallback(
    async (patch: Partial<Settings>) => {
      const current = settingsRef.current;
      const next: Settings = {
        ...current,
        ...patch,
        // 界面固定夜间：不管谁改设置，写回去的永远是 dark
        theme: FIXED_THEME,
        network: { ...current.network, ...(patch.network ?? {}) },
        download: { ...current.download, ...(patch.download ?? {}) },
      };
      await saveSettings(next);
    },
    [saveSettings],
  );

  /** 「换一张」：池里随机换一张，只改本次显示、不写配置。 */
  const rerollBackground = useCallback(() => {
    setRandomBackground((current) => pickRandomBackgroundId(current));
  }, []);

  /** 选择自定义背景：后端弹框、复制图片并落盘，返回 data URL 供显示。 */
  const pickCustomBackground = useCallback(async () => {
    try {
      const url = await api.pickCustomBackground();
      // 空串表示用户在文件选择框里取消，不做任何修改
      if (!url) return;
      setCustomImage(url);
      // 后端已经把 background / custom_background 写进配置，读回来对齐（同时保留路径）
      applySettings(await api.getSettings());
      notify("success", "已设置自定义背景");
    } catch (error) {
      notify("error", "选择自定义背景失败：" + errorText(error));
    }
  }, [applySettings, notify]);

  const setCustomCursor = useCallback(
    async (enabled: boolean) => {
      // 立即生效：界面上的指针不用等后端落盘
      setCustomCursorEnabled(enabled);
      await patchSettings({ custom_cursor: enabled });
    },
    [patchSettings],
  );

  const refresh = useCallback(async () => {
    try {
      const [nextInstances, nextAccounts] = await Promise.all([api.listInstances(), api.listAccounts()]);
      setInstances(nextInstances ?? []);
      setAccounts(nextAccounts ?? []);
    } catch (error) {
      notify("error", "读取实例 / 账号失败：" + errorText(error));
    }
  }, [notify]);

  /** 装完之后选中刚装好的那个实例（刷新一次实例列表后选取）；返回它的 id。 */
  const selectInstalled = useCallback(
    async (versionId: string): Promise<string> => {
      try {
        const list = await api.listInstances();
        setInstances(list ?? []);
        const target = findInstalledInstance(list ?? [], versionId);
        if (!target) return "";
        await patchSettings({ selected_instance: target.id });
        return target.id;
      } catch (error) {
        notify("error", "读取实例列表失败：" + errorText(error));
        return "";
      }
    },
    [notify, patchSettings],
  );

  /**
   * 启动一个实例（`test` 为真走测试模式）。
   *
   * 先落「准备启动」并立刻打开日志窗口（窗口先显示「正在启动…」，随后由
   * `launch:progress` 填准备进度行），再调后端；同步 reject（实例不存在 / 已在运行 /
   * 未选账号）时弹「启动失败」，Java 缺失与文件补全失败由 `launch:error` 走同一条路径。
   * 后端立刻返回之后补拉一次 `GetLaunchLog`，把挂载前就吐出来的行合并进来。
   */
  const runLaunch = useCallback(
    async (instanceId: string, test: boolean) => {
      if (isLaunching(launchesRef.current[instanceId])) return;
      setLaunch(instanceId, { instanceId, lines: [], status: "starting", exitCode: null });
      setLogDialog(instanceId);
      try {
        if (test) await api.testGame(instanceId);
        else await api.launchInstance(instanceId);
      } catch (error) {
        const message = errorText(error);
        setLaunch(instanceId, {
          instanceId,
          lines: [],
          status: "failed",
          exitCode: null,
          error: message,
        });
        // 未成功启动时没有日志：关闭日志窗口并弹出启动失败
        setLogDialog((current) => (current === instanceId ? null : current));
        setLaunchError({ instanceId, error: message });
        return;
      }
      // 补齐早期日志：后端缓冲是整段会话的权威副本
      try {
        const remote = await api.getLaunchLog(instanceId);
        const prev = launchesRef.current[instanceId];
        if (!prev || remote.length === 0) return;
        const merged = mergeLaunchLog(prev.lines, remote);
        if (merged.length === prev.lines.length) return;
        setLaunch(instanceId, { ...prev, lines: merged });
      } catch {
        // 补日志失败不影响事件流
      }
    },
    [setLaunch],
  );

  const launchInstance = useCallback(
    (instanceId: string) => runLaunch(instanceId, false),
    [runLaunch],
  );

  const testGame = useCallback((instanceId: string) => runLaunch(instanceId, true), [runLaunch]);

  const stopLaunch = useCallback(
    async (instanceId: string) => {
      try {
        await api.stopLaunch(instanceId);
      } catch (error) {
        notify("error", "结束游戏进程失败：" + errorText(error));
      }
    },
    [notify],
  );

  const generateLaunchScript = useCallback(
    async (instanceId: string) => {
      try {
        const path = await api.generateLaunchScript(instanceId);
        // 空串表示用户在保存对话框里取消，不提示
        if (!path) return;
        notify("success", launchScriptToast(path));
      } catch (error) {
        notify("error", "生成启动脚本失败：" + errorText(error));
      }
    },
    [notify],
  );

  const closeLogDialog = useCallback(() => setLogDialog(null), []);
  const dismissLaunchError = useCallback(() => setLaunchError(null), []);
  const dismissCrash = useCallback(() => setCrashDialog(null), []);

  /** 清空日志缓冲：只影响已收到的行，后续 `launch:log` 照常追加。 */
  const clearLaunchLog = useCallback(
    (instanceId: string) => {
      const prev = launchesRef.current[instanceId];
      if (!prev || prev.lines.length === 0) return;
      setLaunch(instanceId, { ...prev, lines: [] });
    },
    [setLaunch],
  );

  // 启动事件：补全进度 / 日志 / 结束 / 错误都由后端推送，日志窗口关闭后仍持续监听
  useEffect(() => {
    const offProgress = api.onLaunchProgress((event) => {
      const id = event.instance_id;
      if (!id) return;
      const prev = launchesRef.current[id];
      const base: LaunchState = prev ?? {
        instanceId: id,
        lines: [],
        status: "starting",
        exitCode: null,
      };
      // 补全阶段的进度事件不改变状态：第一条日志到达才算进入运行状态
      setLaunch(id, { ...base, progress: event });
    });
    const offLog = api.onLaunchLog((event) => {
      if (!event.instance_id) return;
      const prev = launchesRef.current[event.instance_id];
      const base: LaunchState = prev ?? {
        instanceId: event.instance_id,
        lines: [],
        status: "starting",
        exitCode: null,
      };
      setLaunch(event.instance_id, {
        ...base,
        lines: appendLaunchLine(base.lines, event.line),
        // 收到第一条日志即视为进入运行状态
        status: base.status === "starting" ? "running" : base.status,
      });
    });
    const offDone = api.onLaunchDone((event) => {
      const id = event.instance_id;
      const prev = launchesRef.current[id];
      const lines = prev?.lines ?? [];
      const crashed = shouldOpenCrash(event);
      setLaunch(id, {
        instanceId: id,
        lines,
        status: crashed ? "crashed" : "exited",
        exitCode: event.exit_code,
        done: event,
      });
      if (!crashed) return;
      // 崩溃：关掉日志窗口，弹崩溃窗口（对齐 HMCL GameCrashWindow）
      setLogDialog((current) => (current === id ? null : current));
      setCrashDialog({ instanceId: id, done: event, lines });
    });
    const offError = api.onLaunchError((event) => {
      const id = event.instance_id;
      if (!id) return;
      const prev = launchesRef.current[id];
      setLaunch(id, {
        instanceId: id,
        lines: prev?.lines ?? [],
        status: "failed",
        exitCode: null,
        error: event.error,
      });
      setLogDialog((current) => (current === id ? null : current));
      setLaunchError({ instanceId: id, error: event.error });
    });
    return () => {
      offProgress();
      offLog();
      offDone();
      offError();
    };
  }, [setLaunch]);

  /**
   * 把当前安装记录落到「已取消」。
   *
   * 取消动作与 `install:canceled` 事件都会走到这里，因此按状态判重：只处理仍处于运行状态的那一条。
   */
  const markInstallCanceled = useCallback(
    (version: string) => {
      const prev = installRef.current;
      if (!prev || prev.status !== "running") return;
      if (version && prev.version !== version) return;
      autoSelectRef.current = "";
      applyInstall({ ...prev, speed: 0, status: "canceled" });
      notify("info", "已取消安装");
    },
    [applyInstall, notify],
  );

  /** 下载任务的写入：同 id 替换，新 id 追加（后端推 `download:update` 与本地新建共用）。 */
  const upsertDownload = useCallback((task: DownloadTask) => {
    // 速度：按两次 `download:update` 的增量 / 时间差估算（暂停 / 完成即清零）
    const speed = nextSpeedState(speedRef.current.get(task.id), task, Date.now());
    speedRef.current.set(task.id, speed);
    setDownloadSpeeds((current) =>
      (current[task.id] ?? 0) === speed.speed ? current : { ...current, [task.id]: speed.speed },
    );
    setDownloads((current) => {
      const index = current.findIndex((item) => item.id === task.id);
      if (index < 0) return [...current, task];
      const next = [...current];
      next[index] = task;
      return next;
    });
  }, []);

  // 下载任务：挂载时拉一次全量，之后只听 `download:update`
  useEffect(() => {
    let alive = true;
    void (async () => {
      try {
        const list = await api.listDownloads();
        if (alive) setDownloads(list ?? []);
      } catch (error) {
        if (alive) notify("warning", "读取下载任务失败：" + errorText(error));
      }
    })();
    const off = api.onDownloadUpdate((task) => upsertDownload(task));
    return () => {
      alive = false;
      off();
    };
  }, [notify, upsertDownload]);

  /** 下载任务操作的统一兜底：失败弹一句「XX失败：原因」。 */
  const taskAction = useCallback(
    async (label: string, run: () => Promise<void>) => {
      try {
        await run();
      } catch (error) {
        notify("error", label + "：" + errorText(error));
      }
    },
    [notify],
  );

  const pickDownloadFile = useCallback((defaultName: string) => api.pickDownloadFile(defaultName), []);

  const addCustomDownload = useCallback(
    async (url: string, dest: string) => {
      try {
        upsertDownload(await api.addCustomDownload(url, dest));
      } catch (error) {
        notify("error", "添加下载失败：" + errorText(error));
      }
    },
    [notify, upsertDownload],
  );

  const pauseDownload = useCallback(
    (id: string) => taskAction("暂停下载失败", () => api.pauseDownload(id)),
    [taskAction],
  );

  const resumeDownload = useCallback(
    (id: string) => taskAction("继续下载失败", () => api.resumeDownload(id)),
    [taskAction],
  );

  const redownloadDownload = useCallback(
    (id: string) => taskAction("重新下载失败", () => api.redownloadDownload(id)),
    [taskAction],
  );

  const cancelDownload = useCallback(
    (id: string) => taskAction("取消下载失败", () => api.cancelDownload(id)),
    [taskAction],
  );

  const removeDownload = useCallback(
    async (id: string) => {
      try {
        await api.removeDownload(id);
        // 后端不提供「已移除」事件，本地从列表中移除
        setDownloads((current) => current.filter((item) => item.id !== id));
        speedRef.current.delete(id);
        setDownloadSpeeds((current) => {
          if (!(id in current)) return current;
          const next = { ...current };
          delete next[id];
          return next;
        });
      } catch (error) {
        notify("error", "移除下载任务失败：" + errorText(error));
      }
    },
    [notify],
  );

  // 安装事件：进度 / 完成 / 失败 / 取消都由后端推送，弹窗关闭后仍持续监听
  useEffect(() => {
    const offProgress = api.onInstallProgress((progress) => {
      const prev = installRef.current;
      // 同一次任务才累加各阶段的计数；换版本就从空表开始
      const base = prev && prev.version === progress.version && prev.status === "running" ? prev : null;
      const stageProgress = { ...(base?.stageProgress ?? {}) };
      if (progress.stage) stageProgress[progress.stage] = { done: progress.done, total: progress.total };
      applyInstall({
        version: progress.version,
        stage: progress.stage,
        message: progress.message,
        done: progress.done,
        total: progress.total,
        bytesDone: progress.bytes_done,
        bytesTotal: progress.bytes_total,
        speed: progress.speed,
        stageProgress,
        status: "running",
      });
    });
    const offDone = api.onInstallDone((event) => {
      const base = sameInstall(installRef.current, event.version);
      applyInstall({
        version: event.version,
        stage: "done",
        message: "安装完成",
        done: 0,
        total: 0,
        bytesDone: base?.bytesDone ?? 0,
        bytesTotal: base?.bytesTotal ?? 0,
        speed: 0,
        stageProgress: base?.stageProgress ?? {},
        status: "completed",
      });
      // 从启动区「开始游戏」发起的安装：装完自动选中新实例并启动（对齐 HMCL launchNoGame）
      const autoSelect = autoSelectRef.current === event.version;
      autoSelectRef.current = "";
      notify("success", autoSelect ? "已安装 " + event.version : "安装成功");
      // 安装完成后刷新实例与账号列表
      void refresh();
      if (autoSelect) {
        void (async () => {
          const id = await selectInstalled(event.version);
          if (id) await runLaunch(id, false);
        })();
      }
    });
    const offError = api.onInstallError((event) => {
      const base = sameInstall(installRef.current, event.version);
      // 记住卡在哪个阶段：阶段列表要把那一行标成失败（后面几行仍是等待）
      applyInstall({
        version: event.version,
        stage: base?.stage ?? "",
        message: base?.message ?? "",
        done: base?.done ?? 0,
        total: base?.total ?? 0,
        bytesDone: base?.bytesDone ?? 0,
        bytesTotal: base?.bytesTotal ?? 0,
        speed: 0,
        stageProgress: base?.stageProgress ?? {},
        status: "failed",
        error: event.error,
      });
      autoSelectRef.current = "";
      notify("error", installErrorText(event.error));
    });
    const offCanceled = api.onInstallCanceled((event) => markInstallCanceled(event.version));
    return () => {
      offProgress();
      offDone();
      offError();
      offCanceled();
    };
  }, [applyInstall, markInstallCanceled, notify, refresh, runLaunch, selectInstalled]);

  const startInstall = useCallback(
    async (versionId: string, options?: { select?: boolean }) => {
      // 同一时间只允许一个安装任务运行
      if (installRef.current?.status === "running") return;
      autoSelectRef.current = options?.select ? versionId : "";
      applyInstall({
        version: versionId,
        stage: "",
        message: "",
        done: 0,
        total: 0,
        bytesDone: 0,
        bytesTotal: 0,
        speed: 0,
        stageProgress: {},
        status: "running",
      });
      try {
        await api.installVersion(versionId);
      } catch (error) {
        const message = errorText(error);
        autoSelectRef.current = "";
        applyInstall({
          version: versionId,
          stage: "",
          message: "",
          done: 0,
          total: 0,
          bytesDone: 0,
          bytesTotal: 0,
          speed: 0,
          stageProgress: {},
          status: "failed",
          error: message,
        });
        notify("error", installErrorText(message));
      }
    },
    [applyInstall, notify],
  );

  const cancelInstall = useCallback(async () => {
    try {
      await api.cancelInstall();
    } catch (error) {
      notify("error", "取消安装失败：" + errorText(error));
      return;
    }
    // 后端推 `install:canceled` 之前先落到「已取消」（同一份记录，不重复提示）
    markInstallCanceled(installRef.current?.version ?? "");
  }, [markInstallCanceled, notify]);

  const acknowledgeInstall = useCallback(() => applyInstall(null), [applyInstall]);

  const openInstallDialog = useCallback(
    (versionId: string) => {
      const current = installRef.current;
      // 清除上一次已结束的记录，避免打开时显示旧状态
      if (current && current.status !== "running") applyInstall(null);
      setInstallDialog(versionId);
    },
    [applyInstall],
  );

  const closeInstallDialog = useCallback(() => setInstallDialog(null), []);

  // 首屏：并行读取版本、设置、实例与账号；指针开关由设置决定，最后应用
  useEffect(() => {
    let alive = true;
    void (async () => {
      try {
        const [loadedVersion, loadedSettings] = await Promise.all([api.getVersion(), api.getSettings()]);
        if (!alive) return;
        setVersion(loadedVersion ?? "");
        applySettings(loadedSettings);
        // 后端存的偏好优先于本机缓存：重装 / 换配置后界面要跟着走
        setCustomCursorEnabled(loadedSettings.custom_cursor);
      } catch (error) {
        if (alive) notify("error", "读取启动器设置失败：" + errorText(error));
      }
      if (!alive) return;
      await refresh();
      if (alive) setReady(true);
    })();
    return () => {
      alive = false;
    };
    // 仅在挂载时执行一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // 设置里选的是「自定义背景」时，把后端存的那张图读出来（只读一次）
  useEffect(() => {
    if (!ready || settings.background !== BACKGROUND_CUSTOM || customImage) return;
    let alive = true;
    void (async () => {
      try {
        const url = await api.loadCustomBackground();
        if (alive) setCustomImage(url || null);
      } catch (error) {
        if (alive) notify("warning", "读取自定义背景失败：" + errorText(error));
      }
    })();
    return () => {
      alive = false;
    };
  }, [ready, settings.background, customImage, notify]);

  // 更新事件：日志与下载进度都由后端推过来
  useEffect(() => {
    const offLog = api.onUpdateLog((message) => {
      setLogs((current) => [...current, message].slice(-LOG_LIMIT));
    });
    const offProgress = api.onUpdateProgress((next) => setProgress(next));
    return () => {
      offLog();
      offProgress();
    };
  }, []);

  const checkUpdate = useCallback(
    async (silent = false) => {
      setChecking(true);
      try {
        const result = await api.checkUpdate();
        setCheck(result);
        if (result.error) {
          if (!silent) notify("warning", result.error);
          return;
        }
        if (silent) {
          // 启动时那次静默检查：有更新就自动弹一次提示，本次运行内只弹这一次
          if (result.available && result.latest && !promptedRef.current) {
            promptedRef.current = true;
            setUpdatePrompt(true);
          }
          return;
        }
        if (result.available && result.latest) notify("success", "发现新版本 " + result.latest.version);
        else notify("info", "已是最新版本");
      } catch (error) {
        const message = errorText(error);
        setCheck({
          current: version,
          latest: null,
          available: false,
          error: message,
        });
        if (!silent) notify("error", "检查更新失败：" + message);
      } finally {
        setChecking(false);
      }
    },
    [notify, version],
  );

  const downloadUpdate = useCallback(
    async (targetVersion?: string) => {
      const release = check?.latest ?? null;
      const target = targetVersion ?? release?.version;
      if (!target) {
        notify("warning", "没有可下载的版本");
        return;
      }
      setDownloading(true);
      setProgress({ done: 0, total: 0 });
      try {
        const result = await api.downloadUpdate(target);
        setStaged(result);
        // 下载完成：弹 Sheet 提示「重启安装」（用户中途点了「稍后」也再弹一次）
        setUpdatePrompt(true);
        notify("success", "更新 " + result.version + " 下载完成");
      } catch (error) {
        notify("error", "下载更新失败：" + errorText(error));
      } finally {
        setDownloading(false);
      }
    },
    [check, notify],
  );

  const applyUpdate = useCallback(async () => {
    try {
      await api.applyUpdate();
      notify("info", "正在重启安装");
    } catch (error) {
      notify("error", "安装更新失败：" + errorText(error));
    }
  }, [notify]);

  const openUpdatePrompt = useCallback(() => setUpdatePrompt(true), []);
  const closeUpdatePrompt = useCallback(() => setUpdatePrompt(false), []);

  // 启动时静默检查一次更新；发现新版本时自动弹一次提示（由 `promptedRef` 保证本次运行只弹一次）
  useEffect(() => {
    if (!ready) return;
    void checkUpdate(true);
    // 只在就绪那一刻查一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready]);

  const selectInstance = useCallback(
    async (id: string) => {
      await patchSettings({ selected_instance: id });
    },
    [patchSettings],
  );

  const selectAccount = useCallback(
    async (id: string) => {
      try {
        await api.selectAccount(id);
        setAccounts(await api.listAccounts());
        await patchSettings({ selected_account: id });
      } catch (error) {
        notify("error", "切换账号失败：" + errorText(error));
      }
    },
    [notify, patchSettings],
  );

  const addOfflineAccount = useCallback(
    async (name: string) => {
      try {
        const account = await api.addOfflineAccount(name);
        setAccounts(await api.listAccounts());
        notify("success", "已创建离线账号 " + account.name);
        if (!settingsRef.current.selected_account) await selectAccount(account.id);
      } catch (error) {
        notify("error", "创建账号失败：" + errorText(error));
      }
    },
    [notify, selectAccount],
  );

  const removeAccount = useCallback(
    async (id: string) => {
      try {
        await api.removeAccount(id);
        setAccounts(await api.listAccounts());
        if (settingsRef.current.selected_account === id) {
          await patchSettings({ selected_account: "" });
        }
        notify("info", "账号已删除");
      } catch (error) {
        notify("error", "删除账号失败：" + errorText(error));
      }
    },
    [notify, patchSettings],
  );

  const selectedInstance = useMemo(
    () => instances.find((item) => item.id === settings.selected_instance) ?? null,
    [instances, settings.selected_instance],
  );

  const selectedAccount = useMemo(
    () => accounts.find((item) => item.id === settings.selected_account) ?? null,
    [accounts, settings.selected_account],
  );

  /**
   * 真正要画的背景。
   *
   * - `random`：用本次启动随机到的 `randomBackground`（不随重渲染变）；
   * - `custom`：用后端的自定义图片 data URL，读不到就退回弥音渐变；
   * - `miyin`：`url` 为 `null`，交给外壳画 CSS 渐变 + 立绘；
   * - 其余（池内具体项）：取对应图片地址，无法识别的取值退回随机结果。
   */
  const background = useMemo<BackgroundState>(() => {
    const setting = settings.background;
    if (setting === BACKGROUND_RANDOM) {
      return {
        setting,
        shown: randomBackground,
        url: backgroundUrl(randomBackground),
        custom: customImage,
      };
    }
    if (setting === BACKGROUND_CUSTOM) {
      return { setting, shown: BACKGROUND_CUSTOM, url: customImage, custom: customImage };
    }
    if (setting === BACKGROUND_MIYIN) {
      return { setting, shown: BACKGROUND_MIYIN, url: null, custom: customImage };
    }
    const url = backgroundUrl(setting);
    if (url) return { setting, shown: setting, url, custom: customImage };
    return {
      setting,
      shown: randomBackground,
      url: backgroundUrl(randomBackground),
      custom: customImage,
    };
  }, [settings.background, randomBackground, customImage]);

  const value = useMemo<AppStateValue>(
    () => ({
      ready,
      desktop: isDesktop,
      version,
      settings,
      patchSettings,
      setCustomCursor,
      background,
      rerollBackground,
      pickCustomBackground,
      instances,
      accounts,
      selectedInstance,
      selectedAccount,
      selectInstance,
      selectAccount,
      addOfflineAccount,
      removeAccount,
      refresh,
      downloads,
      downloadSpeeds,
      pickDownloadFile,
      addCustomDownload,
      pauseDownload,
      resumeDownload,
      redownloadDownload,
      cancelDownload,
      removeDownload,
      install,
      startInstall,
      cancelInstall,
      acknowledgeInstall,
      installDialog,
      openInstallDialog,
      closeInstallDialog,
      launches,
      logDialog,
      crashDialog,
      launchError,
      launchInstance,
      testGame,
      stopLaunch,
      closeLogDialog,
      clearLaunchLog,
      dismissLaunchError,
      dismissCrash,
      generateLaunchScript,
      update: { check, staged, progress, logs, checking, downloading },
      checkUpdate,
      downloadUpdate,
      applyUpdate,
      updatePrompt,
      openUpdatePrompt,
      closeUpdatePrompt,
      notify,
      toasts: notifyApi.toasts,
      dismissToast: notifyApi.dismiss,
      pauseToasts: notifyApi.pause,
      resumeToasts: notifyApi.resume,
    }),
    [
      ready,
      version,
      settings,
      patchSettings,
      setCustomCursor,
      background,
      rerollBackground,
      pickCustomBackground,
      instances,
      accounts,
      selectedInstance,
      selectedAccount,
      selectInstance,
      selectAccount,
      addOfflineAccount,
      removeAccount,
      refresh,
      downloads,
      downloadSpeeds,
      pickDownloadFile,
      addCustomDownload,
      pauseDownload,
      resumeDownload,
      redownloadDownload,
      cancelDownload,
      removeDownload,
      install,
      startInstall,
      cancelInstall,
      acknowledgeInstall,
      installDialog,
      openInstallDialog,
      closeInstallDialog,
      launches,
      logDialog,
      crashDialog,
      launchError,
      launchInstance,
      testGame,
      stopLaunch,
      closeLogDialog,
      clearLaunchLog,
      dismissLaunchError,
      dismissCrash,
      generateLaunchScript,
      check,
      staged,
      progress,
      logs,
      checking,
      downloading,
      checkUpdate,
      downloadUpdate,
      applyUpdate,
      updatePrompt,
      openUpdatePrompt,
      closeUpdatePrompt,
      notify,
      notifyApi.toasts,
      notifyApi.dismiss,
      notifyApi.pause,
      notifyApi.resume,
    ],
  );

  return <AppStateContext.Provider value={value}>{children}</AppStateContext.Provider>;
}

/** 取全局状态；不在 `AppStateProvider` 里调用会抛错。 */
export function useAppState(): AppStateValue {
  const value = useContext(AppStateContext);
  if (!value) throw new Error("useAppState 必须在 AppStateProvider 内部使用");
  return value;
}
