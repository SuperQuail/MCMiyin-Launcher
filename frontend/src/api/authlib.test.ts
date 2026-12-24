import { describe, expect, it } from "vitest";

import { normalizeAccountValue, normalizeAuthlibLoginResult } from "./types";

const alice = { id: "11111111-1111-3111-9111-111111111111", name: "Alice" };

describe("外置登录结果归一化", () => {
  it("已完成的账号补齐缺省字段", () => {
    const result = normalizeAuthlibLoginResult({
      account: { id: "authlib:alex", name: "Alex", uuid: "uuid-alex", type: "authlib" },
    });
    expect(result.account).toEqual({
      id: "authlib:alex",
      type: "authlib",
      name: "Alex",
      uuid: "uuid-alex",
      selected: false,
    });
    expect(result.profiles).toEqual([]);
    expect(result.ticket).toBeUndefined();
  });

  it("缺少 id 的账号视为未返回", () => {
    expect(normalizeAuthlibLoginResult({ account: { name: "Alex" } }).account).toBeNull();
    expect(normalizeAuthlibLoginResult({ account: null }).account).toBeNull();
  });

  it("账号保留认证服务器与登录名，忽略空值", () => {
    const account = normalizeAccountValue(
      {
        id: "authlib:alex",
        type: "authlib",
        name: "Alex",
        uuid: "uuid-alex",
        auth_server: "https://example.com/api/yggdrasil",
        login_name: "alex@example.com",
      },
      "authlib",
    );
    expect(account?.auth_server).toBe("https://example.com/api/yggdrasil");
    expect(account?.login_name).toBe("alex@example.com");
    expect(normalizeAccountValue({ id: "authlib:alex", auth_server: "", login_name: "" }, "authlib"))
      .not.toHaveProperty("auth_server");
  });

  it("角色列表逐项 trim 并丢弃空 id", () => {
    const result = normalizeAuthlibLoginResult({
      ticket: "  ticket-1  ",
      profiles: [
        { id: `  ${alice.id} `, name: " Alice " },
        { id: "   ", name: "Ghost" },
        { name: "No id" },
        null,
      ],
    });
    expect(result.ticket).toBe("ticket-1");
    expect(result.profiles).toEqual([{ id: alice.id, name: "Alice" }]);
  });

  it("空 ticket 与非法输入安全回退", () => {
    expect(normalizeAuthlibLoginResult({ ticket: "   ", profiles: [] }).ticket).toBeUndefined();
    expect(normalizeAuthlibLoginResult({ profiles: "none" })).toEqual({
      account: null,
      profiles: [],
      ticket: undefined,
    });
    expect(normalizeAuthlibLoginResult(null)).toEqual({
      account: null,
      profiles: [],
      ticket: undefined,
    });
  });
});
