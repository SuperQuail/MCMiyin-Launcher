package install

import (
	"context"
	"os"
	"strings"
	"testing"
)

// 日志配置的测试常量：官方 1.12 的日志配置叫 client-1.12.xml。
const (
	testLogConfigID   = "client-1.12.xml"
	testLogConfigURL  = "https://launcher.mojang.com/v1/objects/ddd/client-1.12.xml"
	testLogConfigPath = "assets/log_configs/" + testLogConfigID
)

// logConfigBody 是测试用的日志配置内容。
var logConfigBody = []byte("<Configuration status=\"WARN\"></Configuration>\n")

// addLogConfig 把日志配置登记到假下载器，并写进版本描述文件的 logging.client 段。
func addLogConfig(t *testing.T, f *fixture) {
	t.Helper()
	f.fetcher.set(testLogConfigURL, logConfigBody)
	f.setLogging(t, loggingInfo{
		Argument: "-Dlog4j.configurationFile=${path}",
		Type:     "log4j2-xml",
		File: logConfigFile{
			ID:   testLogConfigID,
			URL:  testLogConfigURL,
			SHA1: sha1HexOf(logConfigBody),
			Size: int64(len(logConfigBody)),
		},
	})
}

// TestInstallVersionDownloadsLogConfig 检查安装时把日志配置下载到 assets/log_configs/<id>。
func TestInstallVersionDownloadsLogConfig(t *testing.T) {
	f := newFixture(t)
	addLogConfig(t, f)
	inst := f.newInstaller(Options{})
	rec := &progressRecorder{}

	if err := inst.InstallVersion(context.Background(), testVersionID, rec.add); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	assertFile(t, f.path(testLogConfigPath), logConfigBody)

	calls := f.fetcher.callsFor(testLogConfigURL)
	if len(calls) != 1 {
		t.Fatalf("日志配置应当只下载 1 次，实际 %d 次", len(calls))
	}
	if calls[0].SHA1 != sha1HexOf(logConfigBody) {
		t.Fatalf("日志配置的 sha1 传错了: %s", calls[0].SHA1)
	}
	if calls[0].Dest != f.path(testLogConfigPath) {
		t.Fatalf("日志配置的目标路径不对: %s", calls[0].Dest)
	}

	// 进度归入 assets 阶段。
	found := false
	for _, p := range rec.all() {
		if p.Stage == StageAssets && strings.Contains(p.Message, "日志配置") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("assets 阶段应当上报日志配置进度，实际事件: %+v", rec.all())
	}

	// 日志配置的 size 已计入 BytesTotal，下载字节也必须计入 BytesDone：
	// 否则首次安装收尾时两者对不上。
	last := rec.last(t)
	if last.BytesDone != last.BytesTotal {
		t.Fatalf("安装完成时 BytesDone 应等于 BytesTotal：%d != %d", last.BytesDone, last.BytesTotal)
	}
}

// TestInstallVersionWithoutLogConfig 检查没有 logging 段的版本（1.6 及更早）不创建日志配置目录。
func TestInstallVersionWithoutLogConfig(t *testing.T) {
	f := newFixture(t)
	inst := f.newInstaller(Options{})

	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	assertNoFile(t, f.path("assets/log_configs"))
}

// TestInstallVersionRejectsBadLogConfigID 检查日志配置文件名里的路径穿越会被拒绝。
func TestInstallVersionRejectsBadLogConfigID(t *testing.T) {
	f := newFixture(t)
	f.fetcher.set(testLogConfigURL, logConfigBody)
	f.setLogging(t, loggingInfo{
		Argument: "-Dlog4j.configurationFile=${path}",
		Type:     "log4j2-xml",
		File: logConfigFile{
			ID:   "../evil.xml",
			URL:  testLogConfigURL,
			SHA1: sha1HexOf(logConfigBody),
			Size: int64(len(logConfigBody)),
		},
	})
	inst := f.newInstaller(Options{})

	err := inst.InstallVersion(context.Background(), testVersionID, nil)
	if err == nil {
		t.Fatal("日志配置文件名含 .. 时应当报错")
	}
	if !strings.Contains(err.Error(), "路径非法") {
		t.Fatalf("错误文案应说明路径非法，实际: %v", err)
	}
	assertNoFile(t, f.path("assets/evil.xml"))
}

// TestRepairVersionToleratesLogConfigFailure 检查日志配置下载失败不阻断补全：
// 日志配置缺失不影响游戏启动，离线时照常启动，其它文件仍会补全。
func TestRepairVersionToleratesLogConfigFailure(t *testing.T) {
	f := newFixture(t)
	addLogConfig(t, f)
	inst := f.newInstaller(Options{})
	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("准备完整安装失败: %v", err)
	}

	// 删掉日志配置与一个资源对象，并让日志配置的地址下载失败。
	removeFile(t, f.path(testLogConfigPath))
	assetPath := f.path("assets/objects/" + f.assetHashes[0][:2] + "/" + f.assetHashes[0])
	removeFile(t, assetPath)
	f.fetcher.failPrefix(testLogConfigURL)

	if err := inst.RepairVersion(context.Background(), testVersionID, false, nil); err != nil {
		t.Fatalf("日志配置下载失败不该让补全失败: %v", err)
	}
	// 日志配置尝试过补全（失败），资源对象照常补回。
	failed := false
	for _, call := range f.fetcher.callsFor(testLogConfigURL) {
		if call.Failed {
			failed = true
			break
		}
	}
	if !failed {
		t.Errorf("日志配置应当尝试补全一次（失败），实际调用: %+v", f.fetcher.callsFor(testLogConfigURL))
	}
	assertFile(t, assetPath, f.assetContents[f.assetHashes[0]])
}

// TestRepairVersionRestoresLogConfig 检查补全时补回缺失的日志配置。
func TestRepairVersionRestoresLogConfig(t *testing.T) {
	f := newFixture(t)
	addLogConfig(t, f)
	inst := f.newInstaller(Options{})
	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("准备完整安装失败: %v", err)
	}

	removeFile(t, f.path(testLogConfigPath))
	before := f.fetcher.startedCount()

	if err := inst.RepairVersion(context.Background(), testVersionID, false, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	assertFile(t, f.path(testLogConfigPath), logConfigBody)
	if got := f.fetcher.startedCount(); got != before+1 {
		t.Fatalf("应当只补下日志配置这 1 个文件，实际新增 %d 次请求", got-before)
	}
}

// TestRepairVersionLogConfigIntegrityCheck 检查 integrityCheck 打开时，内容被改坏
// （大小不变、sha1 不符）的日志配置会被重新下载。
func TestRepairVersionLogConfigIntegrityCheck(t *testing.T) {
	f := newFixture(t)
	addLogConfig(t, f)
	inst := f.newInstaller(Options{})
	if err := inst.InstallVersion(context.Background(), testVersionID, nil); err != nil {
		t.Fatalf("准备完整安装失败: %v", err)
	}

	corrupted := []byte(strings.Repeat("x", len(logConfigBody)))
	if err := os.WriteFile(f.path(testLogConfigPath), corrupted, 0o644); err != nil {
		t.Fatalf("改坏日志配置失败: %v", err)
	}

	// 不做 sha1 校验时，大小一致即视为就位，不重新下载。
	if err := inst.RepairVersion(context.Background(), testVersionID, false, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	assertFile(t, f.path(testLogConfigPath), corrupted)

	if err := inst.RepairVersion(context.Background(), testVersionID, true, nil); err != nil {
		t.Fatalf("补全失败: %v", err)
	}
	assertFile(t, f.path(testLogConfigPath), logConfigBody)
}
