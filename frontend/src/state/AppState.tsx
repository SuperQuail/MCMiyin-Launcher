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

import { api, isDesktop } from "../api/bridge";
import { setCustomCursorEnabled } from "../api/customCursor";
import {
  defaultSettings,
  type Account,
  type Instance,
  type Settings,
  type Staged,
  type UpdateCheck,
  type UpdateProgress,
  type ThemeMode,
} from "../api/types";
import { useNotify, type Notify, type NotifyApi } from "./useNotify";
import { useTheme, type ThemeApi } from "./useTheme";

/** 页面标识。 */
export type ViewId = "home" | "instances" | "download" | "accounts" | "settings";

/** 更新相关的状态与动作。 */
export interface UpdateState {
  check: UpdateCheck | null;
  staged: Staged | null;
  progress: UpdateProgress | null;
  logs: string[];
  checking: boolean;
  downloading: boolean;
}

export interface AppStateValue {
  /** 后端数据是否已就绪（首屏拉取完成）。 */
  ready: boolean;
  /** 跑在 Wails 窗口里（false = 浏览器演示模式）。 */
  desktop: boolean;
  /** 启动器版本号。 */
  version: string;

  settings: Settings;
  theme: ThemeApi;
  /** 合并式修改设置：先落界面，再存后端；失败弹 toast。 */
  patchSettings: (patch: Partial<Settings>) => Promise<void>;
  setThemeMode: (mode: ThemeMode) => Promise<void>;
  setCustomCursor: (enabled: boolean) => Promise<void>;

  instances: Instance[];
  accounts: Account[];
  selectedInstance: Instance | null;
  selectedAccount: Account | null;
  selectInstance: (id: string) => Promise<void>;
  selectAccount: (id: string) => Promise<void>;
  addOfflineAccount: (name: string) => Promise<void>;
  removeAccount: (id: string) => Promise<void>;
  refresh: () => Promise<void>;

  update: UpdateState;
  checkUpdate: (silent?: boolean) => Promise<void>;
  downloadUpdate: (version?: string) => Promise<void>;
  applyUpdate: () => Promise<void>;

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

/** 更新日志最多留多少行（免得演示模式挂久了吃内存）。 */
const LOG_LIMIT = 300;

/**
 * 启动器的全局状态：设置 / 实例 / 账号 / 更新 / 提示。
 *
 * 不引状态库，一层 Context 就够：外壳与视图都从 `useAppState()` 取，
 * 换后端的成本只落在 `api/bridge.ts` 里。
 */
export function AppStateProvider({ children }: { children: ReactNode }) {
  const theme = useTheme();
  const notifyApi = useNotify();
  const { notify } = notifyApi;

  const [ready, setReady] = useState(false);
  const [version, setVersion] = useState("");
  const [settings, setSettingsState] = useState<Settings>(defaultSettings);
  const [instances, setInstances] = useState<Instance[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);

  const [check, setCheck] = useState<UpdateCheck | null>(null);
  const [staged, setStaged] = useState<Staged | null>(null);
  const [progress, setProgress] = useState<UpdateProgress | null>(null);
  const [logs, setLogs] = useState<string[]>([]);
  const [checking, setChecking] = useState(false);
  const [downloading, setDownloading] = useState(false);

  /** 设置的最新值：连续两次 patch 之间不能靠旧的闭包值。 */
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
        network: { ...current.network, ...(patch.network ?? {}) },
      };
      await saveSettings(next);
    },
    [saveSettings],
  );

  const setThemeMode = useCallback(
    async (mode: ThemeMode) => {
      theme.setTheme(mode);
      await patchSettings({ theme: mode });
    },
    [patchSettings, theme],
  );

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

  // 首屏：版本、设置、实例、账号一起拉；设置决定主题与指针，所以最后贴。
  useEffect(() => {
    let alive = true;
    void (async () => {
      try {
        const [loadedVersion, loadedSettings] = await Promise.all([api.getVersion(), api.getSettings()]);
        if (!alive) return;
        setVersion(loadedVersion ?? "");
        applySettings(loadedSettings);
        // 后端存的偏好优先于本机缓存：重装 / 换配置后界面要跟着走
        theme.setTheme(loadedSettings.theme);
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
    // 只在挂载时跑一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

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
        if (!silent) {
          if (result.available && result.latest) notify("success", "发现新版本 " + result.latest.version);
          else notify("info", "已经是最新版本");
        }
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
        notify("warning", "没有可下载的版本，先检查更新");
        return;
      }
      setDownloading(true);
      setProgress({ done: 0, total: 0 });
      try {
        const result = await api.downloadUpdate(target);
        setStaged(result);
        notify("success", "更新 " + result.version + " 已下载完成，可以重启安装");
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
      notify("info", "正在重启并安装更新…");
    } catch (error) {
      notify("error", "安装更新失败：" + errorText(error));
    }
  }, [notify]);

  // 启动时静默检查一次更新（HSCL 也是启动即查，结果放在首页的气泡里）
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

  const value = useMemo<AppStateValue>(
    () => ({
      ready,
      desktop: isDesktop,
      version,
      settings,
      theme,
      patchSettings,
      setThemeMode,
      setCustomCursor,
      instances,
      accounts,
      selectedInstance,
      selectedAccount,
      selectInstance,
      selectAccount,
      addOfflineAccount,
      removeAccount,
      refresh,
      update: { check, staged, progress, logs, checking, downloading },
      checkUpdate,
      downloadUpdate,
      applyUpdate,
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
      theme,
      patchSettings,
      setThemeMode,
      setCustomCursor,
      instances,
      accounts,
      selectedInstance,
      selectedAccount,
      selectInstance,
      selectAccount,
      addOfflineAccount,
      removeAccount,
      refresh,
      check,
      staged,
      progress,
      logs,
      checking,
      downloading,
      checkUpdate,
      downloadUpdate,
      applyUpdate,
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
