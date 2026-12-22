import type { ViewId } from "../state/AppState";

/** 页面 id → 标题（标题栏右侧那一段 + 侧栏高亮）。 */
export const VIEW_TITLES: Record<ViewId, string> = {
  home: "主页",
  instance: "实例设置",
  instances: "实例管理",
  download: "下载",
  accounts: "账号",
  settings: "启动器设置",
};
