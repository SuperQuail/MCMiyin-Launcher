import { describe, expect, it } from "vitest";

import { BACKGROUND_POOL, pickRandomBackgroundId, backgroundUrl, BACKGROUND_POOL_SIZE } from "./art";
import { compareVersions, createDemoApi, DEMO_RELEASES, selectLatestRelease } from "./demo";
import {
  BACKGROUND_CUSTOM,
  BACKGROUND_RANDOM,
  BACKGROUND_POOL_IDS,
  defaultSettings,
  normalizeBackground,
  normalizeSettings,
} from "./types";

describe("版本比较", () => {
  it("按数字比较，不按字符串比", () => {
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
  it("默认只挑正式版 —— 预发行直接筛掉", () => {
    const latest = selectLatestRelease(DEMO_RELEASES, false);
    expect(latest?.version).toBe("0.2.0");
    expect(latest?.prerelease).toBe(false);
  });

  it("打开预发行后才会挑到 beta", () => {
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

  it("自定义背景：没挑过时读出来是空串，挑过之后变成内置图并且背景切到 custom", async () => {
    const api = createDemoApi();
    // 没挑过：读不到东西，也不该报错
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

  it("随机挑背景总在池里，并且会避开「当前这一张」", () => {
    const current = BACKGROUND_POOL[0].id;
    // 一直返回 0 的「随机数」：避开当前这张后应该落到池里的下一张
    expect(pickRandomBackgroundId(current, () => 0)).toBe(BACKGROUND_POOL[1].id);
    expect(pickRandomBackgroundId(current, () => 0.999)).toBe(BACKGROUND_POOL[9].id);
    expect(BACKGROUND_POOL_IDS).toContain(pickRandomBackgroundId());
    // 不传排除项时按随机数落在池里
    expect(pickRandomBackgroundId(undefined, () => 0.5)).toBe(BACKGROUND_POOL[5].id);
  });

  it("归一化：认识 background 池里的值，旧值与乱填的回退到 random", () => {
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
