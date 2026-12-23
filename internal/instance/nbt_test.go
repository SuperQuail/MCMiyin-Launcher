package instance

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"testing"
)

// nbtString 把字符串编码成 NBT 的带长度前缀写法。
func nbtString(s string) []byte {
	buf := new(bytes.Buffer)
	_ = binary.Write(buf, binary.BigEndian, uint16(len(s)))
	buf.WriteString(s)
	return buf.Bytes()
}

// nbtEntry 是 Compound 里的一项。
type nbtEntry struct {
	tag     byte
	name    string
	payload []byte
}

// nbtCompound 把若干项编码成 Compound 的载荷（不含结尾的 TAG_End）。
func nbtCompound(entries ...nbtEntry) []byte {
	buf := new(bytes.Buffer)
	for _, e := range entries {
		buf.WriteByte(e.tag)
		buf.Write(nbtString(e.name))
		buf.Write(e.payload)
	}
	return buf.Bytes()
}

// nbtRootCompound 把载荷包成根 Compound（无名）并 gzip 压缩。
func nbtRootCompound(payload []byte) []byte {
	buf := new(bytes.Buffer)
	buf.WriteByte(tagCompound)
	buf.Write(nbtString(""))
	buf.Write(payload)
	buf.WriteByte(tagEnd)

	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := zw.Write(buf.Bytes()); err != nil {
		panic(err)
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return out.Bytes()
}

// buildServersDat 构造 servers.dat：根 Compound → List<Compound> servers。
func buildServersDat(servers [][2]string) []byte {
	list := new(bytes.Buffer)
	list.WriteByte(tagCompound)
	_ = binary.Write(list, binary.BigEndian, int32(len(servers)))
	for _, s := range servers {
		list.Write(nbtCompound(
			nbtEntry{tag: tagString, name: "name", payload: nbtString(s[0])},
			nbtEntry{tag: tagString, name: "ip", payload: nbtString(s[1])},
		))
		list.WriteByte(tagEnd)
	}
	return nbtRootCompound(nbtCompound(
		nbtEntry{tag: tagList, name: "servers", payload: list.Bytes()},
	))
}

// buildLevelDat 构造 level.dat：根 Compound → Data Compound → LevelName。
func buildLevelDat(levelName string) []byte {
	data := append(nbtCompound(
		nbtEntry{tag: tagString, name: "LevelName", payload: nbtString(levelName)},
	), tagEnd)
	return nbtRootCompound(nbtCompound(
		nbtEntry{tag: tagCompound, name: "Data", payload: data},
	))
}

func TestParseServersDat(t *testing.T) {
	data := buildServersDat([][2]string{
		{"我的服务器", "mc.example.com"},
		{"另一个", "1.2.3.4:25565"},
	})
	servers, err := parseServersDat(data)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(servers) != 2 {
		t.Fatalf("服务器数量 = %d，期望 2", len(servers))
	}
	if servers[0].Name != "我的服务器" || servers[0].IP != "mc.example.com" {
		t.Errorf("第一条 = %+v", servers[0])
	}
	if servers[1].IP != "1.2.3.4:25565" {
		t.Errorf("第二条 = %+v", servers[1])
	}
}

func TestParseServersDatEmptyAndBroken(t *testing.T) {
	// 没有 servers 列表：返回空列表而不是错误。
	empty := nbtRootCompound(nbtCompound())
	servers, err := parseServersDat(empty)
	if err != nil || len(servers) != 0 {
		t.Errorf("空数据应返回空列表: %v %v", servers, err)
	}

	// 损坏的数据：返回错误（调用方降级成空列表）。
	if _, err := parseServersDat([]byte("not nbt at all")); err == nil {
		t.Errorf("损坏的数据应返回错误")
	}
	// 截断的 gzip：返回错误。
	full := buildServersDat([][2]string{{"a", "b"}})
	if _, err := parseServersDat(full[:len(full)-4]); err == nil {
		t.Errorf("截断的数据应返回错误")
	}
}

func TestWorldLevelName(t *testing.T) {
	name, ok := worldLevelName(buildLevelDat("新的世界"))
	if !ok || name != "新的世界" {
		t.Errorf("levelName = %q, ok = %v", name, ok)
	}
	if _, ok := worldLevelName([]byte("garbage")); ok {
		t.Errorf("损坏的 level.dat 应返回 false")
	}
	// 没有 Data 段。
	if _, ok := worldLevelName(nbtRootCompound(nbtCompound())); ok {
		t.Errorf("没有 Data 段时应返回 false")
	}
}

func TestReadNBTUncompressedAndTypes(t *testing.T) {
	// 未压缩的 NBT 也要能读。
	payload := nbtCompound(
		nbtEntry{tag: tagByte, name: "b", payload: []byte{0xff}},
		nbtEntry{tag: tagShort, name: "s", payload: []byte{0x00, 0x2a}},
		nbtEntry{tag: tagInt, name: "i", payload: []byte{0x00, 0x00, 0x00, 0x07}},
		nbtEntry{tag: tagLong, name: "l", payload: []byte{0, 0, 0, 0, 0, 0, 0, 9}},
		nbtEntry{tag: tagFloat, name: "f", payload: []byte{0x3f, 0x80, 0x00, 0x00}},
		nbtEntry{tag: tagDouble, name: "d", payload: []byte{0x3f, 0xf0, 0, 0, 0, 0, 0, 0}},
		nbtEntry{tag: tagString, name: "str", payload: nbtString("hello")},
	)
	buf := new(bytes.Buffer)
	buf.WriteByte(tagCompound)
	buf.Write(nbtString(""))
	buf.Write(payload)
	buf.WriteByte(tagEnd)

	root, err := readNBT(buf.Bytes())
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if root["b"].(int64) != -1 {
		t.Errorf("TAG_Byte = %v", root["b"])
	}
	if root["s"].(int64) != 42 {
		t.Errorf("TAG_Short = %v", root["s"])
	}
	if root["i"].(int64) != 7 {
		t.Errorf("TAG_Int = %v", root["i"])
	}
	if root["l"].(int64) != 9 {
		t.Errorf("TAG_Long = %v", root["l"])
	}
	if root["f"].(float64) != 1 {
		t.Errorf("TAG_Float = %v", root["f"])
	}
	if root["d"].(float64) != 1 {
		t.Errorf("TAG_Double = %v", root["d"])
	}
	if root["str"].(string) != "hello" {
		t.Errorf("TAG_String = %v", root["str"])
	}
}
