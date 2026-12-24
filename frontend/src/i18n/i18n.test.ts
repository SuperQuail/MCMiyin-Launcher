import { describe, expect, it } from "vitest";

import { enUS } from "./en-US";
import {
  DEFAULT_LANGUAGE,
  getLanguage,
  normalizeLanguage,
  setLanguage,
  subscribeLanguage,
  t,
} from "./index";
import { zhCN } from "./zh-CN";

/** 每个用例结束时回到缺省语言，避免用例之间互相影响。 */
function resetLanguage(): void {
  setLanguage(DEFAULT_LANGUAGE);
}

describe("i18n 基础", () => {
  it("缺省语言是简体中文", () => {
    resetLanguage();
    expect(getLanguage()).toBe("zh-CN");
    expect(t("common.cancel")).toBe("取消");
    expect(t("app.title")).toBe("弥音启动器");
  });

  it("未知语言取值回退到缺省语言", () => {
    expect(normalizeLanguage("en-US")).toBe("en-US");
    expect(normalizeLanguage("fr-FR")).toBe("zh-CN");
    expect(normalizeLanguage(null)).toBe("zh-CN");
    expect(normalizeLanguage(undefined)).toBe("zh-CN");
  });

  it("插值替换同名参数，未提供的占位符原样保留", () => {
    resetLanguage();
    expect(t("notify.installed", { name: "1.21.4" })).toBe("已安装 1.21.4");
    expect(t("install.headline.running", { stage: "下载依赖库" })).toBe("正在下载依赖库");
    // 少传参数时保留占位符，不输出 undefined
    expect(t("notify.installed")).toBe("已安装 {name}");
    expect(t("notify.installed", { other: "x" })).toBe("已安装 {name}");
  });

  it("切换语言后取到英文文案，并且只在变化时通知订阅者", () => {
    resetLanguage();
    let calls = 0;
    const off = subscribeLanguage(() => {
      calls += 1;
    });

    setLanguage("en-US");
    expect(getLanguage()).toBe("en-US");
    expect(t("common.cancel")).toBe("Cancel");
    expect(calls).toBe(1);

    // 同一种语言重复设置不再通知
    setLanguage("en-US");
    expect(calls).toBe(1);

    setLanguage("zh-CN");
    expect(calls).toBe(2);
    expect(t("common.cancel")).toBe("取消");

    off();
    setLanguage("en-US");
    expect(calls).toBe(2);
    resetLanguage();
  });

  it("英文缺键时回退到中文，中文也没有时回退到键名", () => {
    resetLanguage();
    setLanguage("en-US");
    // 类型上不存在这些键，测试里强制转换来验证运行时兜底
    const translate = t as (key: string) => string;
    expect(translate("common.cancel")).toBe("Cancel");
    expect(translate("no.such.key")).toBe("no.such.key");
    resetLanguage();
  });

  it("切换语言时同步 <html lang> 与窗口标题", () => {
    resetLanguage();
    setLanguage("en-US");
    expect(document.documentElement.lang).toBe("en-US");
    expect(document.title).toBe("Miyin Launcher");

    setLanguage("zh-CN");
    expect(document.documentElement.lang).toBe("zh-CN");
    expect(document.title).toBe("弥音启动器");
  });
});

describe("中英字典一致性", () => {
  it("两份字典的键集合一致且没有空文案", () => {
    const zhKeys = Object.keys(zhCN).sort();
    const enKeys = Object.keys(enUS).sort();
    expect(enKeys).toEqual(zhKeys);
    for (const key of zhKeys) {
      expect(zhCN[key as keyof typeof zhCN], key).not.toBe("");
      expect(enUS[key as keyof typeof enUS], key).not.toBe("");
    }
  });

  it("英文文案不含中文字符", () => {
    const cjk = /[\u4e00-\u9fff\u3000-\u303f\uff00-\uffef]/;
    const offenders = Object.entries(enUS)
      .filter(([, value]) => cjk.test(value))
      .map(([key]) => key);
    expect(offenders).toEqual([]);
  });

  it("占位符在两种语言里一一对应", () => {
    const placeholders = (text: string) => [...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
    const mismatched: string[] = [];
    for (const key of Object.keys(zhCN) as (keyof typeof zhCN)[]) {
      const zh = placeholders(zhCN[key]).join(",");
      const en = placeholders(enUS[key]).join(",");
      if (zh !== en) mismatched.push(`${key}: zh(${zh}) / en(${en})`);
    }
    expect(mismatched).toEqual([]);
  });
});
