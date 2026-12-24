/**
 * 快速进入（对齐 HMCL `settings.game.quick_play`）的校验口径。
 *
 * 规则与 Go 侧 `internal/instance/settings.go` 的 `normalizeQuickPlay` 一致：
 * 单人游戏的目录名不能含路径分隔符与 `..`，多人联机的地址是 `主机` 或 `主机:端口`
 * （端口 1–65535，也接受 IPv6 的 `[::1]:25565`）。
 */

import { t } from "../i18n";
import type { QuickPlayType } from "./types";

/** 校验快速进入设置：合法返回空串，否则返回提示文字。 */
export function validateQuickPlay(type: QuickPlayType, target: string): string {
  const value = target.trim();
  if (type === "") return "";
  if (type === "singleplayer") {
    if (!value) return t("quickPlay.error.saveName");
    if (/[\\/:]/.test(value) || value.includes("..")) return t("quickPlay.error.saveNameChars");
    return "";
  }
  return validateServerAddress(value);
}

/** 校验服务器地址（`host` 或 `host:port`）。 */
export function validateServerAddress(address: string): string {
  if (!address) return t("quickPlay.error.serverAddress");
  if (/\s/.test(address)) return t("quickPlay.error.serverWhitespace");

  let host = address;
  let port = "";
  if (address.startsWith("[")) {
    const end = address.indexOf("]");
    if (end < 0) return t("quickPlay.error.serverFormat");
    host = address.slice(1, end);
    const rest = address.slice(end + 1);
    if (rest) {
      if (!rest.startsWith(":")) return t("quickPlay.error.serverFormat");
      port = rest.slice(1);
    }
  } else {
    const index = address.lastIndexOf(":");
    if (index >= 0) {
      host = address.slice(0, index);
      port = address.slice(index + 1);
    }
  }

  if (!host) return t("quickPlay.error.serverHost");
  if (/[\\/]/.test(host) || host.includes("..")) return t("quickPlay.error.serverFormat");
  if (port) {
    const parsed = Number(port);
    if (!Number.isInteger(parsed) || parsed < 1 || parsed > 65535) {
      return t("quickPlay.error.serverPort");
    }
  }
  return "";
}

/** 快速进入设置里目标输入框的标签（按类型切换）。 */
export function quickPlayTargetLabel(type: QuickPlayType): string {
  return type === "multiplayer" ? t("quickPlay.target.server") : t("quickPlay.target.save");
}

/** 快速进入设置里目标输入框的占位文字。 */
export function quickPlayTargetPlaceholder(type: QuickPlayType): string {
  return type === "multiplayer" ? "play.example.com:25565" : t("quickPlay.placeholder.save");
}
