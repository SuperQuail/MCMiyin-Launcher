package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/config"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/instance"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/nbt"
)

// newTestApp 构造一个使用临时数据目录与临时游戏目录的 App。
func newTestApp(t *testing.T) (*App, string, string) {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	gameDir := filepath.Join(root, "minecraft")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatalf("创建数据目录失败：%v", err)
	}
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatalf("创建游戏目录失败：%v", err)
	}
	app := &App{dataDir: dataDir}
	app.settings = config.Settings{GameDir: gameDir}
	return app, dataDir, gameDir
}

// makeInstance 在游戏目录下建立实例目录，返回实例 id。
func makeInstance(t *testing.T, gameDir, id string) string {
	t.Helper()
	dir := filepath.Join(gameDir, "versions", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建实例目录失败：%v", err)
	}
	return id
}

// sampleNBTRoot 构造一份用于测试的根节点（复合类型，含多种子项）。
func sampleNBTRoot() NBTNode {
	return NBTNode{
		Type: "compound",
		Children: []NBTNode{
			{Name: "Data", Type: "compound", Children: []NBTNode{
				{Name: "LevelName", Type: "string", Value: "测试世界"},
				{Name: "hardcore", Type: "byte", Value: "1"},
				{Name: "version", Type: "int", Value: "19133"},
				{Name: "spawnX", Type: "int", Value: "-32"},
				{Name: "dayTime", Type: "long", Value: "1234567890123"},
				{Name: "rainLevel", Type: "float", Value: "0.5"},
				{Name: "balance", Type: "double", Value: "1.25"},
				{Name: "heights", Type: "long_array", Value: "1,2,3"},
				{Name: "pos", Type: "int_array", Value: "-1,0,1"},
				{Name: "flags", Type: "byte_array", Value: "-128,0,127"},
				{Name: "players", Type: "list", ElementType: "compound", Children: []NBTNode{
					{Type: "compound", Children: []NBTNode{
						{Name: "name", Type: "string", Value: "Steve"},
					}},
				}},
				{Name: "empty", Type: "list", ElementType: "int"},
			}},
		},
	}
}

// TestNBTNodeRoundTrip 验证节点树的「节点 → 内部标签 → 节点」转换无损。
func TestNBTNodeRoundTrip(t *testing.T) {
	root := sampleNBTRoot()
	value, err := nbtValueFromNode(root)
	if err != nil {
		t.Fatalf("节点转换失败：%v", err)
	}
	data, err := nbt.Encode(&value, true)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	decoded, err := nbt.Decode(data)
	if err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	got := nbtNodeFromValue(decoded)

	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("序列化节点失败：%v", err)
	}
	wantJSON, err := json.Marshal(root)
	if err != nil {
		t.Fatalf("序列化期望节点失败：%v", err)
	}
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("节点往返结果不一致：\n got=%s\nwant=%s", gotJSON, wantJSON)
	}
}

// TestNBTNodeRejectsInvalidValues 验证非法类型与取值给出中文错误。
func TestNBTNodeRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		node NBTNode
	}{
		{"未知类型", NBTNode{Type: "nope"}},
		{"end 类型", NBTNode{Type: "end", Name: "x"}},
		{"int 越界", NBTNode{Type: "compound", Children: []NBTNode{{Name: "n", Type: "int", Value: "99999999999"}}}},
		{"byte 越界", NBTNode{Type: "compound", Children: []NBTNode{{Name: "n", Type: "byte", Value: "200"}}}},
		{"数字写成文本", NBTNode{Type: "compound", Children: []NBTNode{{Name: "n", Type: "int", Value: "abc"}}}},
		{"缺少取值", NBTNode{Type: "compound", Children: []NBTNode{{Name: "n", Type: "double"}}}},
		{"数组元素非法", NBTNode{Type: "compound", Children: []NBTNode{{Name: "n", Type: "int_array", Value: "1,,2"}}}},
		{"浮点非法", NBTNode{Type: "compound", Children: []NBTNode{{Name: "n", Type: "float", Value: "x"}}}},
	}
	for _, c := range cases {
		if _, err := nbtValueFromNode(c.node); err == nil {
			t.Errorf("%s：应当返回错误", c.name)
		}
	}
}

// TestResolveUnderWorkDir 验证相对路径的安全限制。
func TestResolveUnderWorkDir(t *testing.T) {
	work := t.TempDir()
	good := []string{"level.dat", "saves/World/level.dat", "saves/World/playerdata/abc.dat", "servers.dat"}
	for _, rel := range good {
		target, err := resolveUnderWorkDir(work, rel)
		if err != nil {
			t.Errorf("%q 应当被接受：%v", rel, err)
			continue
		}
		if !hasPathPrefix(work, target) {
			t.Errorf("%q 解析出的路径不在工作目录内：%s", rel, target)
		}
	}

	bad := []string{
		"",
		"../outside.dat",
		"saves/../../outside.dat",
		"/etc/passwd.dat",
		"servers.txt",
		"saves/World/nope",
		"..\\outside.dat",
	}
	for _, rel := range bad {
		if _, err := resolveUnderWorkDir(work, rel); err == nil {
			t.Errorf("%q 应当被拒绝", rel)
		}
	}
}

// TestListNBTFiles 验证实例工作目录的 NBT 文件扫描与排序。
func TestListNBTFiles(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	id := makeInstance(t, gameDir, "1.20.1")
	workDir := filepath.Join(gameDir, "versions", id)

	root := sampleNBTRoot()
	value, err := nbtValueFromNode(root)
	if err != nil {
		t.Fatalf("构造 NBT 失败：%v", err)
	}
	write := func(rel string) {
		full := filepath.Join(workDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("创建目录失败：%v", err)
		}
		if err := nbt.WriteFile(full, &value, true); err != nil {
			t.Fatalf("写 NBT 文件 %s 失败：%v", rel, err)
		}
	}
	write("saves/World B/level.dat")
	write("saves/World A/level.dat")
	write("saves/World A/playerdata/steve.dat")
	write("servers.dat")
	// 非 .dat 的玩家数据文件不应出现在列表里。
	if err := os.WriteFile(filepath.Join(workDir, "saves", "World A", "playerdata", "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写杂项文件失败：%v", err)
	}

	entries, err := app.ListNBTFiles(id)
	if err != nil {
		t.Fatalf("扫描 NBT 文件失败：%v", err)
	}
	if len(entries) != 4 {
		t.Fatalf("应当扫描到 4 个文件，实际 %d 个：%+v", len(entries), entries)
	}
	wantKinds := []string{nbtKindPlayer, nbtKindServer, nbtKindWorld, nbtKindWorld}
	wantNames := []string{"World A/playerdata/steve.dat", "servers.dat", "World A/level.dat", "World B/level.dat"}
	wantPaths := []string{"saves/World A/playerdata/steve.dat", "servers.dat", "saves/World A/level.dat", "saves/World B/level.dat"}
	for i, entry := range entries {
		if entry.Kind != wantKinds[i] || entry.Name != wantNames[i] || entry.Path != wantPaths[i] {
			t.Errorf("第 %d 项不符：%+v", i, entry)
		}
		if entry.Size <= 0 {
			t.Errorf("第 %d 项缺少文件大小：%+v", i, entry)
		}
		if _, perr := time.Parse(time.RFC3339, entry.Modified); perr != nil {
			t.Errorf("第 %d 项的修改时间不是 RFC3339：%q", i, entry.Modified)
		}
	}

	// 没有存档时返回空列表而不是错误。
	empty := makeInstance(t, gameDir, "1.20.1-empty")
	entries, err = app.ListNBTFiles(empty)
	if err != nil {
		t.Fatalf("空实例扫描失败：%v", err)
	}
	if len(entries) != 0 {
		t.Errorf("空实例应扫描到 0 个文件，实际 %+v", entries)
	}
	// 不存在的实例报错。
	if _, err := app.ListNBTFiles("no-such-instance"); err == nil {
		t.Error("不存在的实例应当报错")
	}
}

// TestListNBTFilesWithoutVersionIsolation 验证关闭版本隔离时工作目录退回游戏根目录。
func TestListNBTFilesWithoutVersionIsolation(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	id := makeInstance(t, gameDir, "1.20.1")

	// 关闭版本隔离：存档与 servers.dat 都在游戏根目录下。
	if err := app.SaveInstanceSettings(id, instance.InstanceSettings{VersionIsolation: false}); err != nil {
		t.Fatalf("保存实例设置失败：%v", err)
	}
	value, err := nbtValueFromNode(sampleNBTRoot())
	if err != nil {
		t.Fatalf("构造 NBT 失败：%v", err)
	}
	levelPath := filepath.Join(gameDir, "saves", "Shared", "level.dat")
	if err := os.MkdirAll(filepath.Dir(levelPath), 0o755); err != nil {
		t.Fatalf("创建目录失败：%v", err)
	}
	if err := nbt.WriteFile(levelPath, &value, true); err != nil {
		t.Fatalf("写 NBT 文件失败：%v", err)
	}
	if err := nbt.WriteFile(filepath.Join(gameDir, "servers.dat"), &value, true); err != nil {
		t.Fatalf("写 servers.dat 失败：%v", err)
	}

	entries, err := app.ListNBTFiles(id)
	if err != nil {
		t.Fatalf("扫描 NBT 文件失败：%v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("应当扫描到 2 个文件，实际 %d 个：%+v", len(entries), entries)
	}
	if entries[0].Path != "servers.dat" || entries[1].Path != "saves/Shared/level.dat" {
		t.Errorf("文件路径不符：%+v", entries)
	}
	// 关闭隔离时读写也走游戏根目录。
	root, err := app.ReadNBTFile(id, "saves/Shared/level.dat")
	if err != nil {
		t.Fatalf("读取 NBT 文件失败：%v", err)
	}
	if root.Type != "compound" {
		t.Errorf("根节点类型应为 compound：%+v", root)
	}
}

// TestReadWriteNBTFile 验证 NBT 文件的读写与压缩方式保持。
func TestReadWriteNBTFile(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	id := makeInstance(t, gameDir, "1.20.1")
	workDir := filepath.Join(gameDir, "versions", id)

	target := filepath.Join(workDir, "saves", "World A", "level.dat")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("创建目录失败：%v", err)
	}
	root := sampleNBTRoot()
	value, err := nbtValueFromNode(root)
	if err != nil {
		t.Fatalf("构造 NBT 失败：%v", err)
	}
	if err := nbt.WriteFile(target, &value, true); err != nil {
		t.Fatalf("写 NBT 文件失败：%v", err)
	}

	read, err := app.ReadNBTFile(id, "saves/World A/level.dat")
	if err != nil {
		t.Fatalf("读取 NBT 文件失败：%v", err)
	}
	if read.Type != "compound" || len(read.Children) != 1 || read.Children[0].Name != "Data" {
		t.Fatalf("读出的节点结构不符：%+v", read)
	}

	// 改一个字段后写回，再读出来确认改动生效且仍是 gzip。
	read.Children[0].Children[0].Value = "改名后的世界"
	if err := app.WriteNBTFile(id, "saves/World A/level.dat", read); err != nil {
		t.Fatalf("写回 NBT 文件失败：%v", err)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("读取文件失败：%v", err)
	}
	if !nbt.IsGzip(raw) {
		t.Error("原文件是 gzip，写回后应当保持 gzip 压缩")
	}
	again, err := app.ReadNBTFile(id, "saves/World A/level.dat")
	if err != nil {
		t.Fatalf("再次读取失败：%v", err)
	}
	if again.Children[0].Children[0].Value != "改名后的世界" {
		t.Errorf("写回的内容没有生效：%+v", again.Children[0].Children[0])
	}

	// 未压缩的原文件写回后仍未压缩。
	plain := filepath.Join(workDir, "servers.dat")
	if err := nbt.WriteFile(plain, &value, false); err != nil {
		t.Fatalf("写未压缩 NBT 失败：%v", err)
	}
	if err := app.WriteNBTFile(id, "servers.dat", root); err != nil {
		t.Fatalf("写回未压缩 NBT 失败：%v", err)
	}
	raw, err = os.ReadFile(plain)
	if err != nil {
		t.Fatalf("读取文件失败：%v", err)
	}
	if nbt.IsGzip(raw) {
		t.Error("原文件未压缩，写回后不应改成 gzip")
	}

	// 文件不存在时按 gzip 新建。
	fresh := filepath.Join(workDir, "saves", "New", "level.dat")
	if err := os.MkdirAll(filepath.Dir(fresh), 0o755); err != nil {
		t.Fatalf("创建目录失败：%v", err)
	}
	if err := app.WriteNBTFile(id, "saves/New/level.dat", root); err != nil {
		t.Fatalf("新建 NBT 文件失败：%v", err)
	}
	raw, err = os.ReadFile(fresh)
	if err != nil {
		t.Fatalf("读取新建文件失败：%v", err)
	}
	if !nbt.IsGzip(raw) {
		t.Error("新建文件应当按 gzip 写")
	}
}

// TestReadNBTFileRejects 验证越界路径、非 .dat 文件与损坏文件的错误。
func TestReadNBTFileRejects(t *testing.T) {
	app, _, gameDir := newTestApp(t)
	id := makeInstance(t, gameDir, "1.20.1")

	if _, err := app.ReadNBTFile(id, "../escape.dat"); err == nil {
		t.Error("越界路径应当被拒绝")
	}
	if _, err := app.ReadNBTFile(id, "saves/nope.dat"); err == nil {
		t.Error("不存在的文件应当报错")
	}
	if _, err := app.ReadNBTFile(id, "servers.json"); err == nil {
		t.Error("非 .dat 文件应当被拒绝")
	}

	broken := filepath.Join(gameDir, "versions", id, "saves", "Broken", "level.dat")
	if err := os.MkdirAll(filepath.Dir(broken), 0o755); err != nil {
		t.Fatalf("创建目录失败：%v", err)
	}
	if err := os.WriteFile(broken, []byte("not-nbt"), 0o644); err != nil {
		t.Fatalf("写损坏文件失败：%v", err)
	}
	if _, err := app.ReadNBTFile(id, "saves/Broken/level.dat"); err == nil {
		t.Error("损坏的 NBT 文件应当报错")
	}

	// 根节点不是 compound 时拒绝写入。
	if err := app.WriteNBTFile(id, "servers.dat", NBTNode{Type: "string", Value: "x"}); err == nil {
		t.Error("根节点不是 compound 时应当报错")
	}
}

// TestListJavaRuntimesIncludesDownloaded 验证列表合并：管理目录里下载的运行时以
// downloaded 来源出现，无法运行的路径不会出现在列表里。
func TestListJavaRuntimesIncludesDownloaded(t *testing.T) {
	app, dataDir, _ := newTestApp(t)

	// 在管理目录里放一个下载好的 Java 17（用 release 文件描述版本，不执行 java）。
	root := javaManagedRoot(t, dataDir)
	installFakeRuntime(t, root, 17)

	// 再放一个无法运行的自定义路径：应当被跳过。
	bogus := filepath.Join(t.TempDir(), "bin", "java")
	if err := os.MkdirAll(filepath.Dir(bogus), 0o755); err != nil {
		t.Fatalf("创建目录失败：%v", err)
	}
	if err := os.WriteFile(bogus, []byte("not-a-real-binary"), 0o644); err != nil {
		t.Fatalf("写假文件失败：%v", err)
	}
	app.settings.JavaPath = bogus

	runtimes, err := app.ListJavaRuntimes()
	if err != nil {
		t.Fatalf("列出 Java 运行时失败：%v", err)
	}

	found := false
	for _, rt := range runtimes {
		if rt.Source == javaSourceDownloaded && rt.Major == 17 {
			found = true
			if rt.Vendor != "Temurin" || rt.Label == "" || rt.Version == "" {
				t.Errorf("下载的运行时信息不完整：%+v", rt)
			}
		}
		if strings.Contains(rt.Path, "not-a-real-binary") {
			t.Errorf("无法运行的路径不应出现在列表里：%+v", rt)
		}
	}
	if !found {
		t.Fatalf("列表里应当包含管理目录里的 Java 17：%+v", runtimes)
	}

	// 同一路径不应重复出现。
	seen := map[string]int{}
	for _, rt := range runtimes {
		key := strings.ToLower(rt.Path)
		seen[key]++
		if seen[key] > 1 {
			t.Errorf("路径重复：%s", rt.Path)
		}
	}
}

// TestResolveJavaVendorPriority 验证展示用发行商的优先级：
// 路径关键词优先，其次使用 probe 得到的元数据（release IMPLEMENTOR / java.vendor），
// 都没有时由 javaRuntimeFrom 显示“未知”。
func TestResolveJavaVendorPriority(t *testing.T) {
	cases := []struct {
		name           string
		path           string
		detectedVendor string
		want           string
	}{
		{"路径关键词优先", "/opt/eclipse-temurin-21/bin/java", "Arch Linux", "Eclipse Temurin"},
		{"路径猜不到时使用探测元数据", "/usr/sbin/java", "Arch Linux", "Arch Linux"},
		{"路径和元数据都取不到", "/usr/sbin/java", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probed := java.Java{Path: tc.path, Vendor: tc.detectedVendor}
			if got := resolveJavaVendor(probed); got != tc.want {
				t.Errorf("resolveJavaVendor = %q, 期望 %q", got, tc.want)
			}
		})
	}

	probed := java.Java{Path: "/usr/sbin/java", Version: "21.0.13.1", Major: 21}
	if got := javaRuntimeFrom(probed, javaSourceDetected, resolveJavaVendor(probed)).Vendor; got != "未知" {
		t.Errorf("发行商都取不到时应显示“未知”，得到 %q", got)
	}
}

// TestRemoveJavaRejectsUnmanaged 验证移除系统探测到的 Java 会报错。
func TestRemoveJavaRejectsUnmanaged(t *testing.T) {
	app, _, _ := newTestApp(t)
	if err := app.RemoveJava(filepath.Join(t.TempDir(), "bin", "java")); err == nil {
		t.Error("非托管路径应当报错")
	}
	if err := app.RemoveJava("  "); err == nil {
		t.Error("空路径应当报错")
	}
}

// TestRemoveJavaDeletesDownloaded 验证移除已下载的 Java 会删除管理目录。
func TestRemoveJavaDeletesDownloaded(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	root := javaManagedRoot(t, dataDir)
	javaPath := installFakeRuntime(t, root, 21)

	if err := app.RemoveJava(javaPath); err != nil {
		t.Fatalf("移除已下载的 Java 失败：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "21")); !os.IsNotExist(err) {
		t.Errorf("移除后管理目录应当不存在：%v", err)
	}
	if err := app.RemoveJava(javaPath); err == nil {
		t.Error("重复移除应当报错")
	}
}

// TestJavaInstallValidation 验证安装请求的校验与取消未知主版本。
func TestJavaInstallValidation(t *testing.T) {
	app, _, _ := newTestApp(t)
	if err := app.InstallJava(JavaInstallRequest{Major: 7}); err == nil {
		t.Error("主版本 7 应当被拒绝")
	}
	if err := app.InstallJava(JavaInstallRequest{Major: 17, ImageType: "jre-full"}); err == nil {
		t.Error("非法镜像类型应当被拒绝")
	}
	if err := app.CancelJavaInstall(17); err == nil {
		t.Error("没有进行中的安装时应当报错")
	}
}

// TestJavaInstallStateLifecycle 验证安装状态的登记、去重与取消。
func TestJavaInstallStateLifecycle(t *testing.T) {
	state := &javaInstallState{running: map[int]*javaInstallRun{}}

	canceled := false
	cancel := func() { canceled = true }
	run, err := state.begin(17, cancel)
	if err != nil {
		t.Fatalf("登记安装失败：%v", err)
	}
	if _, err := state.begin(17, cancel); err == nil {
		t.Fatal("同一主版本重复登记应当报错")
	}

	got, ok := state.cancel(17)
	if !ok || got != run {
		t.Fatalf("取消应当返回登记的那一次运行：%+v (ok=%v)", got, ok)
	}
	if !canceled {
		t.Error("取消应当调用取消函数")
	}
	if _, ok := state.cancel(17); !ok {
		t.Error("重复取消仍应返回运行凭据（取消函数可重复调用）")
	}

	state.finish(17, run)
	if _, ok := state.cancel(17); ok {
		t.Error("收尾之后不应再能取消")
	}
	// 收尾之后可以重新登记。
	if _, err := state.begin(17, cancel); err != nil {
		t.Errorf("收尾后应能重新登记：%v", err)
	}
}

// TestInitDownloadCacheWiresDefault 验证下载缓存接到数据目录并被设为缺省仓库。
func TestInitDownloadCacheWiresDefault(t *testing.T) {
	app, dataDir, _ := newTestApp(t)
	app.initDownloadCache()

	if got := app.downloadCacheDir(); got != filepath.Join(dataDir, "cache") {
		t.Errorf("缓存目录 = %q", got)
	}
	repo := download.DefaultCache()
	if repo == nil {
		t.Fatal("initDownloadCache 应当设置缺省缓存仓库")
	}
	if filepath.Clean(repo.Dir()) != filepath.Clean(filepath.Join(dataDir, "cache")) {
		t.Errorf("缺省缓存的目录 = %q", repo.Dir())
	}
}

// javaManagedRoot 返回测试用 App 的 Java 管理目录。
func javaManagedRoot(t *testing.T, dataDir string) string {
	t.Helper()
	root := filepath.Join(dataDir, "java")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("创建 Java 管理目录失败：%v", err)
	}
	return root
}

// installFakeRuntime 在管理目录里放一个假的运行时（release 文件描述版本，不执行 java）。
func installFakeRuntime(t *testing.T, root string, major int) string {
	t.Helper()
	exe := "java"
	if runtime.GOOS == "windows" {
		exe = "java.exe"
	}
	home := filepath.Join(root, strconv.Itoa(major), "jdk-"+strconv.Itoa(major))
	if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatalf("创建运行时目录失败：%v", err)
	}
	javaPath := filepath.Join(home, "bin", exe)
	if err := os.WriteFile(javaPath, []byte("fake"), 0o644); err != nil {
		t.Fatalf("写假 java 失败：%v", err)
	}
	release := "JAVA_VERSION=\"" + strconv.Itoa(major) + ".0.11\"\nOS_ARCH=\"x86_64\"\n"
	if err := os.WriteFile(filepath.Join(home, "release"), []byte(release), 0o644); err != nil {
		t.Fatalf("写 release 文件失败：%v", err)
	}
	return javaPath
}
