# 原版安装系统设计（internal/install）

> 目标：把「下载并装好一个原版 Minecraft」拆成一条可观测、可取消、可续装的流水线，
> 产出与官方启动器 / HMCL 完全兼容的 `.minecraft` 目录。
>
> 代码：`internal/install`（纯标准库，无网络实现）。测试：同目录 `*_test.go`（全假 Fetcher，不访问外网）。

---

## 1. 分层

```text
前端（安装向导）
   │  Wails 绑定：ListGameVersions() / InstallVersion(id)
   │  事件：install:progress（StageProgress）/ install:done / install:error
   ▼
app.go（绑定层，只做参数校验、并发闸门、把 ctx 与进度回调转成事件）
   │
   ▼
internal/install（安装流水线：清单 → 版本 JSON → 客户端 → 库 → natives → 资源）
   │  Fetcher 接口：Fetch(ctx, url, dest, sha1, onProgress)
   ▼
internal/download（下载引擎：多线程、分片续传、重试、sha1 校验、并发队列）
```

四条边界，各管一件事：

| 层 | 职责 | 不做什么 |
| --- | --- | --- |
| `internal/download` | 把一个 URL 落到本地文件：分片并发、断点续传、重试、sha1 校验、字节进度 | 不认识 Minecraft 的目录结构与业务概念 |
| `internal/install` | 决定「要下哪些文件、放到哪里、怎么解压、按什么顺序」，并上报阶段进度 | 不做 HTTP，不决定线程数与重试策略 |
| `app.go` | 构造 `Installer`（注入 `download.Manager` 作为 `Fetcher`），把进度回调转成 Wails 事件，做「同一时刻只装一个版本」的闸门 | 不含安装逻辑 |
| 前端 | 版本列表、安装进度条、错误提示 | 不拼路径、不拼 URL |

关键约定是那个 `Fetcher` 接口：

```go
type Fetcher interface {
	Fetch(ctx context.Context, url, dest, sha1Hex string, onProgress func(done, total int64)) error
}
```

`install` 只依赖这三个契约：写进 `dest`、`sha1Hex` 非空时校验、响应 `ctx` 取消。
所以 `internal/install` **不 import `internal/download`**，两边可以并行开发、独立测试。

---

## 2. `.minecraft` 目录布局

`GameDir` 即 `.minecraft`，布局对齐官方启动器与 HMCL（两者目录互通，可以互相识别已装版本）：

```text
.minecraft/
├─ versions/
│  ├─ .manifest.json              版本清单缓存（version_manifest_v2.json 原文）
│  ├─ .manifest.json.tmp          拉取中的临时文件（解析成功才改名）
│  └─ 1.20.1/
│     ├─ 1.20.1.json              版本描述文件
│     ├─ 1.20.1.jar               客户端 jar
│     └─ natives/                 natives 解压目录（java.library.path 指向它）
│        └─ *.dll / *.so / *.jnilib
├─ libraries/
│  └─ com/example/lib/1.0/lib-1.0.jar         Maven 仓库相对路径
├─ assets/
│  ├─ indexes/5.json              资源索引
│  └─ objects/ab/abcdef…          资源对象（前两位 hash 作子目录）
└─ （运行时由启动/游戏产生的：mods/、saves/、logs/、options.txt…）
```

要点：

- 版本目录名 = 版本 id，文件名为 `<id>.json` / `<id>.jar`（HMCL 与官方都按这个规则扫描）。
- `libraries/` 与 `assets/` 是所有版本共享的，装第二个版本时已存在的文件会被覆盖重下（引擎层可优化成跳过，见 §6）。
- `versions/.manifest.json` 不在版本目录里，不会被版本扫描器误认成实例。

---

## 3. 各阶段职责与进度事件

`InstallVersion(ctx, versionID, onProgress)` 依次跑 7 个阶段，每步都发 `StageProgress`：

| # | `Stage` | 做什么 | 产物 | Done/Total 单位 |
| --- | --- | --- | --- | --- |
| 1 | `manifest` | 拉 `version_manifest_v2.json`，定位目标版本（顺便拿到版本 JSON 的 sha1） | `versions/.manifest.json` | 0/1 → 1/1 |
| 2 | `version` | 下载版本描述文件并解析 | `versions/<id>/<id>.json` | 0/1 → 1/1 |
| 3 | `client` | 下载客户端 jar（sha1 取自版本 JSON） | `versions/<id>/<id>.jar` | **字节** |
| 4 | `libraries` | 按 `rules` 过滤后逐个下载 `downloads.artifact` | `libraries/<path>` | **库个数** |
| 5 | `natives` | 下载当前平台的 natives 分类器包并解压 | `libraries/<path>` + `versions/<id>/natives/` | **本地库个数** |
| 6 | `assets` | 下资源索引，再逐个下资源对象（sha1 = hash） | `assets/indexes/`、`assets/objects/` | 索引 0/1 → **对象个数** |
| 7 | `done` | 收尾 | — | 1/1，`Message = "安装完成"` |

```go
type StageProgress struct {
	Version string // 版本 id
	Stage   string // manifest / version / client / libraries / assets / natives / done
	Message string // 简短书面中文，如 "下载依赖库 3/12"
	Done    int64  // 当前阶段已完成数
	Total   int64  // 当前阶段总数（0 表示不确定）
}
```

- `Message` 里的序号表示**正在处理第几个**，`Done` 表示**已经完成几个**；前端进度条用
  `Done/Total`，文字用 `Message`。
- 单文件阶段（`manifest` / `version`）用 0/1 → 1/1；客户端 jar 用字节，直接把引擎的
  字节进度透传出来；多文件阶段按个数，进度稳定可预期。
- 该版本没有资源索引 / 没有 natives 库时也会发一条 `Total=0` 的提示事件，前端不会「卡在上一阶段」。
- 任意阶段 `ctx` 取消都返回 `ctx.Err()`；其它错误都带中文上下文（「install: 下载依赖库 xxx 失败: …」），
  已经下载完的文件保留，重跑即可续装。

### 3.1 rules 判定

`rules[]{action, os{name, arch, version}}`：

- 没有 `rules` → 允许（默认 allow）。
- 有 `allow` 规则 → 从「不允许」起算，命中的规则决定结果，后命中的覆盖先命中的（官方语义）。
- 只有 `disallow` 规则 → 从「允许」起算，命中即排除（兼容「默认 allow」的简写）。
- `os.name`：`windows` / `osx` / `linux`，由 `runtime.GOOS` 映射（windows→windows、darwin→osx、其余→linux）。
- `os.arch`：`x86` / `x86_64`，由 `runtime.GOARCH` 映射（386→x86、amd64→x86_64）。
- `os.version`、`features` 等**未知条件一律忽略（视为满足）**，宁可多装一个库也不要错删。

### 3.2 natives

- 分类器取自库的 `natives` 映射：`natives[当前平台]`，Windows 为 `natives-windows`，
  `${arch}` 按进程位数展开成 `64` / `32`（`strconv.IntSize`）；macOS 同时认 `osx` 与 `macos` 两个键。
- 下载 `downloads.classifiers[分类器]` 到 `libraries/<path>`，缺 `path`/`url` 时按 Maven 坐标推导。
- 解压到 `versions/<id>/natives/`，跳过：目录条目、`extract.exclude` 前缀、`META-INF/`。
- **zip-slip 防护**：条目路径先统一成 `/` 分隔，拒绝绝对路径（含 `/x`、`C:/x`）与任何 `..` 段，
  命中即报错中止，而不是静默跳过。
- 依赖库路径、资源索引路径、资源对象路径同样走 `resolveUnder` 校验，不允许越出目标目录。

---

## 4. 镜像回退策略

`Options.UseMirrors` 为 true 时，`fetchWithFallback` 对每个下载先试 BMCLAPI，失败再回退官方地址：

| 官方前缀 | 镜像地址 |
| --- | --- |
| `https://piston-meta.mojang.com/…` | `https://bmclapi2.bangbang93.com/…`（同路径） |
| `https://launchermeta.mojang.com/…` | `https://bmclapi2.bangbang93.com/…` |
| `https://launcher.mojang.com/…` | `https://bmclapi2.bangbang93.com/…` |
| `https://piston-data.mojang.com/…` | `https://bmclapi2.bangbang93.com/…` |
| `https://libraries.minecraft.net/…` | `https://bmclapi2.bangbang93.com/maven/…` |
| `https://resources.download.minecraft.net/…` | `https://bmclapi2.bangbang93.com/assets/…` |
| 其它（Fabric 元数据、整合包等） | 原样返回，不走镜像 |

细节：

- 前缀匹配带结尾 `/`，`https://piston-meta.mojang.com.evil.example/` 这类形近域名不会被改写。
- 镜像失败 → **先删掉目标文件**（镜像写入的半成品字节和官方源不一定一致，不能留作续传起点）→ 再请求官方地址。
- `ctx` 已取消时不回退，直接返回 `ctx.Err()`。
- 两次都失败时错误信息同时带两个原因（`%w` 双包裹，可用 `errors.Is/As` 追溯）。
- `ListVersions` 与 `InstallVersion` 用的是同一个 `fetchWithFallback`，所以清单也遵循镜像与回退。

---

## 5. 断点续传与多线程下载器的关系

分工是「引擎负责续传，流水线负责幂等」：

- **续传属于 `internal/download`**：分片大小、线程数、重试次数都来自 `config.Download`；
  `Fetch` 收到同一个 `dest` 时会复用 `.part` 半成品文件继续下，下完再校验 sha1。
  `install` 不感知这些细节，也**不自己写 HTTP 代码**。
- **流水线保证幂等**：重复调用 `InstallVersion` 是安全的——已存在的文件会被重新下载覆盖，
  目录结构不会变；中断后重跑会从头走一遍阶段，但每个文件都只是被覆盖，不会产生重复数据。
- **唯一的例外**是镜像回退前主动删 `dest`（见 §4）：这是为了让引擎不要拿镜像的半成品当续传起点。
- 清单缓存用「临时文件 + rename」，失败不会破坏上一次可用的缓存。
- 版本 JSON 的 sha1 来自清单、客户端/库的 sha1 来自版本 JSON、资源对象的 sha1 就是文件名 hash，
  三者都把期望值交给引擎校验，引擎只要按契约校验即可。

> 后续可加一层「按 sha1 跳过已存在文件」的优化：`installed(path, sha1)` 命中就不调 `Fetch`。
> 这对首次安装没影响，但能显著加速「第二个版本共用库/资源」的场景。目前为保证正确性（文件可能被
> 用户手动改坏）先一律重下。

---

## 6. 扩展点

### 6.1 加载器（Fabric / Quilt / Forge / NeoForge）

原版安装完后，加载器安装是**再往后追加的阶段**，复用同一个 `Installer`（同一个 `GameDir`、
同一个 `Fetcher`、同一套镜像回退）：

- **Fabric / Quilt / LegacyFabric**：调各自的 meta API 取 profile JSON，下载加载器库，
  生成 `versions/<自定义 id>/<id>.json`（带 `inheritsFrom: <原版 id>`）与 `libraries/` 下的 jar。
  这类实例的版本目录名与原版 id 不同，`internal/game` 靠 `inheritsFrom` 回溯真实版本号。
- **Forge / NeoForge**：下载安装器 jar，交给 `internal/java` + `internal/launch` 的进程器以
  `--installClient <GameDir>` 运行，产物同样是一个 `inheritsFrom` 的版本 JSON。
- 建议在 `Stage*` 常量后追加 `StageLoader = "loader"`、`StageModpack = "modpack"`，
  `StageProgress` 结构不用改；前端按 `Stage` 前缀区分「原版 / 加载器」即可。
- 加载器阶段同样调用 `fetchWithFallback`，因此 BMCLAPI 镜像与官方回退自动生效（Forge 的 maven
  地址 `https://maven.minecraftforge.net/…` 目前不在镜像表里，要镜像就扩 `mirrorRules`）。

### 6.2 整合包（.mrpack / CurseForge / MultiMC）

整合包 = 「一个已装好的版本 + 一份文件清单」：

- 先把整合包声明的 `minecraft.version` 交给 `InstallVersion` 装原版，再叠加加载器；
- 然后按 manifest 把 `mods/`、`resourcepacks/`、`config/` 等文件下载到 `GameDir` 或实例目录；
- `install` 现有能力（`Fetcher`、`fetchWithFallback`、`resolveUnder`、`StageProgress`）可以直接复用，
  只需要新增一个 `InstallModpack` 入口与对应阶段。

### 6.3 其它可扩展点

| 需求 | 改哪里 |
| --- | --- |
| 更多镜像源 / 自建镜像 | `mirror.go` 的 `mirrorRules`（现在是「官方前缀 → BMCLAPI 前缀」的静态表） |
| 按需下载资源（只下当前用到的） | `downloadAssets` 增加 filter 参数（`assets` 全量与按需两条路径） |
| 并发下载依赖库 | 把 `downloadLibraries` 的串行循环换成 worker pool，`Fetcher` 本身已支持并发调用 |
| 安装进度重试 / 失败重试单个文件 | `fetchWithFallback` 里再包一层重试（重试策略仍归下载引擎更合适） |

---

## 7. 测试

`internal/install/*_test.go` 全部用假 Fetcher（`fake_test.go`），不访问外网：

- 假 Fetcher 按 URL 返回预设内容，**同时校验传下来的 sha1**，因此能顺带测出「sha1 传错」这类 bug；
  失败时可模拟「留下半成品文件」，用于验证镜像回退前的清理。
- 固定数据（`fixture_test.go`）：一个通用库（`artifact.url` 故意留空，验证 Maven 路径推导）、
  一个带 natives 的库（含 `extract.exclude`）、一个被 rules 排除的异平台库、2 个资源对象、客户端 jar、
  一份清单；URL 用真实域名，镜像改写才有东西可测。
- 断言：完整文件树、被排除/未解压的条目不存在、各阶段进度与最终 `done`、镜像优先与失败回退、
  版本不存在 / JSON 损坏 / 资源索引损坏 / hash 非法 / 上下文取消等错误路径，以及 zip-slip 与路径穿越拒绝。
- 运行：`go test ./internal/install/... && go vet ./internal/install/...`。
