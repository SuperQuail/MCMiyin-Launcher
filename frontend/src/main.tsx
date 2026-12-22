import { createRoot } from "react-dom/client";

import { applyInitialCursor } from "./api/customCursor";
import { App } from "./app/App";
import { applyInitialTheme } from "./state/useTheme";

import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/ripple.css";
import "./app/shell.css";

// 首屏主题要在 render 之前贴上去，否则会先按浅色画一帧
applyInitialTheme();
// 自定义鼠标指针：默认开启，在首帧之前把样式表里的 cursor 规则换掉，避免闪一下系统指针
applyInitialCursor();

const container = document.getElementById("app");
if (!container) throw new Error("找不到挂载点 #app");

// index.html 里那段静态占位（「正在启动…」）该让位了 —— 留着会被 React 顶到下面
container.textContent = "";

createRoot(container).render(<App />);
