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
import type { InstallOrigin, InstallState } from "../api/installProgress";
import { defaultInstallName } from "../api/installers";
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
  type AuthlibLoginResult,
  type AuthServer,
  type ContentSearchRequest,
  type ContentSearchResult,
  type ContentVersion,
  type ContentVersionRequest,
  type DownloadTask,
  type GameVersionKind,
  type InstallContentRequest,
  type InstallGameRequest,
  type Instance,
  type InstanceServer,
  type JavaImageType,
  type JavaRuntime,
  type LaunchDone,
  type MicrosoftLogin,
  type MicrosoftLoginFlow,
  type ModpackPreview,
  type Settings,
  type Staged,
  type UpdateCheck,
  type UpdateProgress,
} from "../api/types";
import { setLanguage, t, type MessageKey } from "../i18n";
import { applyDialogOpacity } from "./appearance";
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

/** 一次 Java 下载的状态（同一主版本同时只允许一个）。 */
export interface JavaInstallState {
  major: number;
  imageType: JavaImageType;
  /** `query` / `download` / `extract` / `verify`。 */
  phase: string;
  message: string;
  done: number;
  total: number;
  status: "running" | "failed";
  error?: string;
}

/** 安装弹窗对着哪个游戏版本（`kind` 用于在向导里显示版本类型）。 */
export interface InstallDialogState {
  versionId: string;
  kind?: GameVersionKind;
  /** 弹窗标题里显示的版本；缺省时用 `versionId`（整合包导入用实例名称）。 */
  label?: string;
  /** 进度弹窗的标题；缺省时是「正在安装 <label>」。 */
  title?: string;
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
  /** 刷新账号的访问令牌并保存（离线账号报错）。 */
  refreshAccount: (id: string) => Promise<void>;
  /** 切换「使用镜像」并同步给远程内容客户端。 */
  setMirrors: (enabled: boolean) => Promise<void>

  /** 开始微软登录（`browser` 或 `device` 流程）；会话启动失败会抛出。 */
  startMicrosoftLogin: (flow: MicrosoftLoginFlow) => Promise<MicrosoftLogin>;
  /** 取消正在等待的微软登录会话。 */
  cancelMicrosoftLogin: () => Promise<void>;
  /** 用系统浏览器打开外部链接。 */
  openUrl: (url: string) => Promise<void>;
  /** 已保存的外置登录认证服务器。 */
  listAuthServers: () => Promise<AuthServer[]>;
  addAuthServer: (url: string) => Promise<AuthServer>;
  removeAuthServer: (url: string) => Promise<void>;
  /** 外置登录：成功时刷新并选中新账号；失败抛出（弹窗内展示错误）。 */
  addAuthlibAccount: (serverUrl: string, username: string, password: string) => Promise<Account>;
  /**
   * 外置登录第一步：已直接拿到账号时刷新并选中；返回 `ticket` 与候选角色时原样透传，
   * 由弹窗让用户选角色后再调 {@link completeAuthlibLogin}。
   */
  beginAuthlibLogin: (
    serverUrl: string,
    username: string,
    password: string,
  ) => Promise<AuthlibLoginResult>;
  /** 外置登录第二步：用 `ticket` 与选中的角色完成登录，成功后刷新并选中账号。 */
  completeAuthlibLogin: (ticket: string, profileId: string) => Promise<Account>;

  /** 打开文件选择框选择整合包文件；取消返回空串。 */
  pickModpackFile: () => Promise<string>;
  /** 读取整合包信息。 */
  previewModpack: (path: string) => Promise<ModpackPreview>;
  /**
   * 导入整合包：走全局安装弹窗与 `install:*` 事件，装完自动选中新实例。
   *
   * `gameVersion` 用于把安装弹窗与安装任务对上（事件里的 `version` 是实例 id）。
   */
  importModpack: (path: string, instanceName: string, gameVersion: string) => Promise<void>;
  /** 导出整合包：成功弹路径提示，取消不提示。 */
  exportModpack: (instanceId: string) => Promise<void>;

  /** 搜索远程内容；错误由调用方展示。 */
  searchContent: (request: ContentSearchRequest) => Promise<ContentSearchResult>;
  /** 读取远程项目的版本列表；错误由调用方展示。 */
  listContentVersions: (request: ContentVersionRequest) => Promise<ContentVersion[]>;
  /** 把远程版本安装到指定实例；成功后弹提示，失败抛出。 */
  installContent: (request: InstallContentRequest, title: string) => Promise<void>;

  refresh: () => Promise<void>;
  /** 重命名实例：成功后选中项跟着切到新的实例 id；失败返回 `false`。 */
  renameInstance: (id: string, newName: string) => Promise<boolean>;
  /** 复制实例目录，生成一个新实例；失败返回 `false`。 */
  duplicateInstance: (id: string, newName: string) => Promise<boolean>;
  /** 删除实例；删掉的是当前选中实例时清空选中。失败返回 `false`。 */
  deleteInstance: (id: string) => Promise<boolean>;
  /** 在系统文件管理器里打开实例目录（可指定子目录）。 */
  openInstanceFolder: (id: string, sub?: string) => Promise<void>;
  /** 在系统文件管理器里打开游戏目录。 */
  openGameDir: () => Promise<void>;
  /** 移除实例上已安装的加载器。 */
  removeLoader: (instanceId: string) => Promise<void>;

  /** 复制存档，返回新存档名；失败返回空串（已提示错误）。 */
  copyWorld: (instanceId: string, world: string, newName: string) => Promise<string>;
  /** 重命名存档，返回新存档名；失败返回空串。 */
  renameWorld: (instanceId: string, world: string, newName: string) => Promise<string>;
  /** 导出存档成 zip，返回保存路径；取消或失败返回空串。 */
  exportWorld: (instanceId: string, world: string) => Promise<string>;
  /** 导入存档，返回新存档名；取消或失败返回空串。 */
  importWorld: (instanceId: string) => Promise<string>;
  /** 保存实例的服务器列表（提交完整列表）；失败返回 `false`。 */
  saveInstanceServers: (instanceId: string, servers: InstanceServer[]) => Promise<boolean>;
  /** 选择实例图标文件；取消或失败返回空串。 */
  pickInstanceIcon: () => Promise<string>;
  /** 设置实例图标；成功后刷新实例列表。 */
  setInstanceIcon: (instanceId: string, imagePath: string) => Promise<boolean>;
  /** 清除实例图标，恢复默认；成功后刷新实例列表。 */
  clearInstanceIcon: (instanceId: string) => Promise<boolean>;

  /** 按导入记录更新实例的整合包（走全局安装弹窗与 `install:*` 事件）。 */
  updateModpack: (instanceId: string) => Promise<void>;

  /** 可用的 Java 运行时列表。 */
  javaRuntimes: JavaRuntime[];
  /** 运行时列表是否正在读取。 */
  javaLoading: boolean;
  /** 正在进行的 Java 下载；`null` 表示没有。 */
  javaInstall: JavaInstallState | null;
  /** 重新读取 Java 运行时列表。 */
  refreshJavaRuntimes: () => Promise<void>;
  /** 后台下载指定主版本的 Java。 */
  installJava: (major: number, imageType: JavaImageType) => Promise<void>;
  /** 取消正在进行的 Java 下载。 */
  cancelJavaInstall: () => Promise<void>;
  /** 把手动选择的 java 可执行文件加入列表；失败返回 `false`。 */
  addJavaPath: (path: string) => Promise<boolean>;
  /** 移除一个 Java 条目；失败弹提示。 */
  removeJava: (path: string) => Promise<void>;
  /** 打开 Java 管理目录。 */
  openJavaFolder: () => Promise<void>;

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
   * `options.launch` 为真时，装完自动选中新实例并启动（启动区「开始游戏」的自动安装用）；
   * `options.select` 为真时只选中不启动（安装向导用）。
   */
  startInstall: (
    versionId: string,
    options?: { select?: boolean; launch?: boolean },
  ) => Promise<void>;
  /** 按安装向导的请求安装游戏（原版或带加载器）。 */
  installGame: (request: InstallGameRequest) => Promise<void>;
  /** 取消正在进行的安装（后端会推 `install:canceled`）。 */
  cancelInstall: () => Promise<void>;
  /** 关掉已经结束（完成 / 失败 / 取消）的安装记录。 */
  acknowledgeInstall: () => void;
  /** 安装弹窗对的那个版本（`null` = 没开）；弹窗挂在窗口级，切页不丢。 */
  installDialog: InstallDialogState | null;
  /** 打开安装弹窗（安装向导 / 进度 / 失败都走它）。 */
  openInstallDialog: (versionId: string, kind?: GameVersionKind) => void;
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
  /** 打开某个实例的日志窗口（会话已有日志时用，例如从崩溃弹窗回看）。 */
  openLogDialog: (instanceId: string) => void;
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

/** 一次新安装任务的初始记录（还没有收到任何阶段进度）。 */
function freshInstall(version: string, versionId: string, origin: InstallOrigin): InstallTask {
  return {
    version,
    versionId,
    origin,
    stage: "",
    message: "",
    done: 0,
    total: 0,
    bytesDone: 0,
    bytesTotal: 0,
    speed: 0,
    stageProgress: {},
    status: "running",
  };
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
  const [installDialog, setInstallDialog] = useState<InstallDialogState | null>(null);
  /** 这次安装完成后要自动选中的实例（`launch` 为真时再启动它）。 */
  const autoSelectRef = useRef<{ version: string; launch: boolean } | null>(null);
  /** 这次安装完成时的提示文案；空串表示用默认的「安装成功」。 */
  const installToastRef = useRef("");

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
    // 弹窗不透明度是外观设置：随配置一并落到 <html> 上，改完立即生效
    applyDialogOpacity(next.dialog_opacity);
  }, []);

  /** 合并式保存（网络设置那一块是嵌套对象，单独合并）。 */
  const saveSettings = useCallback(
    async (next: Settings) => {
      applySettings(next);
      try {
        await api.saveSettings(next);
      } catch (error) {
        notify("error", t("notify.saveSettingsFailed", { error: errorText(error) }));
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
        launch: { ...current.launch, ...(patch.launch ?? {}) },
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
      notify("success", t("notify.customBackgroundSet"));
    } catch (error) {
      notify("error", t("notify.customBackgroundFailed", { error: errorText(error) }));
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
      // 后端在扫描实际实例后会按 .minecraft/versions 校正选中项并写回配置；
      // 账号或认证服务器被移除时也可能改写选中账号，这里一并同步回来。
      const nextSettings = await api.getSettings();
      if (
        nextSettings.selected_instance !== settingsRef.current.selected_instance ||
        nextSettings.selected_account !== settingsRef.current.selected_account
      ) {
        applySettings(nextSettings);
      }
    } catch (error) {
      notify("error", t("notify.loadInstancesFailed", { error: errorText(error) }));
    }
  }, [applySettings, notify]);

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
        notify("error", t("notify.loadInstanceListFailed", { error: errorText(error) }));
        return "";
      }
    },
    [notify, patchSettings],
  );

  /** 重命名实例：实例 id 随之改变，选中项与实例列表一起更新。 */
  const renameInstance = useCallback(
    async (id: string, newName: string): Promise<boolean> => {
      try {
        await api.renameInstance(id, newName);
        await refresh();
        if (settingsRef.current.selected_instance === id) {
          await patchSettings({ selected_instance: newName });
        }
        return true;
      } catch (error) {
        notify("error", t("notify.renameFailed", { error: errorText(error) }));
        return false;
      }
    },
    [notify, patchSettings, refresh],
  );

  const duplicateInstance = useCallback(
    async (id: string, newName: string): Promise<boolean> => {
      try {
        await api.duplicateInstance(id, newName);
        await refresh();
        return true;
      } catch (error) {
        notify("error", t("notify.duplicateFailed", { error: errorText(error) }));
        return false;
      }
    },
    [notify, refresh],
  );

  const deleteInstance = useCallback(
    async (id: string): Promise<boolean> => {
      try {
        await api.deleteInstance(id);
        await refresh();
        notify("info", t("notify.instanceDeleted"));
        return true;
      } catch (error) {
        notify("error", t("notify.deleteFailed", { error: errorText(error) }));
        return false;
      }
    },
    [notify, patchSettings, refresh],
  );

  const openInstanceFolder = useCallback(
    async (id: string, sub?: string) => {
      try {
        await api.openInstanceFolder(id, sub);
      } catch (error) {
        notify("error", t("notify.openFolderFailed", { error: errorText(error) }));
      }
    },
    [notify],
  );

  const openGameDir = useCallback(async () => {
    try {
      await api.openGameDir();
    } catch (error) {
      notify("error", t("notify.openGameDirFailed", { error: errorText(error) }));
    }
  }, [notify]);

  /** Java 运行时列表（首次进入设置页时读取）。 */
  const [javaRuntimes, setJavaRuntimes] = useState<JavaRuntime[]>([]);
  const [javaLoading, setJavaLoading] = useState(false);
  /** 正在进行的 Java 下载；ref 供事件回调读到最新值。 */
  const [javaInstall, setJavaInstallState] = useState<JavaInstallState | null>(null);
  const javaInstallRef = useRef<JavaInstallState | null>(null);
  const setJavaInstall = useCallback((next: JavaInstallState | null) => {
    javaInstallRef.current = next;
    setJavaInstallState(next);
  }, []);

  const refreshJavaRuntimes = useCallback(async () => {
    setJavaLoading(true);
    try {
      setJavaRuntimes(await api.listJavaRuntimes());
    } catch (error) {
      notify("error", t("notify.loadJavaFailed", { error: errorText(error) }));
    } finally {
      setJavaLoading(false);
    }
  }, [notify]);

  const installJava = useCallback(
    async (major: number, imageType: JavaImageType) => {
      if (javaInstallRef.current?.status === "running") return;
      setJavaInstall({
        major,
        imageType,
        phase: "query",
        message: "",
        done: 0,
        total: 0,
        status: "running",
      });
      try {
        await api.installJava({ major, image_type: imageType });
      } catch (error) {
        const message = errorText(error);
        setJavaInstall({
          major,
          imageType,
          phase: "",
          message: "",
          done: 0,
          total: 0,
          status: "failed",
          error: message,
        });
        notify("error", t("notify.javaDownloadFailed", { error: message }));
      }
    },
    [notify, setJavaInstall],
  );

  const cancelJavaInstall = useCallback(async () => {
    const current = javaInstallRef.current;
    if (!current || current.status !== "running") return;
    try {
      await api.cancelJavaInstall(current.major);
      setJavaInstall(null);
      notify("info", t("notify.javaCanceled"));
    } catch (error) {
      notify("error", t("notify.javaCancelFailed", { error: errorText(error) }));
    }
  }, [notify, setJavaInstall]);

  const addJavaPath = useCallback(
    async (path: string): Promise<boolean> => {
      try {
        await api.addJavaPath(path);
        await refreshJavaRuntimes();
        notify("success", t("notify.javaAdded"));
        return true;
      } catch (error) {
        notify("error", t("notify.javaAddFailed", { error: errorText(error) }));
        return false;
      }
    },
    [notify, refreshJavaRuntimes],
  );

  const removeJava = useCallback(
    async (path: string) => {
      try {
        await api.removeJava(path);
        await refreshJavaRuntimes();
        notify("info", t("notify.javaRemoved"));
      } catch (error) {
        notify("error", t("notify.javaRemoveFailed", { error: errorText(error) }));
      }
    },
    [notify, refreshJavaRuntimes],
  );

  const openJavaFolder = useCallback(async () => {
    try {
      await api.openJavaFolder();
    } catch (error) {
      notify("error", t("notify.openJavaFolderFailed", { error: errorText(error) }));
    }
  }, [notify]);

  // Java 下载事件：进度 / 完成 / 失败都由后端推送，切页后仍持续监听
  useEffect(() => {
    const offProgress = api.onJavaProgress((event) => {
      const prev = javaInstallRef.current;
      const base: JavaInstallState = prev ?? {
        major: event.major,
        imageType: "jre",
        phase: event.phase,
        message: event.message,
        done: event.done,
        total: event.total,
        status: "running",
      };
      setJavaInstall({
        ...base,
        major: event.major,
        phase: event.phase,
        message: event.message,
        done: event.done,
        total: event.total,
        status: "running",
      });
    });
    const offDone = api.onJavaDone((event) => {
      // 完成只留 toast：进度区收起，列表刷新后能看到新运行时
      setJavaInstall(null);
      notify("success", t("notify.javaDone", { label: event.runtime.label || "Java " + event.major }));
      void refreshJavaRuntimes();
    });
    const offError = api.onJavaError((event) => {
      setJavaInstall({
        major: event.major,
        imageType: javaInstallRef.current?.imageType ?? "jre",
        phase: "",
        message: "",
        done: 0,
        total: 0,
        status: "failed",
        error: event.error,
      });
      notify("error", t("notify.javaDownloadFailed", { error: event.error }));
    });
    return () => {
      offProgress();
      offDone();
      offError();
    };
  }, [notify, refreshJavaRuntimes, setJavaInstall]);

  const removeLoader = useCallback(
    async (instanceId: string) => {
      try {
        await api.removeLoader(instanceId);
        await refresh();
        notify("info", t("notify.loaderRemoved"));
      } catch (error) {
        notify("error", t("notify.removeLoaderFailed", { error: errorText(error) }));
      }
    },
    [notify, refresh],
  );

  /** 世界管理：复制 / 重命名 / 导出 / 导入，失败返回空串（已提示错误）。 */
  const copyWorld = useCallback(
    async (instanceId: string, world: string, newName: string): Promise<string> => {
      try {
        const name = await api.copyWorld(instanceId, world, newName);
        if (name) notify("success", t("instance.content.worldCopied", { name }));
        return name;
      } catch (error) {
        notify("error", t("instance.content.worldCopyFailed", { error: errorText(error) }));
        return "";
      }
    },
    [notify],
  );

  const renameWorld = useCallback(
    async (instanceId: string, world: string, newName: string): Promise<string> => {
      try {
        const name = await api.renameWorld(instanceId, world, newName);
        if (name) notify("success", t("instance.content.worldRenamed", { name }));
        return name;
      } catch (error) {
        notify("error", t("instance.content.worldRenameFailed", { error: errorText(error) }));
        return "";
      }
    },
    [notify],
  );

  const exportWorld = useCallback(
    async (instanceId: string, world: string): Promise<string> => {
      try {
        const path = await api.exportWorld(instanceId, world);
        if (path) notify("success", t("instance.content.worldExported", { path }));
        return path;
      } catch (error) {
        notify("error", t("instance.content.worldExportFailed", { error: errorText(error) }));
        return "";
      }
    },
    [notify],
  );

  const importWorld = useCallback(
    async (instanceId: string): Promise<string> => {
      try {
        const name = await api.importWorld(instanceId);
        if (name) notify("success", t("instance.content.worldImported", { name }));
        return name;
      } catch (error) {
        notify("error", t("instance.content.worldImportFailed", { error: errorText(error) }));
        return "";
      }
    },
    [notify],
  );

  /** 服务器列表：提交完整列表，失败提示错误并返回 false。 */
  const saveInstanceServers = useCallback(
    async (instanceId: string, servers: InstanceServer[]): Promise<boolean> => {
      try {
        await api.saveInstanceServers(instanceId, servers);
        return true;
      } catch (error) {
        notify("error", t("instance.content.serversSaveFailed", { error: errorText(error) }));
        return false;
      }
    },
    [notify],
  );

  /** 实例图标：选图（取消返回空串）、设置与恢复默认（成功后刷新实例列表）。 */
  const pickInstanceIcon = useCallback(async (): Promise<string> => {
    try {
      return await api.pickInstanceIconFile();
    } catch (error) {
      notify("error", t("instances.iconChangeFailed", { error: errorText(error) }));
      return "";
    }
  }, [notify]);

  const setInstanceIcon = useCallback(
    async (instanceId: string, imagePath: string): Promise<boolean> => {
      try {
        await api.setInstanceIcon(instanceId, imagePath);
        await refresh();
        notify("success", t("instances.iconChanged"));
        return true;
      } catch (error) {
        notify("error", t("instances.iconChangeFailed", { error: errorText(error) }));
        return false;
      }
    },
    [notify, refresh],
  );

  const clearInstanceIcon = useCallback(
    async (instanceId: string): Promise<boolean> => {
      try {
        await api.clearInstanceIcon(instanceId);
        await refresh();
        notify("info", t("instances.iconReset"));
        return true;
      } catch (error) {
        notify("error", t("instances.iconResetFailed", { error: errorText(error) }));
        return false;
      }
    },
    [notify, refresh],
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
        notify("error", t("notify.stopLaunchFailed", { error: errorText(error) }));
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
        notify("error", t("notify.scriptFailed", { error: errorText(error) }));
      }
    },
    [notify],
  );

  const openLogDialog = useCallback((instanceId: string) => setLogDialog(instanceId), []);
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
      autoSelectRef.current = null;
      installToastRef.current = "";
      applyInstall({ ...prev, speed: 0, status: "canceled" });
      notify("info", t("notify.installCanceled"));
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
        if (alive) notify("warning", t("notify.loadDownloadsFailed", { error: errorText(error) }));
      }
    })();
    const off = api.onDownloadUpdate((task) => upsertDownload(task));
    return () => {
      alive = false;
      off();
    };
  }, [notify, upsertDownload]);

  /** 下载任务操作的统一兜底：失败弹一句「XX 失败：原因」。 */
  const taskAction = useCallback(
    async (key: MessageKey, run: () => Promise<void>) => {
      try {
        await run();
      } catch (error) {
        notify("error", t(key, { error: errorText(error) }));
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
        notify("error", t("notify.addDownloadFailed", { error: errorText(error) }));
      }
    },
    [notify, upsertDownload],
  );

  const pauseDownload = useCallback(
    (id: string) => taskAction("notify.pauseDownloadFailed", () => api.pauseDownload(id)),
    [taskAction],
  );

  const resumeDownload = useCallback(
    (id: string) => taskAction("notify.resumeDownloadFailed", () => api.resumeDownload(id)),
    [taskAction],
  );

  const redownloadDownload = useCallback(
    (id: string) => taskAction("notify.redownloadFailed", () => api.redownloadDownload(id)),
    [taskAction],
  );

  const cancelDownload = useCallback(
    (id: string) => taskAction("notify.cancelDownloadFailed", () => api.cancelDownload(id)),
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
        notify("error", t("notify.removeDownloadFailed", { error: errorText(error) }));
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
        versionId: base?.versionId ?? progress.version,
        origin: base?.origin,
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
        versionId: base?.versionId ?? event.version,
        origin: base?.origin,
        stage: "done",
        message: t("install.completed"),
        done: 0,
        total: 0,
        bytesDone: base?.bytesDone ?? 0,
        bytesTotal: base?.bytesTotal ?? 0,
        speed: 0,
        stageProgress: base?.stageProgress ?? {},
        status: "completed",
      });
      // 发起安装时登记过的新实例：装完自动选中；从启动区「开始游戏」发起的还会启动
      const pending = autoSelectRef.current;
      autoSelectRef.current = null;
      const match = pending && pending.version === event.version ? pending : null;
      const doneToast = installToastRef.current || t("notify.installSuccess");
      installToastRef.current = "";
      notify("success", match?.launch ? t("notify.installed", { name: event.version }) : doneToast);
      // 安装完成后刷新实例与账号列表
      void refresh();
      if (match) {
        void (async () => {
          const id = await selectInstalled(event.version);
          if (id && match.launch) await runLaunch(id, false);
        })();
      }
    });
    const offError = api.onInstallError((event) => {
      const base = sameInstall(installRef.current, event.version);
      // 记住卡在哪个阶段：阶段列表要把那一行标成失败（后面几行仍是等待）
      applyInstall({
        version: event.version,
        versionId: base?.versionId ?? event.version,
        origin: base?.origin,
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
      autoSelectRef.current = null;
      installToastRef.current = "";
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
    async (versionId: string, options?: { select?: boolean; launch?: boolean }) => {
      // 同一时间只允许一个安装任务运行
      if (installRef.current?.status === "running") return;
      installToastRef.current = "";
      autoSelectRef.current =
        options?.select || options?.launch
          ? { version: versionId, launch: options?.launch === true }
          : null;
      applyInstall(freshInstall(versionId, versionId, "game"));
      try {
        await api.installVersion(versionId);
      } catch (error) {
        const message = errorText(error);
        autoSelectRef.current = null;
        applyInstall({ ...freshInstall(versionId, versionId, "game"), status: "failed", error: message });
        notify("error", installErrorText(message));
      }
    },
    [applyInstall, notify],
  );

  const installGame = useCallback(
    async (request: InstallGameRequest) => {
      if (installRef.current?.status === "running") return;
      // 后端把实例 id 当作事件里的 version，装完后按它选中新实例
      const instanceName =
        request.instance_name?.trim() ||
        defaultInstallName(request.version, request.loader, request.optifine_version ?? "");
      autoSelectRef.current = { version: instanceName, launch: false };
      installToastRef.current = "";
      applyInstall(freshInstall(instanceName, request.version, "game"));
      try {
        await api.installGame(request);
      } catch (error) {
        const message = errorText(error);
        autoSelectRef.current = null;
        applyInstall({ ...freshInstall(instanceName, request.version, "game"), status: "failed", error: message });
        notify("error", installErrorText(message));
      }
    },
    [applyInstall, notify],
  );

  const cancelInstall = useCallback(async () => {
    try {
      await api.cancelInstall();
    } catch (error) {
      notify("error", t("notify.cancelInstallFailed", { error: errorText(error) }));
      return;
    }
    // 后端推 `install:canceled` 之前先落到「已取消」（同一份记录，不重复提示）
    markInstallCanceled(installRef.current?.version ?? "");
  }, [markInstallCanceled, notify]);

  const updateModpack = useCallback(
    async (instanceId: string) => {
      if (installRef.current?.status === "running") return;
      // 更新沿用实例本身：事件里的 `version` 就是实例 id，装完不切换选中项
      autoSelectRef.current = null;
      applyInstall(freshInstall(instanceId, instanceId, "update"));
      installToastRef.current = t("notify.modpackUpdated");
      setInstallDialog({
        versionId: instanceId,
        label: instanceId,
        title: t("notify.updatingModpack", { instance: instanceId }),
      });
      try {
        await api.updateModpack(instanceId);
      } catch (error) {
        const message = errorText(error);
        installToastRef.current = "";
        applyInstall({ ...freshInstall(instanceId, instanceId, "update"), status: "failed", error: message });
        notify("error", installErrorText(message));
      }
    },
    [applyInstall, notify],
  );

  const acknowledgeInstall = useCallback(() => applyInstall(null), [applyInstall]);

  const openInstallDialog = useCallback(
    (versionId: string, kind?: GameVersionKind) => {
      const current = installRef.current;
      if (current?.status === "running") {
        // 已有安装任务在跑：弹窗始终对着它，不覆盖正在显示的进度
        setInstallDialog((dialog) =>
          dialog && dialog.versionId === current.versionId
            ? dialog
            : { versionId: current.versionId },
        );
        return;
      }
      // 清除上一次已结束的记录，避免打开时显示旧状态
      if (current) applyInstall(null);
      setInstallDialog({ versionId, kind });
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
        if (alive) notify("error", t("notify.loadSettingsFailed", { error: errorText(error) }));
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
        if (alive) notify("warning", t("notify.loadCustomBackgroundFailed", { error: errorText(error) }));
      }
    })();
    return () => {
      alive = false;
    };
  }, [ready, settings.background, customImage, notify]);

  // 界面语言：设置变化时立即切换（首帧按缺省中文渲染，设置到达后生效）
  useEffect(() => {
    setLanguage(settings.language);
  }, [settings.language]);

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
        if (result.available && result.latest) {
          notify("success", t("notify.updateFound", { version: result.latest.version }));
        } else notify("info", t("notify.upToDate"));
      } catch (error) {
        const message = errorText(error);
        setCheck({
          current: version,
          latest: null,
          available: false,
          error: message,
        });
        if (!silent) notify("error", t("notify.checkUpdateFailed", { error: message }));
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
        notify("warning", t("notify.noVersionToDownload"));
        return;
      }
      setDownloading(true);
      setProgress({ done: 0, total: 0 });
      try {
        const result = await api.downloadUpdate(target);
        setStaged(result);
        // 下载完成：弹 Sheet 提示「重启安装」（用户中途点了「稍后」也再弹一次）
        setUpdatePrompt(true);
        notify("success", t("notify.updateDownloaded", { version: result.version }));
      } catch (error) {
        notify("error", t("notify.downloadUpdateFailed", { error: errorText(error) }));
      } finally {
        setDownloading(false);
      }
    },
    [check, notify],
  );

  const applyUpdate = useCallback(async () => {
    try {
      await api.applyUpdate();
      notify("info", t("notify.restarting"));
    } catch (error) {
      notify("error", t("notify.applyUpdateFailed", { error: errorText(error) }));
    }
  }, [notify]);

  const openUpdatePrompt = useCallback(() => setUpdatePrompt(true), []);
  const closeUpdatePrompt = useCallback(() => setUpdatePrompt(false), []);

  // 语言切换后重新读取展示数据：实例名、Java 标签与更新说明由后端按语言生成，
  // 已缓存的那一份仍是切换前的语言
  const languageRef = useRef(settings.language);
  useEffect(() => {
    if (languageRef.current === settings.language) return;
    languageRef.current = settings.language;
    if (!ready) return;
    void refresh();
    void refreshJavaRuntimes();
    void checkUpdate(true);
  }, [checkUpdate, ready, refresh, refreshJavaRuntimes, settings.language]);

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
        notify("error", t("notify.selectAccountFailed", { error: errorText(error) }));
      }
    },
    [notify, patchSettings],
  );

  const addOfflineAccount = useCallback(
    async (name: string) => {
      try {
        const account = await api.addOfflineAccount(name);
        setAccounts(await api.listAccounts());
        notify("success", t("notify.offlineAccountCreated", { name: account.name }));
        if (!settingsRef.current.selected_account) await selectAccount(account.id);
      } catch (error) {
        notify("error", t("notify.createAccountFailed", { error: errorText(error) }));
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
        notify("info", t("notify.accountDeleted"));
      } catch (error) {
        notify("error", t("notify.deleteAccountFailed", { error: errorText(error) }));
      }
    },
    [notify, patchSettings],
  );

  /** 「使用镜像」开关：先落设置，再同步给远程内容客户端（失败只提示，不撤销设置）。 */
  const setMirrors = useCallback(
    async (enabled: boolean) => {
      await patchSettings({ network: { ...settingsRef.current.network, use_mirrors: enabled } });
      try {
        await api.setContentMirrors(enabled);
      } catch (error) {
        notify("error", t("notify.mirrorsFailed", { error: errorText(error) }));
      }
    },
    [notify, patchSettings],
  );

  const refreshAccount = useCallback(
    async (id: string) => {
      try {
        await api.refreshAccount(id);
        setAccounts(await api.listAccounts());
        notify("success", t("accounts.refreshed"));
      } catch (error) {
        notify("error", t("accounts.refreshFailed", { error: errorText(error) }));
      }
    },
    [notify],
  );

  const startMicrosoftLogin = useCallback((flow: MicrosoftLoginFlow) => api.startMicrosoftLogin(flow), []);

  const cancelMicrosoftLogin = useCallback(async () => {
    try {
      await api.cancelMicrosoftLogin();
    } catch (error) {
      notify("error", t("notify.cancelMicrosoftFailed", { error: errorText(error) }));
    }
  }, [notify]);

  const openUrl = useCallback(
    async (url: string) => {
      try {
        await api.openUrl(url);
      } catch (error) {
        notify("error", t("notify.openUrlFailed", { error: errorText(error) }));
      }
    },
    [notify],
  );

  const listAuthServers = useCallback(() => api.listAuthServers(), []);
  const addAuthServer = useCallback((url: string) => api.addAuthServer(url), []);

  /** 删除认证服务器后后端会一并清理该服的外置账号，重新读取账号与选中项。 */
  const removeAuthServer = useCallback(
    async (url: string) => {
      await api.removeAuthServer(url);
      await refresh();
    },
    [refresh],
  );

  /** 外置账号登录完成后的收尾：刷新列表、选中新账号并提示。 */
  const finishAuthlibLogin = useCallback(
    async (account: Account): Promise<Account> => {
      setAccounts(await api.listAccounts());
      await selectAccount(account.id);
      notify("success", t("notify.authlibAdded", { name: account.name }));
      return account;
    },
    [notify, selectAccount],
  );

  const addAuthlibAccount = useCallback(
    async (serverUrl: string, username: string, password: string): Promise<Account> =>
      finishAuthlibLogin(await api.addAuthlibAccount(serverUrl, username, password)),
    [finishAuthlibLogin],
  );

  const beginAuthlibLogin = useCallback(
    async (
      serverUrl: string,
      username: string,
      password: string,
    ): Promise<AuthlibLoginResult> => {
      const result = await api.beginAuthlibLogin(serverUrl, username, password);
      if (result.account) await finishAuthlibLogin(result.account);
      return result;
    },
    [finishAuthlibLogin],
  );

  const completeAuthlibLogin = useCallback(
    async (ticket: string, profileId: string): Promise<Account> =>
      finishAuthlibLogin(await api.completeAuthlibLogin(ticket, profileId)),
    [finishAuthlibLogin],
  );

  // 微软登录的结果由后端推送：弹窗关掉之后才到达也要刷新账号并选中
  useEffect(() => {
    const off = api.onMicrosoftLogin((event) => {
      if (!event.ok) return;
      const name = event.account?.name ?? "";
      notify("success", t("notify.microsoftAdded", { name }));
      void (async () => {
        try {
          setAccounts(await api.listAccounts());
          if (event.account?.id) await selectAccount(event.account.id);
        } catch (error) {
          notify("error", t("notify.loadAccountsFailed", { error: errorText(error) }));
        }
      })();
    });
    return () => off();
  }, [notify, selectAccount]);

  const pickModpackFile = useCallback(() => api.pickModpackFile(), []);
  const previewModpack = useCallback((path: string) => api.previewModpack(path), []);

  const importModpack = useCallback(
    async (path: string, instanceName: string, gameVersion: string) => {
      // 同一时间只允许一个安装任务运行
      if (installRef.current?.status === "running") return;
      const versionId = gameVersion.trim() || instanceName;
      autoSelectRef.current = { version: instanceName, launch: false };
      installToastRef.current = "";
      applyInstall(freshInstall(instanceName, versionId, "modpack"));
      setInstallDialog({ versionId, label: instanceName });
      try {
        await api.importModpack(path, instanceName);
      } catch (error) {
        const message = errorText(error);
        autoSelectRef.current = null;
        applyInstall({ ...freshInstall(instanceName, versionId, "modpack"), status: "failed", error: message });
        notify("error", installErrorText(message));
      }
    },
    [applyInstall, notify],
  );

  const exportModpack = useCallback(
    async (instanceId: string) => {
      try {
        const path = await api.exportModpack(instanceId);
        // 空串表示用户在保存对话框里取消，不提示
        if (!path) return;
        notify("success", t("notify.modpackExported", { path }));
      } catch (error) {
        notify("error", t("notify.exportModpackFailed", { error: errorText(error) }));
      }
    },
    [notify],
  );

  const searchContent = useCallback(
    (request: ContentSearchRequest) => api.searchContent(request),
    [],
  );

  const listContentVersions = useCallback(
    (request: ContentVersionRequest) => api.listContentVersions(request),
    [],
  );

  const installContent = useCallback(
    async (request: InstallContentRequest, title: string) => {
      await api.installContent(request);
      notify("success", t("notify.installedContent", { title }));
    },
    [notify],
  );

  const selectedInstance = useMemo(
    () => instances.find((item) => item.id === settings.selected_instance) ?? instances[0] ?? null,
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
      refreshAccount,
      setMirrors,
      startMicrosoftLogin,
      cancelMicrosoftLogin,
      openUrl,
      listAuthServers,
      addAuthServer,
      removeAuthServer,
      addAuthlibAccount,
      beginAuthlibLogin,
      completeAuthlibLogin,
      pickModpackFile,
      previewModpack,
      importModpack,
      exportModpack,
      searchContent,
      listContentVersions,
      installContent,
      refresh,
      renameInstance,
      duplicateInstance,
      deleteInstance,
      openInstanceFolder,
      openGameDir,
      removeLoader,
      copyWorld,
      renameWorld,
      exportWorld,
      importWorld,
      saveInstanceServers,
      pickInstanceIcon,
      setInstanceIcon,
      clearInstanceIcon,
      updateModpack,
      javaRuntimes,
      javaLoading,
      javaInstall,
      refreshJavaRuntimes,
      installJava,
      cancelJavaInstall,
      addJavaPath,
      removeJava,
      openJavaFolder,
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
      installGame,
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
      openLogDialog,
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
      refreshAccount,
      setMirrors,
      startMicrosoftLogin,
      cancelMicrosoftLogin,
      openUrl,
      listAuthServers,
      addAuthServer,
      removeAuthServer,
      addAuthlibAccount,
      beginAuthlibLogin,
      completeAuthlibLogin,
      pickModpackFile,
      previewModpack,
      importModpack,
      exportModpack,
      searchContent,
      listContentVersions,
      installContent,
      refresh,
      renameInstance,
      duplicateInstance,
      deleteInstance,
      openInstanceFolder,
      openGameDir,
      removeLoader,
      copyWorld,
      renameWorld,
      exportWorld,
      importWorld,
      saveInstanceServers,
      pickInstanceIcon,
      setInstanceIcon,
      clearInstanceIcon,
      updateModpack,
      javaRuntimes,
      javaLoading,
      javaInstall,
      refreshJavaRuntimes,
      installJava,
      cancelJavaInstall,
      addJavaPath,
      removeJava,
      openJavaFolder,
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
      installGame,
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
      openLogDialog,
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
