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
│  ├─ objects/ab/abcdef…          资源对象（前两位 hash 作子目录）
│  └─ virtual/5/minecraft/…       虚拟资源（仅 virtual / map_to_resources 索引）
├─ resources/                     旧版资源目录（仅 map_to_resources 索引）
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
| 5 | `natives` | 下载当前平台的 natives 包并解压（老式分类器包 + 现代原生库） | `libraries/<path>` + `versions/<id>/natives/` | **本地库个数** |
| 6 | `assets` | 下资源索引，再逐个下资源对象（sha1 = hash），必要时重建虚拟资源 | `assets/indexes/`、`assets/objects/`、`assets/virtual/`、`resources/` | 索引 0/1 → **对象个数** |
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

### 3.2 natives（三种写法）

`nativesPlan` 逐条库判定（对齐 HMCL `Library.isNative()` / `classifier()`），命中任一即解压到
`versions/<id>/natives/`：

1. **老式 `natives` 映射**：`natives[当前平台]` 给出分类器名，包在 `downloads.classifiers[分类器]` 里。
   Windows 是 `natives-windows`，`${arch}` 按进程位数展开成 `64` / `32`（`strconv.IntSize`）；
   macOS 同时认 `osx` 与 `macos` 两个键。
2. **老式 `classifiers` 键**：`downloads.classifiers` 直接以当前平台的 natives 描述符为键。
   描述符集合照搬 HMCL 的 `POSSIBLE_NATIVE_DESCRIPTORS`：变体 `{"" / native / natives}` ×
   键 `{"" / 架构 / 位数}`，即 `natives-windows`、`native-windows`、`natives-windows-64`、
   `natives-windows-x86_64` 等；只认以 `native` 开头的键（`windows` / `windows-64` 不算原生库）。
3. **现代写法（1.19+）**：原生库就是普通 library 条目，**没有 `natives` 字段**，靠 artifact 认出来：
   Maven 坐标第 4 段（`org.lwjgl:lwjgl:3.3.3:natives-windows`）或 artifact 文件名
   （`lwjgl-3.3.3-natives-windows.jar`）以 `natives-<平台>` 开头即视为原生库，解压它的 artifact。
   现代写法的平台名是 `macos` 而不是 rules 里的 `osx`；`natives-windows-arm64` / `natives-windows-x86`
   这类带架构后缀的变体同样算原生库。仍然先过 `rules`，异平台的条目不下载也不解压。

下载与解压：

- 缺 `path` / `url` 时按 Maven 坐标推导（`mavenPathWithClassifier` / `DefaultLibraryBase`）。
- **不重复下载**：现代原生库的 jar 在 `libraries` 阶段已经下过，`natives` 阶段先看文件在不在
  （有 sha1 时校验内容），对得上就直接解压，不再请求一次网络。
- 解压到 `versions/<id>/natives/`，跳过：目录条目、`extract.exclude` 前缀、`META-INF/`；
  现代原生 jar 没有 `extract` 时 `excludes` 为空。
- **不覆盖已有文件**：目标位置已经是同样大小的普通文件就跳过（对齐 HMCL 的
  `setReplaceExistentFile(false)`）。现代版本 JSON 会把 `natives-windows` / `natives-windows-arm64` /
  `natives-windows-x86` 三个变体都列进来，先解出来的那份留在原地；大小对不上（上次写了一半）
  则重新解压。
- **zip-slip 防护**：条目路径先统一成 `/` 分隔，拒绝绝对路径（含 `/x`、`C:/x`）与任何 `..` 段，
  命中即报错中止，而不是静默跳过。
- 依赖库路径、资源索引路径、资源对象路径同样走 `resolveUnder` 校验，不允许越出目标目录。

### 3.3 版本分类 `kind`（`VersionSummary.Kind`）

清单条目除了原始 `type`，还带一个算好的 `kind`，取值只有四个：
`release` / `snapshot` / `april_fools` / `old`（前端按它分档，对应 HMCL `VersionsPage` 的
`VersionTypeFilter`）。

- `type == "release"` → `release`；
- `type == "snapshot"` → 再按 id 判是不是愚人节快照，是则 `april_fools`，否则 `snapshot`；
- 其它（`old_beta` / `old_alpha` / 认不出的 type）→ `old`。

`isAprilFools(id)` 对齐 HMCL `GameVersionNumber.isAprilFools()`，它建立在版本 id 的形态判定上
（`versionIDFormOf`，顺序同 `asGameVersion`：远古版本 → `0.0` → 传统快照 → 正式版本号 → 非标准写法）：

| 形态 | 例子 | 判定 |
| --- | --- | --- |
| 非标准写法（Special） | `23w13a_or_b`、`24w14potato`、`25w14craftmine`、`20w14infinite`、`3D Shareware v1.34` | 愚人节；例外：`13w12~` 不是，以 `1.` 开头的不是 |
| 传统快照 `NNwNNa` | `24w46a`、`20w14a`、`15w14a` | 只有 `15w14a` 是愚人节 |
| 正式版本号 | `1.20.1`、`1.21.4-rc1`、`26.4.1` | 都不是 |
| 远古版本 | `a1.2.6`、`b1.7.3`、`c0.30_01c`、`rd-…`/`in-…`/`inf-…` | 都不是 |

细节：`1.RV-Pre1` 虽然以 `1.` 开头，但确实是愚人节版本，单独放行；传统快照的年份必须 < 26
（26 起是按年份编号的正式版本号），所以 `26w14a` 落到非标准写法分支 —— 它正是 2026 年的
愚人节快照。按真实清单核对，命中愚人节的正好是历年愚人节版本的全集（9 个）。

### 3.4 虚拟资源重建（1.6 及更早）

老版本资源索引带 `virtual` / `map_to_resources` 标记，资源要按**原文件名**摊开而不是只按 hash 存
（参考 HMCL `DefaultGameInstance.reconstructAssets`）：

- 两个标记任一为真就重建（HMCL 的 `AssetIndex.isVirtual()` 把两者都当「需要虚拟资源」）。
- 每个资源对象从 `assets/objects/<xx>/<hash>` 复制到
  `assets/virtual/<assetIndex.id>/<资源名>`；`map_to_resources` 为真时再复制一份到
  `<GameDir>/resources/<资源名>`。`<资源名>` 就是索引里的 name，原样当相对路径（如
  `minecraft/sounds/a.ogg`）。
- 目标已经是普通文件就跳过（对齐 HMCL），重复安装不会反复覆盖。
- 资源名同样走 `resolveUnder`，索引里带 `..` 或绝对路径的条目会被拒绝而不是写到目录外。
- 非 virtual 索引不会创建 `assets/virtual/` 与 `resources/`。
- 这一步发生在资源对象下载完之后，进度沿用 `assets` 阶段（Done/Total 都是资源名个数，
  文案换成「重建虚拟资源」），不会把进度条往回拨。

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
>
> 例外是 `natives` 阶段：现代原生库的 jar 在 `libraries` 阶段已经下过，所以解压前会先判断
> 文件是否已就位（有 sha1 时校验内容），命中就直接解压、不再发起第二次请求（见 §3.2）。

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
  一个带 `natives` 映射的老式原生库（含 `extract.exclude`）、一个 `classifiers` 键的老式原生库、
  一个现代格式（1.19+）原生库、两个被 rules 排除的异平台库（老式 + 现代各一）、2 个资源对象、
  客户端 jar、一份清单；URL 用真实域名，镜像改写才有东西可测。
- 断言：完整文件树、被排除/未解压的条目不存在、三种 natives 写法都能解压且同一文件只下一次、
  虚拟资源重建（`virtual` / `map_to_resources` 两种组合）与普通索引不产生 virtual 目录、
  各阶段进度与最终 `done`、镜像优先与失败回退、版本不存在 / JSON 损坏 / 资源索引损坏 / hash 非法 /
  上下文取消等错误路径，以及 zip-slip 与路径穿越拒绝。
- `versionkind_test.go` 用真实清单里的代表 id 固定版本分类（含 9 个愚人节版本与各类反例）。
- 运行：`go test ./internal/install/... && go vet ./internal/install/...`。

---

## 8. 下载筛选设置（`config.Download.GameFilter`）

`internal/config` 的 `Download` 结构里有一项 `game_filter`（`json:"game_filter"`），
保存「下载页 / 游戏」列表的版本类型筛选：

| 取值 | 含义 |
| --- | --- |
| `all` | 不过滤 |
| `release` | 只看正式版（**默认**） |
| `snapshot` | 只看普通快照 |
| `april_fools` | 只看愚人节快照 |
| `old` | 只看旧版（`old_beta` / `old_alpha`） |

- 取值与 `internal/install.VersionSummary.Kind` 的四档一一对应（`all` 是额外的一档），
  前端拿 `kind` 与 `game_filter` 比对即可，不需要自己猜 `type`。
- `Default()` 填 `release`；`Normalize()` 把空串、非法值（含大小写与首尾空白）统一归一成
  `release`，所以手工改坏的 `settings.json` 不会把非法值带进界面。
- 常量 `GameFilterAll` / `GameFilterRelease` / `GameFilterSnapshot` / `GameFilterAprilFools` /
  `GameFilterOld` 导出给 `app.go` 与前端契约对齐。
