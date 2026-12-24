/**
 * 轻量国际化。
 *
 * 语言状态放在模块级（不在 React 状态里）：`t()` 可以在组件之外（`api/*` 的纯函数、
 * 事件回调、toast）直接调用；`useI18n()` 通过 `useSyncExternalStore` 订阅语言变化，
 * 切换语言时依赖它的组件立即重渲染。
 *
 * 语言取自设置里的 `settings.language`（缺省 `zh-CN`）；字典见 `zh-CN.ts` / `en-US.ts`，
 * 键名带命名空间前缀（`common.` / `app.` / `download.` 等）。
 */

import { useCallback, useSyncExternalStore } from "react";

import { enUS } from "./en-US";
import { zhCN, type MessageKey } from "./zh-CN";

export type { MessageKey };

/** 界面语言（与 Go 侧 `config.Settings.Language` 一致）。 */
export type Language = "zh-CN" | "en-US";

/** 支持的语言。 */
export const LANGUAGES: Language[] = ["zh-CN", "en-US"];

/** 缺省语言。 */
export const DEFAULT_LANGUAGE: Language = "zh-CN";

/** 文案插值参数：模板里的 `{name}` 由同名参数替换。 */
export type TranslateParams = Record<string, string | number>;

let current: Language = DEFAULT_LANGUAGE;
const listeners = new Set<() => void>();

/** 把任意取值规整成受支持的语言；未知取值回退到缺省语言。 */
export function normalizeLanguage(raw: unknown): Language {
  return raw === "en-US" ? "en-US" : DEFAULT_LANGUAGE;
}

/** 当前语言。 */
export function getLanguage(): Language {
  return current;
}

/** 订阅语言变化（返回取消订阅函数）。 */
export function subscribeLanguage(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/**
 * 取一条文案。
 *
 * 英文缺键时回退到中文，再回退到键名本身；`params` 里的同名参数替换模板中的 `{name}`。
 */
export function t(key: MessageKey, params?: TranslateParams): string {
  const dict = current === "en-US" ? enUS : zhCN;
  const template = dict[key] ?? zhCN[key] ?? key;
  if (!params) return template;
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match,
  );
}

/** 把语言写到 `<html lang>` 与 `document.title` 上。 */
export function applyDocumentLanguage(): void {
  if (typeof document === "undefined") return;
  document.documentElement.lang = current;
  document.title = t("app.title");
}

/**
 * 切换语言。
 *
 * 只在取值变化时通知订阅者；同时同步 `<html lang>` 与窗口标题。
 */
export function setLanguage(raw: unknown): Language {
  const next = normalizeLanguage(raw);
  if (next !== current) {
    current = next;
    for (const listener of [...listeners]) listener();
  }
  applyDocumentLanguage();
  return current;
}

export interface I18n {
  language: Language;
  t: (key: MessageKey, params?: TranslateParams) => string;
}

/** 组件里取语言与取值函数；语言变化时组件重渲染。 */
export function useI18n(): I18n {
  const language = useSyncExternalStore(subscribeLanguage, getLanguage, getLanguage);
  const translate = useCallback(
    (key: MessageKey, params?: TranslateParams) => t(key, params),
    // `t` 读取模块级语言状态，语言变化时需要换一个新的函数引用
    [language],
  );
  return { language, t: translate };
}
