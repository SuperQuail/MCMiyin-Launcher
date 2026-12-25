import { useEffect, useRef, useState } from "react";

import { api } from "../api/bridge";
import { useI18n, type MessageKey } from "../i18n";
import { errorText, useAppState } from "../state/AppState";
import { FloatingMenu, type MenuEntry } from "./FloatingMenu";
import { applyEdit, editableContextActions, type EditAction } from "./contextMenu";

/** 编辑动作 → 文案键。 */
const EDIT_LABEL: Record<EditAction, MessageKey> = {
  cut: "app.contextMenu.cut",
  copy: "app.contextMenu.copy",
  paste: "app.contextMenu.paste",
  selectAll: "app.contextMenu.selectAll",
};

/**
 * 右键菜单宿主（对齐 HSCL 外壳的 `ContextMenu`）。
 *
 * 整个窗口统一拦截原生右键菜单：桌面壳的原生菜单包含刷新 / 另存为 / 检查元素，
 * 与启动器无关。输入框里给出编辑动作，其余位置给出刷新数据、打开数据目录与设置。
 *
 * 组件已自行处理右键的位置（实例行、启动区）会在自己的处理器里 `preventDefault`，
 * 这里看到 `defaultPrevented` 就不再弹出通用菜单。菜单本体复用 `FloatingMenu`
 * （portal 到 `document.body`，不受页面滚动影响）。
 */
export function ContextMenu({ onOpenSettings }: { onOpenSettings: () => void }) {
  const app = useAppState();
  const { t } = useI18n();
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuEntry[] } | null>(null);

  // 监听只注册一次，条目构造每次渲染更新：闭包通过 ref 取到最新的状态与文案
  const build = useRef<(field: HTMLInputElement | HTMLTextAreaElement | null) => MenuEntry[]>(() => []);
  build.current = (field) => {
    if (field) {
      return editableContextActions(field.type).map((action) => ({
        id: action,
        label: t(EDIT_LABEL[action]),
        onSelect: () => void applyEdit(field, action),
      }));
    }
    return [
      { id: "refresh", label: t("app.contextMenu.refresh"), onSelect: () => void app.refresh() },
      {
        id: "openDataDir",
        label: t("app.contextMenu.openDataDir"),
        onSelect: () => {
          void api.openDataDir().catch((error: unknown) => {
            app.notify("error", t("notify.openDataDirFailed", { error: errorText(error) }));
          });
        },
      },
      { id: "sep", separator: true },
      { id: "settings", label: t("app.view.settings"), onSelect: onOpenSettings },
    ];
  };

  useEffect(() => {
    const onContextMenu = (event: MouseEvent) => {
      if (event.defaultPrevented) return;
      event.preventDefault();
      const field = (event.target as HTMLElement | null)?.closest<HTMLInputElement | HTMLTextAreaElement>(
        "input, textarea",
      );
      setMenu({ x: event.clientX, y: event.clientY, items: build.current(field ?? null) });
    };
    window.addEventListener("contextmenu", onContextMenu);
    return () => window.removeEventListener("contextmenu", onContextMenu);
  }, []);

  if (!menu) return null;
  return <FloatingMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => setMenu(null)} />;
}
