# 启动系统设计（internal/java + internal/launch + internal/install 补全）

> 目标：把「启动游戏」拆成可离线单测的几个环节——探测 Java、解析版本继承链、计算 classpath
> 与 natives、装配参数、启动进程并把 stdout/stderr 转为日志、退出后判定结果与崩溃原因；
> 启动前先检查本地文件并按需补全缺失或损坏的部分。
>
> 代码：`internal/java`（Java 探测）、`internal/launch`（启动）、`internal/install`（文件检查与补全），
> 都只用标准库。`internal/java` 与 `internal/launch` 不联网；`internal/install` 的下载全部经 `Fetcher`。
> 测试：同目录 `*_test.go`（用 `t.TempDir` 搭假 `.minecraft` 与假 Fetcher，不需要真实 Java，Linux 上也可运行）。

---

## 1. 分层

```text
前端（启动按钮 / 补全进度 / 日志窗口 / 崩溃窗口）
   │  Wails 绑定：LaunchInstance / TestGame / StopLaunch / GetLaunchLog / GenerateLaunchScript
   │  事件：launch:progress / launch:log / launch:done / launch:error
   ▼
app.go（绑定层：同步校验、启动前检查与补全、异常退出标记、会话表、日志环形缓冲、把回调转成事件）
   │
   ├─▶ internal/install（RepairVersion：版本描述文件 → 客户端 jar → 依赖库 → natives 包 → 资源）
   │      └─ Fetcher（生产环境是 internal/download 的下载管理器）
   ▼
internal/launch（Prepare：版本链 → 规则 → classpath/natives → Java → 参数；Start：进程与日志；AnalyzeCrash）
   │
   ▼
internal/java（Java 探测与选择：customPath → JAVA_HOME → PATH → 注册表 → 常见目录）
```

| 层 | 职责 | 不做什么 |
| --- | --- | --- |
| `internal/java` | 找出本机可用的 Java，解析版本号与架构，按主版本要求选择一个；按游戏版本号推断所需的 Java 主版本 | 不关心 Minecraft 版本的其他细节、不下载 Java |
| `internal/launch` | 版本 JSON 合并、rules 求值、classpath、natives 解压、参数装配、进程与日志、崩溃分析、启动脚本 | 不做 UI、不做网络下载、不读启动器配置（全部由 `Options` 传进来） |
| `internal/install` | 判断哪些文件缺失或损坏并补全（对齐 HMCL 的库 / 资源 / 客户端补下规则），上报阶段进度 | 不启动进程、不解压 natives（解压归启动流程） |
| `internal/instance` | 实例独立设置的存储与合并、实例重命名 / 复制 / 删除 / 移除加载器、实例详情、内容扫描与管理 | 不装配启动参数、不启动进程 |
| `app.go` | 校验实例与账号、启动前检查与补全的编排、异常退出标记、把全局设置与实例设置合并后转成 `launch.Options`、会话表与事件、保存对话框 | 不含装配逻辑 |

边界约定：`launch.Prepare` 只读 `Options` 与游戏目录，返回 `*Plan`；`launch.Start` 只吃 `Plan`；
`launch.GenerateScript` 也只吃 `Plan`——所以「启动」与「生成启动脚本」的参数装配天然一致。
文件补全与参数装配分属两层：`install.RepairVersion` 只负责把文件补齐，`launch.Prepare` 只负责装配。
实例独立设置由 `internal/instance` 读写与合并，`launch` 只通过 `Options` 接收合并后的取值。

---

## 2. Java 探测与选择（internal/java）

### 2.1 探测来源（优先级从高到低）

1. `settings.JavaPath`（用户指定，**必须存在且可执行**：会实际执行一次 `java`）；
2. `JAVA_HOME/bin/java(.exe)`；
3. `PATH` 上的 `java(.exe)`（跳过 `Common Files\Oracle\Java\javapath`：该路径只是转发器，对齐 HMCL）；
4. Windows 注册表：`HKLM\SOFTWARE\JavaSoft\{Java Runtime Environment,Java Development Kit,JRE,JDK}`、
   对应的 `WOW6432Node`，以及 Eclipse Adoptium / AdoptOpenJDK / Microsoft / Zulu / Amazon Corretto /
   BellSoft / GraalVM 的厂商键（只用标准库：并发调 `reg query <key> /s` 解析 `REG_SZ` 路径）；
5. 常见安装目录：`Program Files\Java\*`、`Program Files\Eclipse Adoptium\*`、`Microsoft\*`、`Zulu\*`、
   `Amazon Corretto\*`、`BellSoft\*`、`GraalVM\*`、`%LOCALAPPDATA%\Programs\Eclipse Adoptium`，
   以及用户目录下的 `.jdks` / `.gradle\jdks` / `.sdkman\candidates\java`；
   类 Unix 平台看 `/usr/java`、`/usr/lib*/jvm`、`/Library/Java/JavaVirtualMachines`、Homebrew 等。

同一真实路径只留一个（`filepath.EvalSymlinks` + Windows 下小写化），避免 `jdk-1.8` 与
`jdk1.8.0_301` 这类目录联接被算成两个 Java。

### 2.2 版本与架构解析

`Java{Path, Version, Major, Arch}`：

- 版本优先读 `<java 目录的上两级>/release` 里的 `JAVA_VERSION="..."`，读不到才执行
  `java -XshowSettings:properties -version`（一次拿到 `java.version` 与 `os.arch`），
  再不行退回 `java -version` 的 `version "..."`；
- `Major`：`1.8.0_392` → 8（1.x 系列取第二段），`17.0.9` → 17，`9.0.4` → 9，`21` → 21；
- `Arch`：`amd64` / `x86-64` / `x64` → `x86_64`，`i386` / `i686` → `x86`，`aarch64` → `arm64`，
  取不到为空字符串。

探测命令都带 5 秒超时、Windows 上带 `HideWindow`（启动器为 GUI 程序，需避免控制台窗口闪现）。

### 2.3 选择规则（`FindFor(requiredMajor, customPath)`）

- `requiredMajor > 0`：只接受**主版本号精确相等**的 Java，多个候选取版本号最高的一个
  （`1.8.0_431` > `1.8.0_391`）；一个都不匹配时报错，错误信息里带上需要的版本与已找到的列表：
  `未找到合适的 Java：需要 Java 17，已找到 Java 8（1.8.0_431，C:\...）、Java 26（...），请在设置中指定 Java 路径`。
- `requiredMajor == 0`：`customPath` 可用就用它，否则取版本号最高的一个。
- 本机一个 Java 都没有：`未找到合适的 Java：… 本机未找到任何 Java，请在设置中指定 Java 路径`。

`launch` 里的实际策略（`chooseJava`）：

- **设置里指定了 Java 路径就只用它**（对齐 `FileSettings` 语义，不静默替换）：路径不存在或无法执行
  → `设置中指定的 Java 路径不存在：…`；主版本与游戏要求不符 →
  `设置中指定的 Java 与游戏不兼容：需要 Java 17，当前为 Java 8（1.8.0_392），请在设置中修改 Java 路径`。
- 没指定就按版本要求自动探测（上面的 `FindFor`）。

### 2.4 版本要求的主版本（`requiredJavaMajor`）

1. 版本 JSON 的 `javaVersion.majorVersion`（1.13+ 官方清单都有；加载器补丁 JSON 通常由继承链带过来）；
2. 缺失时按游戏版本号启发式：

| 版本 | 需要的 Java |
| --- | --- |
| 1.20.5 及以上 | 21 |
| 1.17 – 1.20.4 | 17 |
| 其余（1.16 及更早、快照、解析不出） | 8 |

> 1.17 官方要求 Java 16、1.18 起要求 Java 17；本项目 1.17 也按 17 处理，避免为一个 1.17 版本
> 额外安装 Java 16。快照（`23w14a`）与加载器自定义版本号解析不出正式版本号，走「其余 → 8」。

---

## 3. 版本 JSON 链与合并（internal/launch/version.go）

从 `<gameDir>/versions/<instanceID>/<instanceID>.json` 出发（目录里只有一个 `*.json` 时也认，
与 `game.Scan` 同一套查找规则），沿 `inheritsFrom` 递归到根：

- 深度上限 16；环形继承、父版本缺失、JSON 解析失败都返回带中文说明的错误
  （`版本 X 继承的父版本 Y 不可用：缺少 …，请重新安装该版本`）。
- 合并语义对齐 HMCL `GameInstanceManifest.merge(parent)`：

| 字段 | 合并方式 |
| --- | --- |
| `mainClass` / `minecraftArguments` / `assets` / `assetIndex` / `javaVersion` / `type` / `downloads` / `jar` / `logging` | 子版本优先，子版本没写才用父版本 |
| `libraries` | **子在前、父在后**，按 `group:artifact:classifier` 去重（子优先） |
| `arguments.game` / `arguments.jvm` | **父在前、子在后**（HMCL 的 `Arguments.merge(parent, child)`） |

`arguments` 的每一项既可能是纯字符串，也可能是 `{rules, value}`（`value` 可为字符串或数组，
也兼容写成 `values` 的模组包写法）。

### 3.1 rules 求值

对齐 HMCL `CompatibilityRule.appliesToCurrentEnvironment`（也就是官方启动器的语义）：

- 没有 `rules` → 允许；
- 有 `rules` → 从「不允许」起算，命中的规则把结果设为其 `action`（后命中覆盖先命中），
  最终为 `allow` 才允许。**只写 `disallow` 而没有匹配的 `allow` 时结果为不允许**；
- 缺少 `action` 字段的规则按 `allow` 处理；
- `os.name`：`windows` / `linux` / `osx`，也兼容模组包里 `windows-x86_64` 这种 os+arch 合并写法；
- `os.arch`：`x86` / `x86_64` / `arm64` 与别名（`amd64`、`aarch64`…）先归一化再比；
  带正则元字符时按正则全匹配（对齐 HMCL 的 `Pattern.matches`）；
- `os.version`：系统版本正则。**取不到系统版本时忽略该条件**（宁可放行也不误杀）；
- `features`：`has_custom_resolution` / `has_quick_plays_support` / `is_demo` 等；**没有列出的特性
  按 false 处理**，测试模式下 `is_demo=true`。

### 3.2 classpath

- 只看 rules 允许的库；
- **纯 natives 库**（没有 `downloads.artifact`，只有 `natives` 映射或 `native*` 分类器，例如 1.7.10 的
  `org.lwjgl.lwjgl:lwjgl-platform:2.9.1`）**不进 classpath**，只参与 natives 解压；
- 其余库按 `<gameDir>/libraries/<downloads.artifact.path>`（没写 path 时按 Maven 坐标推导）找 jar，
  **文件存在才进 classpath**，保序去重；
- 1.19+ 的 natives 库是普通库条目（名字里带 `:natives-windows`），它们的 artifact 也进 classpath
  （与 HMCL 一致；LWJGL 3 也会从 classpath 里找），同时按 §3.3 解压；
- classpath 顺序：**库在前，客户端 jar 在最后**，整体保序去重（对齐 HMCL 用 `LinkedHashSet` 拼 classpath）。

客户端 jar 的确定顺序：版本 JSON 的 `jar` 字段（加载器补丁版本用它指向父版本）→ 实例自己的
`<instanceID>.jar` → 继承链根版本的 `<rootID>.jar`。

### 3.3 natives 解压

目标目录 `<gameDir>/versions/<instanceID>/natives`（`-Djava.library.path` 指向它）。
每次启动**先清空再解压**（`nativesMu` 串行化，避免并发清目录），已经存在且大小相同的文件不重写。

三种写法都支持：

1. 旧式 `natives` 映射：`natives[平台]` 给出分类器名（`natives-windows-${arch}`，`${arch}` 按主机
   位数展开成 `64` / `32`），包在 `downloads.classifiers` 里；
2. 旧式 `downloads.classifiers` 以平台描述符为键（`natives-windows-64` 等，只认以 `native` 开头的键）；
3. 现代写法（1.19+）：分类器写在 Maven 坐标第 4 段或 artifact 文件名里。

**按主机架构过滤**：描述符集合是 HMCL `POSSIBLE_NATIVE_DESCRIPTORS`
的思路——变体 `{"" / native / natives}` × 键 `{"" / 架构 / 架构别名 / 位数}`，但**键只列主机架构**。
x86_64 的 Windows 主机得到 `natives-windows` / `natives-windows-x86_64` / `natives-windows-amd64` /
`natives-windows-64` 等，**不接受** `natives-windows-x86` 与 `natives-windows-arm64`；arm64 主机反之。
macOS 的现代原生库分类器写作 `natives-macos`（`rules` 里的系统名是 `osx`），因此 `osx` 平台额外
列出 `macos` 变体。安装阶段（`internal/install` 的 `nativesPlan`）用同一套描述符挑包，两边的取包
结果一致。
解压时跳过目录条目、`META-INF/`、`extract.exclude` 前缀、`.sha1` / `.git`，并拒绝绝对路径与 `..`（zip-slip）。

没有任何 natives 包也照样建出空的 natives 目录并继续启动（纯 jar 启动的版本）。

### 3.4 启动前校验（`*MissingFilesError`）

`Prepare` 会检查：客户端 jar、classpath 里的每个库 jar、natives 包、资源索引
`<gameDir>/assets/indexes/<index>.json`。缺任何一个都返回

```go
type MissingFilesError struct{ Items []string }
// Error(): 缺少 3 个必要文件，请重新安装该版本：a.jar、b.jar、c.jar（等 3 个）
```

虚拟资源目录（老版本 `assets/virtual/<index>`）与日志配置文件
（`assets/log_configs/<logging.client.file.id>`）缺失**不阻断**启动，只记进 `Plan.Warnings`：
日志配置文件缺失时本次启动不追加日志配置参数，游戏以默认 log4j 配置运行。
版本 JSON 本身缺失/损坏在链解析阶段就报错（错误信息里带实例 id 与「请重新安装该版本」）。

`Prepare` 的校验是最后一道闸门：启动流程在它之前先执行 `install.RepairVersion`（见 §5.2），
缺失或损坏的文件已经被补全，因此正常路径下不会再看到 `MissingFilesError`；它只在补全之后
文件仍然缺失（例如版本 JSON 里没有下载地址）时出现。

---

## 4. 参数装配（internal/launch/args.go）

顺序对齐 HMCL `DefaultLauncher.generateCommandLine` 的主干：

```text
java
├─ -Xmx<MaxMemoryMB>m                      （合并后的 MaxMemoryMB；<=0 用 2048）
├─ 用户附加 JVM 参数                        （合并后的 JVMArgs，原样追加）
├─ -javaagent:<路径>                        （JavaAgents，authlib-injector 等代理包）
├─ -Djava.library.path=<natives>           ┐
├─ -Dminecraft.launcher.brand=MCMiyin-Launcher │ 版本 JSON 的 arguments.jvm 里已经写了同名参数就不重复
├─ -Dminecraft.launcher.version=<version>  │
├─ -Dminecraft.client.jar=<clientJar>      │
├─ <logging.client.argument>               │ 版本 JSON 的 logging.client（-Dlog4j.configurationFile=${path}）
├─ -Dsun.stdout.encoding=UTF-8             │ 日志输出编码（Java 19 起改用 -Dstdout.encoding）
├─ -Dsun.stderr.encoding=UTF-8             │
├─ -XX:-OmitStackTraceInFastThrow          ┘ 崩溃日志保真（用户已指定同名选项时不加）
├─ 版本 JSON 的 arguments.jvm              （rules 过滤 + 占位符替换 + ignoreList 修正，见 §4.3）
├─ -cp <classpath>                         （arguments.jvm 里已有 -cp / --class-path 就不补）
├─ <mainClass>
├─ 游戏参数                                 （legacy: minecraftArguments 切分；现代: arguments.game）
├─ --width <宽> --height <高>               （启用自定义分辨率且参数里没有时补上）
├─ --demo                                  （仅测试模式，已有就不重复）
└─ 用户附加游戏参数                         （合并后的 GameArgs，原样追加）
```

- legacy（1.12 及更早）没有 `arguments` 段，`-cp` 由本项目补在主类前面；
  现代版本自带 `-cp ${classpath}`，不会重复。
- 自定义分辨率：`WindowWidth` 与 `WindowHeight` 都大于 0 时 `has_custom_resolution` 为 true
  （对齐 HMCL `DefaultLauncher.getFeatures` 的「宽高都非零」判定），版本 JSON 里带该特性规则
  的 `--width ${resolution_width} --height ${resolution_height}` 因此生效；老版本 JSON 没有这段
  参数时由这里补上，参数里已经有 `--width` 就不重复。
- Java 代理包：`Options.JavaAgents` 里的每一项写成 `-javaagent:<路径>`，紧跟在用户 JVM 参数之后、
  默认 JVM 属性与版本 JSON 的 jvm 参数之前；空白项忽略，列表为空时什么都不加。
- 内存、JVM 参数与游戏参数都是**合并后**的取值：实例独立设置覆盖全局设置，未覆盖项沿用全局
  （见 `docs/M5.md` §3）。

### 4.1 占位符

`${...}` 按表替换；**未提供的占位符保持原样**（对齐 HMCL `StringArgument` 的
`keys.getOrDefault(entry, entry)`），日志里还能看出原本写的是什么。

| 占位符 | 取值 |
| --- | --- |
| `${auth_player_name}` | 账号玩家名 |
| `${auth_uuid}` | 账号 UUID（离线账号 = `auth.OfflineUUID(name)`，带横线） |
| `${auth_access_token}` | 账号 `AccessToken`；离线账号（未提供）取 `"0"` |
| `${auth_session}` | 离线账号取 `"0"`；提供了 `AccessToken` 时取 `token:<AccessToken>:<UUID>`（官方启动器的旧版写法） |
| `${user_type}` | 账号 `UserType`；离线账号（未提供）取 `legacy` |
| `${user_properties}` | `{}` |
| `${clientid}` / `${auth_xuid}` | 账号的 `ClientID` / `XUID`（微软登录）；未提供时保持 `${...}` 原文 |
| `${version_name}` | 实例 id |
| `${version_type}` | 版本 JSON 的 `type`，缺省 `release` |
| `${game_directory}` | 实际工作目录：版本隔离时为 `<gameDir>/versions/<id>`，否则 `<gameDir>` |
| `${assets_root}` | `<gameDir>/assets` |
| `${game_assets}` | 老版本 `assets/virtual/<index>` 存在时用它，否则同 `assets_root` |
| `${assets_index_name}` | `assetIndex.id` → `assets` → 缺省 `legacy` |
| `${natives_directory}` | `<gameDir>/versions/<id>/natives` |
| `${library_directory}` / `${libraries_directory}` | `<gameDir>/libraries` |
| `${classpath}` / `${classpath_separator}` | classpath 与分隔符（Windows `;`，其它 `:`） |
| `${primary_jar}` / `${primary_jar_name}` | 客户端 jar 的路径 / 文件名 |
| `${launcher_name}` / `${launcher_version}` | `MCMiyin-Launcher` / `version.Current()` |
| `${resolution_width}` / `${resolution_height}` | 自定义分辨率启用时取设置的尺寸，否则 `854` / `480` |
| `${file_separator}` | Windows `\`，其它 `/` |
| `${language}` | `zh-CN` |
| `${path}` | 日志配置文件路径（仅 `logging.client.argument` 里使用） |
| `${quickPlay*}` | 未实现快速进入，取空串 |

### 4.2 默认 JVM 参数

`-Djava.library.path` / `-Dminecraft.launcher.brand` / `-Dminecraft.launcher.version` /
`-Dminecraft.client.jar` 这四项与 HMCL `CommandBuilder.addDefault` 同义：用户参数或版本 JSON 的
`arguments.jvm` 里已经写了同前缀的参数时不重复追加。

- **日志配置**：版本 JSON 的 `logging.client.argument`（官方清单从 1.7 起写作
  `-Dlog4j.configurationFile=${path}`）追加进 JVM 参数，`${path}` 替换成
  `<gameDir>/assets/log_configs/<file.id>` 的绝对路径。文件由安装/补全阶段下载（见
  `docs/INSTALL.md` §3.4）；子版本用空的 `logging` 段可以关掉父版本的日志配置（LiteLoader 的做法）。
- **日志输出编码**：本项目的日志窗口按 UTF-8 解码进程输出，因此把游戏标准输出的编码固定为
  UTF-8：Java 19 起用 `-Dstdout.encoding` / `-Dstderr.encoding`，更早的版本用
  `-Dsun.stdout.encoding` / `-Dsun.stderr.encoding`（对齐 HMCL 用 `-Dfile.encoding` /
  `-Dsun.stdout.encoding` 统一输出编码的做法，但本项目不改 `file.encoding`，避免影响游戏读写文件）。
- **崩溃日志保真**：默认加 `-XX:-OmitStackTraceInFastThrow`（HMCL 默认同样关闭该优化），
  避免 HotSpot 把反复抛出的异常优化成没有堆栈的异常，日志与崩溃报告里因此仍能看到出错位置。

与 HMCL 的差异（有意保留）：HMCL 还会按内存大小加一组 G1GC / JIT 调优参数
（`-XX:+UseG1GC`、`-XX:G1HeapRegionSize`、`-XX:ReservedCodeCacheSize` 等）、
`-Djava.rmi.server.useCodebaseOnly` 等 log4j 加固参数、代理参数与 `-Dfile.encoding`。
本项目只保留影响运行与日志的项，其余交给用户自己配置。

### 4.3 Forge / NeoForge 的 `-DignoreList` 修正

Forge / NeoForge 1.17+ 的主类是 `cpw.mods.bootstraplauncher.BootstrapLauncher`，它用
`-DignoreList` 决定哪些 classpath 条目不当成模块加载。Forge 生成的清单里写的是
`${version_name}.jar`，实例改名后与实际的客户端 jar 名对不上，原版客户端 jar 就会被当成
模块加载，并与打过补丁的客户端 jar 冲突（`java.lang.module.ResolutionException`）。
`buildArguments` 在替换占位符之后按 HMCL 的做法修正这个参数：

- BootstrapLauncher 0.1.17 及以上只按 classpath 的**文件名**匹配，把客户端 jar 的文件名
  补进列表即可（`repairIgnoreList` → `appendIgnoreName`）；
- 更早的版本按**完整路径**做子串匹配，把列表里的词换成命中的 classpath 绝对路径
  （第一个条目固定是客户端 jar，对齐 HMCL 保留 `${primary_jar}` 的做法），避免游戏目录
  路径里的普通单词（如 `asm`）把无关的库也忽略掉。

BootstrapLauncher 版本从合并后的库列表里取（`cpw.mods:bootstraplauncher:<版本>`）；
不是 BootstrapLauncher 主类的实例不做任何改动。

---

## 5. 进程、日志与结果（internal/launch/process.go）

`Start(ctx, plan, sink)`：`exec.CommandContext` 起 Java 进程，工作目录 = `plan.GameDir`
（实际工作目录：版本隔离开启时是 `<gameDir>/versions/<id>`，否则是 `<gameDir>`；`crash-reports`
与日志也在这个目录下找）。
Windows 上若 `java.exe` 同目录存在 `javaw.exe` 则改用 `javaw.exe`（GUI 子系统，不创建控制台窗口，
也不影响游戏窗口显示，对齐 HMCL `LauncherHelper`）；找不到 `javaw.exe` 时继续使用 `java.exe`，
并以进程创建标志 `CREATE_NO_WINDOW` 隐藏控制台窗口。不使用 `STARTUPINFO` 的 `HideWindow`，
因为该标志会连带隐藏 Java 创建的首个顶层窗口（游戏窗口）。
stdout 与 stderr 写进同一个 `lineWriter` → 两路输出天然合并成一条日志流，按 `\n` 切行、去掉行尾 `\r`，逐行回调 `sink.OnLog`。
单行超过 64KB 时先输出已缓冲内容，避免超长堆栈占用内存。

进程退出后（`cmd.Wait` 返回）：

1. 输出最后未换行的剩余内容；
2. 算 `Result`：
   - `exit_code`：进程退出码（被信号杀死为 -1）；
   - `launched`：日志里出现过启动标记（`Sound engine started` / `Created: ` / `LWJGL version` /
     `Setting user:` / `Started on ` / `OpenAL initialized`）；
   - `user_stopped`：`Session.Stop()` 被调用过；
   - `crashed`：`!user_stopped && (exit_code != 0 || 生成了 crash-report)`；
   - `crash_report_path` / `crash_report`：启动前后对比 `<gameDir>/crash-reports/*.txt` 的状态
     （mtime + size），取本次新生成/更新的最新一个，内容最多 512KB；
   - `reason`：`crashed` 时的中文原因（见 §6）；`user_stopped` 与正常退出时为空。
3. 回调 `sink.OnDone(result)`。

`Session.Stop()` 先打上「用户结束」标记再 `Process.Kill()`，所以 `launch:done` 一定带
`user_stopped=true`、`crashed=false`，前端不会弹崩溃窗。重复调用与进程已退出时都是安全的。

### 5.1 启动脚本（internal/launch/script.go）

`GenerateScript(plan)` 用同一份 `Plan.Arguments` 生成脚本：

```bat
@echo off
chcp 65001>nul
cd /d "D:\path\to\.minecraft"
"C:\Program Files\Java\jdk-17\bin\java.exe" -Xmx2048m "-Djava.library.path=D:\...\natives" -cp "..." Main ...
pause
```

- UTF-8 无 BOM + `chcp 65001`，中文路径不乱码；CRLF 换行；
- 含空格 / 制表符 / 引号 / `^&<>|` 的参数整体包双引号，内部的 `"` 写成 `\"`
  （对齐 HMCL `toBatchStringLiteral` 的思路；**不**把 `\` 翻倍，因为 cmd 不认反斜杠转义，
  翻倍反而让 Windows 路径带上多余的反斜杠）；
- 命令行超过 32767 字符（cmd 上限）时报错，对齐 HMCL 的 `CommandTooLongException`；
- 结尾的 `pause` 对齐 HMCL 生成的批处理：双击运行时窗口不会一闪而过，能看清报错；
- 脚本用的是 `java.exe`（与 HMCL 生成脚本时一致），不用 `javaw.exe`，这样控制台窗口会保留输出；
- 非 Windows 平台生成 POSIX sh（主要给测试与跨平台调试用）。

### 5.2 启动前检查与自动补全（internal/install/repair.go）

`Installer.RepairVersion(ctx, versionID, integrityCheck, onProgress)` 在 `Prepare` 之前检查实例的
本地文件并按需补全（对齐 HMCL `DefaultDependencyManager.checkGameCompletionAsync` 里的
`GameLibrariesTask` / `GameAssetDownloadTask` / `GameDownloadTask`）：

| 顺序 | `Stage` | 检查对象 | 就位判定 | 补全来源 |
| --- | --- | --- | --- | --- |
| 1 | `manifest` / `version` | 版本描述文件（含继承链上缺失的父版本） | 文件存在且能解析 | 版本清单里的 `url` 与 `sha1` |
| 2 | `client` | 客户端 jar | 存在、大小一致、`integrityCheck` 时 sha1 一致 | `downloads.client` |
| 3 | `libraries` | rules 允许的依赖库 artifact（跳过纯 natives 库） | 同上 | `artifact.url` → 库条目 `url` 基址 → `libraries.minecraft.net` |
| 4 | `natives` | 当前平台的 natives 包 | 同上 | 分类器 `url` → 库条目 `url` 基址 → `libraries.minecraft.net` |
| 5 | `assets` | 日志配置、资源索引、去重后的资源对象、老版本虚拟资源 | 同上 | `logging.client.file.url`、`assetIndex.url`、`resources.download.minecraft.net` |

- `integrityCheck` 为 `false` 时只查存在性与已知大小；为 `true` 时额外做 sha1 校验。
- 只处理**缺失或损坏**的文件：已就位的文件不重新下载，也不计入 `Done/Total` 与 `BytesTotal`。
- 只发**实际发生补全**的阶段事件；全部完整时只发一条 `done`（`Message` 为「游戏文件完整」），
  否则为「游戏文件已就绪（补全 N 个文件）」。
- natives 包只补下载、**不解压**：解压仍由 `Prepare` 的 `prepareNativesDir` 完成。
- 继承链按 `inheritsFrom` 加载（深度上限 16，环形继承报错）：libraries 子在前、父在后，按
  `group:artifact[:classifier]` 去重；客户端 jar 与资源索引取根版本的字段；实例自带
  `<id>.jar` 时以它为准。
- 所有补全都走 `fetchWithFallback`（遵守 `Options.UseMirrors`），进度事件与 `InstallVersion` 同构，
  失败的错误带「自动补全…」上下文，`ctx` 取消立即返回 `ctx.Err()`。

### 5.3 异常退出标记与 integrityCheck

`<gameDir>/versions/<id>/.launching` 是「上次启动没有正常结束」的标记（对齐 HMCL
`LauncherHelper` 的 `unmarkLaunchedAbnormally`）：

| 时机 | 动作 |
| --- | --- |
| 启动流程开始 | 读取并删除标记；标记存在 → 本次 `integrityCheck = true`（全量 sha1 校验），否则只查存在性与大小 |
| `launch.Start` 创建进程前 | 写入标记 |
| `launch:done` 且 `crashed && !user_stopped` | 保留标记，下次启动做全量校验 |
| `launch:done` 的其它情况（正常退出、用户结束） | 删除标记 |
| 补全 / 装配 / 创建进程失败 | 删除标记 |

---

## 6. 崩溃原因分析（internal/launch/crash.go）

`AnalyzeCrash(report, logTail, exitCode)` 先看 crash-report 文本，再看日志尾部（最近 200 行），
命中即返回（先命中先返回）：

| 线索 | 结论 |
| --- | --- |
| `UnsupportedClassVersionError` / `Unsupported major.minor version` | Java 版本与游戏不兼容 |
| `Unsupported class file major version` / `because module java.base does not export` / `java.lang.NoSuchFieldException: ucp` 等 | Java 版本过高，该版本或模组不支持当前 Java |
| `OutOfMemoryError` / `Java heap space` / `GC overhead limit exceeded` / 无法创建线程 | 内存不足，请调大最大内存或关闭其他程序 |
| `Could not reserve enough space for` / `Invalid maximum heap size` / `The specified size exceeds the maximum representable size` | 内存设置超出 Java 可用范围（可能使用了 32 位 Java） |
| `NoClassDefFoundError` / `ClassNotFoundException` | 缺少依赖类：`<类名>`（游戏文件不完整或加载器安装不完整） |
| `UnsatisfiedLinkError: Failed to locate library` | 缺少本地库文件，请重新安装该版本 |
| `SHA1 digest error for` / `signer information does not match …` | 游戏文件校验失败（客户端 jar 被修改或损坏） |
| `MixinApplyError` / `MixinTransformerError` / `Mixin apply failed` | 模组或加载器问题：Mixin 应用失败（MixinApplyError）… |
| `ModResolutionException` | 模组或加载器问题：模组依赖解析失败（ModResolutionException）… |
| `ModuleResolutionException` | 模组或加载器问题：模块解析失败（ModuleResolutionException）… |
| `Found a duplicate mod` / `Found duplicate mods:` | 模组或加载器问题：mods 目录里存在重复的模组文件 |
| `Extracted mod jars found` / `The directories below appear to be extracted jar files` | mods 目录里存在被解压的模组 jar |
| `GLFW error` / `Failed to create window` / `Pixel format not accelerated` / `does not appear to support OpenGL` 等 | 显卡驱动初始化失败，请更新显卡驱动或检查显卡是否支持 OpenGL |
| `Manually triggered debug crash` | 这是手动触发的调试崩溃（游戏内按 F3+C） |
| 其它 | 游戏异常退出（退出码 N） |

类名抽取支持 `NoClassDefFoundError: a/b/C`、`ClassNotFoundException: a.b.C` 与
`NoClassDefFoundError: Could not initialize class a.b.C` 三种写法。**`crashed=true` 时 reason 永不为空。**

---

## 7. app.go 绑定与事件契约

### 7.1 绑定方法

| 方法 | 行为 |
| --- | --- |
| `LaunchInstance(instanceID) error` | **同步**只做快速校验（实例存在 → 未在运行 → 有选中账号），失败时同步返回中文 error；通过后**异步**执行「检查并补全文件 → 装配 → 创建进程」，立即返回 `nil` |
| `TestGame(instanceID) error` | 同 `LaunchInstance`，游戏参数追加 `--demo`（HMCL 测试模式），事件流程一致 |
| `StopLaunch(instanceID) error` | 结束该实例进程；启动准备（补全 / 装配）尚未完成时取消准备并以 `user_stopped=true` 的 `launch:done` 收尾；没有运行中的该实例时返回 error |
| `GetLaunchLog(instanceID) []string` | 该实例最近一次会话的日志行（环形缓冲 5000 行，从旧到新）；没有会话返回空切片 |
| `GenerateLaunchScript(instanceID) (string, error)` | 先做一次 `RepairVersion(ctx, id, false, nil)`，再用同一套装配生成 `.bat`，弹保存对话框（默认 `启动脚本-<id>.bat`）写盘，返回保存路径；用户取消返回 `""`（nil error） |

异步阶段依次是：读取并删除异常退出标记得到 `integrityCheck` → `install.RepairVersion`
（进度转成 `launch:progress`）→ `prepareLaunch`（合并实例设置与全局设置 → Java 与参数装配）
→ `launch.Start`。所以 Java 找不到、文件补不上这类问题在异步阶段通过 `launch:error` 上报，
而不是同步返回。

`prepareLaunch` 先读实例独立设置并与全局设置合并（`internal/instance` 的
`EffectiveSettings`：实例覆盖全局、未覆盖项沿用全局），再把合并后的 Java、内存、JVM 参数、
游戏参数、版本隔离与窗口尺寸交给 `launch.Options`。实例设置的字段与存储见 `docs/M5.md` §3。

同步校验与文案（精简中文 + 可操作）：

| 情况 | 文案 |
| --- | --- |
| 实例不存在 | `未找到实例 <id>，请重新安装该版本` |
| 已在运行 | `该实例已在运行` |
| 没有账号 | `尚未添加账号，请先在账号页添加离线账号` |
| 有账号但没选中 | `当前没有选中的账号，请先在账号页选择一个账号` |

异步阶段 `launch:error` 的文案：

| 情况 | 文案 |
| --- | --- |
| 找不到 Java | `未找到合适的 Java：需要 Java 17，已找到 …，请在设置中指定 Java 路径` |
| 指定 Java 不可用 | `设置中指定的 Java 路径不存在：…，请在设置中重新选择 Java 路径` |
| 指定 Java 版本不符 | `设置中指定的 Java 与游戏不兼容：需要 Java 17，当前为 Java 8（…），请在设置中修改 Java 路径` |
| 补全失败 | `自动补全游戏文件失败：…` |
| 必要文件仍缺失 | `缺少 N 个必要文件，请重新安装该版本：…` |

不同实例可以并行启动；同一实例同时只允许一个会话（`launchEntry` 占位，连点两次只会成功一次）。

### 7.2 事件

| 事件 | 载荷 |
| --- | --- |
| `launch:progress` | `{ "instance_id", "stage", "message", "done", "total", "bytes_done", "bytes_total", "speed" }`（启动前检查与自动补全的进度，字段由 `install.StageProgress` 映射而来） |
| `launch:log` | `{ "instance_id": string, "line": string }`（stdout/stderr 合并，去掉结尾换行，保留原始文本） |
| `launch:done` | `{ "instance_id", "exit_code", "launched", "crashed", "user_stopped", "crash_report_path", "crash_report", "reason" }` |
| `launch:error` | `{ "instance_id": string, "error": string }`（异步阶段失败：补全失败、Java 不可用、必要文件缺失、进程创建失败） |

`launch:done` 的载荷就是 `launch.Result` 结构体本身（JSON tag 与上表一致），前端按字段读取即可。

`launch:progress` 的 `stage` 取 `install` 的阶段名（`manifest` / `version` / `client` / `libraries` /
`natives` / `assets` / `done`），只有实际发生补全的阶段才会出现；`message` 是书面中文短语
（如「补全依赖库 3/20」）；`bytes_done` / `bytes_total` / `speed` 是本次补全的聚合下载量与速度。

时序：`launch:progress`（若干，文件已完整时只有一条 `done`）→ `launch:log`（若干）→ `launch:done`。
用户点「结束游戏」后同样经由 `launch:done`，只是 `user_stopped=true`、`crashed=false`、`reason=""`；
在补全或装配阶段被结束时，`launch:done` 为 `{ "exit_code": -1, "launched": false, "crashed": false,
"user_stopped": true, "crash_report_path": "", "crash_report": "", "reason": "" }`。

---

## 8. 已知边界

- **账号类型**：离线 / 微软 / authlib-injector 外置登录（契约见 `docs/M5.md` §6.1）。
  `launch.Account` 支持 `AccessToken` / `UserType` / `ClientID` / `XUID` 四个字段（占位符随之
  取值）；微软账号与外置账号的 `userType` 都是 `msa`（对齐 HMCL），外置账号额外注入
  `-javaagent:<authlib-injector.jar>=<认证服务器>`。`${clientid}` / `${auth_xuid}` 目前不提供
  （占位符原样保留）。
- **补全只覆盖原版与加载器库文件**：版本描述文件、客户端 jar、依赖库、natives 包、资源索引与
  资源对象；模组、`config/` 等实例内容不在补全范围内（由内容管理与整合包流程负责）。
- **补全不校验 jar 内部结构**：`integrityCheck` 只比对大小与 sha1，不做 HMCL 那样的 zip 完整性检查。
- **版本隔离默认开启**：`${game_directory}` 是实例目录，存档与模组在实例目录下；关闭隔离的实例
  共用游戏根目录（见 `docs/M5.md` §3）。资源、依赖库与 natives 始终在游戏根目录下共享。
- **没有 JVM 参数预设 / 内存自动配置**：只加 `-Xmx`，不生成 HMCL 那套 G1GC / JIT 优化参数
  （它们属于 HMCL 的「自动配置」开关，后续做全局游戏设置时再补）。
- **没有 quick play**：`${quickPlay*}` 占位符留空，不带 `--quickPlayMultiplayer` 等参数。
- **没有 OS 版本探测**：`os.version` 规则在拿不到系统版本时被忽略（不会误杀，也不会精确匹配）。
- **原生库解压目录每次启动都清空**：多实例共享同一个 `natives` 目录的场景不存在（每实例一个），
  但如果用户手动在 natives 里放了东西会被清掉。
- **macOS / Linux 只保证可编译与通过单元测试**：注册表与 Program Files 扫描是 Windows 专属，
  其它平台使用 `/usr/lib/jvm`、Homebrew 等路径；`SysProcAttr.HideWindow` 只在 Windows 生效。

---

## 9. 测试覆盖

- `internal/java`：版本号解析（`1.8.0_392`→8、`17.0.9`→17、`9.0.4`→9、`21`、`21-ea`）、
  `java -version` / `-XshowSettings:properties` / `release` 文件解析、架构归一化、版本号比较、
  选择逻辑（精确匹配 / 无匹配 / 多版本取最高 / 要求为 0 取最高）、坏路径与「存在但不是 Java」的拒绝。
- `internal/launch`：
  - `inheritsFrom` 合并（libraries 子在前父在后去重、arguments 父在前子在后、mainClass 覆盖、
    缺失父版本 / 环形继承 / 深度上限报错）；
  - rules 过滤（windows/linux、x86_64 vs arm64、合并写法、features、只有 disallow）；
  - natives 描述符与任务（旧式映射 + `${arch}`、现代 `:natives-windows`、跨架构过滤）；
  - 占位符与参数装配（1.7.10 legacy 全量断言、1.20.1 现代 + `-cp` 不重复 + `--demo` + `is_demo` 规则）；
  - natives 解压（排除 META-INF、按架构过滤）；
  - 缺失文件 `*MissingFilesError`、Java 版本不符、非法实例 id；
  - 崩溃原因分析（7 类线索 + 兜底退出码）；
  - 进程（用 `os.Args[0] -test.run=TestHelperProcess` 当假游戏进程）：逐行日志、退出码、
    crash-report 发现与内容、日志尾部兜底分析、`Stop()` 得到 `user_stopped`、超长行；
  - `GenerateScript`（.bat 引号 / CRLF / 前缀、sh、命令过长报错）与 `LogRing`（容量、覆盖、并发）；
  - 版本隔离（`--gameDir` 与 `${game_directory}` 指向实例目录，资源与库仍在根目录）、
    自定义分辨率（特性开关、`--width/--height` 不重复、老版本补参数）、
    `-javaagent:` 注入顺序、账号字段对占位符的影响（离线默认 `0` / `legacy`、`token:<令牌>:<UUID>`）、
    BootstrapLauncher 的 `-DignoreList` 修正（新版补文件名、旧版换成精确路径）。
- `internal/install` 的 `RepairVersion`（`repair_test.go`）：文件完整时零下载且只发 `done`、
  缺客户端 jar / 依赖库 / natives 包 / 资源索引 / 资源对象时按需补全且不重下已有文件、
  `integrityCheck` 开关的差异、大小不符必重下、`inheritsFrom` 链（子库 + 父根客户端与资源）、
  实例自带 jar、虚拟资源重建、从零补全、镜像优先与回退、`ctx` 取消、失败错误带「自动补全…」上下文。

真机验证（Windows，2026-12）：本机 8 个 Java（26.0.1 / 1.8.0_431 / 1.8.0_391 / 1.8.0_301 /
17.0.11 / 19.0.2 / 21.0.3 / 22.0.1）全部探测到；`FindFor(8)` 选中 1.8.0_431；真实 `1.7.10.json`
装配出 30 条 classpath（29 库 + 客户端 jar）与完整的 legacy 参数；生成的 `.bat`（路径带空格）
用真实 Java 8 执行，命令行解析正确。`dist/.minecraft/versions/1.7.10` 只有版本 JSON 与 `.jar.part`
时如实报「缺少 35 个必要文件」；补齐文件后离线启动 1.7.10 进入游戏。

补全真机验证（Windows，2026-12，BMCLAPI 镜像）：`dist/.minecraft` 里被中断的 1.7.10
（只有版本 JSON、客户端 jar 的 `.part` 与版本清单缓存，共 7 个文件）执行
`RepairVersion(ctx, "1.7.10", true, …)` 后补下 709 个文件——客户端 jar 1（从 `.part` 续传完成）、
依赖库 33、资源索引 1、资源对象 674（索引里 686 条按 hash 去重），随后 `launch.Prepare`
解压 14 个 natives dll 并通过（classpath 30 条、参数 25 个、无 warning），目录共 728 个文件；
再次执行 `RepairVersion` 零下载，只发一条「游戏文件完整」。

加载器实例真机验证（Windows，2026-12，临时目录）：`InstallGame` 安装 1.20.1 + Fabric 0.16.10
后 `launch.Prepare` 通过（Java 17、主类 `KnotClient`、classpath 73 条、参数 41 个、工作目录为实例
目录），`RepairVersion` 零补全（「游戏文件完整」），短时启动日志出现 `Sound engine started` 后
正常结束；`InstallGame` 安装 1.20.1 + Forge 47.4.32（安装器 `--installClient`，产物目录改名为
实例名）后 `Prepare` 通过（classpath 94 条、参数 63 个），短时启动同样到达 `Sound engine started`。
Forge 1.17+ 的 `-DignoreList` 修正在这次真机验证中发现并补上（未修正时启动报
`java.lang.module.ResolutionException: Module minecraft contains package net.minecraft.server`）。
