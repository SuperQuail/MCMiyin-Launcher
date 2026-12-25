import { createRoot } from "react-dom/client";

import { applyInitialCursor } from "./api/customCursor";
import { App } from "./app/App";
import { installWebviewGuards } from "./app/webviewGuards";
import { applyInitialTheme } from "./state/theme";

import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/ripple.css";
import "./app/shell.css";
// 液态玻璃层放最后：它要盖过 base.css / toast.css 里的实色表面
import "./styles/glass.css";

// 界面固定夜间调色：在 render 之前写入 data-theme="dark"，保证首帧即为深色
applyInitialTheme();
// 自定义鼠标指针：默认开启，在首帧之前替换样式表中的 cursor 规则，避免短暂显示系统指针
applyInitialCursor();
// 屏蔽浏览器的默认行为（刷新、缩放、拖入文件跳转、中键新窗口）；开发模式保留开发者工具快捷键
installWebviewGuards({
  allow: import.meta.env.DEV ? ["F12", "Ctrl+Shift+I", "Ctrl+Shift+J", "Ctrl+Shift+C"] : [],
});

const container = document.getElementById("app");
if (!container) throw new Error("Mount point #app not found");

// 清除 index.html 中的静态占位（「正在启动…」），否则会被 React 内容推到下方
container.textContent = "";

createRoot(container).render(<App />);
