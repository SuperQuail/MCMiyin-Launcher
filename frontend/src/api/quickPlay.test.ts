import { describe, expect, it } from "vitest";

import {
  quickPlayTargetLabel,
  quickPlayTargetPlaceholder,
  validateQuickPlay,
  validateServerAddress,
} from "./quickPlay";

describe("快速进入校验", () => {
  it("类型为「无」时不校验目标", () => {
    expect(validateQuickPlay("", "")).toBe("");
    expect(validateQuickPlay("", "任意内容")).toBe("");
  });

  it("单人游戏要求非空且不含路径分隔符与 ..", () => {
    expect(validateQuickPlay("singleplayer", "")).toBe("请填写存档目录名");
    expect(validateQuickPlay("singleplayer", "新的世界")).toBe("");
    expect(validateQuickPlay("singleplayer", "a/b")).toContain("不能包含");
    expect(validateQuickPlay("singleplayer", "a\\b")).toContain("不能包含");
    expect(validateQuickPlay("singleplayer", "C:world")).toContain("不能包含");
    expect(validateQuickPlay("singleplayer", "..")).toContain("不能包含");
  });

  it("多人联机接受主机与主机:端口", () => {
    expect(validateQuickPlay("multiplayer", "play.example.com")).toBe("");
    expect(validateQuickPlay("multiplayer", "play.example.com:25565")).toBe("");
    expect(validateQuickPlay("multiplayer", "[::1]:25565")).toBe("");
    expect(validateQuickPlay("multiplayer", "")).toBe("请填写服务器地址");
    expect(validateQuickPlay("multiplayer", "play example")).toContain("空白");
    expect(validateQuickPlay("multiplayer", "play.example.com:70000")).toContain("1–65535");
    expect(validateQuickPlay("multiplayer", "play.example.com:abc")).toContain("1–65535");
  });

  it("地址校验单独可测", () => {
    expect(validateServerAddress(":25565")).toBe("服务器地址缺少主机名");
    expect(validateServerAddress("[::1")).toBe("服务器地址格式不正确");
    expect(validateServerAddress("host:")).toBe("");
  });

  it("目标输入框的标签与占位文字随类型切换", () => {
    expect(quickPlayTargetLabel("singleplayer")).toBe("存档目录名");
    expect(quickPlayTargetLabel("multiplayer")).toBe("服务器地址");
    expect(quickPlayTargetPlaceholder("multiplayer")).toContain(":25565");
    expect(quickPlayTargetPlaceholder("singleplayer")).toBe("新的世界");
  });
});
