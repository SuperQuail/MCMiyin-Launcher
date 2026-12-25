# 弥音版 Minecraft 启动器 · 后续开发计划

> 本文档只记录尚未实现的功能与后续计划。已完成功能的行为说明见 `docs/INSTALL.md`、`docs/LAUNCH.md`、`docs/M5.md`、`docs/M6.md`、`docs/BUILD.md`、`docs/ALIGNMENT.md`。

---

## M6 · 完善与发布（剩余项）

### 1. 启动与体验补充
- 主题包（对齐 HMCL 主题包清单、外观与资源资产；当前仅背景池与自定义背景）。
- 其它加载器安装（LiteLoader / OptiFabric / Cleanroom）。
- 离线皮肤进游戏生效（内嵌 Yggdrasil 服务）。
- 多游戏目录切换、世界页「启动并进入世界」、截图全尺寸预览、服务器图标编辑。

### 3. 发布准备
- 应用图标、版本信息与绿色版打包配置复核。
- 在干净的 Windows 10 / 11 环境验证安装、启动与自更新全流程。
- 在真实的 Linux（GTK3 + WebKit2GTK 4.0）与 macOS（通用二进制）环境运行验证，确认窗口、路径与进程行为。
- 静态美术素材许可复核。

---

## 范围外（明确不做）

- Terracotta 联机。
- 更新通道切换与公告卡片：更新保持走 GitHub Releases（更新提示里展示发布说明）。
- HMCL 3.17 `patches` 清单的写入（只读取兼容，仍写标准合并 JSON）。

## 待评估项（来自对齐检查）

- 启动界面：`${clientid}` / `${auth_xuid}`（账号记录未保存这两个字段，占位符保持原样）。
- 渲染后端选择（Mesa / Vulkan）。
- 实例 `lastPlayed` 与文件管理器细节对齐。

完整差异记录见 `docs/ALIGNMENT.md`。

---

## 风险点

- **微软登录**：登录使用内置的公共客户端 ID（与 HMCL 官方包一致），走微软 OAuth 与 Xbox Live 服务，受网络环境与微软接口变更影响。
- **网络可达性**：NeoForge Maven、authlib-injector 下载、Adoptium 与各内容来源受网络环境影响，镜像与回退需按实际可用性验证。
- **镜像源与 API 变更**：Modrinth / CurseForge / BMCLAPI 接口变化可能影响远程内容与下载。
- **桌面运行库**：Windows 需要 Edge WebView2 Runtime；Linux 需要 GTK3 与 WebKit2GTK 4.0（构建需开发包）；macOS 需要 10.15 及以上。
- **跨平台构建**：Windows 主机上的 Wails 不支持交叉编译 Linux / macOS，需在对应系统或 CI 原生 runner 上构建（见 `docs/BUILD.md`）。
