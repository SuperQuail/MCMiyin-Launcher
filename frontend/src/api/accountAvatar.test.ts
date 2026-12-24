import { describe, expect, it } from "vitest";

import { pendingAvatarIds, pruneAvatars } from "./accountAvatar";
import type { Account } from "./types";

function account(id: string): Account {
  return { id, type: "offline", name: id, uuid: "00000000-0000-3000-9000-000000000000" };
}

describe("账号头像加载口径", () => {
  it("只挑没有头像、也不在请求中的账号", () => {
    const list = [account("a"), account("b"), account("c")];
    const loaded = { a: "data:image/png;base64,AA" };
    const requested = new Set(["b"]);

    expect(pendingAvatarIds(list, loaded, requested)).toEqual(["c"]);
  });

  it("全部已加载或在途时不重复请求", () => {
    const list = [account("a"), account("b")];
    const loaded = { a: "data:image/png;base64,AA", b: "data:image/png;base64,BB" };
    expect(pendingAvatarIds(list, loaded, new Set())).toEqual([]);
  });

  it("清掉已删除账号的头像，保留仍在列表里的条目", () => {
    const loaded = { a: "data:image/png;base64,AA", gone: "data:image/png;base64,CC" };
    expect(pruneAvatars(loaded, [account("a"), account("b")])).toEqual({
      a: "data:image/png;base64,AA",
    });
  });

  it("没有可清理的条目时返回原对象，避免多余渲染", () => {
    const loaded = { a: "data:image/png;base64,AA" };
    expect(pruneAvatars(loaded, [account("a"), account("b")])).toBe(loaded);
  });
});
