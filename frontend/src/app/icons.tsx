import type { ReactNode } from "react";

/** 界面里那套线性图标的字形（16×16，描边风格统一）。 */
export type IconName =
  | "account"
  | "instance"
  | "instances"
  | "download"
  | "settings"
  | "plus"
  | "import"
  | "server"
  | "mod"
  | "pack"
  | "shader"
  | "world"
  | "game"
  | "home"
  | "refresh"
  | "caret"
  | "arrow"
  | "warn"
  | "check"
  | "close"
  | "more"
  | "moreVert"
  | "search";

const GLYPHS: Record<IconName, ReactNode> = {
  account: (
    <>
      <circle cx="8" cy="5.4" r="2.6" />
      <path d="M2.9 13.6c0-2.6 2.3-4.3 5.1-4.3s5.1 1.7 5.1 4.3" />
    </>
  ),
  instance: (
    <>
      <path d="M8 1.9 13.4 4.7v6.6L8 14.1 2.6 11.3V4.7z" />
      <path d="M2.6 4.7 8 7.5l5.4-2.8M8 7.5v6.6" />
    </>
  ),
  instances: (
    <>
      <path d="M5.4 4h8M5.4 8h8M5.4 12h8" />
      <circle cx="2.6" cy="4" r="0.9" />
      <circle cx="2.6" cy="8" r="0.9" />
      <circle cx="2.6" cy="12" r="0.9" />
    </>
  ),
  download: (
    <>
      <path d="M8 2.2v7.6" />
      <path d="M5.1 7.2 8 10.1l2.9-2.9" />
      <path d="M2.8 12.4v1.4h10.4v-1.4" />
    </>
  ),
  settings: (
    <>
      <path d="M2.6 5.2h10.8M2.6 10.8h10.8" />
      <circle cx="6" cy="5.2" r="1.9" />
      <circle cx="10.2" cy="10.8" r="1.9" />
    </>
  ),
  plus: <path d="M8 3v10M3 8h10" />,
  import: (
    <>
      <path d="M8 2.2v7.2" />
      <path d="M5.2 6.8 8 9.6l2.8-2.8" />
      <path d="M2.8 12.2v1.6h10.4v-1.6" />
    </>
  ),
  server: (
    <>
      <rect x="2.4" y="2.6" width="11.2" height="4.2" rx="1.2" />
      <rect x="2.4" y="9.2" width="11.2" height="4.2" rx="1.2" />
      <path d="M5 4.7h.01M5 11.3h.01" />
    </>
  ),
  mod: (
    <>
      <path d="M8 2.2 13.2 5v6L8 13.8 2.8 11V5z" />
      <path d="M8 7.6v6.2" />
      <path d="M2.8 5 8 7.6 13.2 5" />
    </>
  ),
  pack: (
    <>
      <rect x="2.6" y="3.4" width="10.8" height="9.2" rx="1.6" />
      <path d="M2.6 6.6h10.8M6.6 6.6v6" />
    </>
  ),
  shader: (
    <>
      <circle cx="8" cy="8" r="3.1" />
      <path d="M8 1.6v1.9M8 12.5v1.9M1.6 8h1.9M12.5 8h1.9M3.5 3.5l1.3 1.3M11.2 11.2l1.3 1.3M12.5 3.5l-1.3 1.3M4.8 11.2l-1.3 1.3" />
    </>
  ),
  world: (
    <>
      <circle cx="8" cy="8" r="5.6" />
      <path d="M2.4 8h11.2M8 2.4c1.7 1.7 1.7 9.5 0 11.2M8 2.4c-1.7 1.7-1.7 9.5 0 11.2" />
    </>
  ),
  game: (
    <>
      <path d="M4.4 4.6h7.2a2.4 2.4 0 0 1 2.4 2.4v3.2a2.4 2.4 0 0 1-4.3 1.5l-.3-.4H6.6l-.3.4a2.4 2.4 0 0 1-4.3-1.5V7a2.4 2.4 0 0 1 2.4-2.4Z" />
      <path d="M6 8h1.8M6.9 7.1v1.8M10.2 8.6h.01" />
    </>
  ),
  home: (
    <>
      <path d="M2.6 7.6 8 3l5.4 4.6" />
      <path d="M4.2 7v6h7.6V7" />
    </>
  ),
  refresh: (
    <>
      <path d="M13 8a5 5 0 1 1-1.6-3.7" />
      <path d="M13.2 2.4v2.9h-2.9" />
    </>
  ),
  caret: <path d="M5.2 6.6 8 9.4l2.8-2.8" />,
  arrow: (
    <>
      <path d="M3.2 8h9.4" />
      <path d="M9 4.4 12.6 8 9 11.6" />
    </>
  ),
  warn: (
    <>
      <path d="M8 2.6 14 13H2z" />
      <path d="M8 6.6v3.2" />
      <path d="M8 11.2h.01" />
    </>
  ),
  check: <path d="M3.2 8.4 6.4 11.6 12.8 4.8" />,
  close: <path d="M4 4l8 8M12 4l-8 8" />,
  more: <path d="M3.4 8h.01M8 8h.01M12.6 8h.01" />,
  moreVert: <path d="M8 3.4v.01M8 8v.01M8 12.6v.01" />,
  search: (
    <>
      <circle cx="7.2" cy="7.2" r="4.2" />
      <path d="M10.4 10.4 13.6 13.6" />
    </>
  ),
};

/** 统一风格的线性图标（描边走 currentColor，尺寸由外层 CSS 定）。 */
export function Icon({ name }: { name: IconName }) {
  return (
    <svg className="icon" viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      {GLYPHS[name]}
    </svg>
  );
}
