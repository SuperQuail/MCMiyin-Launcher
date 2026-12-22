import { describe, expect, it } from "vitest";

import { compareVersions, createDemoApi, DEMO_RELEASES, selectLatestRelease } from "./demo";
import { defaultSettings, normalizeSettings } from "./types";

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
  it("默认设置里：接收预发行是关的、自定义指针是开的", () => {
    const settings = defaultSettings();
    expect(settings.network.receive_prerelease_updates).toBe(false);
    expect(settings.network.use_mirrors).toBe(true);
    expect(settings.custom_cursor).toBe(true);
    expect(settings.theme).toBe("dark");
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
