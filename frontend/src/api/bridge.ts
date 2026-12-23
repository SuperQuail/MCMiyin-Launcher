/**
 * 与 Go 后端说话的那一层。
 *
 * Wails v2 会把绑定的方法挂到 `window.go.main.App`，事件挂在 `window.runtime`。
 * 页面不直接碰这两个全局对象 —— 只认 {@link LauncherApi}：
 *
 * - 跑在 Wails 窗口里（`window.go.main.App` 存在）→ 走真实后端；
 * - 纯浏览器 `pnpm dev` → 退回 {@link createDemoApi} 的演示数据。
 *
 * 这样 Go 侧还没实现完（比如 `app.go` 现在是空的）也能把界面跑起来看。
 */

import { createDemoApi } from "./demo";
import {
  normalizeGameManifest,
  normalizeInstallProgress,
  normalizeLaunchDone,
  normalizeLaunchError,
  normalizeLaunchLog,
  normalizeSettings,
  type DownloadTask,
  type InstallProgress,
  type LauncherApi,
  type LaunchDone,
  type LaunchErrorEvent,
  type LaunchLogEvent,
  type Settings,
} from "./types";

/** Wails v2 注入到页面里的两个全局对象。 */
interface WailsGlobals {
  go?: {
    main?: {
      App?: Record<string, (...args: unknown[]) => Promise<unknown> | unknown>;
    };
  };
  runtime?: {
    EventsOn?: (name: string, handler: (...data: unknown[]) => void) => void;
    EventsOff?: (name: string) => void;
    WindowMinimise?: () => void;
    WindowToggleMaximise?: () => void;
    WindowIsMaximised?: () => boolean;
    Quit?: () => void;
  };
}

function globals(): WailsGlobals | null {
  if (typeof window === "undefined") return null;
  return window as unknown as WailsGlobals;
}

/** 是否跑在 Wails 窗口里（绑定对象在不在）。 */
export function detectWails(): boolean {
  const app = globals()?.go?.main?.App;
  return typeof app?.GetVersion === "function";
}

/** 事件名（后端 `runtime.EventsEmit` 用的是同一批名字）。 */
export const UPDATE_LOG_EVENT = "update:log";
export const UPDATE_PROGRESS_EVENT = "update:progress";
export const INSTALL_PROGRESS_EVENT = "install:progress";
export const INSTALL_DONE_EVENT = "install:done";
export const INSTALL_ERROR_EVENT = "install:error";
export const INSTALL_CANCELED_EVENT = "install:canceled";
export const DOWNLOAD_UPDATE_EVENT = "download:update";
export const LAUNCH_LOG_EVENT = "launch:log";
export const LAUNCH_DONE_EVENT = "launch:done";
export const LAUNCH_ERROR_EVENT = "launch:error";

/** 桌面后端：所有调用都转到 `window.go.main.App`。 */
function createDesktopApi(): LauncherApi {
  function binding(): Record<string, (...args: unknown[]) => Promise<unknown> | unknown> {
    const app = globals()?.go?.main?.App;
    if (!app) throw new Error("Wails 后端尚未就绪");
    return app;
  }

  async function call<T>(name: string, ...args: unknown[]): Promise<T> {
    const fn = binding()[name];
    if (typeof fn !== "function") throw new Error("后端方法 " + name + " 不存在");
    return (await fn(...args)) as T;
  }

  let maximised = false;

  /**
   * 把 Wails 事件转成「多订阅者」的形态。
   *
   * `runtime.EventsOff(name)` 会一次性摘掉该事件的全部监听，所以这里只挂**一个**
   * 真正的 Wails 监听，订阅者加在自己的集合里。
   */
  function eventChannel<T>(name: string, pick: (payload: unknown) => T) {
    const handlers = new Set<(value: T) => void>();
    let installed = false;
    return (handler: (value: T) => void): (() => void) => {
      handlers.add(handler);
      if (!installed) {
        installed = true;
        globals()?.runtime?.EventsOn?.(name, (payload: unknown) => {
          const value = pick(payload);
          for (const current of handlers) current(value);
        });
      }
      return () => {
        handlers.delete(handler);
      };
    };
  }

  return {
    mode: "desktop",

    getVersion: () => call<string>("GetVersion"),

    checkUpdate: () => call("CheckUpdate"),

    downloadUpdate: (version) => call("DownloadUpdate", version),

    applyUpdate: async () => {
      await call<void>("ApplyUpdate");
    },

    async getSettings(): Promise<Settings> {
      return normalizeSettings(await call("GetSettings"));
    },

    saveSettings: (settings) => call<void>("SaveSettings", settings),

    // 自定义背景：后端弹文件选择框 + 复制图片 + 落盘，然后把 data URL 交回来
    async pickCustomBackground(): Promise<string> {
      const value = await call<string>("PickCustomBackground");
      return typeof value === "string" ? value : "";
    },

    async loadCustomBackground(): Promise<string> {
      const value = await call<string>("LoadCustomBackground");
      return typeof value === "string" ? value : "";
    },

    listInstances: () => call("ListInstances"),

    listAccounts: () => call("ListAccounts"),

    addOfflineAccount: (name) => call("AddOfflineAccount", name),

    removeAccount: (id) => call<void>("RemoveAccount", id),

    selectAccount: (id) => call<void>("SelectAccount", id),

    listGameVersions: async () => normalizeGameManifest(await call("ListGameVersions")),

    installVersion: (versionId) => call<void>("InstallVersion", versionId),

    cancelInstall: () => call<void>("CancelInstall"),

    launchInstance: (instanceId) => call<void>("LaunchInstance", instanceId),

    testGame: (instanceId) => call<void>("TestGame", instanceId),

    stopLaunch: (instanceId) => call<void>("StopLaunch", instanceId),

    // 保存对话框：用户取消时返回空串，这里统一成「一定是字符串」
    async generateLaunchScript(instanceId: string): Promise<string> {
      const value = await call<string>("GenerateLaunchScript", instanceId);
      return typeof value === "string" ? value : "";
    },

    async getLaunchLog(instanceId: string): Promise<string[]> {
      const value = await call<string[]>("GetLaunchLog", instanceId);
      return Array.isArray(value) ? value.map((line) => String(line ?? "")) : [];
    },

    listDownloads: () => call("ListDownloads"),

    // 保存对话框：后端取消时返回空串，这里统一成「一定是字符串」
    async pickDownloadFile(defaultName: string): Promise<string> {
      const value = await call<string>("PickDownloadFile", defaultName);
      return typeof value === "string" ? value : "";
    },

    addCustomDownload: (url, dest) => call<DownloadTask>("AddCustomDownload", url, dest),

    pauseDownload: (id) => call<void>("PauseDownload", id),

    resumeDownload: (id) => call<void>("ResumeDownload", id),

    redownloadDownload: (id) => call<void>("RedownloadDownload", id),

    cancelDownload: (id) => call<void>("CancelDownload", id),

    removeDownload: (id) => call<void>("RemoveDownload", id),

    onUpdateLog: eventChannel<string>(UPDATE_LOG_EVENT, (payload) => String(payload ?? "")),

    onUpdateProgress: eventChannel(UPDATE_PROGRESS_EVENT, (payload) => {
      const value = (payload ?? {}) as { done?: number; total?: number };
      return { done: Number(value.done ?? 0), total: Number(value.total ?? 0) };
    }),

    onInstallProgress: eventChannel<InstallProgress>(INSTALL_PROGRESS_EVENT, (payload) =>
      normalizeInstallProgress(payload),
    ),

    onInstallDone: eventChannel(INSTALL_DONE_EVENT, (payload) => {
      const value = (payload ?? {}) as { version?: unknown };
      return { version: String(value.version ?? "") };
    }),

    onInstallError: eventChannel(INSTALL_ERROR_EVENT, (payload) => {
      const value = (payload ?? {}) as { version?: unknown; error?: unknown };
      return { version: String(value.version ?? ""), error: String(value.error ?? "") };
    }),

    onInstallCanceled: eventChannel(INSTALL_CANCELED_EVENT, (payload) => {
      const value = (payload ?? {}) as { version?: unknown };
      return { version: String(value.version ?? "") };
    }),

    onDownloadUpdate: eventChannel<DownloadTask>(DOWNLOAD_UPDATE_EVENT, (payload) => {
      const value = (payload ?? {}) as Partial<DownloadTask>;
      return {
        id: String(value.id ?? ""),
        url: String(value.url ?? ""),
        destination: String(value.destination ?? ""),
        name: String(value.name ?? ""),
        kind: String(value.kind ?? ""),
        status: (value.status ?? "pending") as DownloadTask["status"],
        done: Number(value.done ?? 0),
        total: Number(value.total ?? 0),
        error: value.error === undefined ? undefined : String(value.error),
        created_at: Number(value.created_at ?? 0),
      };
    }),

    onLaunchLog: eventChannel<LaunchLogEvent>(LAUNCH_LOG_EVENT, (payload) =>
      normalizeLaunchLog(payload),
    ),

    onLaunchDone: eventChannel<LaunchDone>(LAUNCH_DONE_EVENT, (payload) =>
      normalizeLaunchDone(payload),
    ),

    onLaunchError: eventChannel<LaunchErrorEvent>(LAUNCH_ERROR_EVENT, (payload) =>
      normalizeLaunchError(payload),
    ),

    windowMinimise() {
      globals()?.runtime?.WindowMinimise?.();
    },

    windowToggleMaximise() {
      const runtime = globals()?.runtime;
      runtime?.WindowToggleMaximise?.();
      const next = runtime?.WindowIsMaximised;
      maximised = typeof next === "function" ? next() : !maximised;
    },

    windowQuit() {
      globals()?.runtime?.Quit?.();
    },

    windowIsMaximised() {
      const runtime = globals()?.runtime;
      if (typeof runtime?.WindowIsMaximised === "function") {
        try {
          return runtime.WindowIsMaximised();
        } catch {
          return maximised;
        }
      }
      return maximised;
    },
  };
}

/** 当前是否跑在桌面壳里（false = 浏览器演示模式）。 */
export const isDesktop = detectWails();

/**
 * 用系统浏览器打开外链。
 *
 * WebView 里直接 `<a href>` 会把启动器自己导航走（界面上就再也回不来了），
 * 所以一律走系统的浏览器 —— Wails 有 `BrowserOpenURL`，浏览器模式下退回 `window.open`。
 */
export function openExternal(url: string): void {
  if (!/^https?:\/\//i.test(url)) return;
  const runtime = globals()?.runtime as { BrowserOpenURL?: (target: string) => void } | undefined;
  if (typeof runtime?.BrowserOpenURL === "function") {
    runtime.BrowserOpenURL(url);
    return;
  }
  window.open(url, "_blank", "noopener,noreferrer");
}

/** 全局唯一的后端入口。 */
export const api: LauncherApi = isDesktop ? createDesktopApi() : createDemoApi();
