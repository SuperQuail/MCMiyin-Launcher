package instance

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/nbt"
)

// serversDatPath 返回实例目录下的 servers.dat 路径（版本隔离开启时）。
func serversTestPath(e *testEnv, id string) string {
	return filepath.Join(e.gameDir, "versions", id, datFileName)
}

// serverInstance 建一个版本隔离开启的实例，返回测试环境。
func serverInstance(t *testing.T) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	e.writeVersion("1.20.1", vanillaVersion("1.20.1"))
	return e
}

// serversDatBytes 手工拼一份 servers.dat（用最原始的字节写法，模拟 MC 的文件），
// 条目按 name / ip 顺序写 byte 形式的 acceptTextures 与可选 icon。
func serversDatBytes(t *testing.T, compress bool, entries []map[string]string) []byte {
	t.Helper()
	item := new(bytes.Buffer)
	// List<Compound> 的载荷：每项先写 compound 的字段。
	var list bytes.Buffer
	for _, entry := range entries {
		// 每项是 Compound 的载荷（不含类型字节与名字，也不含结尾 TAG_End）。
		item.Reset()
		writeStr := func(name, value string) {
			item.WriteByte(tagString)
			item.Write(nbtString(name))
			item.Write(nbtString(value))
		}
		writeStr("name", entry["name"])
		writeStr("ip", entry["ip"])
		if icon, ok := entry["icon"]; ok {
			writeStr("icon", icon)
		}
		item.WriteByte(tagByte)
		item.Write(nbtString("acceptTextures"))
		item.WriteByte(1)
		item.WriteByte(tagEnd)
		list.Write(item.Bytes())
	}

	payload := new(bytes.Buffer)
	payload.WriteByte(tagList)
	payload.Write(nbtString(serversListName))
	payload.WriteByte(tagCompound)
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(entries)))
	payload.Write(length[:])
	payload.Write(list.Bytes())

	raw := nbtRootCompoundRaw(payload.Bytes())
	if !compress {
		return raw
	}
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := zw.Write(raw); err != nil {
		t.Fatalf("压缩 NBT 失败: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 gzip 失败: %v", err)
	}
	return out.Bytes()
}

// nbtRootCompoundRaw 把载荷包成无名根 Compound（不压缩）。
func nbtRootCompoundRaw(payload []byte) []byte {
	buf := new(bytes.Buffer)
	buf.WriteByte(tagCompound)
	buf.Write(nbtString(""))
	buf.Write(payload)
	buf.WriteByte(tagEnd)
	return buf.Bytes()
}

// TestServersMissingReturnsEmpty 断言没有 servers.dat 时返回空列表而不是错误。
func TestServersMissingReturnsEmpty(t *testing.T) {
	e := serverInstance(t)
	servers, err := e.m.Servers("1.20.1")
	if err != nil {
		t.Fatalf("Servers 失败: %v", err)
	}
	if len(servers) != 0 {
		t.Fatalf("应是空列表，实际 %v", servers)
	}
	if servers == nil {
		t.Fatalf("应返回非 nil 的空切片")
	}
}

// TestServersReadsExistingFile 断言能读出手工拼的 servers.dat（含 icon 与 boolean）。
func TestServersReadsExistingFile(t *testing.T) {
	e := serverInstance(t)
	data := serversDatBytes(t, true, []map[string]string{
		{"name": "主服务器", "ip": "mc.example.com:25565", "icon": "abc="},
		{"name": "", "ip": "127.0.0.1"},
	})
	e.writeFile(serversTestPath(e, "1.20.1"), data)

	servers, err := e.m.Servers("1.20.1")
	if err != nil {
		t.Fatalf("Servers 失败: %v", err)
	}
	if len(servers) != 2 {
		t.Fatalf("服务器数量 = %d，期望 2", len(servers))
	}
	if servers[0].Name != "主服务器" || servers[0].Address != "mc.example.com:25565" || servers[0].Icon != "abc=" || !servers[0].AcceptTextures {
		t.Errorf("第一条解析错误: %+v", servers[0])
	}
	if servers[1].Name != "" || servers[1].Address != "127.0.0.1" || servers[1].Icon != "" || !servers[1].AcceptTextures {
		t.Errorf("第二条解析错误: %+v", servers[1])
	}
}

// TestServersReadsUncompressedFile 断言未压缩（无 gzip 头）的 servers.dat 也能读。
func TestServersReadsUncompressedFile(t *testing.T) {
	e := serverInstance(t)
	e.writeFile(serversTestPath(e, "1.20.1"), serversDatBytes(t, false, []map[string]string{
		{"name": "内网", "ip": "192.168.1.10:25565"},
	}))
	servers, err := e.m.Servers("1.20.1")
	if err != nil {
		t.Fatalf("Servers 失败: %v", err)
	}
	if len(servers) != 1 || servers[0].Address != "192.168.1.10:25565" {
		t.Fatalf("解析结果错误: %+v", servers)
	}
}

// TestServersSaveRoundTrip 断言保存后能原样回读，顺序与字段都保留。
func TestServersSaveRoundTrip(t *testing.T) {
	e := serverInstance(t)
	want := []InstanceServer{
		{Name: "主服务器", Address: "mc.example.com:25565", Icon: "abc=", AcceptTextures: true},
		{Name: "副服务器", Address: "play.example.com", AcceptTextures: false},
		{Name: "本地", Address: "127.0.0.1:25565", AcceptTextures: true},
	}
	if err := e.m.SaveServers("1.20.1", want); err != nil {
		t.Fatalf("SaveServers 失败: %v", err)
	}

	// 文件应是 gzip 压缩的 NBT。
	data, err := os.ReadFile(serversTestPath(e, "1.20.1"))
	if err != nil {
		t.Fatalf("读 servers.dat 失败: %v", err)
	}
	if !nbt.IsGzip(data) {
		t.Errorf("servers.dat 应是 gzip 压缩的 NBT")
	}

	got, err := e.m.Servers("1.20.1")
	if err != nil {
		t.Fatalf("Servers 失败: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("服务器数量 = %d，期望 %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条 = %+v，期望 %+v", i, got[i], want[i])
		}
	}
}

// TestServersSaveEmptyList 断言空列表写成空的 servers 列表，读回也是空列表。
func TestServersSaveEmptyList(t *testing.T) {
	e := serverInstance(t)
	if err := e.m.SaveServers("1.20.1", []InstanceServer{}); err != nil {
		t.Fatalf("SaveServers 失败: %v", err)
	}
	// 用 nbt 解一遍确认结构是 servers: List<Compound> 且长度为 0。
	root, _, err := nbt.ReadFile(serversTestPath(e, "1.20.1"))
	if err != nil {
		t.Fatalf("读取 NBT 失败: %v", err)
	}
	list := root.Find(serversListName)
	if list == nil || list.Type != nbt.TagList {
		t.Fatalf("根下应有 servers 列表: %+v", root.Compound)
	}
	if len(list.List) != 0 {
		t.Errorf("列表长度 = %d，期望 0", len(list.List))
	}

	got, err := e.m.Servers("1.20.1")
	if err != nil {
		t.Fatalf("Servers 失败: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("读回的列表应空: %+v", got)
	}
}

// TestServersSaveNormalizesName 断言名称为空时用地址兜底，两侧空白被去掉。
func TestServersSaveNormalizesName(t *testing.T) {
	e := serverInstance(t)
	if err := e.m.SaveServers("1.20.1", []InstanceServer{
		{Name: "   ", Address: "  mc.example.com  ", AcceptTextures: true},
	}); err != nil {
		t.Fatalf("SaveServers 失败: %v", err)
	}
	got, err := e.m.Servers("1.20.1")
	if err != nil {
		t.Fatalf("Servers 失败: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("服务器数量 = %d", len(got))
	}
	if got[0].Name != "mc.example.com" || got[0].Address != "mc.example.com" {
		t.Errorf("规范化结果错误: %+v", got[0])
	}
	if got[0].Icon != "" {
		t.Errorf("空 icon 应省略: %+v", got[0])
	}
}

// TestServersSaveRejectsBadInput 断言非法地址与名称被拒绝，原文件不受影响。
func TestServersSaveRejectsBadInput(t *testing.T) {
	e := serverInstance(t)
	// 先写一份合法列表作为基线。
	if err := e.m.SaveServers("1.20.1", []InstanceServer{{Name: "基线", Address: "mc.example.com"}}); err != nil {
		t.Fatalf("SaveServers 失败: %v", err)
	}

	cases := []struct {
		name   string
		server InstanceServer
	}{
		{"地址为空", InstanceServer{Name: "a", Address: "  "}},
		{"地址含空格", InstanceServer{Name: "a", Address: "mc example.com"}},
		{"地址含控制字符", InstanceServer{Name: "a", Address: "mc.example.com\x00"}},
		{"地址端口非法", InstanceServer{Name: "a", Address: "mc.example.com:99999"}},
		{"地址过长", InstanceServer{Name: "a", Address: strings.Repeat("a", maxServerAddressLen+1)}},
		{"名称含控制字符", InstanceServer{Name: "a\x01b", Address: "mc.example.com"}},
		{"名称过长", InstanceServer{Name: strings.Repeat("n", maxServerNameLen+1), Address: "mc.example.com"}},
		{"图标含控制字符", InstanceServer{Name: "a", Address: "mc.example.com", Icon: "x\x00y"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := e.m.SaveServers("1.20.1", []InstanceServer{tc.server}); err == nil {
				t.Fatalf("SaveServers(%+v) 应该报错", tc.server)
			}
		})
	}

	got, err := e.m.Servers("1.20.1")
	if err != nil {
		t.Fatalf("Servers 失败: %v", err)
	}
	if len(got) != 1 || got[0].Name != "基线" {
		t.Errorf("失败时不该改写原文件: %+v", got)
	}
}

// TestServersCorruptFile 断言损坏的 servers.dat 返回明确错误。
func TestServersCorruptFile(t *testing.T) {
	e := serverInstance(t)
	e.writeFile(serversTestPath(e, "1.20.1"), []byte("not nbt at all"))

	if _, err := e.m.Servers("1.20.1"); err == nil {
		t.Fatalf("损坏文件应报错")
	} else if !strings.Contains(err.Error(), "servers.dat") {
		t.Errorf("错误信息应提到 servers.dat: %v", err)
	}

	// 根不是 compound 的 NBT（只有 gzip 头与一个 TAG_End）。
	bad := new(bytes.Buffer)
	zw := gzip.NewWriter(bad)
	_, _ = zw.Write([]byte{tagString, 0, 0})
	_ = zw.Close()
	e.writeFile(serversTestPath(e, "1.20.1"), bad.Bytes())
	if _, err := e.m.Servers("1.20.1"); err == nil {
		t.Fatalf("根不是 compound 应报错")
	}
}

// TestServersRespectsVersionIsolation 断言关闭版本隔离时读写游戏根目录的 servers.dat。
func TestServersRespectsVersionIsolation(t *testing.T) {
	e := serverInstance(t)
	settings := DefaultSettings()
	settings.VersionIsolation = false
	if err := e.m.SaveSettings("1.20.1", settings); err != nil {
		t.Fatalf("保存实例设置失败: %v", err)
	}
	if err := e.m.SaveServers("1.20.1", []InstanceServer{{Name: "共享", Address: "shared.example.com"}}); err != nil {
		t.Fatalf("SaveServers 失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.gameDir, datFileName)); err != nil {
		t.Errorf("关闭版本隔离时应写到游戏根目录: %v", err)
	}
	if _, err := os.Stat(serversTestPath(e, "1.20.1")); !os.IsNotExist(err) {
		t.Errorf("关闭版本隔离时不该写到实例目录: %v", err)
	}
	got, err := e.m.Servers("1.20.1")
	if err != nil {
		t.Fatalf("Servers 失败: %v", err)
	}
	if len(got) != 1 || got[0].Name != "共享" {
		t.Errorf("读回结果错误: %+v", got)
	}
}

// TestServersRejectMissingInstance 断言实例不存在时报错。
func TestServersRejectMissingInstance(t *testing.T) {
	e := serverInstance(t)
	if _, err := e.m.Servers("不存在"); err == nil {
		t.Fatalf("实例不存在应报错")
	}
	if err := e.m.SaveServers("不存在", nil); err == nil {
		t.Fatalf("实例不存在应报错")
	}
}

// TestServersDatMatchesContentScan 断言保存后 Content 扫描也能看到这些服务器。
func TestServersDatMatchesContentScan(t *testing.T) {
	e := serverInstance(t)
	if err := e.m.SaveServers("1.20.1", []InstanceServer{
		{Name: "A", Address: "a.example.com"},
		{Name: "", Address: "b.example.com"},
	}); err != nil {
		t.Fatalf("SaveServers 失败: %v", err)
	}
	content, err := e.m.Content("1.20.1")
	if err != nil {
		t.Fatalf("Content 失败: %v", err)
	}
	if len(content.Servers) != 2 {
		t.Fatalf("Content.Servers 数量 = %d，期望 2", len(content.Servers))
	}
	// 名字为空的那条在内容列表里用地址兜底。
	names := map[string]bool{}
	for _, item := range content.Servers {
		names[item.Name] = true
	}
	if !names["A"] || !names["b.example.com"] {
		t.Errorf("内容列表里的服务器名 = %v", names)
	}
}
