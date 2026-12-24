package nbt

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fullTree 构造一棵覆盖全部标签类型的 NBT 树，用于往返测试。
func fullTree() *Value {
	return &Value{
		Type: TagCompound,
		Name: "",
		Compound: []Value{
			{Type: TagByte, Name: "byte", Int: -128},
			{Type: TagShort, Name: "short", Int: -32768},
			{Type: TagInt, Name: "int", Int: -2147483648},
			{Type: TagLong, Name: "long", Int: -9223372036854775808},
			{Type: TagFloat, Name: "float", Float: 1.5},
			{Type: TagDouble, Name: "double", Float: -2.25},
			{Type: TagByteArray, Name: "bytes", Bytes: []byte{0, 1, 2, 255}},
			{Type: TagString, Name: "string", Str: "中文与 ASCII"},
			{Type: TagIntArray, Name: "ints", Ints: []int32{-1, 0, 2147483647}},
			{Type: TagLongArray, Name: "longs", Longs: []int64{-1, 0, 9223372036854775807}},
			{
				Type: TagList, Name: "list", ElemType: TagCompound,
				List: []Value{
					{Type: TagCompound, Compound: []Value{
						{Type: TagString, Name: "name", Str: "第一个"},
						{Type: TagByte, Name: "on", Int: 1},
					}},
					{Type: TagCompound, Compound: []Value{
						{Type: TagString, Name: "name", Str: "第二个"},
						{Type: TagByte, Name: "on", Int: 0},
					}},
				},
			},
			{
				Type: TagList, Name: "strings", ElemType: TagString,
				List: []Value{
					{Type: TagString, Str: "a"},
					{Type: TagString, Str: "b"},
				},
			},
			{
				// 空列表：元素类型必须原样保留。
				Type: TagList, Name: "empty_ints", ElemType: TagInt, List: []Value{},
			},
		},
	}
}

// TestRoundTripAllTypes 验证全部标签类型的 gzip 与未压缩往返都无损。
func TestRoundTripAllTypes(t *testing.T) {
	tree := fullTree()
	for _, compress := range []bool{true, false} {
		data, err := Encode(tree, compress)
		if err != nil {
			t.Fatalf("compress=%v 编码失败：%v", compress, err)
		}
		if IsGzip(data) != compress {
			t.Fatalf("compress=%v 时 gzip 头判定不符", compress)
		}
		got, err := Decode(data)
		if err != nil {
			t.Fatalf("compress=%v 解码失败：%v", compress, err)
		}
		if !reflect.DeepEqual(got, tree) {
			t.Fatalf("compress=%v 往返结果不一致：\n got=%+v\nwant=%+v", compress, got, tree)
		}
	}
}

// TestRoundTripPreservesRootName 验证根标签名与 Compound 子项顺序都被保留。
func TestRoundTripPreservesRootName(t *testing.T) {
	tree := &Value{
		Type: TagCompound,
		Name: "根名字",
		Compound: []Value{
			{Type: TagString, Name: "z", Str: "1"},
			{Type: TagString, Name: "a", Str: "2"},
			{Type: TagInt, Name: "m", Int: 3},
		},
	}
	data, err := Encode(tree, true)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	got, err := Decode(data)
	if err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	if got.Name != "根名字" {
		t.Errorf("根标签名被改写：%q", got.Name)
	}
	order := make([]string, 0, len(got.Compound))
	for _, child := range got.Compound {
		order = append(order, child.Name)
	}
	if strings.Join(order, ",") != "z,a,m" {
		t.Errorf("Compound 子项顺序被改写：%v", order)
	}
	if found := got.Find("a"); found == nil || found.Str != "2" {
		t.Errorf("Find 查找失败：%+v", found)
	}
	if got.Find("nope") != nil {
		t.Error("Find 找不到时应当返回 nil")
	}
}

// TestEmptyListKeepsElementType 验证空列表的元素类型在往返后保持不变。
func TestEmptyListKeepsElementType(t *testing.T) {
	for _, elem := range []byte{TagInt, TagCompound, TagString, TagEnd} {
		tree := &Value{
			Type: TagCompound,
			Compound: []Value{
				{Type: TagList, Name: "empty", ElemType: elem, List: []Value{}},
			},
		}
		data, err := Encode(tree, false)
		if err != nil {
			t.Fatalf("元素类型 %s 编码失败：%v", TypeName(elem), err)
		}
		got, err := Decode(data)
		if err != nil {
			t.Fatalf("元素类型 %s 解码失败：%v", TypeName(elem), err)
		}
		list := got.Find("empty")
		if list == nil {
			t.Fatal("解码后找不到 empty 列表")
		}
		if list.ElemType != elem {
			t.Errorf("空列表的元素类型被改写：期望 %s，实际 %s", TypeName(elem), TypeName(list.ElemType))
		}
		if len(list.List) != 0 {
			t.Errorf("空列表解出了 %d 个元素", len(list.List))
		}
	}
}

// TestWriteReadFile 验证文件读写与压缩方式保持。
func TestWriteReadFile(t *testing.T) {
	dir := t.TempDir()
	tree := fullTree()
	for _, compress := range []bool{true, false} {
		path := filepath.Join(dir, "level.dat")
		if err := WriteFile(path, tree, compress); err != nil {
			t.Fatalf("compress=%v 写文件失败：%v", compress, err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读取文件失败：%v", err)
		}
		if IsGzip(raw) != compress {
			t.Errorf("compress=%v 时文件头判定不符", compress)
		}
		got, wasCompressed, err := ReadFile(path)
		if err != nil {
			t.Fatalf("读文件失败：%v", err)
		}
		if wasCompressed != compress {
			t.Errorf("ReadFile 返回的压缩标记不符：%v", wasCompressed)
		}
		if !reflect.DeepEqual(got, tree) {
			t.Error("文件往返内容不一致")
		}
	}
	// 写文件不留下临时文件。
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取目录失败：%v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("不应留下临时文件：%s", entry.Name())
		}
	}
}

// TestDecodeRejectsBrokenData 验证损坏数据只返回错误。
func TestDecodeRejectsBrokenData(t *testing.T) {
	data, err := Encode(fullTree(), false)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	cases := []struct {
		name string
		data []byte
	}{
		{"空数据", []byte{}},
		{"只有类型", []byte{TagCompound}},
		{"被截断", data[:len(data)/2]},
		{"根标签是 TAG_End", []byte{TagEnd, 0, 0}},
		{"根标签类型非法", []byte{99, 0, 0}},
		{"gzip 头损坏", append([]byte{0x1f, 0x8b}, 1, 2, 3, 4)},
	}
	for _, c := range cases {
		if _, derr := Decode(c.data); derr == nil {
			t.Errorf("%s：应当返回错误", c.name)
		}
	}
}

// TestDecodeRejectsDeepNesting 验证嵌套深度超过上限时报错而不是递归到栈溢出。
func TestDecodeRejectsDeepNesting(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteByte(TagCompound)
	buf.Write([]byte{0x00, 0x00})
	levels := MaxDepth + 10
	for i := 0; i < levels; i++ {
		buf.WriteByte(TagCompound)
		buf.Write([]byte{0x00, 0x01, 'a'})
	}
	for i := 0; i < levels+1; i++ {
		buf.WriteByte(TagEnd)
	}
	if _, err := Decode(buf.Bytes()); err == nil {
		t.Fatal("超过嵌套深度上限的数据应当报错")
	}
}

// TestDecodeRejectsHugeCollections 验证巨大的集合声明被拒绝，不会预先分配内存。
func TestDecodeRejectsHugeCollections(t *testing.T) {
	// 根 Compound 里放一个声明了 1<<30 个元素的 int 列表，但文件里没有内容。
	build := func(elemType byte, length uint32) []byte {
		var buf bytes.Buffer
		buf.WriteByte(TagCompound)
		buf.Write([]byte{0x00, 0x00})
		buf.WriteByte(TagList)
		buf.Write([]byte{0x00, 0x01, 'a'})
		buf.WriteByte(elemType)
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], length)
		buf.Write(lenBuf[:])
		buf.WriteByte(TagEnd)
		return buf.Bytes()
	}

	if _, err := Decode(build(TagInt, 1<<30)); err == nil {
		t.Error("超过长度上限的列表应当报错")
	}
	if _, err := Decode(build(TagInt, 1000)); err == nil {
		t.Error("剩余字节不足的列表应当报错")
	}

	// 字节数组同理。
	var buf bytes.Buffer
	buf.WriteByte(TagCompound)
	buf.Write([]byte{0x00, 0x00})
	buf.WriteByte(TagByteArray)
	buf.Write([]byte{0x00, 0x01, 'b'})
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], 1<<20)
	buf.Write(lenBuf[:])
	buf.WriteByte(TagEnd)
	if _, err := Decode(buf.Bytes()); err == nil {
		t.Error("剩余字节不足的字节数组应当报错")
	}
}

// TestEncodeValidatesRanges 验证写回时的取值校验：类型与取值范围不符要报错。
func TestEncodeValidatesRanges(t *testing.T) {
	cases := []struct {
		name string
		tree *Value
	}{
		{"byte 越界", &Value{Type: TagCompound, Compound: []Value{{Type: TagByte, Name: "b", Int: 200}}}},
		{"short 越界", &Value{Type: TagCompound, Compound: []Value{{Type: TagShort, Name: "s", Int: 40000}}}},
		{"int 越界", &Value{Type: TagCompound, Compound: []Value{{Type: TagInt, Name: "i", Int: 1 << 40}}}},
		{"列表元素类型不一致", &Value{Type: TagCompound, Compound: []Value{{
			Type: TagList, Name: "l", ElemType: TagInt,
			List: []Value{{Type: TagInt}, {Type: TagString}},
		}}}},
		{"列表与 element_type 不一致", &Value{Type: TagCompound, Compound: []Value{{
			Type: TagList, Name: "l", ElemType: TagString,
			List: []Value{{Type: TagInt}},
		}}}},
		{"未知类型", &Value{Type: TagCompound, Compound: []Value{{Type: 99, Name: "x"}}}},
		{"直接写 TAG_End", &Value{Type: TagEnd}},
	}
	for _, c := range cases {
		if _, err := Encode(c.tree, false); err == nil {
			t.Errorf("%s：应当返回错误", c.name)
		}
	}
}

// TestTypeNameRoundTrip 验证类型名与类型编号互转。
func TestTypeNameRoundTrip(t *testing.T) {
	all := []byte{TagEnd, TagByte, TagShort, TagInt, TagLong, TagFloat, TagDouble,
		TagByteArray, TagString, TagList, TagCompound, TagIntArray, TagLongArray}
	for _, tagType := range all {
		name := TypeName(tagType)
		got, err := ParseType(name)
		if err != nil {
			t.Fatalf("类型 %d 的名字 %q 无法解析：%v", tagType, name, err)
		}
		if got != tagType {
			t.Errorf("类型 %d 往返得到 %d", tagType, got)
		}
	}
	if _, err := ParseType("nope"); err == nil {
		t.Error("未知类型名应当报错")
	}
	if got, err := ParseType(""); err != nil || got != TagEnd {
		t.Errorf("空类型名应当解析成 TAG_End，实际 %d（err=%v）", got, err)
	}
}

// TestFormatFloat 验证浮点文本的精度：float 用 32 位、double 用 64 位。
func TestFormatFloat(t *testing.T) {
	if got := FormatFloat(0.1, 32); got != "0.1" {
		t.Errorf("float32 文本 = %q，期望 0.1", got)
	}
	if got := FormatFloat(1.0/3.0, 64); !strings.HasPrefix(got, "0.3333333333333333") {
		t.Errorf("double 文本 = %q", got)
	}
}
