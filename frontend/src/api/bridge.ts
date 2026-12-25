/**
 * 与 Go 后端通信的适配层。
 *
 * Wails v2 会把绑定的方法挂到 `window.go.main.App`，事件挂在 `window.runtime`。
 * 页面不直接访问这两个全局对象，只依赖 {@link LauncherApi}：
 *
 * - 运行在 Wails 窗口内（`window.go.main.App` 存在）→ 使用真实后端；
 * - 纯浏览器 `pnpm dev` → 退回 {@link createDemoApi} 的演示数据。
 *
 * 这样即使 Go 侧尚未实现，界面也能运行。
 */

import { t } from "../i18n";
import { createDemoApi } from "./demo";
import {
  normalizeAccountSkin,
  normalizeAuthServers,
  normalizeAuthlibLoginResult,
  normalizeContentCategories,
  normalizeContentProjectDetail,
  normalizeContentSearchResult,
  normalizeContentVersions,
  normalizeDownloadCacheInfo,
  normalizeGameManifest,
  normalizeInstallProgress,
  normalizeInstanceContent,
  normalizeInstanceDetail,
  normalizeInstanceServers,
  normalizeInstanceSettings,
  normalizeJavaDone,
  normalizeJavaError,
  normalizeJavaProgress,
  normalizeJavaRuntimes,
  normalizeLaunchDone,
  normalizeLaunchError,
  normalizeLaunchLog,
  normalizeLaunchProgress,
  normalizeLoaders,
  normalizeLocalFileUpdates,
  normalizeMicrosoftLogin,
  normalizeMicrosoftLoginEvent,
  normalizeMicrosoftLoginProgress,
  normalizeModpackPreview,
  normalizeNBTFiles,
  normalizeNBTNode,
  normalizeSettings,
  normalizeSystemMemory,
  normalizeWorldBackups,
  type Account,
  type AccountSkin,
  type AuthlibLoginResult,
  type AuthServer,
  type ContentCategoriesRequest,
  type ContentCategory,
  type ContentKind,
  type ContentProjectDetail,
  type ContentSearchRequest,
  type ContentSearchResult,
  type ContentVersion,
  type ContentVersionRequest,
  type DownloadCacheInfo,
  type DownloadTask,
  type InstallContentRequest,
  type InstallGameRequest,
  type InstallProgress,
  type InstanceContent,
  type InstanceDetail,
  type InstanceServer,
  type InstanceSettings,
  type JavaDone,
  type JavaErrorEvent,
  type JavaInstallRequest,
  type JavaProgress,
  type JavaRuntime,
  type LauncherApi,
  type LaunchDone,
  type LaunchErrorEvent,
  type LaunchLogEvent,
  type LaunchProgress,
  type LoaderOption,
  type LocalFileUpdate,
  type MicrosoftLogin,
  type MicrosoftLoginEvent,
  type MicrosoftLoginFlow,
  type MicrosoftLoginProgress,
  type ModpackPreview,
  type NBTFileEntry,
  type NBTNode,
  type OfflineSkin,
  type Settings,
  type WorldBackup,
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

/** 是否运行在 Wails 窗口内（绑定对象是否存在）。 */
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
export const MICROSOFT_LOGIN_EVENT = "auth:microsoft-login";
export const MICROSOFT_PROGRESS_EVENT = "auth:microsoft-progress";
export const LAUNCH_PROGRESS_EVENT = "launch:progress";
export const LAUNCH_LOG_EVENT = "launch:log";
export const LAUNCH_DONE_EVENT = "launch:done";
export const LAUNCH_ERROR_EVENT = "launch:error";
export const JAVA_PROGRESS_EVENT = "java:progress";
export const JAVA_DONE_EVENT = "java:done";
export const JAVA_ERROR_EVENT = "java:error";

/** 桌面后端：所有调用都转到 `window.go.main.App`。 */
function createDesktopApi(): LauncherApi {
  function binding(): Record<string, (...args: unknown[]) => Promise<unknown> | unknown> {
    const app = globals()?.go?.main?.App;
    if (!app) throw new Error(t("bridge.notReady"));
    return app;
  }

  async function call<T>(name: string, ...args: unknown[]): Promise<T> {
    const fn = binding()[name];
    if (typeof fn !== "function") throw new Error(t("bridge.methodMissing", { name }));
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

    // 自定义背景：后端弹文件选择框、复制图片并落盘，然后返回 data URL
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

    // 头像：后端返回 PNG data URL，离线账号或读取失败时 reject（调用方保留首字母兜底）
    async getAccountAvatar(accountId: string): Promise<string> {
      const value = await call<string>("GetAccountAvatar", accountId);
      return typeof value === "string" ? value : "";
    },

    // 取不到皮肤时后端退回按 UUID 选的默认头像，仍失败才 reject
    async getAccountAvatarOrFallback(accountId: string): Promise<string> {
      const value = await call<string>("GetAccountAvatarOrFallback", accountId);
      return typeof value === "string" ? value : "";
    },

    getAccountSkin: async (accountId: string): Promise<AccountSkin> =>
      normalizeAccountSkin(await call("GetAccountSkin", accountId)),

    setOfflineSkin: (accountId: string, skin: OfflineSkin) =>
      call<Account>("SetOfflineSkin", accountId, skin),

    clearOfflineSkin: (accountId: string) => call<Account>("ClearOfflineSkin", accountId),

    uploadAccountSkin: (accountId: string, skinPath: string, model: string) =>
      call<void>("UploadAccountSkin", accountId, skinPath, model),

    async canUploadAccountSkin(accountId: string): Promise<boolean> {
      const value = await call<boolean>("CanUploadAccountSkin", accountId);
      return value === true;
    },

    // 文件选择框：用户取消时返回空串
    async pickSkinFile(): Promise<string> {
      const value = await call<string>("PickSkinFile");
      return typeof value === "string" ? value : "";
    },

    refreshAccount: (accountId: string) => call<Account>("RefreshAccount", accountId),

    async startMicrosoftLogin(flow: MicrosoftLoginFlow): Promise<MicrosoftLogin> {
      return normalizeMicrosoftLogin(await call("StartMicrosoftLogin", flow));
    },

    cancelMicrosoftLogin: () => call<void>("CancelMicrosoftLogin"),

    openUrl: (url) => call<void>("OpenUrl", url),

    listAuthServers: async (): Promise<AuthServer[]> =>
      normalizeAuthServers(await call("ListAuthServers")),

    addAuthServer: async (url: string): Promise<AuthServer> => {
      const list = normalizeAuthServers([await call("AddAuthServer", url)]);
      return list[0] ?? { url, name: url, register_url: "" };
    },

    removeAuthServer: (url) => call<void>("RemoveAuthServer", url),

    addAuthlibAccount: (serverUrl, username, password) =>
      call<Account>("AddAuthlibAccount", serverUrl, username, password),

    beginAuthlibLogin: async (serverUrl, username, password): Promise<AuthlibLoginResult> =>
      normalizeAuthlibLoginResult(
        await call("BeginAuthlibLogin", serverUrl, username, password),
      ),

    async completeAuthlibLogin(ticket: string, profileId: string): Promise<Account> {
      const account = await call<Account>("CompleteAuthlibLogin", ticket, profileId);
      if (!account || typeof account !== "object" || !account.id) {
        throw new Error(t("bridge.badResult"));
      }
      return account;
    },

    // 文件选择框：用户取消时返回空串，这里统一成「一定是字符串」
    async pickModpackFile(): Promise<string> {
      const value = await call<string>("PickModpackFile");
      return typeof value === "string" ? value : "";
    },

    previewModpack: async (path: string): Promise<ModpackPreview> =>
      normalizeModpackPreview(await call("PreviewModpack", path)),

    importModpack: (path, instanceName) => call<void>("ImportModpack", path, instanceName),

    async exportModpack(instanceId: string): Promise<string> {
      const value = await call<string>("ExportModpack", instanceId);
      return typeof value === "string" ? value : "";
    },

    searchContent: async (request: ContentSearchRequest): Promise<ContentSearchResult> =>
      normalizeContentSearchResult(await call("SearchContent", request)),

    listContentCategories: async (
      request: ContentCategoriesRequest,
    ): Promise<ContentCategory[]> =>
      normalizeContentCategories(await call("ListContentCategories", request)),

    getContentProject: async (
      source: string,
      kind: string,
      projectId: string,
    ): Promise<ContentProjectDetail> =>
      normalizeContentProjectDetail(await call("GetContentProject", source, kind, projectId)),

    listContentVersions: async (request: ContentVersionRequest): Promise<ContentVersion[]> =>
      normalizeContentVersions(await call("ListContentVersions", request)),

    installContent: (request: InstallContentRequest) => call<void>("InstallContent", request),

    checkInstanceContentUpdates: async (
      instanceId: string,
      kind: string,
      releaseOnly: boolean,
    ): Promise<LocalFileUpdate[]> =>
      normalizeLocalFileUpdates(
        await call("CheckInstanceContentUpdates", instanceId, kind, releaseOnly),
      ),

    setContentMirrors: (enabled: boolean) => call<void>("SetContentMirrors", enabled),

    listGameVersions: async () => normalizeGameManifest(await call("ListGameVersions")),

    installVersion: (versionId) => call<void>("InstallVersion", versionId),

    cancelInstall: () => call<void>("CancelInstall"),

    listLoaders: async (mcVersion: string): Promise<LoaderOption[]> =>
      normalizeLoaders(await call("ListLoaders", mcVersion)),

    installGame: (request: InstallGameRequest) => call<void>("InstallGame", request),

    renameInstance: (id, newName) => call<void>("RenameInstance", id, newName),

    duplicateInstance: (id, newName) => call<void>("DuplicateInstance", id, newName),

    deleteInstance: (id) => call<void>("DeleteInstance", id),

    openInstanceFolder: (id, sub) => call<void>("OpenInstanceFolder", id, sub ?? ""),

    openGameDir: () => call<void>("OpenGameDir"),

    removeLoader: (instanceId) => call<void>("RemoveLoader", instanceId),

    getInstanceDetail: async (id: string): Promise<InstanceDetail> =>
      normalizeInstanceDetail(await call("GetInstanceDetail", id)),

    getInstanceSettings: async (id: string): Promise<InstanceSettings> =>
      normalizeInstanceSettings(await call("GetInstanceSettings", id)),

    saveInstanceSettings: (id, settings) => call<void>("SaveInstanceSettings", id, settings),

    listInstanceContent: async (id: string): Promise<InstanceContent> =>
      normalizeInstanceContent(await call("ListInstanceContent", id)),

    setContentEnabled: (instanceId, kind: ContentKind, fileName, enabled) =>
      call<void>("SetContentEnabled", instanceId, kind, fileName, enabled),

    deleteContent: (instanceId, kind: ContentKind, fileName) =>
      call<void>("DeleteContent", instanceId, kind, fileName),

    // 存档备份：三个返回路径的绑定都要求「一定是字符串」，空串表示没有结果
    async backupWorld(instanceId: string, world: string): Promise<string> {
      const value = await call<string>("BackupWorld", instanceId, world);
      return typeof value === "string" ? value : "";
    },

    listWorldBackups: async (instanceId: string): Promise<WorldBackup[]> =>
      normalizeWorldBackups(await call("ListWorldBackups", instanceId)),

    async restoreWorldBackup(instanceId: string, backupPath: string): Promise<string> {
      const value = await call<string>("RestoreWorldBackup", instanceId, backupPath);
      return typeof value === "string" ? value : "";
    },

    deleteWorldBackup: (instanceId, backupPath) =>
      call<void>("DeleteWorldBackup", instanceId, backupPath),

    // 世界管理：返回名字与路径的绑定统一成「一定是字符串」，空串表示没有结果
    async copyWorld(instanceId: string, world: string, newName: string): Promise<string> {
      const value = await call<string>("CopyWorld", instanceId, world, newName);
      return typeof value === "string" ? value : "";
    },

    async renameWorld(instanceId: string, world: string, newName: string): Promise<string> {
      const value = await call<string>("RenameWorld", instanceId, world, newName);
      return typeof value === "string" ? value : "";
    },

    async exportWorld(instanceId: string, world: string): Promise<string> {
      const value = await call<string>("ExportWorld", instanceId, world);
      return typeof value === "string" ? value : "";
    },

    async importWorld(instanceId: string): Promise<string> {
      const value = await call<string>("ImportWorld", instanceId);
      return typeof value === "string" ? value : "";
    },

    listInstanceServers: async (instanceId: string): Promise<InstanceServer[]> =>
      normalizeInstanceServers(await call("ListInstanceServers", instanceId)),

    saveInstanceServers: (instanceId, servers) =>
      call<void>("SaveInstanceServers", instanceId, servers),

    async getScreenshotThumbnail(instanceId: string, fileName: string): Promise<string> {
      const value = await call<string>("GetScreenshotThumbnail", instanceId, fileName);
      return typeof value === "string" ? value : "";
    },

    // 文件选择框：用户取消时返回空串
    async pickInstanceIconFile(): Promise<string> {
      const value = await call<string>("PickInstanceIconFile");
      return typeof value === "string" ? value : "";
    },

    setInstanceIcon: (instanceId, imagePath) => call<void>("SetInstanceIcon", instanceId, imagePath),

    clearInstanceIcon: (instanceId) => call<void>("ClearInstanceIcon", instanceId),

    async getInstanceIcon(instanceId: string): Promise<string> {
      const value = await call<string>("GetInstanceIcon", instanceId);
      return typeof value === "string" ? value : "";
    },

    updateModpack: (instanceId) => call<void>("UpdateModpack", instanceId),

    listNBTFiles: async (instanceId: string): Promise<NBTFileEntry[]> =>
      normalizeNBTFiles(await call("ListNBTFiles", instanceId)),

    readNBTFile: async (instanceId: string, relativePath: string): Promise<NBTNode> =>
      normalizeNBTNode(await call("ReadNBTFile", instanceId, relativePath)),

    writeNBTFile: (instanceId, relativePath, root) =>
      call<void>("WriteNBTFile", instanceId, relativePath, root),

    getSystemMemory: async () => normalizeSystemMemory(await call("GetSystemMemory")),

    listJavaRuntimes: async (): Promise<JavaRuntime[]> =>
      normalizeJavaRuntimes(await call("ListJavaRuntimes")),

    installJava: (request: JavaInstallRequest) => call<void>("InstallJava", request),

    cancelJavaInstall: (major) => call<void>("CancelJavaInstall", major),

    addJavaPath: (path) => call<void>("AddJavaPath", path),

    removeJava: (path) => call<void>("RemoveJava", path),

    openJavaFolder: () => call<void>("OpenJavaFolder"),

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

    getDownloadCacheInfo: async (): Promise<DownloadCacheInfo> =>
      normalizeDownloadCacheInfo(await call("GetDownloadCacheInfo")),

    clearDownloadCache: () => call<void>("ClearDownloadCache"),

    openDataDir: () => call<void>("OpenDataDir"),

    openLogsDir: () => call<void>("OpenLogsDir"),

    // 保存对话框：用户取消时返回空串
    async exportLauncherLog(): Promise<string> {
      const value = await call<string>("ExportLauncherLog");
      return typeof value === "string" ? value : "";
    },

    async exportTextFile(content: string, suggestedName: string): Promise<string> {
      const value = await call<string>("ExportTextFile", content, suggestedName);
      return typeof value === "string" ? value : "";
    },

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

    onMicrosoftLogin: eventChannel<MicrosoftLoginEvent>(MICROSOFT_LOGIN_EVENT, (payload) =>
      normalizeMicrosoftLoginEvent(payload),
    ),

    onMicrosoftProgress: eventChannel<MicrosoftLoginProgress>(MICROSOFT_PROGRESS_EVENT, (payload) =>
      normalizeMicrosoftLoginProgress(payload),
    ),

    onLaunchProgress: eventChannel<LaunchProgress>(LAUNCH_PROGRESS_EVENT, (payload) =>
      normalizeLaunchProgress(payload),
    ),

    onLaunchLog: eventChannel<LaunchLogEvent>(LAUNCH_LOG_EVENT, (payload) =>
      normalizeLaunchLog(payload),
    ),

    onLaunchDone: eventChannel<LaunchDone>(LAUNCH_DONE_EVENT, (payload) =>
      normalizeLaunchDone(payload),
    ),

    onLaunchError: eventChannel<LaunchErrorEvent>(LAUNCH_ERROR_EVENT, (payload) =>
      normalizeLaunchError(payload),
    ),

    onJavaProgress: eventChannel<JavaProgress>(JAVA_PROGRESS_EVENT, (payload) =>
      normalizeJavaProgress(payload),
    ),

    onJavaDone: eventChannel<JavaDone>(JAVA_DONE_EVENT, (payload) => normalizeJavaDone(payload)),

    onJavaError: eventChannel<JavaErrorEvent>(JAVA_ERROR_EVENT, (payload) =>
      normalizeJavaError(payload),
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

/** 当前是否运行在桌面壳内（false = 浏览器演示模式）。 */
export const isDesktop = detectWails();

/**
 * 用系统浏览器打开外链。
 *
 * 在 WebView 中直接使用 `<a href>` 会使启动器窗口导航到目标页面而无法返回，
 * 因此一律交由系统浏览器打开：Wails 提供 `BrowserOpenURL`，浏览器模式下退回 `window.open`。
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
