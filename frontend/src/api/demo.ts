/**
 * 演示后端（纯浏览器 `pnpm dev` 用）。
 *
 * 没有 Wails 运行时（`window.go.main.App` 不存在）时，`bridge.ts` 会退回这里：
 * 全部数据在内存里，更新下载与进度用本地定时器模拟。目的是**不装 Go 也能把界面跑起来**，
 * 所以这里不碰网络、不写磁盘。
 */

import {
  BACKGROUND_CUSTOM,
  defaultSettings,
  type Account,
  type Instance,
  type LauncherApi,
  type ReleaseInfo,
  type Settings,
  type Staged,
  type UpdateCheck,
  type UpdateProgress,
} from "./types";

/** 演示用的当前版本号 —— 故意低于演示里的发行版本，好让更新气泡有东西可看。 */
export const DEMO_VERSION = "0.1.0";

/**
 * 演示模式没有系统文件选择框，也就没有 data URL 可给：
 * 挑自定义背景时直接回一张**内置图片的地址**，前端拿到的形态与真实后端一致
 * （一个能塞进 `background-image` 的字符串）。
 */
export const DEMO_CUSTOM_BACKGROUND = "/backgrounds/miyin-smile.jpg";

/** 演示里「已经把图片复制到这里」的那条假路径（真实后端存的是数据目录下的真实文件）。 */
const DEMO_CUSTOM_BACKGROUND_PATH = "C:\\Users\\demo\\AppData\\Roaming\\miyin\\data\\backgrounds\\custom.jpg";

/** 演示用的发行列表：一个正式版 + 一个预发行版，用来验证「默认只收正式版」。 */
export const DEMO_RELEASES: ReleaseInfo[] = [
  {
    version: "0.2.0",
    tag: "v0.2.0",
    published_at: "2026-08-26T10:00:00Z",
    html_url: "https://github.com/SuperQuail/MCMiyin-Launcher/releases/tag/v0.2.0",
    notes: "## 新增\n- 实例管理与下载页骨架\n- 更新检查与自动更新\n\n## 修复\n- 修正自定义指针在标题栏按钮上的热点",
    prerelease: false,
    assets: [
      {
        name: "MCMiyin-Launcher-0.2.0-windows-amd64.zip",
        size: 12 * 1024 * 1024,
        download_url: "https://example.invalid/MCMiyin-Launcher-0.2.0-windows-amd64.zip",
      },
    ],
  },
  {
    version: "0.3.0-beta.1",
    tag: "v0.3.0-beta.1",
    published_at: "2026-09-30T10:00:00Z",
    html_url: "https://github.com/SuperQuail/MCMiyin-Launcher/releases/tag/v0.3.0-beta.1",
    notes: "## 预览\n- 下载与安装引擎（原版）\n- 启动流程（实验）",
    prerelease: true,
    assets: [
      {
        name: "MCMiyin-Launcher-0.3.0-beta.1-windows-amd64.zip",
        size: 13 * 1024 * 1024,
        download_url: "https://example.invalid/MCMiyin-Launcher-0.3.0-beta.1-windows-amd64.zip",
      },
    ],
  },
];

/** 演示用的实例列表。 */
const DEMO_INSTANCES: Instance[] = [
  {
    id: "1.20.1-fabric",
    name: "1.20.1 · 弥音生存",
    version: "1.20.1",
    loader: "fabric",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.20.1-fabric",
    last_played: "2026-12-20T20:11:00Z",
  },
  {
    id: "1.19.2-forge",
    name: "1.19.2 · 暮色森林",
    version: "1.19.2",
    loader: "forge",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.19.2-forge",
    last_played: "2026-12-11T21:30:00Z",
  },
  {
    id: "1.21-neoforge",
    name: "1.21 · 机械动力",
    version: "1.21",
    loader: "neoforge",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.21-neoforge",
  },
  {
    id: "1.20.4-vanilla",
    name: "1.20.4 · 原版",
    version: "1.20.4",
    loader: "vanilla",
    path: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\versions\\1.20.4",
    last_played: "2026-09-02T18:05:00Z",
  },
];

/** 把版本号切成 `核心号 + 预发行标识`；认不出来的一律当 0。 */
function parseVersion(version: string): { core: [number, number, number]; pre: string[] } {
  const cleaned = version.trim().replace(/^v/i, "");
  const [core = "", ...rest] = cleaned.split("-");
  const parts = core.split(".");
  const numbers: [number, number, number] = [
    Number.parseInt(parts[0] ?? "0", 10) || 0,
    Number.parseInt(parts[1] ?? "0", 10) || 0,
    Number.parseInt(parts[2] ?? "0", 10) || 0,
  ];
  const pre = rest.join("-").split(".");
  return { core: numbers, pre: cleaned.includes("-") ? pre : [] };
}

/**
 * 比较两个版本号：`a > b` 返回 1，相等返回 0，`a < b` 返回 -1。
 *
 * 预发行（`0.2.0-beta.1`）小于同号的正式版（`0.2.0`）—— 和 semver 一致。
 */
export function compareVersions(a: string, b: string): number {
  const left = parseVersion(a);
  const right = parseVersion(b);
  for (let index = 0; index < 3; index += 1) {
    if (left.core[index] !== right.core[index]) return left.core[index] > right.core[index] ? 1 : -1;
  }
  if (left.pre.length === 0 && right.pre.length === 0) return 0;
  if (left.pre.length === 0) return 1;
  if (right.pre.length === 0) return -1;
  for (let index = 0; index < Math.max(left.pre.length, right.pre.length); index += 1) {
    const one = left.pre[index];
    const two = right.pre[index];
    if (one === undefined) return -1;
    if (two === undefined) return 1;
    const oneNumber = /^\d+$/.test(one);
    const twoNumber = /^\d+$/.test(two);
    if (oneNumber && twoNumber) {
      const delta = Number(one) - Number(two);
      if (delta !== 0) return delta > 0 ? 1 : -1;
      continue;
    }
    if (one !== two) return one > two ? 1 : -1;
  }
  return 0;
}

/**
 * 在发行列表里挑出「该收的那一个」。
 *
 * **默认只看正式版**：`includePrerelease` 为 false 时，`prerelease: true` 的条目直接筛掉
 * —— 这是设置页「接收预发行版本」开关默认关闭时的行为。
 */
export function selectLatestRelease(
  releases: ReleaseInfo[],
  includePrerelease: boolean,
): ReleaseInfo | null {
  let best: ReleaseInfo | null = null;
  for (const release of releases) {
    if (release.prerelease && !includePrerelease) continue;
    if (!best || compareVersions(release.version, best.version) > 0) best = release;
  }
  return best;
}

/** 演示用的离线 UUID：够像就行（真 UUID 由 Go 侧的 `MD5("OfflinePlayer:" + name)` 算）。 */
function demoUuid(name: string): string {
  let hash = 0x811c9dc5;
  const hex: string[] = [];
  for (let round = 0; round < 4; round += 1) {
    for (let index = 0; index < name.length; index += 1) {
      hash = (hash ^ (name.charCodeAt(index) + round)) >>> 0;
      hash = Math.imul(hash, 0x01000193) >>> 0;
    }
    hex.push(hash.toString(16).padStart(8, "0"));
  }
  const digits = hex.join("");
  return [
    digits.slice(0, 8),
    digits.slice(8, 12),
    "3" + digits.slice(13, 16),
    "9" + digits.slice(17, 20),
    digits.slice(20, 32),
  ].join("-");
}

/** 演示后端：数据全在内存，定时器模拟下载进度。 */
export function createDemoApi(): LauncherApi {
  let version = DEMO_VERSION;
  let settings: Settings = {
    ...defaultSettings(),
    game_dir: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft",
    java_path: "C:\\Program Files\\Java\\jdk-21\\bin\\javaw.exe",
    max_memory_mb: 4096,
    selected_instance: DEMO_INSTANCES[0].id,
    selected_account: "offline:miyin",
  };

  let instances: Instance[] = DEMO_INSTANCES.map((item) => ({ ...item }));
  let accounts: Account[] = [
    {
      id: "offline:miyin",
      type: "offline",
      name: "Miyin",
      uuid: demoUuid("Miyin"),
      selected: true,
    },
  ];

  /** 演示里的自定义背景（图片地址）；没挑过就是空串。 */
  let customBackground = "";

  const logHandlers = new Set<(message: string) => void>();
  const progressHandlers = new Set<(progress: UpdateProgress) => void>();

  function emitLog(message: string): void {
    for (const handler of logHandlers) handler(message);
  }

  function emitProgress(progress: UpdateProgress): void {
    for (const handler of progressHandlers) handler(progress);
  }

  function isSelected(account: Account): boolean {
    return account.id === settings.selected_account;
  }

  return {
    mode: "demo",

    async getVersion() {
      return version;
    },

    async checkUpdate(): Promise<UpdateCheck> {
      emitLog("（演示模式）检查更新…");
      const latest = selectLatestRelease(DEMO_RELEASES, settings.network.receive_prerelease_updates);
      const available = latest ? compareVersions(latest.version, version) > 0 : false;
      emitLog(
        latest
          ? "（演示模式）发现 " + latest.version + (available ? "，可更新" : "，已是最新")
          : "（演示模式）没有可用的版本",
      );
      return { current: version, latest, available, via: "demo" };
    },

    downloadUpdate(target: string): Promise<Staged> {
      const release = DEMO_RELEASES.find((item) => item.version === target) ?? DEMO_RELEASES[0];
      const total = release.assets[0]?.size ?? 8 * 1024 * 1024;
      const steps = 12;

      return new Promise((resolve) => {
        let step = 0;
        emitLog("（演示模式）开始下载 " + release.version);
        emitProgress({ done: 0, total });
        const timer = setInterval(() => {
          step += 1;
          const done = Math.min(total, Math.round((total * step) / steps));
          emitProgress({ done, total });
          if (step >= steps) {
            clearInterval(timer);
            emitLog("（演示模式）下载完成");
            resolve({
              version: release.version,
              archive: "C:\\Users\\demo\\AppData\\Local\\Temp\\Miyin\\update.zip",
              root: "C:\\Users\\demo\\AppData\\Local\\Temp\\Miyin\\staged",
              executable: "MCMiyin-Launcher.exe",
              extras: ["README.md"],
              url: release.assets[0]?.download_url ?? "",
              bytes: total,
            });
          }
        }, 120);
      });
    },

    async applyUpdate() {
      emitLog("（演示模式）重启并安装更新");
    },

    async getSettings() {
      return { ...settings, network: { ...settings.network } };
    },

    async saveSettings(next: Settings) {
      settings = { ...next, network: { ...next.network } };
      accounts = accounts.map((account) => ({ ...account, selected: isSelected(account) }));
    },

    async pickCustomBackground() {
      emitLog("（演示模式）已选择自定义背景");
      customBackground = DEMO_CUSTOM_BACKGROUND;
      // 真实后端在这一步会把 background 设成 custom 并把复制后的路径写进配置
      settings = {
        ...settings,
        background: BACKGROUND_CUSTOM,
        custom_background: DEMO_CUSTOM_BACKGROUND_PATH,
      };
      return customBackground;
    },

    async loadCustomBackground() {
      return customBackground;
    },

    async listInstances() {
      return instances.map((item) => ({ ...item }));
    },

    async listAccounts() {
      return accounts.map((account) => ({ ...account, selected: isSelected(account) }));
    },

    async addOfflineAccount(name) {
      const trimmed = name.trim();
      if (!trimmed) throw new Error("账号名不能为空");
      if (accounts.some((account) => account.type === "offline" && account.name === trimmed)) {
        throw new Error("账号名已存在");
      }
      const account: Account = {
        id: "offline:" + trimmed.toLowerCase(),
        type: "offline",
        name: trimmed,
        uuid: demoUuid(trimmed),
      };
      accounts = [...accounts, account];
      if (!settings.selected_account) settings = { ...settings, selected_account: account.id };
      return { ...account, selected: isSelected(account) };
    },

    async removeAccount(id) {
      accounts = accounts.filter((account) => account.id !== id);
      if (settings.selected_account === id) {
        settings = { ...settings, selected_account: accounts[0]?.id ?? "" };
      }
    },

    async selectAccount(id) {
      if (!accounts.some((account) => account.id === id)) throw new Error("账号不存在");
      settings = { ...settings, selected_account: id };
      accounts = accounts.map((account) => ({ ...account, selected: isSelected(account) }));
    },

    onUpdateLog(handler) {
      logHandlers.add(handler);
      return () => logHandlers.delete(handler);
    },

    onUpdateProgress(handler) {
      progressHandlers.add(handler);
      return () => progressHandlers.delete(handler);
    },

    // 演示模式没有窗口可管：这几个都是空操作，界面照常显示按钮。
    windowMinimise() {},
    windowToggleMaximise() {},
    windowQuit() {},
    windowIsMaximised() {
      return false;
    },
  };
}
