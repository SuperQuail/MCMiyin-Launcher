import { describe, expect, it, vi } from "vitest";

import { BACKGROUND_POOL, pickRandomBackgroundId, backgroundUrl, BACKGROUND_POOL_SIZE } from "./art";
import {
  compareVersions,
  createDemoApi,
  demoAuthServers,
  demoJavaRuntimes,
  demoLaunchLines,
  demoLaunchPrepare,
  demoModpackPreview,
  demoReleases,
  DEMO_GAME_VERSIONS,
  DEMO_AUTHLIB_PROFILES,
  DEMO_AUTHLIB_TICKET,
  DEMO_JAVA_MAX_AVAILABLE,
  DEMO_MICROSOFT_ACCOUNT_NAME,
  DEMO_MICROSOFT_BROWSER_LOGIN,
  DEMO_MICROSOFT_DEVICE_LOGIN,
  DEMO_MICROSOFT_LOGIN_MS,
  DEMO_MICROSOFT_PROGRESS_MS,
  DEMO_MODPACK_PATH,
  selectLatestRelease,
} from "./demo";
import { fileNameFromPath, fileNameFromUrl, isHttpUrl } from "./download";
import { installerOptions, optifineOptions } from "./installers";
import { instanceSubtitle } from "./instances";
import { shouldOpenCrash } from "./launch";
import {
  BACKGROUND_CUSTOM,
  BACKGROUND_RANDOM,
  BACKGROUND_POOL_IDS,
  DEFAULT_DOWNLOAD_SETTINGS,
  DEFAULT_GAME_FILTER,
  defaultSettings,
  gameDirInputValue,
  isDefaultGameDir,
  joinJvmArgs,
  normalizeGameDirInput,
  normalizeSystemMemory,
  normalizeBackground,
  normalizeDownload,
  normalizeGameFilter,
  normalizeGameVersion,
  normalizeInstanceSettings,
  normalizeJavaRuntimes,
  normalizeLaunchSettings,
  normalizeNBTFiles,
  normalizeQuickPlayType,
  normalizeSettings,
  normalizeWorldBackups,
  splitJvmArgs,
  type DownloadTask,
  type InstallDone,
  type InstallProgress,
  type JavaDone,
  type JavaErrorEvent,
  type JavaProgress,
  type LaunchDone,
  type LaunchLogEvent,
  type LaunchProgress,
  type MicrosoftLoginEvent,
  type MicrosoftLoginProgress,
} from "./types";
import { filterGameVersions, matchesGameFilter } from "./versions";

describe("版本比较", () => {
  it("按数值比较，不按字符串比较", () => {
    expect(compareVersions("0.10.0", "0.2.0")).toBe(1);
    expect(compareVersions("0.2.0", "0.2.0")).toBe(0);
    expect(compareVersions("v0.2.0", "0.2.0")).toBe(0);
    expect(compareVersions("1.0.0", "0.99.99")).toBe(1);
  });

  it("预发行小于同号正式版，预发行之间按标识比较", () => {
    expect(compareVersions("0.2.0-beta.1", "0.2.0")).toBe(-1);
    expect(compareVersions("0.2.0", "0.2.0-beta.1")).toBe(1);
    expect(compareVersions("0.3.0-beta.1", "0.3.0-beta.2")).toBe(-1);
    expect(compareVersions("0.3.0-beta.10", "0.3.0-beta.2")).toBe(1);
    expect(compareVersions("0.3.0-alpha", "0.3.0-beta")).toBe(-1);
  });
});

describe("更新通道过滤", () => {
  it("默认只选正式版：过滤掉预发行版本", () => {
    const latest = selectLatestRelease(demoReleases(), false);
    expect(latest?.version).toBe("0.2.0");
    expect(latest?.prerelease).toBe(false);
  });

  it("开启预发行后才会选到 beta", () => {
    const latest = selectLatestRelease(demoReleases(), true);
    expect(latest?.version).toBe("0.3.0-beta.1");
    expect(latest?.prerelease).toBe(true);
  });

  it("没有可用版本时返回 null", () => {
    expect(selectLatestRelease([], false)).toBeNull();
  });
});

describe("演示后端", () => {
  it("默认设置里：接收预发行是关的、自定义指针是开的、背景是随机", () => {
    const settings = defaultSettings();
    expect(settings.network.receive_prerelease_updates).toBe(false);
    expect(settings.network.use_mirrors).toBe(true);
    expect(settings.custom_cursor).toBe(true);
    expect(settings.theme).toBe("dark");
    expect(settings.background).toBe(BACKGROUND_RANDOM);
    expect(settings.dialog_opacity).toBe(80);
  });

  it("checkUpdate 默认只报正式版", async () => {
    const api = createDemoApi();
    const result = await api.checkUpdate();

    expect(result.current).toBe("0.1.0");
    expect(result.available).toBe(true);
    expect(result.latest?.version).toBe("0.2.0");
    expect(result.latest?.prerelease).toBe(false);
    expect(result.via).toBe("demo");
  });

  it("在设置里打开预发行后，checkUpdate 才会报 beta", async () => {
    const api = createDemoApi();
    const settings = await api.getSettings();
    await api.saveSettings({
      ...settings,
      network: { ...settings.network, receive_prerelease_updates: true },
    });

    const result = await api.checkUpdate();
    expect(result.latest?.version).toBe("0.3.0-beta.1");
    expect(result.latest?.prerelease).toBe(true);

    // 再关掉就该回到正式版
    await api.saveSettings({
      ...settings,
      network: { ...settings.network, receive_prerelease_updates: false },
    });
    expect((await api.checkUpdate()).latest?.version).toBe("0.2.0");
  });

  it("离线账号：创建 / 切换 / 删除", async () => {
    const api = createDemoApi();
    const before = await api.listAccounts();
    expect(before).toHaveLength(1);
    expect(before[0].selected).toBe(true);

    const created = await api.addOfflineAccount("Steve");
    expect(created.type).toBe("offline");
    expect(created.name).toBe("Steve");
    expect(created.uuid).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-3[0-9a-f]{3}-9[0-9a-f]{3}-[0-9a-f]{12}$/);

    await api.selectAccount(created.id);
    const afterSelect = await api.listAccounts();
    expect(afterSelect.find((item) => item.id === created.id)?.selected).toBe(true);
    expect(afterSelect.filter((item) => item.selected)).toHaveLength(1);

    await api.removeAccount(created.id);
    expect((await api.listAccounts()).some((item) => item.id === created.id)).toBe(false);

    await expect(api.addOfflineAccount("   ")).rejects.toThrow();
  });

  it("账号头像：演示账号返回 data URI，结果稳定，未知账号报错", async () => {
    const api = createDemoApi();
    const [first] = await api.listAccounts();

    const avatar = await api.getAccountAvatar(first.id);
    expect(avatar.startsWith("data:image/")).toBe(true);
    expect(avatar.length).toBeGreaterThan(64);
    // 同一账号的头像固定，不会每次读取都变
    expect(await api.getAccountAvatar(first.id)).toBe(avatar);

    const second = await api.addOfflineAccount("Steve");
    const other = await api.getAccountAvatar(second.id);
    expect(other.startsWith("data:image/")).toBe(true);
    expect(other).not.toBe(avatar);

    await expect(api.getAccountAvatar("offline:nobody")).rejects.toThrow();
  });

  it("示例数据里的实例列表不为空，且 id 唯一", async () => {
    const api = createDemoApi();
    const instances = await api.listInstances();
    expect(instances.length).toBeGreaterThan(0);
    expect(new Set(instances.map((item) => item.id)).size).toBe(instances.length);
  });

  it("自定义背景：未选择时读出空串，选择后返回内置图片且背景切换为 custom", async () => {
    const api = createDemoApi();
    // 未选择时读不到内容，也不应报错
    expect(await api.loadCustomBackground()).toBe("");

    const url = await api.pickCustomBackground();
    expect(url).not.toBe("");
    expect(await api.loadCustomBackground()).toBe(url);

    const settings = await api.getSettings();
    expect(settings.background).toBe(BACKGROUND_CUSTOM);
    expect(settings.custom_background).toContain("custom");
  });
});

describe("背景池", () => {
  it("池里有 10 张：3 张弥音插画 + 3 张 HMCL 壁纸 + 4 张忘却的旋律", () => {
    expect(BACKGROUND_POOL_SIZE).toBe(10);
    expect(BACKGROUND_POOL).toHaveLength(BACKGROUND_POOL_IDS.length);
    expect(BACKGROUND_POOL.filter((item) => item.id.startsWith("miyin-"))).toHaveLength(3);
    expect(BACKGROUND_POOL.filter((item) => item.id.startsWith("wallpaper-"))).toHaveLength(3);
    expect(BACKGROUND_POOL.filter((item) => item.id.startsWith("melody-"))).toHaveLength(4);
  });

  it("每张图都有唯一 id 与地址，地址指向已打包的图片", () => {
    const ids = BACKGROUND_POOL.map((item) => item.id);
    expect(new Set(ids).size).toBe(ids.length);
    for (const item of BACKGROUND_POOL) {
      expect(item.url.startsWith("/")).toBe(true);
      expect(item.url).toMatch(/\.(jpg|png|webp)$/);
      expect(backgroundUrl(item.id)).toBe(item.url);
    }
  });

  it("随机选出的背景始终在池内，并避开「当前这一张」", () => {
    const current = BACKGROUND_POOL[0].id;
    // 始终返回 0 的「随机数」：避开当前这一张后应落到池中的下一张
    expect(pickRandomBackgroundId(current, () => 0)).toBe(BACKGROUND_POOL[1].id);
    expect(pickRandomBackgroundId(current, () => 0.999)).toBe(BACKGROUND_POOL[9].id);
    expect(BACKGROUND_POOL_IDS).toContain(pickRandomBackgroundId());
    // 不传排除项时按随机数落在池里
    expect(pickRandomBackgroundId(undefined, () => 0.5)).toBe(BACKGROUND_POOL[5].id);
  });

  it("归一化：识别 background 池内的值，旧值与非法值回退到 random", () => {
    expect(normalizeBackground("miyin-snow")).toBe("miyin-snow");
    expect(normalizeBackground("MELODY-3")).toBe("melody-3");
    expect(normalizeBackground("custom")).toBe("custom");
    expect(normalizeBackground("miyin")).toBe("miyin");
    // 旧版本的 backdrop / 其它乱填值一律回到默认的随机
    expect(normalizeBackground("backdrop")).toBe(BACKGROUND_RANDOM);
    expect(normalizeBackground("")).toBe(BACKGROUND_RANDOM);
    expect(normalizeBackground(undefined)).toBe(BACKGROUND_RANDOM);
    expect(normalizeSettings({ background: "backdrop" }).background).toBe(BACKGROUND_RANDOM);
    expect(normalizeSettings({ background: "melody-2" }).background).toBe("melody-2");
  });

  it("归一化时把 theme 强行拉回 dark（界面只做夜间调色）", () => {
    expect(normalizeSettings({ theme: "light" }).theme).toBe("dark");
  });
});

describe("设置兜底", () => {
  it("后端字段缺失时补齐缺省值，坏值不往下传", () => {
    const settings = normalizeSettings({ theme: "nonsense", network: { proxy_mode: "weird" } });
    expect(settings.theme).toBe("dark");
    expect(settings.custom_cursor).toBe(true);
    expect(settings.network.proxy_mode).toBe("auto");
    expect(settings.network.receive_prerelease_updates).toBe(false);
    expect(settings.max_memory_mb).toBe(2048);
    expect(settings.auto_memory).toBe(true);
  });

  it("全局内存默认自动分配，非布尔值回退为 true", () => {
    expect(defaultSettings().auto_memory).toBe(true);
    expect(normalizeSettings({ auto_memory: false }).auto_memory).toBe(false);
    expect(normalizeSettings({ auto_memory: "yes" }).auto_memory).toBe(true);
    expect(normalizeSettings({ auto_memory: null }).auto_memory).toBe(true);
  });

  it("null / 非对象一律退回缺省设置", () => {
    expect(normalizeSettings(null).theme).toBe("dark");
    expect(normalizeSettings(undefined).network.use_mirrors).toBe(true);
  });

  it("弹窗不透明度缺省 80，越界钳制，非法值回退", () => {
    expect(normalizeSettings({}).dialog_opacity).toBe(80);
    expect(normalizeSettings({ dialog_opacity: 65 }).dialog_opacity).toBe(65);
    expect(normalizeSettings({ dialog_opacity: 150 }).dialog_opacity).toBe(100);
    expect(normalizeSettings({ dialog_opacity: 20 }).dialog_opacity).toBe(50);
    expect(normalizeSettings({ dialog_opacity: 0 }).dialog_opacity).toBe(80);
    expect(normalizeSettings({ dialog_opacity: "nonsense" }).dialog_opacity).toBe(80);
  });
});

describe("下载设置归一化", () => {
  it("缺省值与 Go 侧一致", () => {
    const download = defaultSettings().download;
    expect(download).toEqual(DEFAULT_DOWNLOAD_SETTINGS);
    expect(download).toEqual({
      enabled: true,
      threads: 8,
      chunk_size: 2 * 1024 * 1024,
      retries: 3,
      game_filter: "release",
    });
  });

  it("越界钳制，无法识别的值回退到缺省值", () => {
    expect(normalizeDownload({ threads: 999 }).threads).toBe(32);
    expect(normalizeDownload({ threads: 0 }).threads).toBe(1);
    expect(normalizeDownload({ chunk_size: 1 }).chunk_size).toBe(256 * 1024);
    expect(normalizeDownload({ chunk_size: 1024 * 1024 * 1024 }).chunk_size).toBe(32 * 1024 * 1024);
    expect(normalizeDownload({ retries: -5 }).retries).toBe(0);
    expect(normalizeDownload({ retries: 99 }).retries).toBe(10);
    expect(normalizeDownload({ threads: "abc" }).threads).toBe(8);
    expect(normalizeDownload({ enabled: false }).enabled).toBe(false);
    expect(normalizeDownload(undefined)).toEqual(DEFAULT_DOWNLOAD_SETTINGS);
  });

  it("整份设置里缺 download 时补缺省值，坏值不往下传", () => {
    expect(normalizeSettings({}).download).toEqual(DEFAULT_DOWNLOAD_SETTINGS);
    expect(normalizeSettings({ download: { threads: 64, retries: 42 } }).download).toMatchObject({
      threads: 32,
      retries: 10,
    });
    expect(normalizeSettings(null).download).toEqual(DEFAULT_DOWNLOAD_SETTINGS);
  });

  it("game_filter：默认正式版，非法值回退，五档都能存下来", () => {
    expect(defaultSettings().download.game_filter).toBe(DEFAULT_GAME_FILTER);
    expect(DEFAULT_GAME_FILTER).toBe("release");
    expect(normalizeDownload({}).game_filter).toBe("release");
    expect(normalizeDownload({ game_filter: "nonsense" }).game_filter).toBe("release");
    expect(normalizeDownload({ game_filter: 3 }).game_filter).toBe("release");
    for (const filter of ["all", "release", "snapshot", "april_fools", "old"]) {
      expect(normalizeDownload({ game_filter: filter }).game_filter).toBe(filter);
      expect(normalizeGameFilter(filter)).toBe(filter);
    }
    expect(normalizeSettings({ download: { game_filter: "old" } }).download.game_filter).toBe("old");
    expect(normalizeSettings({ download: { game_filter: "beta" } }).download.game_filter).toBe(
      "release",
    );
  });

  it("demo 后端能存下并读回 game_filter", async () => {
    const api = createDemoApi();
    const settings = await api.getSettings();
    expect(settings.download.game_filter).toBe("release");

    await api.saveSettings({
      ...settings,
      download: { ...settings.download, game_filter: "april_fools" },
    });
    expect((await api.getSettings()).download.game_filter).toBe("april_fools");
  });
});

describe("版本类型筛选（下载页游戏 tab）", () => {
  it("示例清单里四种 kind 都有，愚人节与旧版分开", () => {
    const kinds = new Set(DEMO_GAME_VERSIONS.map((item) => item.kind));
    expect(kinds).toEqual(new Set(["release", "snapshot", "april_fools", "old"]));
    // 愚人节那条是快照，但不该被算进「快照」档
    const april = DEMO_GAME_VERSIONS.filter((item) => item.kind === "april_fools");
    expect(april).toHaveLength(1);
    expect(april[0].type).toBe("snapshot");
    // 旧版 = old_beta 与 old_alpha，都归到 old
    const old = DEMO_GAME_VERSIONS.filter((item) => item.kind === "old");
    expect(old.map((item) => item.type).sort()).toEqual(["old_alpha", "old_beta"]);
    expect(DEMO_GAME_VERSIONS.filter((item) => item.kind === "release").length).toBeGreaterThan(1);
    expect(DEMO_GAME_VERSIONS.filter((item) => item.kind === "snapshot")).toHaveLength(1);
  });

  it("五档筛选各自只留下对应 kind", () => {
    const ids = (filter: Parameters<typeof filterGameVersions>[1]) =>
      filterGameVersions(DEMO_GAME_VERSIONS, filter, "").map((item) => item.id);

    expect(ids("all")).toHaveLength(DEMO_GAME_VERSIONS.length);
    expect(ids("release")).toEqual(["1.21.4", "1.21.3", "1.20.1"]);
    expect(ids("snapshot")).toEqual(["24w46a"]);
    expect(ids("april_fools")).toEqual(["25w14craftmine"]);
    expect(ids("old")).toEqual(["b1.7.3", "a1.2.6"]);

    expect(matchesGameFilter("april_fools", "snapshot")).toBe(false);
    expect(matchesGameFilter("april_fools", "all")).toBe(true);
  });

  it("名称搜索不区分大小写，按版本 id 子串过滤，并与类型叠加", () => {
    const search = (query: string) =>
      filterGameVersions(DEMO_GAME_VERSIONS, "all", query).map((item) => item.id);

    expect(search("1.21")).toEqual(["1.21.4", "1.21.3"]);
    expect(search("24W")).toEqual(["24w46a"]);
    expect(search("  CRAFT  ")).toEqual(["25w14craftmine"]);
    expect(search("")).toHaveLength(DEMO_GAME_VERSIONS.length);
    expect(search("不存在的版本")).toEqual([]);

    // 类型 + 搜索叠加：正式版里搜 1.21 → 只剩正式版
    expect(
      filterGameVersions(DEMO_GAME_VERSIONS, "release", "1.21").map((item) => item.id),
    ).toEqual(["1.21.4", "1.21.3"]);
    // 快照档里搜 1.21 → 空（愚人节那条不算快照）
    expect(filterGameVersions(DEMO_GAME_VERSIONS, "snapshot", "1.21")).toEqual([]);
  });

  it("后端没给 kind 时按 type 兜底推断", () => {
    expect(normalizeGameVersion({ id: "1.20.1", type: "release" }).kind).toBe("release");
    expect(normalizeGameVersion({ id: "24w46a", type: "snapshot" }).kind).toBe("snapshot");
    expect(normalizeGameVersion({ id: "b1.7.3", type: "old_beta" }).kind).toBe("old");
    expect(normalizeGameVersion({ id: "a1.2.6", type: "old_alpha" }).kind).toBe("old");
    // 后端明确给了 kind 就听后端的
    expect(
      normalizeGameVersion({ id: "25w14craftmine", type: "snapshot", kind: "april_fools" }).kind,
    ).toBe("april_fools");
    expect(normalizeGameVersion({ id: "x", type: "release", kind: "nope" }).kind).toBe("release");
  });

  it("regex: 前缀按正则匹配，正则非法时忽略搜索条件", () => {
    const search = (query: string) =>
      filterGameVersions(DEMO_GAME_VERSIONS, "all", query).map((item) => item.id);

    expect(search("regex:^1\\.21\\.[34]$")).toEqual(["1.21.4", "1.21.3"]);
    expect(search("regex:^[ab]\\d")).toEqual(["b1.7.3", "a1.2.6"]);
    // 正则非法：与 HMCL 一样只忽略搜索，不把列表清空
    expect(search("regex:(")).toHaveLength(DEMO_GAME_VERSIONS.length);
  });
});

describe("Java 虚拟机参数文本", () => {
  it("按空白拆成参数数组，空输入得到空数组", () => {
    expect(splitJvmArgs("")).toEqual([]);
    expect(splitJvmArgs("   ")).toEqual([]);
    expect(splitJvmArgs("-XX:+UseG1GC -Xss1M")).toEqual(["-XX:+UseG1GC", "-Xss1M"]);
  });

  it("双引号内的空白留在同一个参数里，引号本身不进结果", () => {
    expect(splitJvmArgs('-Dname="My Game" -Xmx2G')).toEqual(["-Dname=My Game", "-Xmx2G"]);
  });

  it("与 joinJvmArgs 互为逆操作（含空白的参数补引号）", () => {
    const args = ["-Dname=My Game", "-Xmx2G"];
    expect(joinJvmArgs(args)).toBe('"-Dname=My Game" -Xmx2G');
    expect(splitJvmArgs(joinJvmArgs(args))).toEqual(args);
    expect(joinJvmArgs(["-XX:+UseG1GC"])).toBe("-XX:+UseG1GC");
    expect(joinJvmArgs([])).toBe("");
  });
});

describe("下载链接助手", () => {
  it("只认 http / https", () => {
    expect(isHttpUrl("https://example.com/file.zip")).toBe(true);
    expect(isHttpUrl("  http://example.com/a ")).toBe(true);
    expect(isHttpUrl("ftp://example.com/file.zip")).toBe(false);
    expect(isHttpUrl("file:///C:/file.zip")).toBe(false);
    expect(isHttpUrl("example.com/file.zip")).toBe(false);
    expect(isHttpUrl("")).toBe(false);
  });

  it("从链接推断文件名，无法推断时使用兜底名", () => {
    expect(fileNameFromUrl("https://example.com/path/file.zip")).toBe("file.zip");
    expect(fileNameFromUrl("https://example.com/a/b%20c.jar?token=1")).toBe("b c.jar");
    expect(fileNameFromUrl("https://example.com/dir/")).toBe("download.bin");
    expect(fileNameFromUrl("https://example.com/dir/", "custom.bin")).toBe("custom.bin");
    expect(fileNameFromUrl("not a url", "custom.bin")).toBe("custom.bin");
  });

  it("从本地路径里取文件名", () => {
    expect(fileNameFromPath("C:\\Users\\demo\\Downloads\\file.zip")).toBe("file.zip");
    expect(fileNameFromPath("/home/demo/file.zip")).toBe("file.zip");
    expect(fileNameFromPath("")).toBe("");
  });
});

describe("演示后端：版本清单与安装", () => {
  it("版本清单里有正式版 / 快照 / 旧版", async () => {
    const api = createDemoApi();
    const manifest = await api.listGameVersions();

    expect(manifest.versions.length).toBeGreaterThan(0);
    expect(manifest.versions.some((item) => item.type === "release")).toBe(true);
    expect(manifest.versions.some((item) => item.type === "snapshot")).toBe(true);
    expect(manifest.versions.some((item) => item.type === "old_beta")).toBe(true);
    expect(manifest.latest.release).toBeTruthy();
    expect(manifest.latest.snapshot).toBeTruthy();
  });

  it("安装：阶段依次推进，完成后推 install:done 并把版本记进实例列表", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const stages: string[] = [];
      const totals: number[] = [];
      let doneVersion = "";

      api.onInstallProgress((progress) => {
        stages.push(progress.stage);
        totals.push(progress.total);
      });
      api.onInstallDone((event) => {
        doneVersion = event.version;
      });

      await api.installVersion("1.21.4");
      // 第一帧立刻推出去，界面不用等定时器
      expect(stages[0]).toBe("manifest");

      // 同一时间只允许一个安装任务
      await expect(api.installVersion("1.20.1")).rejects.toThrow();

      await vi.advanceTimersByTimeAsync(5000);

      expect(stages).toContain("client");
      expect(stages).toContain("libraries");
      expect(stages).toContain("assets");
      expect(stages[stages.length - 1]).toBe("done");
      // 有 total 为 0 的阶段（进度条走不确定态）
      expect(totals.some((total) => total === 0)).toBe(true);
      expect(totals.some((total) => total > 0)).toBe(true);
      expect(doneVersion).toBe("1.21.4");

      const instances = await api.listInstances();
      expect(instances.some((item) => item.id === "vanilla-1.21.4")).toBe(true);

      // 装完之后又能开下一个任务
      await expect(api.installVersion("1.20.1")).resolves.toBeUndefined();
    } finally {
      vi.useRealTimers();
    }
  });

  it("安装进度事件带 bytes_done / bytes_total / speed", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const events: InstallProgress[] = [];
      api.onInstallProgress((progress) => events.push(progress));

      await api.installVersion("1.21.4");
      await vi.advanceTimersByTimeAsync(5000);

      expect(events.length).toBeGreaterThan(0);
      const last = events[events.length - 1];
      expect(last.stage).toBe("done");
      // 收尾时累计字节走满，速度归零
      expect(last.bytes_total).toBeGreaterThan(0);
      expect(last.bytes_done).toBe(last.bytes_total);
      expect(last.speed).toBe(0);

      // 下载阶段有速度（约 3 MiB/s），不下载的阶段是 0
      const client = events.filter((item) => item.stage === "client");
      expect(client.length).toBeGreaterThan(0);
      expect(client.every((item) => item.speed > 0)).toBe(true);
      expect(client[client.length - 1].speed).toBeGreaterThan(2 * 1024 * 1024);
      expect(events.filter((item) => item.stage === "manifest").every((item) => item.speed === 0)).toBe(
        true,
      );
      expect(events.filter((item) => item.stage === "natives").every((item) => item.speed === 0)).toBe(
        true,
      );

      // client 阶段的 done/total 是字节；累计字节单调不减
      expect(client[client.length - 1].total).toBeGreaterThan(1024 * 1024);
      for (let index = 1; index < events.length; index += 1) {
        expect(events[index].bytes_done).toBeGreaterThanOrEqual(events[index - 1].bytes_done);
        expect(events[index].bytes_total).toBe(events[0].bytes_total);
      }
    } finally {
      vi.useRealTimers();
    }
  });

  it("取消安装：推送 install:canceled、停止定时器，之后可以再次安装", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const stages: string[] = [];
      const canceled: string[] = [];
      let doneVersion = "";

      api.onInstallProgress((progress) => stages.push(progress.stage));
      api.onInstallCanceled((event) => canceled.push(event.version));
      api.onInstallDone((event) => {
        doneVersion = event.version;
      });

      await api.installVersion("1.21.4");
      await vi.advanceTimersByTimeAsync(200);
      expect(stages.length).toBeGreaterThan(0);

      await api.cancelInstall();
      expect(canceled).toEqual(["1.21.4"]);

      // 取消后定时器不再推进：既不推进度也不再推 done
      const after = stages.length;
      await vi.advanceTimersByTimeAsync(5000);
      expect(stages.length).toBe(after);
      expect(doneVersion).toBe("");
      // 取消掉的安装不会把版本记进实例列表
      expect((await api.listInstances()).some((item) => item.id === "vanilla-1.21.4")).toBe(false);

      // 取消后可以立刻再开一个安装任务
      await expect(api.installVersion("1.20.1")).resolves.toBeUndefined();
      await vi.advanceTimersByTimeAsync(5000);
      expect(doneVersion).toBe("1.20.1");
      expect((await api.listInstances()).some((item) => item.id === "vanilla-1.20.1")).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it("没有安装任务时取消会报错", async () => {
    const api = createDemoApi();
    await expect(api.cancelInstall()).rejects.toThrow();

    // 装完之后再取消也算「没有任务」
    vi.useFakeTimers();
    try {
      await api.installVersion("1.21.4");
      await vi.advanceTimersByTimeAsync(5000);
      await expect(api.cancelInstall()).rejects.toThrow();
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("演示后端：下载任务", () => {
  /** 取当前任务表里某个 id 的那一条。 */
  async function taskOf(api: ReturnType<typeof createDemoApi>, id: string): Promise<DownloadTask> {
    const list = await api.listDownloads();
    const task = list.find((item) => item.id === id);
    if (!task) throw new Error("任务不存在：" + id);
    return task;
  }

  it("自定义链接：文件名从链接推，保存路径来自对话框", async () => {
    const api = createDemoApi();
    const dest = await api.pickDownloadFile("file.zip");
    expect(dest).toContain("file.zip");

    const task = await api.addCustomDownload("https://example.com/files/file.zip", dest);
    expect(task.name).toBe("file.zip");
    expect(task.destination).toBe(dest);
    expect(task.status).toBe("running");
    expect(task.total).toBeGreaterThan(0);
    expect((await api.listDownloads()).map((item) => item.id)).toContain(task.id);
  });

  it("暂停 / 继续 / 重新下载 / 取消 / 移除的状态流转", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const seen: string[] = [];
      api.onDownloadUpdate((task) => seen.push(task.status));

      const created = await api.addCustomDownload(
        "https://example.com/files/pack.zip",
        "C:\\Users\\demo\\Downloads\\pack.zip",
      );
      // pending → running 都会推一次
      expect(seen.slice(0, 2)).toEqual(["pending", "running"]);

      await vi.advanceTimersByTimeAsync(140 * 3);
      const progressed = await taskOf(api, created.id);
      expect(progressed.done).toBeGreaterThan(0);
      expect(progressed.done).toBeLessThan(progressed.total);

      // 暂停之后不再前进
      await api.pauseDownload(created.id);
      const paused = await taskOf(api, created.id);
      expect(paused.status).toBe("paused");
      await vi.advanceTimersByTimeAsync(140 * 5);
      expect((await taskOf(api, created.id)).done).toBe(paused.done);

      // 继续：接着走
      await api.resumeDownload(created.id);
      expect((await taskOf(api, created.id)).status).toBe("running");
      await vi.advanceTimersByTimeAsync(140 * 3);
      expect((await taskOf(api, created.id)).done).toBeGreaterThan(paused.done);

      // 重新下载：归零重来
      await api.redownloadDownload(created.id);
      const restarted = await taskOf(api, created.id);
      expect(restarted.done).toBe(0);
      expect(restarted.status).toBe("running");

      // 取消：停在原处
      await api.cancelDownload(created.id);
      const canceled = await taskOf(api, created.id);
      expect(canceled.status).toBe("canceled");
      await vi.advanceTimersByTimeAsync(140 * 5);
      expect((await taskOf(api, created.id)).done).toBe(canceled.done);

      // 取消之后仍可重新下载并运行至完成
      await api.redownloadDownload(created.id);
      await vi.advanceTimersByTimeAsync(140 * 40);
      const completed = await taskOf(api, created.id);
      expect(completed.status).toBe("completed");
      expect(completed.done).toBe(completed.total);

      // 移除
      await api.removeDownload(created.id);
      expect((await api.listDownloads()).some((item) => item.id === created.id)).toBe(false);

      // 找不到的任务要报错
      await expect(api.pauseDownload("nope")).rejects.toThrow();
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("演示后端：启动游戏", () => {
  it("启动：先推进度事件，再按时间推日志，正常结束时推 launch:done，日志缓冲可补齐", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const progress: LaunchProgress[] = [];
      const lines: LaunchLogEvent[] = [];
      const dones: LaunchDone[] = [];
      api.onLaunchProgress((event) => progress.push(event));
      api.onLaunchLog((event) => lines.push(event));
      api.onLaunchDone((event) => dones.push(event));

      await api.launchInstance("1.20.1-fabric");
      // 准备阶段：第一条进度立即推送，此时还没有日志
      expect(progress).toHaveLength(1);
      expect(progress[0].instance_id).toBe("1.20.1-fabric");
      expect(progress[0].stage).toBe("libraries");
      expect(progress[0].total).toBeGreaterThan(0);
      expect(progress[0].speed).toBeGreaterThan(0);
      expect(lines).toHaveLength(0);
      expect(dones).toHaveLength(0);

      await vi.advanceTimersByTimeAsync(3000);

      // 进度事件按 DEMO_LAUNCH_PREPARE 全部推完，最后一条是「游戏文件完整」
      expect(progress).toHaveLength(demoLaunchPrepare().length);
      expect(progress[progress.length - 1].stage).toBe("done");
      expect(progress[progress.length - 1].speed).toBe(0);
      // 累计字节单调不减
      for (let index = 1; index < progress.length; index += 1) {
        expect(progress[index].bytes_done).toBeGreaterThanOrEqual(progress[index - 1].bytes_done);
      }

      expect(lines).toHaveLength(demoLaunchLines().length + 1);
      expect(lines.every((item) => item.instance_id === "1.20.1-fabric")).toBe(true);
      // 日志里带上选中账号的名字
      expect(lines.some((item) => item.line.includes("Setting user: Miyin"))).toBe(true);

      expect(dones).toHaveLength(1);
      expect(dones[0].exit_code).toBe(0);
      expect(dones[0].launched).toBe(true);
      expect(dones[0].crashed).toBe(false);
      expect(dones[0].user_stopped).toBe(false);
      expect(shouldOpenCrash(dones[0])).toBe(false);

      // 后挂载的日志窗口用 GetLaunchLog 补齐早期日志
      const buffer = await api.getLaunchLog("1.20.1-fabric");
      expect(buffer).toHaveLength(lines.length);
      expect(buffer[0]).toBe(lines[0].line);
      expect(buffer[buffer.length - 1]).toBe(lines[lines.length - 1].line);
    } finally {
      vi.useRealTimers();
    }
  });

  it("测试模式启动：进入日志阶段后第一行带 --demo 标记", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const lines: string[] = [];
      api.onLaunchLog((event) => lines.push(event.line));

      await api.testGame("1.20.1-fabric");
      // 准备阶段还没有日志：推完准备事件后才进入日志阶段
      expect(lines).toHaveLength(0);
      await vi.advanceTimersByTimeAsync(600);
      expect(lines[0]).toContain("--demo");
    } finally {
      vi.useRealTimers();
    }
  });

  it("准备阶段结束进程：推 user_stopped，进程尚未启动过", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const lines: string[] = [];
      const dones: LaunchDone[] = [];
      api.onLaunchLog((event) => lines.push(event.line));
      api.onLaunchDone((event) => dones.push(event));

      await api.launchInstance("1.20.1-fabric");
      await vi.advanceTimersByTimeAsync(200);
      // 此时仍在准备阶段：还没有任何日志
      expect(lines).toHaveLength(0);
      await api.stopLaunch("1.20.1-fabric");

      expect(dones).toHaveLength(1);
      expect(dones[0].user_stopped).toBe(true);
      expect(dones[0].crashed).toBe(false);
      expect(dones[0].launched).toBe(false);
      expect(dones[0].exit_code).toBe(-1);
      expect(shouldOpenCrash(dones[0])).toBe(false);

      await vi.advanceTimersByTimeAsync(3000);
      expect(lines).toHaveLength(0);
      expect(dones).toHaveLength(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("结束进程：推送 user_stopped 的结束事件，之后不再推送日志，也不判定为崩溃", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const lines: string[] = [];
      const dones: LaunchDone[] = [];
      api.onLaunchLog((event) => lines.push(event.line));
      api.onLaunchDone((event) => dones.push(event));

      await api.launchInstance("1.20.1-fabric");
      // 推进到日志阶段之后再结束进程
      await vi.advanceTimersByTimeAsync(1000);
      expect(lines.length).toBeGreaterThan(0);
      await api.stopLaunch("1.20.1-fabric");

      expect(dones).toHaveLength(1);
      expect(dones[0].user_stopped).toBe(true);
      expect(dones[0].crashed).toBe(false);
      expect(dones[0].launched).toBe(true);
      expect(dones[0].exit_code).toBe(0);
      // 用户自己结束的进程不弹崩溃窗口
      expect(shouldOpenCrash(dones[0])).toBe(false);

      const count = lines.length;
      await vi.advanceTimersByTimeAsync(3000);
      expect(lines).toHaveLength(count);
      expect(dones).toHaveLength(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("名字以 crash 开头的实例会崩溃并带崩溃报告", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const dones: LaunchDone[] = [];
      api.onLaunchDone((event) => dones.push(event));

      // 装一个名字以 crash 开头的版本（demo 装完会在实例列表里加 `vanilla-<版本>`）
      await api.installVersion("crash-demo");
      await vi.advanceTimersByTimeAsync(5000);
      expect((await api.listInstances()).some((item) => item.id === "vanilla-crash-demo")).toBe(true);

      await api.launchInstance("vanilla-crash-demo");
      await vi.advanceTimersByTimeAsync(4000);

      expect(dones).toHaveLength(1);
      expect(dones[0].crashed).toBe(true);
      expect(dones[0].exit_code).toBe(1);
      expect(dones[0].user_stopped).toBe(false);
      expect(dones[0].reason).toContain("异常退出");
      expect(dones[0].crash_report).toContain("Minecraft Crash Report");
      expect(dones[0].crash_report_path).toContain("crash-reports");
      expect(shouldOpenCrash(dones[0])).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it("重复启动同一实例会报错；没有运行中的进程时结束也会报错", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      await expect(api.stopLaunch("1.20.1-fabric")).rejects.toThrow();
      await expect(api.launchInstance("nope")).rejects.toThrow();

      await api.launchInstance("1.20.1-fabric");
      await expect(api.launchInstance("1.20.1-fabric")).rejects.toThrow();
      // 另一个实例可以同时启动
      await expect(api.launchInstance("1.19.2-forge")).resolves.toBeUndefined();
    } finally {
      vi.useRealTimers();
    }
  });

  it("生成启动脚本返回保存路径；实例不存在时报错", async () => {
    const api = createDemoApi();
    const path = await api.generateLaunchScript("1.20.1-fabric");
    expect(path).toContain("启动脚本-1.20.1-fabric.bat");
    await expect(api.generateLaunchScript("nope")).rejects.toThrow();
  });
});

describe("M5 实例操作与加载器安装", () => {
  it("listLoaders：加载器带版本清单，OptiFine 走单独的版本下拉", async () => {
    const api = createDemoApi();
    const loaders = await api.listLoaders("1.21.4");
    expect(loaders.find((item) => item.kind === "fabric")?.versions.length).toBeGreaterThan(0);
    const optifine = loaders.find((item) => item.kind === "optifine");
    expect(optifine?.available).toBe(true);
    expect(optifine?.versions.length).toBeGreaterThan(0);
    // OptiFine 不进入主加载器下拉，只在「OptiFine 版本」下拉里出现
    expect(installerOptions(loaders).some((item) => item.value === "optifine")).toBe(false);
    expect(installerOptions(loaders)[0].value).toBe("vanilla");
    expect(optifineOptions(loaders)[0]).toEqual({ value: "", label: "不安装" });
    expect(optifineOptions(loaders).length).toBe(optifine!.versions.length + 1);
  });

  it("installGame：带加载器安装，事件里的 version 是实例 id，完成后实例带加载器", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const done: string[] = [];
      const stages: string[] = [];
      api.onInstallDone((event) => done.push(event.version));
      api.onInstallProgress((progress) => stages.push(progress.version));

      await api.installGame({
        version: "1.21.4",
        loader: "fabric",
        loader_version: "0.16.10",
        instance_name: "1.21.4-fabric",
      });
      await vi.advanceTimersByTimeAsync(5000);

      expect(done).toEqual(["1.21.4-fabric"]);
      expect(stages.every((item) => item === "1.21.4-fabric")).toBe(true);

      const created = (await api.listInstances()).find((item) => item.id === "1.21.4-fabric");
      expect(created?.loader).toBe("fabric");
      expect(created?.version).toBe("1.21.4");

      const detail = await api.getInstanceDetail("1.21.4-fabric");
      expect(detail.loaders).toEqual([{ kind: "fabric", version: "0.16.10" }]);
    } finally {
      vi.useRealTimers();
    }
  });

  it("installGame：Forge 与 OptiFine 组合安装，实例显示两个加载器", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const done: string[] = [];
      api.onInstallDone((event) => done.push(event.version));

      // 不传实例名称时按「版本-加载器-optifine」生成
      await api.installGame({
        version: "1.21.4",
        loader: "forge",
        loader_version: "47.3.0",
        optifine_version: "HD_U_I6",
      });
      await vi.advanceTimersByTimeAsync(5000);

      expect(done).toEqual(["1.21.4-forge-optifine"]);
      const created = (await api.listInstances()).find((item) => item.id === "1.21.4-forge-optifine");
      expect(created?.loader).toBe("forge");
      expect(created?.optifine).toBe("HD_U_I6");
      expect(instanceSubtitle(created!)).toBe("1.21.4, Forge · OptiFine");

      const detail = await api.getInstanceDetail("1.21.4-forge-optifine");
      expect(detail.loaders).toEqual([
        { kind: "forge", version: "47.3.0" },
        { kind: "optifine", version: "HD_U_I6" },
      ]);
    } finally {
      vi.useRealTimers();
    }
  });

  it("installGame：原版与 OptiFine 组合，默认实例名带 -optifine 后缀", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      await api.installGame({ version: "1.21.4", loader: "vanilla", optifine_version: "HD_U_I6" });
      await vi.advanceTimersByTimeAsync(5000);

      const created = (await api.listInstances()).find((item) => item.id === "1.21.4-optifine");
      expect(created?.loader).toBe("vanilla");
      expect(instanceSubtitle(created!)).toBe("1.21.4, OptiFine");
      const detail = await api.getInstanceDetail("1.21.4-optifine");
      expect(detail.loaders).toEqual([{ kind: "optifine", version: "HD_U_I6" }]);
    } finally {
      vi.useRealTimers();
    }
  });

  it("installGame：Fabric 与 OptiFine 的组合被拒绝", async () => {
    const api = createDemoApi();
    await expect(
      api.installGame({
        version: "1.21.4",
        loader: "fabric",
        loader_version: "0.16.10",
        optifine_version: "HD_U_I6",
      }),
    ).rejects.toThrow();
  });

  it("installGame：实例名重复或已有安装任务时拒绝", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      await expect(
        api.installGame({ version: "1.21.4", loader: "vanilla", instance_name: "1.20.1-fabric" }),
      ).rejects.toThrow();

      await api.installGame({ version: "1.21.4", loader: "vanilla", instance_name: "1.21.4" });
      await expect(
        api.installGame({ version: "1.21.3", loader: "vanilla", instance_name: "1.21.3" }),
      ).rejects.toThrow();
      await vi.advanceTimersByTimeAsync(5000);
    } finally {
      vi.useRealTimers();
    }
  });

  it("renameInstance：改名后实例 id 变化，选中项跟着迁移", async () => {
    const api = createDemoApi();
    const before = (await api.getSettings()).selected_instance;
    expect(before).toBe("1.20.1-fabric");

    await api.renameInstance("1.20.1-fabric", "1.20.1-fabric-copy");
    const list = await api.listInstances();
    expect(list.some((item) => item.id === "1.20.1-fabric")).toBe(false);
    expect(list.some((item) => item.id === "1.20.1-fabric-copy")).toBe(true);
    expect((await api.getSettings()).selected_instance).toBe("1.20.1-fabric-copy");
    await expect(api.renameInstance("1.20.1-fabric-copy", "1.19.2-forge")).rejects.toThrow();
  });

  it("duplicateInstance 复制出独立实例，deleteInstance 删除并改选剩余实例", async () => {
    const api = createDemoApi();
    await api.duplicateInstance("1.20.1-fabric", "1.20.1-fabric-copy");
    const list = await api.listInstances();
    expect(list.filter((item) => item.id.startsWith("1.20.1-fabric"))).toHaveLength(2);
    await expect(api.duplicateInstance("1.20.1-fabric", "1.20.1-fabric-copy")).rejects.toThrow();

    await api.deleteInstance("1.20.1-fabric");
    const remaining = await api.listInstances();
    expect(remaining.some((item) => item.id === "1.20.1-fabric")).toBe(false);
    expect((await api.getSettings()).selected_instance).toBe(remaining[0]?.id ?? "");
    // 副本仍可用
    expect((await api.getInstanceDetail("1.20.1-fabric-copy")).instance.id).toBe("1.20.1-fabric-copy");
  });

  it("实例独立设置：读取缺省值，保存后往返一致", async () => {
    const api = createDemoApi();
    const initial = await api.getInstanceSettings("1.20.4-vanilla");
    expect(initial.version_isolation).toBe(true);
    expect(initial.max_memory_mb).toBe(0);
    expect(initial.jvm_args).toBeNull();

    await api.saveInstanceSettings("1.20.4-vanilla", {
      java_path: "C:\Java\jdk21\bin\javaw.exe",
      max_memory_mb: 4096,
      jvm_args: ["-XX:+UseG1GC"],
      game_args: [],
      window_width: 1280,
      window_height: 720,
      version_isolation: false,
      quick_play_type: "singleplayer",
      quick_play_target: "新的世界",
    });
    const saved = await api.getInstanceSettings("1.20.4-vanilla");
    expect(saved.max_memory_mb).toBe(4096);
    expect(saved.jvm_args).toEqual(["-XX:+UseG1GC"]);
    expect(saved.game_args).toEqual([]);
    expect(saved.version_isolation).toBe(false);
    expect(saved.quick_play_type).toBe("singleplayer");
    expect(saved.quick_play_target).toBe("新的世界");

    const detail = await api.getInstanceDetail("1.20.4-vanilla");
    expect(detail.settings.max_memory_mb).toBe(4096);
  });

  it("实例内容：读取、启用 / 禁用、删除都作用在对应分类", async () => {
    const api = createDemoApi();
    const content = await api.listInstanceContent("1.20.1-fabric");
    expect(content.mods.length).toBeGreaterThan(0);
    const fileName = content.mods[0].file_name;

    await api.setContentEnabled("1.20.1-fabric", "mods", fileName, false);
    const afterToggle = await api.listInstanceContent("1.20.1-fabric");
    expect(afterToggle.mods.find((item) => item.file_name === fileName)?.enabled).toBe(false);

    await api.deleteContent("1.20.1-fabric", "mods", fileName);
    const afterDelete = await api.listInstanceContent("1.20.1-fabric");
    expect(afterDelete.mods.some((item) => item.file_name === fileName)).toBe(false);
    await expect(api.deleteContent("1.20.1-fabric", "mods", fileName)).rejects.toThrow();

    // 原版实例没有模组，但仍有资源包与世界
    const vanilla = await api.listInstanceContent("1.20.4-vanilla");
    expect(vanilla.mods).toEqual([]);
    expect(vanilla.worlds.length).toBeGreaterThan(0);
  });

  it("打开文件夹与移除加载器：原版实例没有加载器可移除", async () => {
    const api = createDemoApi();
    await expect(api.openInstanceFolder("1.20.1-fabric", "mods")).resolves.toBeUndefined();
    await expect(api.openGameDir()).resolves.toBeUndefined();

    await api.removeLoader("1.20.1-fabric");
    expect((await api.listInstances()).find((item) => item.id === "1.20.1-fabric")?.loader).toBe(
      "vanilla",
    );
    await expect(api.removeLoader("1.20.1-fabric")).rejects.toThrow();
  });
});

describe("演示后端：微软登录与外置登录", () => {
  it("浏览器流程：返回授权地址，先推授权完成再推送成功事件并新增选中的账号", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const results: MicrosoftLoginEvent[] = [];
      const progress: MicrosoftLoginProgress[] = [];
      api.onMicrosoftLogin((event) => results.push(event));
      api.onMicrosoftProgress((event) => progress.push(event));

      const login = await api.startMicrosoftLogin("browser");
      expect(login.flow).toBe("browser");
      expect(login.url).toBe(DEMO_MICROSOFT_BROWSER_LOGIN.url);
      expect(login.user_code).toBeUndefined();
      expect(results).toHaveLength(0);
      expect(progress).toHaveLength(0);

      await vi.advanceTimersByTimeAsync(DEMO_MICROSOFT_PROGRESS_MS + 10);
      expect(progress).toEqual([{ flow: "browser", stage: "browser-authorized" }]);
      expect(results).toHaveLength(0);

      await vi.advanceTimersByTimeAsync(DEMO_MICROSOFT_LOGIN_MS);
      expect(results).toHaveLength(1);
      expect(results[0].ok).toBe(true);
      expect(results[0].account?.type).toBe("microsoft");
      expect(results[0].account?.name).toBe(DEMO_MICROSOFT_ACCOUNT_NAME);

      const accounts = await api.listAccounts();
      const added = accounts.find((item) => item.type === "microsoft");
      expect(added?.name).toBe(DEMO_MICROSOFT_ACCOUNT_NAME);
      expect(added?.selected).toBe(true);
      expect((await api.getSettings()).selected_account).toBe(added?.id);
    } finally {
      vi.useRealTimers();
    }
  });

  it("设备代码流程：返回用户码与二维码内容，授权完成后推送设备流程进度", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const results: MicrosoftLoginEvent[] = [];
      const progress: MicrosoftLoginProgress[] = [];
      api.onMicrosoftLogin((event) => results.push(event));
      api.onMicrosoftProgress((event) => progress.push(event));

      const login = await api.startMicrosoftLogin("device");
      expect(login.flow).toBe("device");
      expect(login.user_code).toBe(DEMO_MICROSOFT_DEVICE_LOGIN.user_code);
      expect(login.verification_uri).toBe(DEMO_MICROSOFT_DEVICE_LOGIN.verification_uri);
      expect(login.qr_data).toBe(DEMO_MICROSOFT_DEVICE_LOGIN.qr_data);
      expect(login.expires_in).toBeGreaterThan(0);
      expect(login.interval).toBeGreaterThan(0);

      await vi.advanceTimersByTimeAsync(DEMO_MICROSOFT_PROGRESS_MS + 10);
      expect(progress).toEqual([{ flow: "device", stage: "device-authorized" }]);

      await vi.advanceTimersByTimeAsync(DEMO_MICROSOFT_LOGIN_MS);
      expect(results).toHaveLength(1);
      expect(results[0].ok).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it("取消微软登录后不再推送进度与结果", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const results: MicrosoftLoginEvent[] = [];
      const progress: MicrosoftLoginProgress[] = [];
      api.onMicrosoftLogin((event) => results.push(event));
      api.onMicrosoftProgress((event) => progress.push(event));

      await api.startMicrosoftLogin("device");
      await api.cancelMicrosoftLogin();
      await vi.advanceTimersByTimeAsync(DEMO_MICROSOFT_LOGIN_MS + 10);
      expect(progress).toHaveLength(0);
      expect(results).toHaveLength(0);
      // 没有会话时取消是空操作
      await expect(api.cancelMicrosoftLogin()).resolves.toBeUndefined();
    } finally {
      vi.useRealTimers();
    }
  });

  it("外置登录：认证服务器的增删与账号登录", async () => {
    const api = createDemoApi();
    const before = await api.listAuthServers();
    expect(before).toHaveLength(demoAuthServers().length);

    const added = await api.addAuthServer("https://new.example/api/yggdrasil");
    expect(added.url).toBe("https://new.example/api/yggdrasil");
    expect(added.name).toBe("new.example");
    expect(await api.listAuthServers()).toHaveLength(before.length + 1);

    await expect(api.addAuthServer("https://new.example/api/yggdrasil")).rejects.toThrow();
    await expect(api.addAuthServer("new.example")).rejects.toThrow();

    const account = await api.addAuthlibAccount(added.url, "Alex", "secret");
    expect(account.type).toBe("authlib");
    expect(account.name).toBe("Alex");
    expect(account.auth_server).toBe(added.url);
    await api.selectAccount(account.id);
    expect((await api.getSettings()).selected_account).toBe(account.id);

    await expect(api.addAuthlibAccount(added.url, "  ", "secret")).rejects.toThrow();
    await expect(api.addAuthlibAccount(added.url, "Alex", "")).rejects.toThrow();
    await expect(api.addAuthlibAccount("https://missing.example", "Alex", "secret")).rejects.toThrow();

    await api.removeAuthServer(added.url);
    expect((await api.listAuthServers()).some((item) => item.url === added.url)).toBe(false);
    await expect(api.removeAuthServer(added.url)).rejects.toThrow();
  });

  it("外置登录：BeginAuthlibLogin 直接返回账号", async () => {
    const api = createDemoApi();
    const [server] = await api.listAuthServers();

    const result = await api.beginAuthlibLogin(server.url, "Alex", "secret");
    expect(result.account).not.toBeNull();
    expect(result.account?.name).toBe("Alex");
    expect(result.account?.type).toBe("authlib");
    expect(result.account?.auth_server).toBe(server.url);
    expect(result.profiles).toHaveLength(0);
    expect(result.ticket).toBeUndefined();

    const accounts = await api.listAccounts();
    expect(accounts.some((item) => item.id === result.account?.id)).toBe(true);

    await expect(api.beginAuthlibLogin(server.url, "  ", "secret")).rejects.toThrow();
    await expect(api.beginAuthlibLogin(server.url, "Alex", "")).rejects.toThrow();
    await expect(api.beginAuthlibLogin("https://missing.example", "Alex", "secret")).rejects.toThrow();
  });

  it("外置登录：多角色账号返回 ticket，CompleteAuthlibLogin 选中角色后建号", async () => {
    const api = createDemoApi();
    const [server] = await api.listAuthServers();

    const result = await api.beginAuthlibLogin(server.url, "Multi", "secret");
    expect(result.account ?? null).toBeNull();
    expect(result.ticket).toBe(DEMO_AUTHLIB_TICKET);
    expect(result.profiles).toHaveLength(DEMO_AUTHLIB_PROFILES.length);
    expect(result.profiles.map((item) => item.name)).toEqual([...DEMO_AUTHLIB_PROFILES]);
    // 选角前不应建号
    expect((await api.listAccounts()).some((item) => item.type === "authlib")).toBe(false);

    const [alice, bob] = result.profiles;
    await expect(api.completeAuthlibLogin(result.ticket!, "missing-profile")).rejects.toThrow();
    await expect(api.completeAuthlibLogin("missing-ticket", alice.id)).rejects.toThrow();

    const account = await api.completeAuthlibLogin(result.ticket!, bob.id);
    expect(account.name).toBe("Bob");
    expect(account.type).toBe("authlib");
    expect(account.uuid).toBe(bob.id);
    expect(account.auth_server).toBe(server.url);
    expect(account.id).toBe("authlib:bob");
    expect((await api.listAccounts()).some((item) => item.id === account.id)).toBe(true);

    // ticket 用过即失效
    await expect(api.completeAuthlibLogin(result.ticket!, alice.id)).rejects.toThrow();
  });

  it("外置登录：删除认证服务器会清理该服账号并同步选中项", async () => {
    const api = createDemoApi();
    const [first, second] = await api.listAuthServers();
    const kept = await api.addAuthlibAccount(second.url, "Kept", "secret");
    const removed = await api.addAuthlibAccount(first.url, "Gone", "secret");
    await api.selectAccount(removed.id);
    expect((await api.getSettings()).selected_account).toBe(removed.id);

    await api.removeAuthServer(first.url);

    const accounts = await api.listAccounts();
    expect(accounts.some((item) => item.id === removed.id)).toBe(false);
    expect(accounts.some((item) => item.id === kept.id)).toBe(true);
    const selected = (await api.getSettings()).selected_account;
    expect(selected).not.toBe(removed.id);
    expect(accounts.some((item) => item.id === selected)).toBe(true);
    // 剩下的账号里只有新选中的那个带 selected 标记
    expect(accounts.filter((item) => item.selected)).toHaveLength(1);
  });

  it("打开链接只接受 http / https", async () => {
    const api = createDemoApi();
    await expect(api.openUrl("https://example.com")).resolves.toBeUndefined();
    await expect(api.openUrl("file:///c:/windows")).rejects.toThrow();
  });

  it("设置里没有微软客户端 ID 字段", async () => {
    const api = createDemoApi();
    const settings = (await api.getSettings()) as unknown as Record<string, unknown>;
    expect("microsoft_client_id" in settings).toBe(false);

    // 旧配置里残留的字段在归一化时被丢弃
    const normalized = normalizeSettings({
      ...((await api.getSettings()) as unknown as Record<string, unknown>),
      microsoft_client_id: "client-id",
    }) as unknown as Record<string, unknown>;
    expect("microsoft_client_id" in normalized).toBe(false);
  });
});

describe("演示后端：整合包导入导出", () => {
  it("选择文件与读取预览返回演示数据", async () => {
    const api = createDemoApi();
    const path = await api.pickModpackFile();
    expect(path).toBe(DEMO_MODPACK_PATH);

    const preview = await api.previewModpack(path);
    expect(preview.name).toBe(demoModpackPreview().name);
    expect(preview.format).toBe("mrpack");
    expect(preview.file_count).toBe(demoModpackPreview().file_count);
    await expect(api.previewModpack("  ")).rejects.toThrow();
  });

  it("导入整合包：走安装事件，完成后实例列表出现新实例", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const done: string[] = [];
      const stages: string[] = [];
      api.onInstallDone((event) => done.push(event.version));
      api.onInstallProgress((progress) => stages.push(progress.stage));

      await api.importModpack(DEMO_MODPACK_PATH, "miyin-pack");
      await vi.advanceTimersByTimeAsync(5000);

      expect(stages.length).toBeGreaterThan(0);
      expect(stages[stages.length - 1]).toBe("done");
      expect(done).toEqual(["miyin-pack"]);

      const instances = await api.listInstances();
      const created = instances.find((item) => item.id === "miyin-pack");
      expect(created?.version).toBe(demoModpackPreview().minecraft_version);
      expect(created?.loader).toBe(demoModpackPreview().loader);
    } finally {
      vi.useRealTimers();
    }
  });

  it("导入整合包：名称非法或重复时拒绝", async () => {
    const api = createDemoApi();
    await expect(api.importModpack(DEMO_MODPACK_PATH, "1.20.1-fabric")).rejects.toThrow();
    await expect(api.importModpack(DEMO_MODPACK_PATH, "a/b")).rejects.toThrow();
    await expect(api.importModpack("", "new-pack")).rejects.toThrow();
  });

  it("导出整合包返回演示路径", async () => {
    const api = createDemoApi();
    const path = await api.exportModpack("1.20.1-fabric");
    expect(path).toContain("1.20.1-fabric");
    expect(path.endsWith(".mrpack")).toBe(true);
    await expect(api.exportModpack("missing")).rejects.toThrow();
  });
});

describe("演示后端：远程内容浏览", () => {
  it("搜索按来源与分类过滤，并按关键词匹配", async () => {
    const api = createDemoApi();
    const mods = await api.searchContent({
      source: "modrinth",
      kind: "mod",
      query: "",
      game_version: "",
      loader: "",
      offset: 0,
      limit: 20,
      sort: "relevance",
    });
    expect(mods.items.length).toBeGreaterThan(0);
    expect(mods.items.every((item) => item.source === "modrinth" && item.kind === "mod")).toBe(true);

    const searched = await api.searchContent({
      source: "modrinth",
      kind: "mod",
      query: "SODIUM",
      game_version: "",
      loader: "",
      offset: 0,
      limit: 20,
      sort: "relevance",
    });
    expect(searched.items.map((item) => item.id)).toEqual(["sodium"]);

    const worlds = await api.searchContent({
      source: "curseforge",
      kind: "world",
      query: "",
      game_version: "",
      loader: "",
      offset: 0,
      limit: 20,
      sort: "relevance",
    });
    // 世界分类只有 CurseForge，直接返回结果
    expect(worlds.items.length).toBeGreaterThan(0);
    expect(worlds.items.every((item) => item.kind === "world")).toBe(true);
  });

  it("搜索支持分页与按下载量排序", async () => {
    const api = createDemoApi();
    const all = await api.searchContent({
      source: "curseforge",
      kind: "mod",
      query: "",
      game_version: "",
      loader: "",
      offset: 0,
      limit: 20,
      sort: "downloads",
    });
    expect(all.items.length).toBeGreaterThan(1);
    for (let index = 1; index < all.items.length; index += 1) {
      expect(all.items[index - 1].downloads).toBeGreaterThanOrEqual(all.items[index].downloads);
    }

    const first = await api.searchContent({
      source: "curseforge",
      kind: "mod",
      query: "",
      game_version: "",
      loader: "",
      offset: 0,
      limit: 1,
      sort: "downloads",
    });
    expect(first.items).toHaveLength(1);
    expect(first.total).toBe(all.items.length);
    expect(first.has_more).toBe(all.items.length > 1);

    const second = await api.searchContent({
      source: "curseforge",
      kind: "mod",
      query: "",
      game_version: "",
      loader: "",
      offset: 1,
      limit: 1,
      sort: "downloads",
    });
    expect(second.items[0].id).toBe(all.items[1].id);
  });

  it("版本列表返回多个可安装版本，主文件带大小", async () => {
    const api = createDemoApi();
    const versions = await api.listContentVersions({
      source: "modrinth",
      kind: "mod",
      project_id: "sodium",
      game_version: "1.21.4",
      loader: "fabric",
    });
    expect(versions.length).toBeGreaterThan(1);
    expect(versions[0].game_versions).toEqual(["1.21.4"]);
    expect(versions[0].loaders).toEqual(["fabric"]);
    expect(versions[0].files[0].primary).toBe(true);
    expect(versions[0].files[0].size).toBeGreaterThan(0);

    await expect(
      api.listContentVersions({
        source: "modrinth",
        kind: "mod",
        project_id: "missing",
        game_version: "",
        loader: "",
      }),
    ).rejects.toThrow();
  });

  it("安装内容：成功后写进实例内容列表", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const before = await api.listInstanceContent("1.20.1-fabric");
      const task = api.installContent({
        source: "modrinth",
        kind: "mod",
        project_id: "sodium",
        version_id: "sodium-4.0",
        instance_id: "1.20.1-fabric",
      });
      await vi.advanceTimersByTimeAsync(1000);
      await task;

      const after = await api.listInstanceContent("1.20.1-fabric");
      expect(after.mods.length).toBe(before.mods.length + 1);
      expect(after.mods.some((item) => item.name === "Sodium" && item.file_name === "sodium-4.0.jar")).toBe(
        true,
      );

      const worldTask = api.installContent({
        source: "curseforge",
        kind: "world",
        project_id: "skyblock",
        version_id: "skyblock-4.0",
        instance_id: "1.20.1-fabric",
      });
      await vi.advanceTimersByTimeAsync(1000);
      await worldTask;
      expect((await api.listInstanceContent("1.20.1-fabric")).worlds.length).toBe(before.worlds.length + 1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("安装内容：实例或项目不存在时拒绝", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      await expect(
        api.installContent({
          source: "modrinth",
          kind: "mod",
          project_id: "sodium",
          version_id: "sodium-4.0",
          instance_id: "missing",
        }),
      ).rejects.toThrow();
      await expect(
        api.installContent({
          source: "modrinth",
          kind: "mod",
          project_id: "missing",
          version_id: "x-1.0",
          instance_id: "1.20.1-fabric",
        }),
      ).rejects.toThrow();
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("设置：语言与启动设置", () => {
  it("默认值包含语言与启动设置", () => {
    const base = defaultSettings();
    expect(base.language).toBe("zh-CN");
    expect(base.launch.tuning).toBe(true);
    expect(base.launch.use_javaw).toBe(true);
    expect(base.launch.process_priority).toBe("normal");
    expect(base.launch.min_memory_mb).toBe(0);
    expect(base.launch.metaspace_mb).toBe(0);
    expect(base.launch.pre_command).toBe("");
    expect(base.launch.post_command).toBe("");
  });

  it("语言与启动设置按字段归一化，非法取值回退", () => {
    const normalized = normalizeSettings({
      language: "en-US",
      launch: {
        tuning: false,
        min_memory_mb: 512,
        metaspace_mb: 128,
        pre_command: "echo hi",
        post_command: "echo bye",
        process_priority: "high",
        use_javaw: false,
      },
    });
    expect(normalized.language).toBe("en-US");
    expect(normalized.launch).toEqual({
      tuning: false,
      min_memory_mb: 512,
      metaspace_mb: 128,
      pre_command: "echo hi",
      post_command: "echo bye",
      process_priority: "high",
      use_javaw: false,
    });

    const fallback = normalizeSettings({
      language: "fr-FR",
      launch: { process_priority: "urgent", min_memory_mb: -5, tuning: "yes" },
    });
    expect(fallback.language).toBe("zh-CN");
    expect(fallback.launch.process_priority).toBe("normal");
    expect(fallback.launch.min_memory_mb).toBe(0);
    expect(fallback.launch.tuning).toBe(true);
    expect(normalizeLaunchSettings(null).use_javaw).toBe(true);
  });

  it("demo 后端保存语言与启动设置后可回读", async () => {
    const api = createDemoApi();
    const settings = await api.getSettings();
    await api.saveSettings({
      ...settings,
      language: "en-US",
      launch: { ...settings.launch, tuning: false, min_memory_mb: 1024, process_priority: "low" },
    });
    const saved = await api.getSettings();
    expect(saved.language).toBe("en-US");
    expect(saved.launch.tuning).toBe(false);
    expect(saved.launch.min_memory_mb).toBe(1024);
    expect(saved.launch.process_priority).toBe("low");
  });

  it("demo 后端内存自动分配开关往返保留", async () => {
    const api = createDemoApi();
    const settings = await api.getSettings();
    expect(settings.auto_memory).toBe(true);
    await api.saveSettings({ ...settings, auto_memory: false });
    expect((await api.getSettings()).auto_memory).toBe(false);
    await api.saveSettings({ ...(await api.getSettings()), auto_memory: true });
    expect((await api.getSettings()).auto_memory).toBe(true);
  });

  it("实例设置新增快速进入字段：缺省为空，非法类型回退", () => {
    const settings = normalizeInstanceSettings({});
    expect(settings.quick_play_type).toBe("");
    expect(settings.quick_play_target).toBe("");
    const saved = normalizeInstanceSettings({
      quick_play_type: "multiplayer",
      quick_play_target: "play.example.com:25565",
    });
    expect(saved.quick_play_type).toBe("multiplayer");
    expect(saved.quick_play_target).toBe("play.example.com:25565");
    expect(normalizeInstanceSettings({ quick_play_type: "coop" }).quick_play_type).toBe("");
    expect(normalizeQuickPlayType("singleplayer")).toBe("singleplayer");
  });
});

describe("Java 运行时管理", () => {
  it("列表包含三种来源的运行时", async () => {
    const api = createDemoApi();
    const list = await api.listJavaRuntimes();
    expect(list).toHaveLength(demoJavaRuntimes().length);
    expect([...list.map((item) => item.source)].sort()).toEqual(["custom", "detected", "downloaded"]);
    expect(normalizeJavaRuntimes(list)).toHaveLength(demoJavaRuntimes().length);
  });

  it("下载依次推 java:progress，完成后推 java:done 并新增运行时", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const progress: JavaProgress[] = [];
      const done: JavaDone[] = [];
      api.onJavaProgress((event) => progress.push(event));
      api.onJavaDone((event) => done.push(event));

      await api.installJava({ major: 21, image_type: "jdk" });
      expect(progress[0].major).toBe(21);
      expect(progress[0].phase).toBe("query");

      await vi.advanceTimersByTimeAsync(120 * 20);
      expect(progress.some((event) => event.phase === "download" && event.total > 0)).toBe(true);
      expect(progress.some((event) => event.phase === "verify")).toBe(true);
      expect(done).toHaveLength(1);
      expect(done[0].major).toBe(21);
      expect(done[0].runtime.source).toBe("downloaded");

      const list = await api.listJavaRuntimes();
      expect(list.some((item) => item.major === 21 && item.source === "downloaded")).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it("取消下载后不再推进，也不推 java:done", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const done: JavaDone[] = [];
      api.onJavaDone((event) => done.push(event));
      await api.installJava({ major: 8 });
      await vi.advanceTimersByTimeAsync(240);
      await api.cancelJavaInstall(8);
      await vi.advanceTimersByTimeAsync(3000);
      expect(done).toHaveLength(0);
      await expect(api.cancelJavaInstall(8)).rejects.toThrow();
    } finally {
      vi.useRealTimers();
    }
  });

  it("非法主版本与同一主版本重复下载被拒绝", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      await expect(api.installJava({ major: 4 })).rejects.toThrow();
      await expect(api.installJava({ major: 31 })).rejects.toThrow();
      await api.installJava({ major: 17 });
      await expect(api.installJava({ major: 17 })).rejects.toThrow("正在下载中");
    } finally {
      vi.useRealTimers();
    }
  });

  it("超出演示清单的主版本推 java:error", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const errors: JavaErrorEvent[] = [];
      api.onJavaError((event) => errors.push(event));
      await api.installJava({ major: DEMO_JAVA_MAX_AVAILABLE + 1 });
      await vi.advanceTimersByTimeAsync(10);
      expect(errors).toHaveLength(1);
      expect(errors[0].major).toBe(DEMO_JAVA_MAX_AVAILABLE + 1);
      expect(errors[0].error).toContain("下载包");
    } finally {
      vi.useRealTimers();
    }
  });

  it("添加与移除：路径需合法，系统探测到的 Java 不能移除", async () => {
    const api = createDemoApi();
    await expect(api.addJavaPath("")).rejects.toThrow("Java 路径不正确");
    await expect(api.addJavaPath("C:\\notes.txt")).rejects.toThrow("Java 路径不正确");
    await api.addJavaPath("D:\\Java\\jdk-17\\bin\\java.exe");
    const added = await api.listJavaRuntimes();
    expect(added.some((item) => item.path === "D:\\Java\\jdk-17\\bin\\java.exe")).toBe(true);
    expect(added.find((item) => item.path === "D:\\Java\\jdk-17\\bin\\java.exe")?.source).toBe("custom");
    await expect(api.addJavaPath("D:\\Java\\jdk-17\\bin\\java.exe")).rejects.toThrow("已在列表中");

    await api.removeJava("D:\\Java\\jdk-17\\bin\\java.exe");
    expect((await api.listJavaRuntimes()).some((item) => item.path.startsWith("D:\\Java"))).toBe(false);

    const detected = demoJavaRuntimes().find((item) => item.source === "detected");
    await expect(api.removeJava(detected!.path)).rejects.toThrow("只能移除");
    await expect(api.removeJava("C:\\missing\\bin\\java.exe")).rejects.toThrow("找不到 Java");
  });
});

describe("存档备份", () => {
  it("备份、列出、恢复与删除", async () => {
    const api = createDemoApi();
    const world = (await api.listInstanceContent("1.20.1-fabric")).worlds[0];
    expect(await api.listWorldBackups("1.20.1-fabric")).toEqual([]);

    const path = await api.backupWorld("1.20.1-fabric", world.file_name);
    expect(path).toContain("1.20.1-fabric");
    const backups = await api.listWorldBackups("1.20.1-fabric");
    expect(backups).toHaveLength(1);
    expect(backups[0].world).toBe(world.file_name);
    expect(backups[0].size).toBe(world.size);
    expect(normalizeWorldBackups(backups)).toHaveLength(1);

    expect(await api.restoreWorldBackup("1.20.1-fabric", path)).toBe(world.file_name);
    await api.deleteWorldBackup("1.20.1-fabric", path);
    expect(await api.listWorldBackups("1.20.1-fabric")).toEqual([]);
    await expect(api.deleteWorldBackup("1.20.1-fabric", path)).rejects.toThrow("找不到备份");
    await expect(api.restoreWorldBackup("1.20.1-fabric", path)).rejects.toThrow("找不到备份");
    await expect(api.backupWorld("1.20.1-fabric", "不存在的存档")).rejects.toThrow("找不到存档");
  });

  it("备份随实例重命名迁移、随实例删除清空", async () => {
    const api = createDemoApi();
    const world = (await api.listInstanceContent("1.20.4-vanilla")).worlds[0];
    await api.backupWorld("1.20.4-vanilla", world.file_name);
    await api.renameInstance("1.20.4-vanilla", "1.20.4-renamed");
    expect(await api.listWorldBackups("1.20.4-renamed")).toHaveLength(1);
    await api.deleteInstance("1.20.4-renamed");
    await expect(api.listWorldBackups("1.20.4-renamed")).rejects.toThrow("找不到实例");
  });
});

describe("整合包更新", () => {
  it("没有导入记录的实例拒绝更新", async () => {
    const api = createDemoApi();
    await expect(api.updateModpack("1.20.1-fabric")).rejects.toThrow("整合包记录");
    await expect(api.updateModpack("missing")).rejects.toThrow("找不到实例");
  });

  it("导入整合包后可以更新：事件里的 version 是实例 id，实例与加载器保持不变", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const done: InstallDone[] = [];
      api.onInstallDone((event) => done.push(event));
      await api.importModpack(DEMO_MODPACK_PATH, "pack-one");
      await vi.advanceTimersByTimeAsync(90 * 60);
      expect(done.map((event) => event.version)).toContain("pack-one");

      const before = await api.listInstances();
      const progress: InstallProgress[] = [];
      api.onInstallProgress((event) => progress.push(event));

      await api.updateModpack("pack-one");
      await vi.advanceTimersByTimeAsync(90 * 60);

      expect(progress.length).toBeGreaterThan(0);
      expect(progress.every((event) => event.version === "pack-one")).toBe(true);
      expect(done.filter((event) => event.version === "pack-one")).toHaveLength(2);
      expect(await api.listInstances()).toHaveLength(before.length);
      const detail = await api.getInstanceDetail("pack-one");
      expect(detail.loaders.some((item) => item.kind === "fabric")).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("NBT 文件读写", () => {
  it("列出文件、读取示例树、写回后再次读取得到修改后的取值", async () => {
    const api = createDemoApi();
    const files = await api.listNBTFiles("1.20.1-fabric");
    expect(files.some((item) => item.kind === "world")).toBe(true);
    expect(files.some((item) => item.kind === "server")).toBe(true);
    expect(normalizeNBTFiles(files)).toHaveLength(files.length);

    const level = files.find((item) => item.kind === "world")!;
    const tree = await api.readNBTFile("1.20.1-fabric", level.path);
    expect(tree.type).toBe("compound");
    const data = tree.children?.find((item) => item.name === "Data");
    expect(data?.children?.find((item) => item.name === "SpawnY")?.value).toBe("64");

    const updated = {
      ...tree,
      children: tree.children?.map((child) =>
        child.name !== "Data"
          ? child
          : {
              ...child,
              children: child.children?.map((node) =>
                node.name === "SpawnY" ? { ...node, value: "128" } : node,
              ),
            },
      ),
    };
    await api.writeNBTFile("1.20.1-fabric", level.path, updated);
    const reread = await api.readNBTFile("1.20.1-fabric", level.path);
    expect(
      reread.children
        ?.find((item) => item.name === "Data")
        ?.children?.find((item) => item.name === "SpawnY")?.value,
    ).toBe("128");

    await expect(api.readNBTFile("1.20.1-fabric", "saves/missing/level.dat")).rejects.toThrow(
      "文件不存在",
    );
    await expect(
      api.writeNBTFile("1.20.1-fabric", level.path, { name: "", type: "list", children: [] }),
    ).rejects.toThrow("compound");
    await expect(api.listNBTFiles("missing")).rejects.toThrow("找不到实例");
  });

  it("玩家数据与服务器列表各有示例树", async () => {
    const api = createDemoApi();
    const files = await api.listNBTFiles("1.20.1-fabric");
    const player = files.find((item) => item.kind === "player")!;
    const playerTree = await api.readNBTFile("1.20.1-fabric", player.path);
    expect(playerTree.children?.some((item) => item.name === "Health")).toBe(true);

    const server = files.find((item) => item.kind === "server")!;
    const serverTree = await api.readNBTFile("1.20.1-fabric", server.path);
    const servers = serverTree.children?.find((item) => item.name === "servers");
    expect(servers?.element_type).toBe("compound");
    expect(servers?.children?.length).toBeGreaterThan(0);
  });
});

describe("演示后端：游戏目录与系统内存", () => {
  it("默认游戏目录为 .minecraft，演示路径按绝对目录拼接", async () => {
    const api = createDemoApi();
    const settings = await api.getSettings();
    expect(settings.game_dir).toBe(".minecraft");

    const script = await api.generateLaunchScript("1.20.1-fabric");
    expect(script).toBe(
      "C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\启动脚本-1.20.1-fabric.bat",
    );
    const modpack = await api.exportModpack("1.20.1-fabric");
    expect(modpack.startsWith("C:\\Users\\demo\\AppData\\Roaming\\.minecraft\\")).toBe(true);
  });

  it("自定义游戏目录可以往返，留空或写回默认目录时归一化为 .minecraft", async () => {
    const api = createDemoApi();
    const base = await api.getSettings();

    await api.saveSettings({ ...base, game_dir: "D:\\Games\\.minecraft" });
    expect((await api.getSettings()).game_dir).toBe("D:\\Games\\.minecraft");
    expect(await api.generateLaunchScript("1.20.1-fabric")).toBe(
      "D:\\Games\\.minecraft\\启动脚本-1.20.1-fabric.bat",
    );

    await api.saveSettings({ ...base, game_dir: "" });
    expect((await api.getSettings()).game_dir).toBe(".minecraft");

    await api.saveSettings({
      ...base,
      game_dir: "C:\\Users\\demo\\AppData\\Roaming\\.minecraft",
    });
    expect((await api.getSettings()).game_dir).toBe(".minecraft");
  });

  it("系统内存信息为演示设备的合理数值", async () => {
    const api = createDemoApi();
    const memory = await api.getSystemMemory();
    const gib = 1024 * 1024 * 1024;
    expect(memory.total_bytes).toBe(16 * gib);
    expect(memory.used_bytes).toBe(6 * gib);
    expect(memory.available_bytes).toBe(10 * gib);
    expect(memory.available_bytes).toBeGreaterThan(0);
    expect(memory.auto_allocate_mb).toBeGreaterThan(0);
    expect(memory.auto_allocate_mb).toBeLessThan(memory.total_bytes / (1024 * 1024));
  });

  it("实例设置的三态自动内存字段可以往返并保留 null", async () => {
    const api = createDemoApi();
    const initial = await api.getInstanceSettings("1.20.1-fabric");
    expect(initial.auto_memory).toBeNull();

    await api.saveInstanceSettings("1.20.1-fabric", {
      ...initial,
      auto_memory: true,
      max_memory_mb: 0,
    });
    expect((await api.getInstanceSettings("1.20.1-fabric")).auto_memory).toBe(true);

    await api.saveInstanceSettings("1.20.1-fabric", {
      ...initial,
      auto_memory: false,
      max_memory_mb: 3072,
    });
    const manual = await api.getInstanceSettings("1.20.1-fabric");
    expect(manual.auto_memory).toBe(false);
    expect(manual.max_memory_mb).toBe(3072);

    await api.saveInstanceSettings("1.20.1-fabric", { ...initial, auto_memory: null, max_memory_mb: 0 });
    expect((await api.getInstanceSettings("1.20.1-fabric")).auto_memory).toBeNull();

    expect(normalizeInstanceSettings({ auto_memory: true }).auto_memory).toBe(true);
    expect(normalizeInstanceSettings({ auto_memory: "yes" }).auto_memory).toBeNull();
    expect(normalizeInstanceSettings({}).auto_memory).toBeNull();
  });
});

describe("游戏目录输入与系统内存归一化", () => {
  it("默认目录在输入框里显示为空串，由占位提示", () => {
    expect(isDefaultGameDir("")).toBe(true);
    expect(isDefaultGameDir(".minecraft")).toBe(true);
    expect(isDefaultGameDir(".Minecraft")).toBe(true);
    expect(isDefaultGameDir("D:\\Games\\.minecraft")).toBe(false);

    expect(gameDirInputValue(".minecraft")).toBe("");
    expect(gameDirInputValue("")).toBe("");
    expect(gameDirInputValue("D:\\Games\\.minecraft")).toBe("D:\\Games\\.minecraft");
  });

  it("留空或写默认目录都提交空串，自定义路径去掉首尾空白", () => {
    expect(normalizeGameDirInput("")).toBe("");
    expect(normalizeGameDirInput("   ")).toBe("");
    expect(normalizeGameDirInput(".minecraft")).toBe("");
    expect(normalizeGameDirInput("  D:\\Games\\.minecraft  ")).toBe("D:\\Games\\.minecraft");
    expect(defaultSettings().game_dir).toBe(".minecraft");
  });

  it("系统内存归一化：字段缺失补 0，可用内存按未知处理", () => {
    expect(normalizeSystemMemory(null)).toEqual({
      total_bytes: 0,
      available_bytes: -1,
      used_bytes: 0,
      auto_allocate_mb: 0,
    });
    expect(normalizeSystemMemory({ total_bytes: "1024", available_bytes: "bad" })).toEqual({
      total_bytes: 1024,
      available_bytes: -1,
      used_bytes: 0,
      auto_allocate_mb: 0,
    });
    expect(
      normalizeSystemMemory({
        total_bytes: 16384,
        available_bytes: 1024,
        used_bytes: 15360,
        auto_allocate_mb: 2048,
      }),
    ).toEqual({
      total_bytes: 16384,
      available_bytes: 1024,
      used_bytes: 15360,
      auto_allocate_mb: 2048,
    });
  });
});

describe("演示后端：账号皮肤与刷新", () => {
  it("离线账号默认没有皮肤图片，设置后能读回并清除", async () => {
    const api = createDemoApi();
    const before = await api.getAccountSkin("offline:miyin");
    expect(before).toMatchObject({ source: "default", data_uri: "", offline: true });

    await api.setOfflineSkin("offline:miyin", { source: "alex", model: "slim" });
    const after = await api.getAccountSkin("offline:miyin");
    expect(after.source).toBe("alex");
    expect(after.model).toBe("slim");
    expect(after.data_uri.startsWith("data:image/")).toBe(true);

    await api.clearOfflineSkin("offline:miyin");
    expect((await api.getAccountSkin("offline:miyin")).source).toBe("default");
  });

  it("离线皮肤参数校验：本地图片与 CustomSkinAPI 的必填项", async () => {
    const api = createDemoApi();
    await expect(api.setOfflineSkin("offline:miyin", { source: "local" })).rejects.toThrow();
    await expect(
      api.setOfflineSkin("offline:miyin", { source: "custom_skin_loader_api" }),
    ).rejects.toThrow();
    await expect(
      api.setOfflineSkin("offline:miyin", {
        source: "custom_skin_loader_api",
        csl_api: "https://example.com/api",
      }),
    ).resolves.toMatchObject({ id: "offline:miyin" });
  });

  it("皮肤上传只对非离线账号可用", async () => {
    const api = createDemoApi();
    expect(await api.canUploadAccountSkin("offline:miyin")).toBe(false);
    await expect(api.uploadAccountSkin("offline:miyin", "C:/skin.png", "")).rejects.toThrow();
  });

  it("演示文件选择框返回固定皮肤路径", async () => {
    const api = createDemoApi();
    expect((await api.pickSkinFile()).endsWith("skin.png")).toBe(true);
  });

  it("离线账号刷新会报错，未知账号读取头像会报错", async () => {
    const api = createDemoApi();
    await expect(api.refreshAccount("offline:miyin")).rejects.toThrow();
    await expect(api.getAccountAvatarOrFallback("offline:missing")).rejects.toThrow();
    expect((await api.getAccountAvatarOrFallback("offline:miyin")).startsWith("data:image/")).toBe(true);
  });
});

describe("演示后端：内容分类、项目详情与更新检查", () => {
  it("分类来自该来源该类型的演示项目", async () => {
    const api = createDemoApi();
    const categories = await api.listContentCategories({ source: "modrinth", kind: "mod" });
    expect(categories.length).toBeGreaterThan(0);
    expect(categories.every((item) => item.id !== "" && item.children.length === 0)).toBe(true);
    expect(await api.listContentCategories({ source: "modrinth", kind: "world" })).toEqual([]);
  });

  it("按分类过滤搜索结果", async () => {
    const api = createDemoApi();
    const all = await api.searchContent({
      source: "modrinth",
      kind: "mod",
      query: "",
      game_version: "",
      loader: "",
      offset: 0,
      limit: 20,
      sort: "relevance",
    });
    const target = all.items[0];
    const filtered = await api.searchContent({
      source: "modrinth",
      kind: "mod",
      query: "",
      game_version: "",
      loader: "",
      offset: 0,
      limit: 20,
      sort: "relevance",
      category: target.categories[0],
    });
    expect(filtered.items.length).toBeGreaterThan(0);
    expect(filtered.items.every((item) => item.categories.includes(target.categories[0]))).toBe(
      true,
    );
  });

  it("项目详情带正文与支持的版本", async () => {
    const api = createDemoApi();
    const detail = await api.getContentProject("modrinth", "mod", "sodium");
    expect(detail.title).toBe("Sodium");
    expect(detail.body).toContain(detail.description);
    expect(detail.game_versions.length).toBeGreaterThan(0);
    await expect(api.getContentProject("modrinth", "mod", "missing")).rejects.toThrow();
  });

  it("检查更新返回一条可更新版本，安装后替换本地内容", async () => {
    const api = createDemoApi();
    const updates = await api.checkInstanceContentUpdates("1.20.1-fabric", "mods", false);
    expect(updates.length).toBe(1);
    const update = updates[0];
    expect(update.new_version_id).not.toBe("");

    await api.installContent({
      source: "modrinth",
      kind: "mod",
      project_id: "",
      version_id: update.new_version_id,
      instance_id: "1.20.1-fabric",
    });

    const content = await api.listInstanceContent("1.20.1-fabric");
    expect(content.mods.some((item) => item.base_name === update.base_name)).toBe(true);
  });

  it("内容镜像切换与实例内容类型校验", async () => {
    const api = createDemoApi();
    await expect(api.setContentMirrors(true)).resolves.toBeUndefined();
    await expect(
      api.checkInstanceContentUpdates("1.20.1-fabric", "servers", false),
    ).rejects.toThrow();
  });
});

describe("演示后端：下载缓存与日志导出", () => {
  it("读取缓存信息，清空后归零", async () => {
    const api = createDemoApi();
    const before = await api.getDownloadCacheInfo();
    expect(before.files).toBeGreaterThan(0);
    expect(before.size_bytes).toBeGreaterThan(0);
    expect(before.dir.endsWith("cache")).toBe(true);

    await api.clearDownloadCache();
    const after = await api.getDownloadCacheInfo();
    expect(after).toMatchObject({ files: 0, size_bytes: 0 });
  });

  it("导出启动器日志与任意文本文件都返回演示路径", async () => {
    const api = createDemoApi();
    expect((await api.exportLauncherLog()).endsWith("launcher.log")).toBe(true);
    expect((await api.exportTextFile("hello", "crash-report.txt")).endsWith("crash-report.txt")).toBe(
      true,
    );
  });

  it("打开日志目录与数据目录不报错", async () => {
    const api = createDemoApi();
    await expect(api.openLogsDir()).resolves.toBeUndefined();
    await expect(api.openDataDir()).resolves.toBeUndefined();
  });
});

describe("演示后端：实例加载器版本与整合包标记", () => {
  it("实例带加载器版本号，副标题写成 Forge: 47.3.0", async () => {
    const api = createDemoApi();
    const instances = await api.listInstances();
    const forge = instances.find((item) => item.id === "1.19.2-forge");
    expect(forge === undefined ? undefined : forge.loader_version).toBe("47.3.0");
    expect(instanceSubtitle(forge!)).toBe("1.19.2, Forge: 47.3.0");
  });

  it("只有整合包导入的实例带 modpack 标记", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const before = await api.listInstances();
      expect(before.every((item) => item.modpack !== true)).toBe(true);

      await api.importModpack(DEMO_MODPACK_PATH, "pack-one");
      await vi.advanceTimersByTimeAsync(5000);

      const after = await api.listInstances();
      expect(after.find((item) => item.id === "pack-one")?.modpack).toBe(true);
      const detail = await api.getInstanceDetail("pack-one");
      expect(detail.instance.modpack).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("演示后端：世界管理", () => {
  it("复制存档生成新条目，重名与非法名称被拒", async () => {
    const api = createDemoApi();
    const world = (await api.listInstanceContent("1.20.1-fabric")).worlds[0];

    const copied = await api.copyWorld("1.20.1-fabric", world.file_name, world.file_name + "-copy");
    expect(copied).toBe(world.file_name + "-copy");
    const names = (await api.listInstanceContent("1.20.1-fabric")).worlds.map((item) => item.file_name);
    expect(names).toContain(copied);
    expect(names).toContain(world.file_name);

    await expect(
      api.copyWorld("1.20.1-fabric", world.file_name, world.file_name + "-copy"),
    ).rejects.toThrow("存档已存在");
    await expect(api.copyWorld("1.20.1-fabric", world.file_name, "a/b")).rejects.toThrow(
      "存档名称不能包含",
    );
    await expect(api.copyWorld("1.20.1-fabric", world.file_name, "  ")).rejects.toThrow("请输入存档名称");
    await expect(api.copyWorld("1.20.1-fabric", "不存在的存档", "x")).rejects.toThrow("找不到存档");
  });

  it("重命名存档改名且允许只改大小写，导出返回 zip 路径", async () => {
    const api = createDemoApi();
    const world = (await api.listInstanceContent("1.20.4-vanilla")).worlds[0];

    const renamed = await api.renameWorld("1.20.4-vanilla", world.file_name, "冒险存档");
    expect(renamed).toBe("冒险存档");
    const names = (await api.listInstanceContent("1.20.4-vanilla")).worlds.map((item) => item.file_name);
    expect(names).toEqual(["冒险存档", "创造测试"]);

    // 改名成自己（只变大小写）不算重名
    expect(await api.renameWorld("1.20.4-vanilla", "冒险存档", "冒险存档")).toBe("冒险存档");
    // 与另一个存档重名被拒
    await expect(api.renameWorld("1.20.4-vanilla", "冒险存档", "创造测试")).rejects.toThrow("存档已存在");

    const path = await api.exportWorld("1.20.4-vanilla", "冒险存档");
    expect(path.endsWith("存档-冒险存档.zip")).toBe(true);
    await expect(api.exportWorld("1.20.4-vanilla", "不存在")).rejects.toThrow("找不到存档");
  });

  it("导入存档追加新存档，重名时加序号", async () => {
    const api = createDemoApi();
    const first = await api.importWorld("1.20.1-fabric");
    expect(first).toBe("导入的世界");
    const second = await api.importWorld("1.20.1-fabric");
    expect(second).toBe("导入的世界-2");
    const names = (await api.listInstanceContent("1.20.1-fabric")).worlds.map((item) => item.file_name);
    expect(names.filter((name) => name.startsWith("导入的世界"))).toHaveLength(2);
    await expect(api.importWorld("missing")).rejects.toThrow("找不到实例");
  });
});

describe("演示后端：服务器列表", () => {
  it("读取演示服务器，保存后内容清单同步", async () => {
    const api = createDemoApi();
    const before = await api.listInstanceServers("1.20.1-fabric");
    expect(before.length).toBeGreaterThan(0);
    expect(before[0].address).not.toBe("");

    await api.saveInstanceServers("1.20.1-fabric", [
      { name: "新服务器", address: "mc.example.net", accept_textures: true },
      { name: "", address: "play.example.org:25565", accept_textures: false },
    ]);
    const after = await api.listInstanceServers("1.20.1-fabric");
    expect(after).toEqual([
      { name: "新服务器", address: "mc.example.net", icon: undefined, accept_textures: true },
      { name: "play.example.org:25565", address: "play.example.org:25565", icon: undefined, accept_textures: false },
    ]);
    const content = await api.listInstanceContent("1.20.1-fabric");
    expect(content.servers.map((item) => item.name)).toEqual(["新服务器", "play.example.org:25565"]);
  });

  it("地址为空时拒绝保存", async () => {
    const api = createDemoApi();
    await expect(
      api.saveInstanceServers("1.20.1-fabric", [{ name: "空地址", address: "  ", accept_textures: false }]),
    ).rejects.toThrow("服务器地址不能为空");
  });
});

describe("演示后端：截图缩略图与实例图标", () => {
  it("截图缩略图返回 data URI，找不到文件时报错", async () => {
    const api = createDemoApi();
    const shot = (await api.listInstanceContent("1.20.1-fabric")).screenshots[0];
    const thumb = await api.getScreenshotThumbnail("1.20.1-fabric", shot.file_name);
    expect(thumb.startsWith("data:image/svg+xml")).toBe(true);
    expect(await api.getScreenshotThumbnail("1.20.1-fabric", shot.file_name)).toBe(thumb);
    await expect(api.getScreenshotThumbnail("1.20.1-fabric", "missing.png")).rejects.toThrow(
      "找不到截图",
    );
  });

  it("设置图标后实例带上标记并返回 data URI，清除后回到空", async () => {
    const api = createDemoApi();
    expect(await api.getInstanceIcon("1.20.1-fabric")).toBe("");
    expect((await api.listInstances()).find((item) => item.id === "1.20.1-fabric")?.icon).toBeUndefined();

    await api.setInstanceIcon("1.20.1-fabric", "C:\\Users\\demo\\Pictures\\icon.png");
    const src = await api.getInstanceIcon("1.20.1-fabric");
    expect(src.startsWith("data:image/")).toBe(true);
    expect((await api.listInstances()).find((item) => item.id === "1.20.1-fabric")?.icon).toBe("icon.png");

    await api.clearInstanceIcon("1.20.1-fabric");
    expect(await api.getInstanceIcon("1.20.1-fabric")).toBe("");
    expect((await api.listInstances()).find((item) => item.id === "1.20.1-fabric")?.icon).toBeUndefined();

    await expect(api.setInstanceIcon("1.20.1-fabric", " ")).rejects.toThrow("没有选择图标文件");
    await expect(api.setInstanceIcon("missing", "x.png")).rejects.toThrow("找不到实例");
  });

  it("图标随实例重命名迁移、随实例删除清空", async () => {
    const api = createDemoApi();
    await api.setInstanceIcon("1.20.4-vanilla", "C:\\icon.png");
    await api.renameInstance("1.20.4-vanilla", "1.20.4-icon");
    expect((await api.getInstanceIcon("1.20.4-icon")).startsWith("data:image/")).toBe(true);
    await api.deleteInstance("1.20.4-icon");
    await expect(api.getInstanceIcon("1.20.4-icon")).rejects.toThrow("找不到实例");
  });
});
