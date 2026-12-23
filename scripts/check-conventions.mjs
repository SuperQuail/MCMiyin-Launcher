#!/usr/bin/env node
// 开发约定静态检查（约定见 AGENTS.md）。
// 这些规则都是机器可判定的硬约定，本地可用 `pnpm -C frontend run check:conventions` 执行，
// CI 中由 .github/workflows/ci.yml 的 conventions job 执行。
//
// 只用 Node 标准库，不依赖安装任何包。

import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");

/** @type {Array<{ name: string; ok: boolean; detail?: string }>} */
const results = [];

function check(name, fn) {
  try {
    const detail = fn();
    results.push({ name, ok: true, detail: detail ?? "" });
  } catch (error) {
    results.push({ name, ok: false, detail: error instanceof Error ? error.message : String(error) });
  }
}

function read(rel) {
  const abs = join(root, rel);
  if (!existsSync(abs)) throw new Error(`文件不存在：${rel}`);
  return readFileSync(abs, "utf8");
}

/** 递归收集指定扩展名的文件（相对仓库根目录的 posix 路径）。 */
function walk(relDir, exts) {
  const absDir = join(root, relDir);
  const out = [];
  if (!existsSync(absDir)) return out;
  for (const entry of readdirSync(absDir)) {
    const abs = join(absDir, entry);
    const rel = relative(root, abs).replaceAll("\\", "/");
    if (statSync(abs).isDirectory()) {
      out.push(...walk(rel, exts));
    } else if (exts.some((ext) => entry.endsWith(ext))) {
      out.push(rel);
    }
  }
  return out;
}

// ---------- 1. 开发约定文档 ----------

check("AGENTS.md 存在且写明总约定（基础功能补齐阶段 / 复刻 HMCL / 弹窗约定）", () => {
  const text = read("AGENTS.md");
  for (const keyword of ["基础功能补齐阶段", "复刻 HMCL", "弹窗"]) {
    if (!text.includes(keyword)) throw new Error(`AGENTS.md 缺少关键约定：${keyword}`);
  }
});

// ---------- 2. 弹窗必须相对整个启动器窗口，禁止绑定滚动页面 ----------

check("Sheet 组件 portal 到 document.body（窗口级定位）", () => {
  const text = read("frontend/src/ui/Sheet.tsx");
  if (!text.includes("createPortal(")) throw new Error("Sheet.tsx 没有使用 createPortal");
  if (!text.includes("document.body")) throw new Error("Sheet.tsx 没有挂到 document.body");
});

check("页面里不得手写 .sheet 遮罩结构（统一用 Sheet 组件）", () => {
  const offenders = [];
  for (const file of walk("frontend/src", [".tsx"])) {
    if (file === "frontend/src/ui/Sheet.tsx") continue;
    const text = read(file);
    const pattern = /className\s*=\s*\{?\s*["'`]sheet(?=["'`\s}])/g;
    if (pattern.test(text)) offenders.push(file);
  }
  if (offenders.length) throw new Error(`手写遮罩（应改用 <Sheet>）：${offenders.join(", ")}`);
});

check("views/**/*.css 不得使用 position: fixed（浮层统一挂窗口级）", () => {
  const offenders = [];
  for (const file of walk("frontend/src/views", [".css"])) {
    const text = read(file);
    if (/position\s*:\s*fixed/.test(text)) offenders.push(file);
  }
  if (offenders.length) throw new Error(`页面样式里出现 position: fixed：${offenders.join(", ")}`);
});

check(".view 切页动画不得保留 transform 包含块（禁用 both / forwards 填充）", () => {
  const text = read("frontend/src/app/shell.css");
  const block = text.match(/(^|\n)\.view\s*\{([^}]*)\}/);
  if (!block) throw new Error("shell.css 里找不到 .view 规则");
  const animation = block[2].match(/animation\s*:\s*([^;]+);/);
  if (!animation) return "无 animation 声明";
  const value = animation[1].trim();
  if (value === "none") return;
  if (/\b(both|forwards)\b/.test(value)) {
    throw new Error(`.view 的 animation 使用了保留终帧的填充（${value}），会继续成为 fixed 包含块`);
  }
});

// ---------- 3. 背景保持清晰（不加模糊） ----------

check(".app-backdrop 相关样式不得带 blur 滤镜", () => {
  const offenders = [];
  for (const file of walk("frontend/src", [".css"])) {
    const text = read(file);
    const rule = /([^{}]+)\{([^{}]*)\}/g;
    for (const match of text.matchAll(rule)) {
      const selector = match[1];
      if (!selector.includes(".app-backdrop")) continue;
      // 去掉明确写 none 的声明后，剩下的声明里不允许出现 blur(。
      const body = match[2].replace(/(?:-webkit-)?(?:backdrop-)?filter\s*:\s*none\s*;?/g, "");
      if (/blur\s*\(/.test(body)) offenders.push(`${file} :: ${selector.trim().replace(/\s+/g, " ")}`);
    }
  }
  if (offenders.length) throw new Error(`背景层被加了模糊：${offenders.join("；")}`);
});

// ---------- 4. 顶部工具栏为不透明实色 ----------

check("--topbar-glass 为实色（不透明 #hex，不是半透明/渐变）", () => {
  const text = read("frontend/src/styles/tokens.css");
  const values = [...text.matchAll(/--topbar-glass\s*:\s*([^;]+);/g)].map((m) => m[1].trim());
  if (values.length === 0) throw new Error("tokens.css 里找不到 --topbar-glass");
  const bad = values.filter((v) => !/^#[0-9a-fA-F]{3,8}$/.test(v));
  if (bad.length) throw new Error(`--topbar-glass 不是实色：#${bad.join(" / ")}`);
});

// ---------- 5. 不使用 HMCL logo / 已废弃旧资产 ----------

check("frontend/public/art 不含 HMCL logo 文件（icon* 前缀）", () => {
  const dir = join(root, "frontend/public/art");
  if (!existsSync(dir)) return;
  const bad = readdirSync(dir).filter((name) => name.toLowerCase().startsWith("icon"));
  if (bad.length) throw new Error(`存在 HMCL logo 文件：${bad.join(", ")}`);
});

check("已废弃的旧头像资产 frontend/public/miyin/chibi.png 不存在", () => {
  if (existsSync(join(root, "frontend/public/miyin/chibi.png"))) {
    throw new Error("frontend/public/miyin/chibi.png 应已删除");
  }
});

// ---------- 6. 特定功能默认值 ----------

check("下载页默认筛选正式版（后端 GameFilterRelease / 前端 release）", () => {
  const backend = read("internal/config/settings.go");
  if (!/defaultGameFilter\s*=\s*GameFilterRelease/.test(backend)) {
    throw new Error("internal/config/settings.go 的 defaultGameFilter 不是 GameFilterRelease");
  }
  const frontend = read("frontend/src/api/types.ts");
  if (!/DEFAULT_GAME_FILTER\s*(?::\s*GameFilter)?\s*=\s*"release"/.test(frontend)) {
    throw new Error('frontend/src/api/types.ts 的 DEFAULT_GAME_FILTER 不是 "release"');
  }
});

check("多线程下载器默认开启", () => {
  const backend = read("internal/config/settings.go");
  if (!/defaultDownloadEnabled\s*=\s*true/.test(backend)) {
    throw new Error("internal/config/settings.go 的 defaultDownloadEnabled 不是 true");
  }
});

// ---------- 输出 ----------

let failed = 0;
for (const r of results) {
  if (!r.ok) failed++;
  const mark = r.ok ? "✓" : "✗";
  console.log(`${mark} ${r.name}${r.detail ? ` — ${r.detail}` : ""}`);
}
console.log(`\n${results.length - failed}/${results.length} 项约定检查通过`);
if (failed > 0) process.exit(1);
