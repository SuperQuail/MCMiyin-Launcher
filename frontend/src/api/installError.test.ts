import { describe, expect, it } from "vitest";

import { installErrorText, splitInstallError } from "./installError";

/** 后端真实推过的那条 404：依赖库在镜像与官方都拿不到。 */
const LIB_404 =
  "install: 下载依赖库 org.lwjgl:lwjgl:lwjgl-platform:2.9.1 失败: " +
  "镜像（https://bmclapi2.bangbang93.com/maven/org/lwjgl/lwjgl/lwjgl-platform/2.9.1/lwjgl-platform-2.9.1-natives-windows.jar）" +
  "与官方地址均下载失败（镜像: HTTP 404；官方: HTTP 404）";

describe("splitInstallError", () => {
  it("依赖库 404：摘要只留「下载依赖库 … 失败」，镜像 / 官方细节归入细节", () => {
    const { summary, detail } = splitInstallError(LIB_404);
    expect(summary).toBe("下载依赖库 org.lwjgl:lwjgl:lwjgl-platform:2.9.1 失败");
    expect(detail.startsWith("镜像（https://bmclapi2.bangbang93.com/")).toBe(true);
    expect(detail).toContain("与官方地址均下载失败");
    expect(detail).toContain("官方: HTTP 404");
    // 摘要里带冒号的依赖库名不能被切断
    expect(summary).toContain("lwjgl-platform:2.9.1");
    // 「install: 」前缀属于噪音
    expect(summary).not.toContain("install:");
    expect(detail).not.toContain("install:");
  });

  it("客户端 jar 失败", () => {
    const raw =
      "install: 下载客户端 jar 失败: 镜像（https://bmclapi2.bangbang93.com/version/1.21.4/client.jar）" +
      "与官方地址均下载失败（镜像: HTTP 404；官方: HTTP 404）";
    expect(splitInstallError(raw)).toEqual({
      summary: "下载客户端 jar 失败",
      detail:
        "镜像（https://bmclapi2.bangbang93.com/version/1.21.4/client.jar）" +
        "与官方地址均下载失败（镜像: HTTP 404；官方: HTTP 404）",
    });
  });

  it("拉取版本清单失败", () => {
    const raw =
      'install: 拉取版本清单失败: Get "https://launchermeta.mojang.com/mc/game/version_manifest_v2.json": ' +
      "dial tcp: lookup launchermeta.mojang.com: no such host";
    expect(splitInstallError(raw)).toEqual({
      summary: "拉取版本清单失败",
      detail:
        'Get "https://launchermeta.mojang.com/mc/game/version_manifest_v2.json": ' +
        "dial tcp: lookup launchermeta.mojang.com: no such host",
    });
  });

  it("全角冒号同样能拆", () => {
    expect(splitInstallError("install: 解析版本清单失败：unexpected end of JSON input")).toEqual({
      summary: "解析版本清单失败",
      detail: "unexpected end of JSON input",
    });
  });

  it("没有「失败: 」包装的短错误：整段作摘要，细节为空", () => {
    expect(splitInstallError("install: 版本清单里没有任何版本")).toEqual({
      summary: "版本清单里没有任何版本",
      detail: "",
    });
    expect(splitInstallError('install: 版本清单里找不到版本 "9.9.9"，请检查版本号是否正确')).toEqual({
      summary: '版本清单里找不到版本 "9.9.9"，请检查版本号是否正确',
      detail: "",
    });
  });

  it("「非法」+ 冒号也按包装拆", () => {
    const raw = 'install: 依赖库 "x:y:1.0" 的路径 "../../etc/passwd" 非法: 路径越出游戏目录';
    expect(splitInstallError(raw)).toEqual({
      summary: '依赖库 "x:y:1.0" 的路径 "../../etc/passwd" 非法',
      detail: "路径越出游戏目录",
    });
  });

  it("标记词后面不是冒号时不拆（含「含非法字符」这种半句）", () => {
    const raw = 'install: 版本 id "../x" 含非法字符';
    expect(splitInstallError(raw)).toEqual({ summary: '版本 id "../x" 含非法字符', detail: "" });
  });

  it("标记词在开头时不截出「失败」半句", () => {
    expect(splitInstallError("install: 失败: 写不进目标目录")).toEqual({
      summary: "失败: 写不进目标目录",
      detail: "",
    });
  });

  it("没有 install: 前缀也能拆", () => {
    expect(splitInstallError("下载资源索引 17 失败: HTTP 404")).toEqual({
      summary: "下载资源索引 17 失败",
      detail: "HTTP 404",
    });
  });

  it("空串与纯空白：两层都空", () => {
    expect(splitInstallError("")).toEqual({ summary: "", detail: "" });
    expect(splitInstallError("   ")).toEqual({ summary: "", detail: "" });
    expect(splitInstallError("install: ")).toEqual({ summary: "", detail: "" });
  });

  it("细节里的换行原样保留", () => {
    const raw = "install: 下载依赖库 a:b:1.0 失败: 镜像: HTTP 404\n官方: HTTP 404";
    expect(splitInstallError(raw)).toEqual({
      summary: "下载依赖库 a:b:1.0 失败",
      detail: "镜像: HTTP 404\n官方: HTTP 404",
    });
  });
});

describe("installErrorText", () => {
  it("提示条只带摘要", () => {
    expect(installErrorText(LIB_404)).toBe("安装失败：下载依赖库 org.lwjgl:lwjgl:lwjgl-platform:2.9.1 失败");
    expect(installErrorText("install: 版本清单里没有任何版本")).toBe("安装失败：版本清单里没有任何版本");
  });

  it("空错误只留「安装失败」", () => {
    expect(installErrorText("")).toBe("安装失败");
  });
});
