import { describe, expect, it, vi } from "vitest";

import { BACKGROUND_POOL, pickRandomBackgroundId, backgroundUrl, BACKGROUND_POOL_SIZE } from "./art";
import {
  compareVersions,
  createDemoApi,
  DEMO_AUTH_SERVERS,
  DEMO_GAME_VERSIONS,
  DEMO_LAUNCH_LINES,
  DEMO_LAUNCH_PREPARE,
  DEMO_MICROSOFT_ACCOUNT_NAME,
  DEMO_MICROSOFT_LOGIN,
  DEMO_MICROSOFT_LOGIN_MS,
  DEMO_MODPACK_PATH,
  DEMO_MODPACK_PREVIEW,
  DEMO_RELEASES,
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
  joinJvmArgs,
  normalizeBackground,
  normalizeDownload,
  normalizeGameFilter,
  normalizeGameVersion,
  normalizeSettings,
  splitJvmArgs,
  type DownloadTask,
  type InstallProgress,
  type LaunchDone,
  type LaunchLogEvent,
  type LaunchProgress,
  type MicrosoftLoginEvent,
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
    const latest = selectLatestRelease(DEMO_RELEASES, false);
    expect(latest?.version).toBe("0.2.0");
    expect(latest?.prerelease).toBe(false);
  });

  it("开启预发行后才会选到 beta", () => {
    const latest = selectLatestRelease(DEMO_RELEASES, true);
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
  });

  it("null / 非对象一律退回缺省设置", () => {
    expect(normalizeSettings(null).theme).toBe("dark");
    expect(normalizeSettings(undefined).network.use_mirrors).toBe(true);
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
      expect(progress).toHaveLength(DEMO_LAUNCH_PREPARE.length);
      expect(progress[progress.length - 1].stage).toBe("done");
      expect(progress[progress.length - 1].speed).toBe(0);
      // 累计字节单调不减
      for (let index = 1; index < progress.length; index += 1) {
        expect(progress[index].bytes_done).toBeGreaterThanOrEqual(progress[index - 1].bytes_done);
      }

      expect(lines).toHaveLength(DEMO_LAUNCH_LINES.length + 1);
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

  it("duplicateInstance 复制出独立实例，deleteInstance 删除并清空选中", async () => {
    const api = createDemoApi();
    await api.duplicateInstance("1.20.1-fabric", "1.20.1-fabric-copy");
    const list = await api.listInstances();
    expect(list.filter((item) => item.id.startsWith("1.20.1-fabric"))).toHaveLength(2);
    await expect(api.duplicateInstance("1.20.1-fabric", "1.20.1-fabric-copy")).rejects.toThrow();

    await api.deleteInstance("1.20.1-fabric");
    expect((await api.listInstances()).some((item) => item.id === "1.20.1-fabric")).toBe(false);
    expect((await api.getSettings()).selected_instance).toBe("");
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
    });
    const saved = await api.getInstanceSettings("1.20.4-vanilla");
    expect(saved.max_memory_mb).toBe(4096);
    expect(saved.jvm_args).toEqual(["-XX:+UseG1GC"]);
    expect(saved.game_args).toEqual([]);
    expect(saved.version_isolation).toBe(false);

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
  it("微软登录：返回设备码，延时后推送成功事件并新增选中的账号", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const events: MicrosoftLoginEvent[] = [];
      api.onMicrosoftLogin((event) => events.push(event));

      const login = await api.startMicrosoftLogin();
      expect(login.user_code).toBe(DEMO_MICROSOFT_LOGIN.user_code);
      expect(login.verification_uri).toMatch(/^https:\/\//);
      expect(events).toHaveLength(0);

      await vi.advanceTimersByTimeAsync(DEMO_MICROSOFT_LOGIN_MS + 10);
      expect(events).toHaveLength(1);
      expect(events[0].ok).toBe(true);
      expect(events[0].account?.type).toBe("microsoft");
      expect(events[0].account?.name).toBe(DEMO_MICROSOFT_ACCOUNT_NAME);

      const accounts = await api.listAccounts();
      const added = accounts.find((item) => item.type === "microsoft");
      expect(added?.name).toBe(DEMO_MICROSOFT_ACCOUNT_NAME);
      expect(added?.selected).toBe(true);
      expect((await api.getSettings()).selected_account).toBe(added?.id);
    } finally {
      vi.useRealTimers();
    }
  });

  it("取消微软登录后不再推送事件", async () => {
    vi.useFakeTimers();
    try {
      const api = createDemoApi();
      const events: MicrosoftLoginEvent[] = [];
      api.onMicrosoftLogin((event) => events.push(event));

      await api.startMicrosoftLogin();
      await api.cancelMicrosoftLogin();
      await vi.advanceTimersByTimeAsync(DEMO_MICROSOFT_LOGIN_MS + 10);
      expect(events).toHaveLength(0);
      // 没有会话时取消是空操作
      await expect(api.cancelMicrosoftLogin()).resolves.toBeUndefined();
    } finally {
      vi.useRealTimers();
    }
  });

  it("外置登录：认证服务器的增删与账号登录", async () => {
    const api = createDemoApi();
    const before = await api.listAuthServers();
    expect(before).toHaveLength(DEMO_AUTH_SERVERS.length);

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

  it("打开链接只接受 http / https", async () => {
    const api = createDemoApi();
    await expect(api.openUrl("https://example.com")).resolves.toBeUndefined();
    await expect(api.openUrl("file:///c:/windows")).rejects.toThrow();
  });

  it("设置里的微软客户端 ID 能存取", async () => {
    const api = createDemoApi();
    const settings = await api.getSettings();
    expect(settings.microsoft_client_id).toBe("");

    await api.saveSettings({ ...settings, microsoft_client_id: "client-id" });
    const saved = await api.getSettings();
    expect(saved.microsoft_client_id).toBe("client-id");
  });
});

describe("演示后端：整合包导入导出", () => {
  it("选择文件与读取预览返回演示数据", async () => {
    const api = createDemoApi();
    const path = await api.pickModpackFile();
    expect(path).toBe(DEMO_MODPACK_PATH);

    const preview = await api.previewModpack(path);
    expect(preview.name).toBe(DEMO_MODPACK_PREVIEW.name);
    expect(preview.format).toBe("mrpack");
    expect(preview.file_count).toBe(DEMO_MODPACK_PREVIEW.file_count);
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
      expect(created?.version).toBe(DEMO_MODPACK_PREVIEW.minecraft_version);
      expect(created?.loader).toBe(DEMO_MODPACK_PREVIEW.loader);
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
