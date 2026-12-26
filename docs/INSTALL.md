# 原版安装系统设计（internal/install）

> 目标：把「下载并装好一个原版 Minecraft」拆成一条可观测、可取消、可续装的流水线，
> 产出与官方启动器 / HMCL 完全兼容的 `.minecraft` 目录；已安装的实例同样可以按需补全
> 缺失或损坏的文件（`RepairVersion`）。
>
> 代码：`internal/install`（纯标准库，无网络实现）。测试：同目录 `*_test.go`（全假 Fetcher，不访问外网）。

---

## 1. 分层

```text
前端（安装向导 / 启动前的补全进度）
   │  Wails 绑定：ListGameVersions() / InstallVersion(id) / LaunchInstance(id)
   │  事件：install:progress（StageProgress）/ install:done / install:error
   │        launch:progress（StageProgress）/ launch:done / launch:error
   ▼
app.go（绑定层，只做参数校验、并发闸门、把 ctx 与进度回调转成事件）
   │
   ▼
internal/install（安装流水线：清单 → 版本 JSON → 客户端 → 库 → natives → 资源；
│                 RepairVersion：检查并补全已安装实例）
   │  Fetcher 接口：Fetch(ctx, url, dest, sha1, onProgress)
   ▼
internal/download（下载引擎：小文件单流 / 大文件多线程分片、断点续传、重试、sha1 校验）
```

四条边界，各管一件事：

| 层 | 职责 | 不做什么 |
| --- | --- | --- |
| `internal/download` | 把一个 URL 落到本地文件：默认单连接流式、大文件分片并发、断点续传、重试、sha1 校验、字节进度 | 不认识 Minecraft 的目录结构与业务概念 |
| `internal/install` | 决定「要下哪些文件、放到哪里、怎么解压、按什么并发度下」，并上报阶段进度；检查已安装实例并补全缺失或损坏的文件 | 不做 HTTP，不决定线程数与重试策略 |
| `app.go` | 构造 `Installer`（注入 `download.Manager` 作为 `Fetcher`），把进度回调转成 Wails 事件，做「同一时刻只装一个版本」的闸门 | 不含安装逻辑 |
| 前端 | 版本列表、安装进度条、错误提示 | 不拼路径、不拼 URL |

关键约定是那个 `Fetcher` 接口：

```go
type Fetcher interface {
	Fetch(ctx context.Context, url, dest, sha1Hex string, onProgress func(done, total int64)) error
}
```

`install` 只依赖这三个契约：写进 `dest`、`sha1Hex` 非空时校验、响应 `ctx` 取消。
所以 `internal/install` **不 import `internal/download`**，两边可独立测试。

---

## 2. `.minecraft` 目录布局

`GameDir` 即 `.minecraft`，布局对齐官方启动器与 HMCL（两者目录互通，可互相识别已装版本）。
默认游戏目录是启动器同目录下的 `.minecraft`，配置里以相对值 `.minecraft` 保存：复制启动器
（连同 `.miyin` 配置）到新位置后，仍会读取新目录下的 `.minecraft`；旧版本写下的默认绝对路径
在启动时按 `.miyin` 标记迁移为当前目录的默认游戏目录，用户自定义的其它路径保持原样。

目录布局如下：

```text
.minecraft/
├─ versions/
│  ├─ .manifest.json              版本清单缓存（version_manifest_v2.json 原文）
│  ├─ .manifest.json.tmp          拉取中的临时文件（解析成功才改名）
│  └─ 1.20.1/
│     ├─ 1.20.1.json              版本描述文件
│     ├─ 1.20.1.jar               客户端 jar
│     ├─ .launching               上次启动未正常结束的标记（启动流程使用，见 LAUNCH.md §5.3）
│     └─ natives/                 natives 解压目录（java.library.path 指向它）
│        └─ *.dll / *.so / *.jnilib
├─ libraries/
│  └─ com/example/lib/1.0/lib-1.0.jar         Maven 仓库相对路径
├─ assets/
│  ├─ indexes/5.json              资源索引
│  ├─ objects/ab/abcdef…          资源对象（前两位 hash 作子目录）
│  ├─ log_configs/client-1.12.xml 日志配置（版本 JSON 的 logging.client.file）
│  └─ virtual/5/minecraft/…       虚拟资源（仅 virtual / map_to_resources 索引）
├─ resources/                     旧版资源目录（仅 map_to_resources 索引）
└─ （运行时由启动/游戏产生的：mods/、saves/、logs/、options.txt…）
```

要点：

- 版本目录名 = 版本 id，文件名为 `<id>.json` / `<id>.jar`（HMCL 与官方都按这个规则扫描）。
- `libraries/` 与 `assets/` 是所有版本共享的；已存在且 sha1 一致的文件由下载引擎跳过，不再发起请求（见 §5.1）。
- `versions/.manifest.json` 不在版本目录里，不会被版本扫描器误认成实例。

---

## 3. 各阶段职责与进度事件

`InstallVersion(ctx, versionID, onProgress)` 依次执行 7 个阶段，每步都发 `StageProgress`：

| # | `Stage` | 做什么 | 产物 | Done/Total 单位 |
| --- | --- | --- | --- | --- |
| 1 | `manifest` | 拉 `version_manifest_v2.json`，定位目标版本（同时取得版本 JSON 的 sha1） | `versions/.manifest.json` | 0/1 → 1/1 |
| 2 | `version` | 下载版本描述文件并解析 | `versions/<id>/<id>.json` | 0/1 → 1/1 |
| 3 | `client` | 下载客户端 jar（sha1 取自版本 JSON） | `versions/<id>/<id>.jar` | **字节** |
| 4 | `libraries` | 按 `rules` 过滤后**并发**下载 `downloads.artifact`（纯 natives 库跳过，见 §3.7） | `libraries/<path>` | **库个数** |
| 5 | `natives` | **并发**下载当前平台的 natives 包，再**按顺序**解压（老式分类器包 + 现代原生库） | `libraries/<path>` + `versions/<id>/natives/` | **本地库个数** |
| 6 | `assets` | 下日志配置（`logging.client`），再下资源索引，然后**并发**下资源对象（sha1 = hash），必要时重建虚拟资源 | `assets/log_configs/`、`assets/indexes/`、`assets/objects/`、`assets/virtual/`、`resources/` | 索引 0/1 → **对象个数** |
| 7 | `done` | 收尾 | — | 1/1，`Message = "安装完成"` |

`InstallGame` 在 `done` 之前多一段 `loader`（见 §6.1），其余阶段与原版安装完全相同。

```go
type StageProgress struct {
	Version string // 版本 id
	Stage   string // manifest / version / client / libraries / natives / assets / loader / done
	Message string // 简短书面中文，如 "下载依赖库 3/12"
	Done    int64  // 当前阶段已完成数
	Total   int64  // 当前阶段总数（0 表示不确定）
	BytesDone  int64 // 本次安装已完成的计划下载字节数（跨阶段累加，重试不重复计入）
	BytesTotal int64 // 已知需要下载的总字节数（0 表示未知 / 暂无）
	Speed      int64 // 聚合下载速度（字节/秒），1 秒采样窗口
}
```

- `Message` 里的序号是**已完成数**（从 1 递增到 `Total`），与 `Done` 同步；前端进度条用
  `Done/Total`，文字用 `Message`。多文件阶段的序号在锁内自增，所以并发下载时也不会乱序或回退。
- 单文件阶段（`manifest` / `version`）用 0/1 → 1/1；客户端 jar 用字节，透传引擎的
  字节进度；多文件阶段按个数，进度稳定可预期。
- `BytesDone` / `BytesTotal` / `Speed` 是**整次安装**的聚合量（不随阶段归零），对应 HMCL
  任务列表底部的「已下载 / 总量 + 聚合速度」，见 §3.8。
- 该版本没有资源索引 / 没有 natives 库时也会发一条 `Total=0` 的提示事件，前端不会「卡在上一阶段」。
- 任意阶段 `ctx` 取消都返回 `ctx.Err()`；其它错误都带中文上下文（「install: 下载依赖库 xxx 失败: …」），
  已经下载的文件保留，重新执行即可续装。

### 3.1 rules 判定

`rules[]{action, os{name, arch, version}, features}`，语义与 `internal/launch` 的规则求值一致
（对齐 HMCL `CompatibilityRule.appliesToCurrentEnvironment`）：

- 没有 `rules` → 允许。
- 有 `rules` → 从「不允许」起算，逐条应用命中的规则，后命中的覆盖先命中的；最终为 `allow` 才允许。
- 缺少 `action` 字段的规则按 `allow` 处理。
- `os.name`：`windows` / `osx` / `linux`，由 `runtime.GOOS` 映射（windows→windows、darwin→osx、其余→linux）；
  也支持 `windows-x86_64` 这类把系统与架构写在一起的合并写法。
- `os.arch`：先归一化再比（`amd64`/`x86_64`/`x64` → `x86_64`，`i386`/`i686` → `x86`，`aarch64` → `arm64`）；
  带正则元字符时按正则全匹配。
- `os.version`：安装阶段没有系统版本信息，忽略该条件。
- `features`：安装阶段没有任何特性为真，要求某特性为真的规则不命中。

### 3.2 natives（三种写法）

`nativesPlan` 逐条库判定（对齐 HMCL `Library.isNative()` / `classifier()`），命中任一即解压到
`versions/<id>/natives/`：

1. **老式 `natives` 映射**：`natives[当前平台]` 给出分类器名，包在 `downloads.classifiers[分类器]` 里。
   Windows 是 `natives-windows`，`${arch}` 按进程位数展开成 `64` / `32`（`strconv.IntSize`）；
   macOS 同时认 `osx` 与 `macos` 两个键。
2. **老式 `classifiers` 键**：`downloads.classifiers` 以当前平台的 natives 描述符为键。
   描述符集合照搬 HMCL 的 `POSSIBLE_NATIVE_DESCRIPTORS`：变体 `{"" / native / natives}` ×
   键 `{"" / 架构 / 位数}`，即 `natives-windows`、`native-windows`、`natives-windows-64`、
   `natives-windows-x86_64` 等；只认以 `native` 开头的键（`windows` / `windows-64` 不算原生库）。
3. **现代写法（1.19+）**：原生库就是普通 library 条目，**没有 `natives` 字段**，靠 artifact 认出来：
   Maven 坐标第 4 段（`org.lwjgl:lwjgl:3.3.3:natives-windows`）或 artifact 文件名
   （`lwjgl-3.3.3-natives-windows.jar`）以 `natives-<平台>` 开头即视为原生库，解压它的 artifact。
   现代写法的平台名是 `macos` 而不是 rules 里的 `osx`；`natives-windows-arm64` / `natives-windows-x86`
   这类带架构后缀的变体同样算原生库。仍然先过 `rules`，异平台的条目不下载也不解压。

下载与解压：

- 缺 `path` / `url` 时按 Maven 坐标推导（`mavenPathWithClassifier` / `libraryURL`：先用下载信息里的
  `url`，其次库条目自身的 `url` 基址拼相对路径，最后退回 `DefaultLibraryBase`）。
- **不重复下载**：现代原生库的 jar 在 `libraries` 阶段已经下过，`natives` 阶段先检查文件是否存在
  （有 sha1 时校验内容），校验一致则就地解压，不再发起网络请求。
- 解压到 `versions/<id>/natives/`，跳过：目录条目、`extract.exclude` 前缀、`META-INF/`；
  现代原生 jar 没有 `extract` 时 `excludes` 为空。
- **不覆盖已有文件**：目标位置已经是同样大小的普通文件就跳过（对齐 HMCL 的
  `setReplaceExistentFile(false)`）。现代版本 JSON 会把 `natives-windows` / `natives-windows-arm64` /
  `natives-windows-x86` 三个变体都列进来，先解出来的那份留在原地；大小对不上（上次写了一半）
  则重新解压。
- **zip-slip 防护**：条目路径先统一成 `/` 分隔，拒绝绝对路径（含 `/x`、`C:/x`）与任何 `..` 段，
  命中即报错中止，不静默跳过。
- 依赖库路径、资源索引路径、资源对象路径同样经 `resolveUnder` 校验，不允许越出目标目录。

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

细节：`1.RV-Pre1` 虽然以 `1.` 开头，但属于愚人节版本，单独放行；传统快照的年份必须 < 26
（26 起是按年份编号的正式版本号），因此 `26w14a` 落入非标准写法分支 —— 它是 2026 年的
愚人节快照。按真实清单核对，命中愚人节的条目与历年愚人节版本全集一致（9 个）。

### 3.4 日志配置（`logging.client`）

官方清单从 1.7 起在版本 JSON 里带 `logging.client`：

```json
"logging": { "client": {
  "argument": "-Dlog4j.configurationFile=${path}",
  "type": "log4j2-xml",
  "file": { "id": "client-1.12.xml", "url": "…", "sha1": "…", "size": 1234 }
} }
```

- 安装时把 `file.url` 下载到 `assets/log_configs/<file.id>`（布局对齐 HMCL
  `DefaultGameRepositoryLayout.getLoggingObject`，所有版本共用），与资源索引同属 `assets` 阶段：
  先下日志配置（0/1 → 1/1），再下资源索引与资源对象，不额外增加阶段。
- 文件名来自版本 JSON，走 `resolveUnder` 校验，带 `..` 或绝对路径的条目被拒绝。
- 没有 `logging` 段的版本（1.6 及更早）直接跳过，不创建 `assets/log_configs/`。
- `RepairVersion` 同样检查该文件并按需补全，但**下载失败不算补全失败**：日志配置缺失不影响游戏
  启动（游戏以默认 log4j 配置运行），离线时照常启动，等能联网时再补。
- 1.7 及以上启动时不再直接使用该 XML 文件：`launch.Prepare` 在实例目录生成纯文本 layout 的
  `log4j2.xml`，并通过 `-Dlog4j.configurationFile` 指向它（对齐 HMCL）；`assets/log_configs/`
  里的官方配置仍会安装/补全，用于 1.6.4 及更早版本或写入失败时的回退。详见 `docs/LAUNCH.md` §4.7。

### 3.5 虚拟资源重建（1.6 及更早）

老版本资源索引带 `virtual` / `map_to_resources` 标记，资源要按**原文件名**展开而不是只按 hash 存
（参考 HMCL `DefaultGameInstance.reconstructAssets`）：

- 两个标记任一为真就重建（HMCL 的 `AssetIndex.isVirtual()` 把两者都当「需要虚拟资源」）。
- 每个资源对象从 `assets/objects/<xx>/<hash>` 复制到
  `assets/virtual/<assetIndex.id>/<资源名>`；`map_to_resources` 为真时再复制一份到
  `<GameDir>/resources/<资源名>`。`<资源名>` 就是索引里的 name，原样当相对路径（如
  `minecraft/sounds/a.ogg`）。
- 目标已经是普通文件就跳过（对齐 HMCL），重复安装不会反复覆盖。
- 资源名同样经 `resolveUnder` 校验，索引里带 `..` 或绝对路径的条目会被拒绝而不是写到目录外。
- 非 virtual 索引不会创建 `assets/virtual/` 与 `resources/`。
- 这一步发生在资源对象下载完之后，进度沿用 `assets` 阶段（Done/Total 都是资源名个数，
  文案换成「重建虚拟资源」），不会把进度条往回拨。

### 3.6 并发下载（对齐 HMCL）

多文件阶段（`libraries` / `natives` / `assets`）都走同一个并发下载辅助 `downloadAll`：

- **worker 数** = `min(runtime.NumCPU()*4, 64)`（至少 4），与 HMCL
  `FetchTask.DEFAULT_CONCURRENCY` 的公式一致；HMCL 的 `GameLibrariesTask` /
  `GameAssetDownloadTask` 也是先把所有文件建成下载任务，再
  `context.runAll(..., FetchTask.getDownloadExecutorConcurrency())`。
- **一个 worker 同时只处理一个文件**：文件内部的并发（分片）由下载引擎自己负责（见 §5），
  所以「多文件并发」和「单文件多连接」不会互相抢 worker。
- **任一文件失败**：立刻取消其余任务（`context.WithCancel`）并返回第一个错误；返回前会等所有
  worker 退出，不会留下还在写文件的 goroutine。`ctx` 被取消时同样立刻停。
- **进度**：每完成一个文件就上报一次「<阶段文案> n/total」，`n` 是已完成数，只增不减。
- **解压仍然串行**：`natives` 阶段只把「下载」并发化，解压按 `nativesPlan` 的顺序逐个做
  （不同架构的 natives 包里可能有同名 dll，并发解压会互相覆盖；`extractNatives` 不覆盖
  同样大小的已有文件，所以顺序解压时先解出来的那份留在原地）。
- **依赖库先算完再下**：`libraryPlan` / 资源对象的路径都在并发开始前算好，hash 或路径非法
  会整批报错，不会下了一半才发现。

### 3.7 依赖库下载规则（纯 natives 库跳过）

`libraryPlan` 对每条过 `rules` 的库按三档判定（对齐 HMCL `Library.getRawDownloadInfo()` /
`isNative()`）：

| 库的形状 | 处理 |
| --- | --- |
| 有 `downloads.artifact` | 在 `libraries` 阶段下载 artifact（现代 1.19+ 的原生库也走这条：它的 artifact 分类器本身就是 `natives-<平台>`） |
| 没有 `artifact`，但有 `natives` 映射或 `downloads.classifiers` | **纯 natives 库**：跳过，交给 `natives` 阶段按当前平台的分类器下载 |
| `downloads` 完全为空（legacy 只写了 `name`） | 按 Maven 坐标推导路径，从 `libraries.minecraft.net` 下载 |

第三方仓库的库条目（Fabric / Quilt 的 profile）把摘要与文件大小直接写在库条目上
（顶层 `sha1` / `size`）而不是 `downloads.artifact` 里：`libraryPlan` 在缺少
`downloads.artifact` 时用它们校验下载结果并计入聚合字节。库条目的 `url` 是仓库基址，
按 Maven 相对路径拼接后直连（这类地址不在镜像表里，不走 BMCLAPI）。

为什么第二档必须跳过：1.7.10 的 `org.lwjgl.lwjgl:lwjgl-platform:2.9.1` 在版本 JSON 里只有
`downloads.classifiers`（`natives-linux` / `natives-osx` / `natives-windows`）与 `natives` 映射，
**没有 `artifact`**。按 Maven 坐标推导出的 `lwjgl-platform-2.9.1.jar` 在镜像与官方都不存在，
请求它只会得到 404 并中断整次安装。

### 3.8 聚合字节与速度采样（`meter.go`）

`StageProgress` 的 `BytesDone` / `BytesTotal` / `Speed` 是**整次安装**的聚合量，由
`InstallVersion` 内部创建的 `meter`（一次安装一份，不跨次复用）统计；前端把它们画成
HMCL 任务列表底部的「已下载 / 总量 + 聚合速度」。

| 字段 | 含义 |
| --- | --- |
| `bytes_done` | 本次安装**已完成的计划下载字节数**，只增不减（跨阶段累加，阶段切换不归零；重试与换源不重复计入） |
| `bytes_total` | 已知**需要下载的总字节数**；`0` 表示还不知道 / 没有可下的文件，随安装推进逐步变大 |
| `speed` | 聚合下载速度（**字节 / 秒**），1 秒采样窗口，按实际收到的字节计（含重试）；没有新字节的窗口就是 `0` |

**统计口径（只算真正要下载的文件）**：

- `bytes_total` 的来源（`meter.addTotal(dest, size)`，按**目标路径去重**，`size <= 0` 不计）：
  客户端 jar（`downloads.client.size`）＋ 依赖库 artifact（`libraryPlan` 每条的
  `downloads.artifact.size`）＋ 要下载的 natives 包（分类器 `downloadInfo.size`）＋
  去重后各资源对象的 `size` 之和 ＋ 日志配置（`logging.client.file.size`）。
- **不重复计数**：现代版本 JSON（1.19+）的原生库既是 libraries 阶段的 artifact、又出现在
  natives 计划里。libraries 阶段已经把它下好了，natives 阶段判定「已就位」就不再下载，
  也不计入总量（`installNatives` 先串行做完就位判定，再把真正要下的包计入总量）。
  同一个 hash 被多个资源名共用时也只算一次。
- **不计入**：版本清单、版本 JSON、资源索引这类**元数据文件**（体积不在计划里，计进去会让
  `bytes_done` 永远超过 `bytes_total`，进度条收不满），以及虚拟资源重建（本地复制，不走网络）。
  因此**首次安装且版本 JSON 的 size 齐全时，`done` 阶段满足 `bytes_done == bytes_total`**。
- `bytes_done` 由每次 `Fetcher.Fetch` 的进度回调累加（`meter.wrap`）：每个文件包装记录
  已经计入的**最高 `done`**，只有超过历史最高点的部分才累加进全局累计；`done` 回退
  （单线程重试清零、镜像回退重新开始、远程资源变化重新探测）时已累计的字节不回退，
  重新下载到上次最高点之前也不重复计入，因此重试与换源不会重复累计已完成的字节
  （文件实际大小与计划一致时，`bytes_done` 不会超过 `bytes_total`）。
- **速度**的口径与已下载量不同：当前 1 秒窗口按实际收到的字节统计，`done` 回退后再
  增长的部分（重试真正重新传输的流量）仍会计入速度，不会因为重试而凭空归零。
- 下载器**跳过已存在文件**时会回调一次 `(size, size)`，按字节照常计入：首次安装完全准确，
  重装时表现为一次突发（文件已存在，实际未走网络）。
- 镜像回退（§4）时镜像那一轮已经下载到的字节计入速度，但不会重复计入 `bytes_done`。

**1 秒采样窗口（对齐 HMCL `FetchTask.SPEED_EVENT`）**：

- HMCL 的 `FetchTask` 用一个静态 `Timer` 每 1000ms fire 一次 `SpeedEvent`，把这一秒内所有
  下载流累加的字节数当作「字节 / 秒」发出去并清零（`downloadSpeed.getAndSet(0)`）。
  本项目的 `meter.sample()` 语义相同：取走窗口字节 → 作为 `speed`，然后清零窗口。
- `InstallVersion` 在开始时起一个每 1 秒触发一次的采样 goroutine（`progressEmitter.startTicker`）：
  每次先 `sample()`，再**主动补发一条「当前阶段」的事件**——`stage` / `message` / `done` / `total`
  与上一条一致，只刷新 `bytes_done` / `bytes_total` / `speed`。所以即使没有新文件完成，
  前端每秒也能看到速度刷新；没有新字节的窗口推出来的 `speed` 就是 `0`。
- 周期事件与其它 emit 走**同一个加锁的 `progressEmitter`**，所有事件（阶段切换、并发 worker
  的完成计数、周期采样）都自动带上当时的聚合值，转发严格串行。
- **生命周期**：`stop` 会等采样 goroutine 真正退出，且幂等。成功路径在发 `done` 事件前先
  `stop()`（收尾后不再补发周期事件）；失败 / 取消路径由 `defer stop()` 兜底。因此
  `InstallVersion` 返回后**不会再 emit，也不会留下 goroutine**。
- **收尾事件**：`done` 阶段发最终 `bytes_done` / `bytes_total`，`speed` 归零（`meter.clearSpeed`）。

### 3.9 启动前检查与自动补全（`RepairVersion`）

`RepairVersion(ctx, versionID, integrityCheck, onProgress)` 检查一个已安装实例的本地文件，只补
**缺失或损坏**的部分，对齐 HMCL `DefaultDependencyManager.checkGameCompletionAsync` 里的
`GameLibrariesTask` / `GameAssetDownloadTask` / `GameDownloadTask`。阶段名、`StageProgress` 结构、
进度 emitter、meter 与 1 秒速度采样都与 `InstallVersion` 相同，区别是**只在实际发生补全时才发
对应阶段的事件**。

| # | `Stage` | 检查对象 | 就位判定 | 补全来源 |
| --- | --- | --- | --- | --- |
| 1 | `manifest` / `version` | 版本描述文件（含继承链上缺失的父版本） | 文件存在且能解析 | 版本清单（`fetchManifest` → `find` → `fetchWithFallback`） |
| 2 | `client` | 客户端 jar | 存在、大小一致、`integrityCheck` 时 sha1 一致 | `downloads.client` |
| 3 | `libraries` | rules 允许的依赖库 artifact（跳过纯 natives 库） | 同上 | `artifact.url` → 库条目 `url` 基址 → `DefaultLibraryBase` |
| 4 | `natives` | 当前平台的 natives 包（`nativesPlan`） | 同上 | 分类器 `url` → 库条目 `url` 基址 → `DefaultLibraryBase` |
| 5 | `assets` | 日志配置、资源索引、去重后的资源对象、老版本虚拟资源 | 同上 | `logging.client.file.url`、`assetIndex.url`、`DefaultAssetBase` |
| 6 | `done` | 收尾 | — | `Message` 为「游戏文件完整」或「游戏文件已就绪（补全 N 个文件）」 |

细节：

- `integrityCheck` 为 `false` 时只检查存在性与**已知大小**；为 `true` 时额外做 sha1 校验
  （对齐 HMCL：只有上次异常退出的那次启动才做全量 sha1，其余只看文件在不在）。
- 继承链按 `inheritsFrom` 加载（深度上限 16，环形继承报错）：libraries 子在前、父在后，按
  `group:artifact[:classifier]` 去重；客户端 jar 与资源索引取根版本的字段；实例自带
  `versions/<id>/<id>.jar` 时以它为准，没有才检查根版本的 jar。
- 加载器实例（Fabric / Quilt / Forge / NeoForge）不需要特殊处理：加载器库的地址来自库条目的
  `url` 基址或 `downloads.artifact`，摘要与大小取 `downloads.artifact` 或库条目上的 `sha1` /
  `size`；没有摘要时只按存在性判定。
- natives 包只补下载、**不解压**：解压归启动流程（`launch.Prepare` 的 `prepareNativesDir`）。
- 资源索引带 `virtual` / `map_to_resources` 时调用 `rebuildVirtualAssets` 补虚拟资源目录；
  虚拟资源齐全时不重复复制，也不发阶段事件。
- 多文件阶段同样走 `downloadAll`（`min(NumCPU*4, 64)` 并发），只有补全清单计入 `p.addTotal`
  与 `p.advance`；`BytesTotal` 的口径与 `InstallVersion` 一致（清单、版本 JSON、资源索引不计）。
- 所有补全都走 `fetchWithFallback`，因此遵守 `Options.UseMirrors`（镜像失败回退官方）。
- 失败的错误带中文上下文（「install: 自动补全依赖库 <库名> 失败: …」）；`ctx` 取消立即返回 `ctx.Err()`。
- 下载引擎在目标已存在且 sha1 匹配时跳过、`.part` / `.part.json` 继续断点续传，本层无需额外处理。

启动流程在 `launch.Prepare` 之前调用它：`app.go` 把 `integrityCheck` 取自异常退出标记
（`<gameDir>/versions/<id>/.launching`），并把进度事件转成 `launch:progress` 推给前端，
详见 `docs/LAUNCH.md` §5.2 与 §5.3。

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
- 候选源顺序对齐 HMCL 的 `DownloadCandidates`：先镜像（primary candidate）、再官方；每个候选源
  内部的「重试 + 退避 + 超时 + 校验」由下载引擎（对应 HMCL `FetchTask`）负责，这里只管换源。
- 镜像失败 → **先删掉目标文件**（镜像写入的半成品字节和官方源不一定一致，不能留作续传起点）→ 再请求官方地址。
- `ctx` 已取消时不回退，立即返回 `ctx.Err()`。
- 两个源都失败时的文案只留根因，不重复长 URL：
  `镜像与官方源均下载失败（镜像：HTTP 404 Not Found；官方：HTTP 404 Not Found）`；
  错误对象仍然 `Unwrap` 出两边的原始错误，`errors.Is/As` 照旧可追溯（`fallbackError`）。
- `ListVersions` 与 `InstallVersion` 用的是同一个 `fetchWithFallback`，所以清单也遵循镜像与回退。

---

## 5. 断点续传与多线程下载器的关系

分工是「引擎负责续传，流水线负责幂等」：

- **续传属于 `internal/download`**：分片大小、线程数、重试次数都来自 `config.Download`；
  `Fetch` 收到同一个 `dest` 时会复用 `.part` 半成品文件继续下，下完再校验 sha1。
  `install` 不感知这些细节，也**不实现 HTTP 逻辑**。只有大文件（≥ 2×ChunkSize，见 §5.1）
  才有分片与 sidecar，因此也只有它们能断点续传；小文件重下比维护 sidecar 更划算。
- **流水线保证幂等**：重复调用 `InstallVersion` 是安全的——已存在且 sha1 一致的文件被下载引擎
  跳过，摘要不符或缺失的文件重新下载覆盖，目录结构不变；中断后重新执行会从头走一遍阶段，
  不会产生重复数据。
- **唯一的例外**是镜像回退前主动删 `dest`（见 §4）：避免引擎把镜像的半成品当作续传起点。
- 清单缓存用「临时文件 + rename」，失败不会破坏上一次可用的缓存。
- 版本 JSON 的 sha1 来自清单、客户端/库的 sha1 来自版本 JSON、资源对象的 sha1 就是文件名 hash，
  三者都把期望值交给引擎校验，引擎只要按契约校验即可。

> `natives` 阶段的跳过范围更大：现代原生库的 jar 在 `libraries` 阶段已经下过，解压前会先判断
> 文件是否已就位（有 sha1 时校验内容），命中则就地解压、不再发起第二次请求（见 §3.2）。
>
> 下载引擎本身也做这层跳过：`Fetch` 拿到 sha1 且 `dest` 已存在、摘要一致时立即成功，一个请求
> 都不发（对齐 HMCL `FileDownloadTask.findCachedFile` / `GameAssetDownloadTask` 的「已有有效文件
> 就不下载」）。

### 5.1 下载引擎的取径（对齐 HMCL + 本项目自研的多线程分片）

`internal/download` 的 `engine.fetch` 流程：

1. `dest` 已存在且 sha1 一致 → 立即成功（不发起请求）。
2. **首请求不带 Range**（对齐 HMCL `FileDownloadTask` / `FetchTask` 的单连接流式下载）：
   - 小文件（`< 2 × ChunkSize`）、`Settings.Enabled == false`、服务器没声明
     `Accept-Ranges: bytes`、或长度未知 → 把这一**份 200 响应**流式写入 `<dest>.part`，
     一个请求完成（绝大多数资源对象属于此类，无需额外的探测请求）；
   - 大文件（`≥ 2 × ChunkSize`，默认 2MiB 分片 → 4MiB 以上）且开着多线程 → 关掉这份响应，
     按 `ChunkSize` 切片并发 Range 请求（多线程下载器对自定义链接 / 大文件的能力保留）。
3. `finalize`：校验长度与 sha1，通过才 rename 成 `dest` 并清理 sidecar。

阈值取 `2 × ChunkSize` 的理由：比它小的文件切片后只有 1~2 片，多出来的请求、暂存文件与
sidecar 落盘都不划算。

其它对齐 HMCL 的数值与语义（`FetchTask` / `NetworkUtils`）：

| 项 | 本项目取值 | HMCL 出处 |
| --- | --- | --- |
| 连接超时 | 10s（`dialTimeout`） | `NetworkUtils.TIMEOUT = 10s`（`setConnectTimeout`） |
| 响应头超时 | 10s（`responseHeaderTimeout`） | 同上（`setReadTimeout` 覆盖取响应头） |
| 响应体读取空闲超时 | 10s（`readIdleTimeout`，`idleTimeoutBody`） | 同上（`setReadTimeout`） |
| 重试间隔 | 固定 200ms（`retryDelay`） | `FetchTask` 的 `Thread.sleep(200)`（固定值，不是指数退避） |
| 每个源的重试次数 | `Settings.Retries`（默认 5，与 HMCL 一致）→ 尝试 `Retries+1` 次 | `DEFAULT_RETRY = 5`（`attemptsLimit = retry + 1`）；本项目按 AGENTS 把它做成可配置项 |
| 多文件并发度 | `min(NumCPU*4, 64)`（`install.downloadWorkers`） | `FetchTask.DEFAULT_CONCURRENCY` |
| 4xx | 不重试（永久错误） | `FileNotFoundException`，「we will not try this URL again」 |
| 5xx / 429 | 重试 | `ResponseCodeException` 走重试分支 |
| 重定向上限 | 20 次 | `FetchTask` 的 20 次（「Too much redirects」） |
| 长度校验 | 收到的字节数 != `Content-Length` 就重试 | `download()` 里的 `Unexpected file size` |
| 状态码文案 | `HTTP 404 Not Found`（带状态文本） | `ResponseCodeException` 带状态码语义 |
| 已存在的有效文件 | 跳过、不发起请求 | `FileDownloadTask.findCachedFile` / `GameAssetDownloadTask` |

本项目额外保留（HMCL 没有或做法不同）的部分：多线程分片、`.part` + `.part.json` 断点续传、
BMCLAPI 资源变化重启（分片请求收到 416 或 `Content-Range` 总长度不符时清空暂存重新请求，
`errResourceChanged`）、服务器忽略 Range 时降级单流（`errRangeIgnored`）。

---

## 6. 加载器安装与扩展点

### 6.1 加载器安装（`InstallGame`）

`Installer.InstallGame(ctx, req, onProgress)` 先装原版、再装加载器，全部阶段串在一条进度序列里
（`manifest → version → client → libraries → natives → assets → loader → done`）。请求体与实例 id
规则见 `docs/M5.md` §1.2；加载器的版本清单与 profile 元数据由 `internal/modloader` 提供（直连
各官方 meta / maven，不走 BMCLAPI）。

- **Fabric / Quilt / LegacyFabric**：调各自的 meta profile 接口取一份完整的版本 JSON，把其中
  的依赖库下载到共享的 `libraries/`（库条目的 `url` 基址 + Maven 相对路径，摘要与大小取库条目
  上的 `sha1` / `size`），再写出 `versions/<实例id>/<实例id>.json`：`id` 改成实例 id、
  `inheritsFrom` 改成 `<原版 id>`，`mainClass` / `arguments` / `libraries` 原样保留。这类实例的
  版本目录名与原版 id 不同，`internal/game` 靠 `inheritsFrom` 回溯真实版本号。
- **Forge / NeoForge**：下载安装器 jar 到临时目录，按目标版本要求选 Java
  （`java.RequiredMajorForGameVersion`），以 `java -jar <安装器> --installClient <游戏目录>` 运行
  （工作目录为游戏目录，stdout/stderr 合并捕获，失败时错误带最后 5 行输出）；安装器要求游戏目录里
  存在 `launcher_profiles.json`，缺失时先写一份最小内容。运行前后对比 `versions/` 目录快照识别
  安装器生成的版本目录，把它改名为 `versions/<实例id>/` 并同步版本 JSON 的 `id` 与 jar 文件名。
  临时安装器 jar 用完删除。
- **失败清理**：加载器阶段失败时删除本次创建的实例目录与安装器新建的版本目录，基础版本保持完好。
- 进度：加载器阶段统一用 `StageLoader`，`StageProgress` 结构不变；`Done` / `Total` 在库下载时是
  文件个数，运行安装器时是 0/0（表示不确定）。
- 镜像：加载器元数据与 maven 都不在 `mirrorRules` 里，按原地址直连；原版阶段的下载仍然走
  `fetchWithFallback`，BMCLAPI 镜像与官方回退自动生效。

### 6.2 整合包（.mrpack / CurseForge / MultiMC）

整合包 = 「一个已装好的版本 + 一份文件清单」：

- 先把整合包声明的 `minecraft.version` 交给 `InstallGame` 装原版与加载器；
- 然后按 manifest 把 `mods/`、`resourcepacks/`、`config/` 等文件下载到实例目录；
- 可复用 `install` 现有能力（`Fetcher`、`fetchWithFallback`、`resolveUnder`、`StageProgress`），
  只需新增一个 `InstallModpack` 入口与对应阶段（`StageModpack = "modpack"`）。

### 6.3 其它可扩展点

| 需求 | 改哪里 |
| --- | --- |
| 更多镜像源 / 自建镜像 | `mirror.go` 的 `mirrorRules`（官方前缀 → BMCLAPI 前缀的静态表） |
| 按需下载资源（只下当前用到的） | `downloadAssets` 增加 filter 参数（`assets` 全量与按需两条路径） |
| 调整并发度 | `parallel.go` 的 `downloadWorkers()`（对齐 HMCL 的 `min(NumCPU*4, 64)`） |
| 安装进度重试 / 失败重试单个文件 | `fetchWithFallback` 里再包一层重试（重试策略仍归下载引擎更合适） |
| 新增加载器种类 | `modloader.Kinds` 与 `install.installLoader` 的分支 |

---

## 7. 测试

`internal/install/*_test.go` 全部用假 Fetcher（`fake_test.go`），不访问外网：

- 假 Fetcher 按 URL 返回预设内容，**同时校验传下来的 sha1**，因此可测出「sha1 传错」这类缺陷；
  失败时可模拟「留下半成品文件」，用于验证镜像回退前的清理；它还用原子计数记录同时进行的
  `Fetch` 数量（`maxConcurrent`），并支持可配置的耗时（`setDelay`），用于验证并发与失败即停。
- 固定数据（`fixture_test.go`）：一个通用库（`artifact.url` 故意留空，验证 Maven 路径推导）、
  一个带 `natives` 映射的老式原生库（含 `extract.exclude`）、一个 `classifiers` 键的老式原生库、
  一个**纯 natives 库**（没有 artifact，只有 `classifiers` + `natives` 映射，对应 1.7.10 的
  `lwjgl-platform:2.9.1`）、一个现代格式（1.19+）原生库、两个被 rules 排除的异平台库
  （老式 + 现代各一）、2 个资源对象、客户端 jar、一份清单；URL 用真实域名，镜像改写才有东西可测。
- 断言：完整文件树、被排除/未解压的条目不存在、三种 natives 写法都能解压且同一文件只下一次、
  虚拟资源重建（`virtual` / `map_to_resources` 两种组合）与普通索引不产生 virtual 目录、
  各阶段进度与最终 `done`、镜像优先与失败回退、版本不存在 / JSON 损坏 / 资源索引损坏 / hash 非法 /
  上下文取消等错误路径，以及 zip-slip 与路径穿越拒绝。
- 并发相关（`parallel_test.go`）：依赖库 / 资源对象 / natives 包的下载并发度 `maxConcurrent >= 2`、
  文件内容正确、进度单调并停在 `total/total`；某个库失败时整体报错且不再继续下载剩下的；
  空库表与单文件也正常；natives 并发下载但**顺序解压**（同名 dll 保留先列出来的那份）；
  以及 `downloadAll` 本身的空任务 / ctx 取消 / 第一个错误语义。
- 纯 natives 库（`TestInstallPureNativesLibrary` / `TestLibraryPlanPureNatives`）：断言
  libraries 阶段**不会**请求按 Maven 坐标猜出来的 `lwjgl-platform-2.9.1.jar`（也不出现它的镜像地址），
  natives 阶段仍按 classifier 下载并解压；现代原生库与普通库的行为不回归。
- 镜像与官方都失败时，`TestInstallMirrorAndOfficialBothFailMessage` 断言文案里只有两边的根因
  （不重复长 URL），且 `errors.Is` 仍能追到原始错误。
- 聚合字节与速度采样（`meter_test.go`，全部离线）：
  - `TestMeterWrapAccumulates` / `TestMeterSpeedWindow` 针对计量器本身断言：按文件算增量、`done`
    回退视为重置且只按最高水位累计、`(size, size)` 跳过回调按字节计入、`addTotal` 按路径去重、
    1 秒窗口采样后清零；`TestMeterRetryKeepsSpeedButNotDoubleCountsProgress` 断言重试不计入已下载量
    但仍计入速度窗口。
  - `TestInstallVersionByteAccounting` 走完整条流水线：`bytes_done` / `bytes_total` 单调递增、
    每条事件都带当时的累计值、`bytes_total` 等于 client + 依赖库 artifact + natives 包 +
    去重资源对象的 size 之和、`done` 阶段 `bytes_done == bytes_total` 且 `speed == 0`；
    `TestInstallVersionDownloadsLogConfig` 断言日志配置的大小与下载字节同时计入 `bytes_done`。
  - `TestInstallVersionSpeedSampling` 用脚本下载器（可按步等待 + 分批回调）造出跨 1 秒窗口的
    慢下载与停顿：断言中途收到**非阶段切换触发**的周期事件，慢下载窗口 `speed > 0`、
    停顿窗口 `speed == 0`，且周期事件保持当前阶段与 `done/total`。
  - `TestInstallVersionTickerStops`（成功 / 失败 / 取消三条路径）与 `TestInstallVersionNoGoroutineLeak`：
    安装返回后再等一个采样周期收不到任何事件，采样 goroutine 已退出。
- `versionkind_test.go` 用真实清单里的代表 id 固定版本分类（含 9 个愚人节版本与各类反例）。
- 补全（`repair_test.go`，同样全假 Fetcher）：文件完整时零下载且只发一条 `done`（「游戏文件完整」）；
  缺客户端 jar / 依赖库 / natives 包 / 资源索引 / 资源对象时按需补下且不重下已有文件、阶段顺序与
  「补全 N 个文件」文案正确；natives 只补下载不解压；`integrityCheck=false` 时大小一致但内容被篡改
  的文件不重下、`true` 时重下，大小不符一律重下；`inheritsFrom` 链（子版本的库 + 根版本的客户端
  jar 与资源索引）；实例自带 `<id>.jar` 时不再下载根版本 jar；`virtual` / `map_to_resources` 索引
  重建虚拟资源且齐全后不再复制；从零补全等价于一次完整安装、再次补全零请求；镜像优先与回退；
  `ctx` 取消返回 `context.Canceled`；失败错误带「自动补全…」上下文；环形继承、版本 JSON 损坏、
  参数校验等错误路径。
- 加载器安装（`loader_test.go`，假 Fetcher + 假 meta 服务 + 注入的安装器运行函数）：
  - `TestInstallGameVanilla`：vanilla 请求等价于 `InstallVersion`，事件里的 `version` 是实例 id；
  - `TestInstallGameFabric` / `TestInstallGameCustomInstanceName`：profile 解析、依赖库下载到
    共享 `libraries/` 并按库条目上的 sha1 校验、实例 JSON 的 `id` / `inheritsFrom` / `mainClass`
    / `libraries`、`loader` 阶段在 `done` 之前、默认与自定义实例名；
  - `TestInstallGameFabricFailureCleansUp`：依赖库下载失败时报错并清理半成品实例目录、基础版本完好；
  - `TestCheckInstallGameValidation`：缺版本 / 非法版本 / 非法实例名 / 实例名与基础版本相同 /
    缺加载器版本 / 不支持的加载器 / 实例已存在；
  - `TestInstallGameForge` / `TestInstallGameForgeSameInstanceName` / `TestInstallGameNeoForgeURL`：
    安装器地址、Java 选择（按版本要求）、`launcher_profiles.json`、生成的版本目录改名为实例目录
    并同步 `id` 与 jar 名、安装器生成 id 与实例名相同时不改名；
  - `TestInstallGameForgeInstallerFailure` / `TestInstallGameForgeNoGeneratedVersion`：安装器失败时
    错误带输出、清理生成的版本目录；安装器什么都没生成时报错；
  - `TestInstallGameJavaSelection`：没有注入 `JavaFor` 时用设置里指定的 Java 并校验；
  - `TestLastLines` / `TestTailBufferKeepsLastBytes`：安装器输出截取。
- 运行：`go test ./internal/install/... && go vet ./internal/install/...`。

真机验证（Windows，临时目录）：`InstallGame` 可安装并启动 Fabric（1.20.1 / 1.21.4）、Quilt
（1.20.1）、LegacyFabric（1.8.9）、Forge（1.7.10 / 1.12.2 / 1.20.1）、OptiFine（1.12.2）以及
Forge + OptiFine 组合（1.7.10 / 1.12.2）；安装后 `launch.Prepare` 通过、`RepairVersion` 零补全。
`ListLoaders` 按游戏版本返回可用加载器与版本（最新在前，最多 30 个）；NeoForge 的 maven 仓库
（`maven.neoforged.net`）在部分网络环境下不可达，此时该加载器标记为不可用。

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
  前端用 `kind` 与 `game_filter` 比对即可，无需自行推断 `type`。
- `Default()` 填 `release`；`Normalize()` 把空串、非法值（含大小写与首尾空白）统一归一成
  `release`，所以手工改坏的 `settings.json` 不会把非法值带进界面。
- 常量 `GameFilterAll` / `GameFilterRelease` / `GameFilterSnapshot` / `GameFilterAprilFools` /
  `GameFilterOld` 导出给 `app.go` 与前端契约对齐。
