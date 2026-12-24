// Package nbt 读写 Minecraft 的 NBT 数据格式（Named Binary Tag）。
//
// NBT 是「标签类型 + 名字 + 载荷」的二进制树，Minecraft 把它写成 gzip 压缩（部分
// 文件不压缩）的根 Compound。本包完整支持类型 1–12（byte / short / int / long /
// float / double / byte_array / string / list / compound / int_array / long_array），
// 保留根标签名与 Compound 子项顺序，读写无损；gzip 由文件头（1f 8b）自动识别，
// 也可以按调用方的要求决定是否压缩。
//
// 解析带防御性上限（嵌套深度、集合长度、解压后字节数），畸形或恶意数据只会得到
// 错误，不会耗尽内存或递归栈。
package nbt

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
)

// 标签类型编号（NBT 规范的 1–12，0 是 Compound 的结束标记）。
const (
	TagEnd       byte = 0
	TagByte      byte = 1
	TagShort     byte = 2
	TagInt       byte = 3
	TagLong      byte = 4
	TagFloat     byte = 5
	TagDouble    byte = 6
	TagByteArray byte = 7
	TagString    byte = 8
	TagList      byte = 9
	TagCompound  byte = 10
	TagIntArray  byte = 11
	TagLongArray byte = 12
)

// 解析上限：防止畸形数据耗尽内存或递归栈。
const (
	// MaxDepth 是嵌套深度上限（Compound / List 逐层计数）。
	MaxDepth = 512
	// MaxCollectionLength 是 List / 数组的元素个数上限。
	MaxCollectionLength = 1 << 24
	// MaxDecompressedBytes 是解压之后的字节数上限。
	MaxDecompressedBytes = 256 << 20
	// maxStringBytes 是单个字符串的字节数上限（NBT 用 uint16 存长度，天然不超过 64 KiB）。
	maxStringBytes = 1 << 16
)

// 类型名（与界面契约的 type / element_type 字段一致）。
const (
	TypeNameEnd       = "end"
	TypeNameByte      = "byte"
	TypeNameShort     = "short"
	TypeNameInt       = "int"
	TypeNameLong      = "long"
	TypeNameFloat     = "float"
	TypeNameDouble    = "double"
	TypeNameByteArray = "byte_array"
	TypeNameString    = "string"
	TypeNameList      = "list"
	TypeNameCompound  = "compound"
	TypeNameIntArray  = "int_array"
	TypeNameLongArray = "long_array"
)

// typeNames 把标签类型编号映射成类型名。
var typeNames = map[byte]string{
	TagEnd:       TypeNameEnd,
	TagByte:      TypeNameByte,
	TagShort:     TypeNameShort,
	TagInt:       TypeNameInt,
	TagLong:      TypeNameLong,
	TagFloat:     TypeNameFloat,
	TagDouble:    TypeNameDouble,
	TagByteArray: TypeNameByteArray,
	TagString:    TypeNameString,
	TagList:      TypeNameList,
	TagCompound:  TypeNameCompound,
	TagIntArray:  TypeNameIntArray,
	TagLongArray: TypeNameLongArray,
}

// nameTypes 是 typeNames 的反向表。
var nameTypes = map[string]byte{
	TypeNameEnd:       TagEnd,
	TypeNameByte:      TagByte,
	TypeNameShort:     TagShort,
	TypeNameInt:       TagInt,
	TypeNameLong:      TagLong,
	TypeNameFloat:     TagFloat,
	TypeNameDouble:    TagDouble,
	TypeNameByteArray: TagByteArray,
	TypeNameString:    TagString,
	TypeNameList:      TagList,
	TypeNameCompound:  TagCompound,
	TypeNameIntArray:  TagIntArray,
	TypeNameLongArray: TagLongArray,
}

// TypeName 返回标签类型编号对应的类型名。
func TypeName(tagType byte) string {
	if name, ok := typeNames[tagType]; ok {
		return name
	}
	return "unknown"
}

// ParseType 把类型名解析成标签类型编号。
//
// 空字符串按 TAG_End（0）处理——空列表在 NBT 里就用 0 表示「没有元素类型」。
func ParseType(name string) (byte, error) {
	if name == "" {
		return TagEnd, nil
	}
	if tagType, ok := nameTypes[name]; ok {
		return tagType, nil
	}
	return 0, fmt.Errorf("未知的 NBT 类型：%s", name)
}

// Value 是一个 NBT 标签：类型、名字与载荷。
//
// 载荷字段按 Type 取用：Type 决定哪个字段有意义，其余字段为零值。Compound 的子项
// 保存在 Compound 切片里（保持文件里的顺序），List 的元素保存在 List 切片里，
// 并用 ElemType 记录元素类型（空列表也保留原类型）。
type Value struct {
	// Type 是标签类型编号。
	Type byte
	// Name 是标签名。列表元素与根 Compound 之外通常为空。
	Name string
	// Int 承载 byte / short / int / long 的取值（有符号）。
	Int int64
	// Float 承载 float / double 的取值。
	Float float64
	// Str 承载 string 的取值。
	Str string
	// Bytes 承载 byte_array 的取值。
	Bytes []byte
	// Ints 承载 int_array 的取值。
	Ints []int32
	// Longs 承载 long_array 的取值。
	Longs []int64
	// List 承载 list 的元素。
	List []Value
	// ElemType 是 list 的元素类型（空列表也保留原类型，0 表示未知）。
	ElemType byte
	// Compound 承载 compound 的字项，顺序与文件一致。
	Compound []Value
}

// IsGzip 判断一段数据是否带 gzip 文件头。
func IsGzip(data []byte) bool {
	return len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b
}

// Decode 解析 NBT 数据，返回根标签（根标签必须是 Compound）。
//
// 数据带 gzip 头时先解压，解压后的字节数上限是 MaxDecompressedBytes。
func Decode(data []byte) (*Value, error) {
	raw := data
	if IsGzip(data) {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("解压 NBT 失败：%w", err)
		}
		defer func() { _ = zr.Close() }()
		unzipped, err := io.ReadAll(io.LimitReader(zr, MaxDecompressedBytes+1))
		if err != nil {
			return nil, fmt.Errorf("解压 NBT 失败：%w", err)
		}
		if len(unzipped) > MaxDecompressedBytes {
			return nil, fmt.Errorf("NBT 解压后超过 %d 字节上限", MaxDecompressedBytes)
		}
		raw = unzipped
	}

	d := &decoder{data: raw}
	tagType, err := d.readByte()
	if err != nil {
		return nil, fmt.Errorf("读取 NBT 根标签类型失败：%w", err)
	}
	if tagType == TagEnd {
		return nil, errors.New("NBT 根标签不能是 TAG_End")
	}
	name, err := d.readString()
	if err != nil {
		return nil, fmt.Errorf("读取 NBT 根标签名失败：%w", err)
	}
	root, err := d.readPayload(tagType, 0)
	if err != nil {
		return nil, err
	}
	root.Name = name
	return root, nil
}

// Encode 把根标签编码成 NBT 数据；compress 为真时输出 gzip 压缩结果。
func Encode(v *Value, compress bool) ([]byte, error) {
	if v == nil {
		return nil, errors.New("NBT 数据为空")
	}
	var body bytes.Buffer
	e := &encoder{w: &body}
	if err := e.writeTag(v); err != nil {
		return nil, err
	}
	if !compress {
		return body.Bytes(), nil
	}
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write(body.Bytes()); err != nil {
		return nil, fmt.Errorf("压缩 NBT 失败：%w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("压缩 NBT 失败：%w", err)
	}
	return compressed.Bytes(), nil
}

// ReadFile 读取一个 NBT 文件，返回根标签与「原文件是否 gzip 压缩」。
func ReadFile(path string) (*Value, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	root, err := Decode(data)
	if err != nil {
		return nil, false, err
	}
	return root, IsGzip(data), nil
}

// WriteFile 原子写入一个 NBT 文件：先写同目录临时文件，再 rename 替换目标。
//
// compress 决定是否 gzip 压缩（由调用方按原文件决定，新文件通常压缩）。
func WriteFile(path string, v *Value, compress bool) error {
	data, err := Encode(v, compress)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录 %s 失败：%w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败：%w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入 NBT 失败：%w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("刷盘 NBT 失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭 NBT 文件失败：%w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换文件 %s 失败：%w", path, err)
	}
	return nil
}

// ---------- 解码 ----------

// decoder 是按字节游标读取 NBT 的解码器。
type decoder struct {
	data []byte
	pos  int
}

// remaining 返回还没读到的字节数。
func (d *decoder) remaining() int { return len(d.data) - d.pos }

// readByte 读一个字节。
func (d *decoder) readByte() (byte, error) {
	if d.pos >= len(d.data) {
		return 0, io.ErrUnexpectedEOF
	}
	b := d.data[d.pos]
	d.pos++
	return b, nil
}

// take 读 n 个字节。
func (d *decoder) take(n int) ([]byte, error) {
	if n < 0 || n > d.remaining() {
		return nil, io.ErrUnexpectedEOF
	}
	out := d.data[d.pos : d.pos+n]
	d.pos += n
	return out, nil
}

// readUint16 读一个大端 uint16。
func (d *decoder) readUint16() (uint16, error) {
	b, err := d.take(2)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(b), nil
}

// readUint32 读一个大端 uint32。
func (d *decoder) readUint32() (uint32, error) {
	b, err := d.take(4)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(b), nil
}

// readUint64 读一个大端 uint64。
func (d *decoder) readUint64() (uint64, error) {
	b, err := d.take(8)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(b), nil
}

// readString 读一个带 uint16 长度前缀的字符串。
func (d *decoder) readString() (string, error) {
	length, err := d.readUint16()
	if err != nil {
		return "", err
	}
	b, err := d.take(int(length))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// readLength 读一个集合长度并做上限与剩余字节检查。
//
// minBytesPerElement 是每个元素至少占用的字节数：据此可以提前拒绝「号称几千万个
// 元素但文件里根本没那么多字节」的畸形数据，不必先分配内存。
func (d *decoder) readLength(minBytesPerElement int64) (int, error) {
	raw, err := d.readUint32()
	if err != nil {
		return 0, err
	}
	length := int64(raw)
	if length < 0 || length > MaxCollectionLength {
		return 0, fmt.Errorf("NBT 集合长度 %d 超过上限 %d", raw, MaxCollectionLength)
	}
	if minBytesPerElement > 0 && length*minBytesPerElement > int64(d.remaining()) {
		return 0, fmt.Errorf("NBT 集合声明 %d 个元素，但剩余字节不足", length)
	}
	return int(length), nil
}

// readPayload 按类型读出一个标签的载荷（不含类型字节与名字）。
func (d *decoder) readPayload(tagType byte, depth int) (*Value, error) {
	if depth > MaxDepth {
		return nil, fmt.Errorf("NBT 嵌套层数超过上限 %d", MaxDepth)
	}
	v := &Value{Type: tagType}
	switch tagType {
	case TagByte:
		b, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v.Int = int64(int8(b))
	case TagShort:
		raw, err := d.readUint16()
		if err != nil {
			return nil, err
		}
		v.Int = int64(int16(raw))
	case TagInt:
		raw, err := d.readUint32()
		if err != nil {
			return nil, err
		}
		v.Int = int64(int32(raw))
	case TagLong:
		raw, err := d.readUint64()
		if err != nil {
			return nil, err
		}
		v.Int = int64(raw)
	case TagFloat:
		raw, err := d.readUint32()
		if err != nil {
			return nil, err
		}
		v.Float = float64(math.Float32frombits(raw))
	case TagDouble:
		raw, err := d.readUint64()
		if err != nil {
			return nil, err
		}
		v.Float = math.Float64frombits(raw)
	case TagByteArray:
		length, err := d.readLength(1)
		if err != nil {
			return nil, err
		}
		b, err := d.take(length)
		if err != nil {
			return nil, err
		}
		v.Bytes = append([]byte(nil), b...)
	case TagString:
		s, err := d.readString()
		if err != nil {
			return nil, err
		}
		v.Str = s
	case TagList:
		elemType, err := d.readByte()
		if err != nil {
			return nil, err
		}
		if _, known := typeNames[elemType]; !known {
			return nil, fmt.Errorf("NBT 列表的元素类型 %d 非法", elemType)
		}
		if elemType == TagEnd {
			// 元素类型为 TAG_End 时列表必为空（规范如此）。
			length, lerr := d.readUint32()
			if lerr != nil {
				return nil, lerr
			}
			if length != 0 {
				return nil, fmt.Errorf("NBT 列表元素类型为 TAG_End，但声明了 %d 个元素", length)
			}
			v.ElemType = TagEnd
			v.List = []Value{}
			return v, nil
		}
		length, err := d.readLength(1)
		if err != nil {
			return nil, err
		}
		v.ElemType = elemType
		v.List = make([]Value, 0, length)
		for i := 0; i < length; i++ {
			item, ierr := d.readPayload(elemType, depth+1)
			if ierr != nil {
				return nil, ierr
			}
			v.List = append(v.List, *item)
		}
	case TagCompound:
		v.Compound = []Value{}
		for {
			childType, err := d.readByte()
			if err != nil {
				return nil, err
			}
			if childType == TagEnd {
				break
			}
			if _, known := typeNames[childType]; !known {
				return nil, fmt.Errorf("NBT 标签类型 %d 非法", childType)
			}
			name, err := d.readString()
			if err != nil {
				return nil, err
			}
			child, err := d.readPayload(childType, depth+1)
			if err != nil {
				return nil, err
			}
			child.Name = name
			v.Compound = append(v.Compound, *child)
		}
	case TagIntArray:
		length, err := d.readLength(4)
		if err != nil {
			return nil, err
		}
		v.Ints = make([]int32, 0, length)
		for i := 0; i < length; i++ {
			raw, rerr := d.readUint32()
			if rerr != nil {
				return nil, rerr
			}
			v.Ints = append(v.Ints, int32(raw))
		}
	case TagLongArray:
		length, err := d.readLength(8)
		if err != nil {
			return nil, err
		}
		v.Longs = make([]int64, 0, length)
		for i := 0; i < length; i++ {
			raw, rerr := d.readUint64()
			if rerr != nil {
				return nil, rerr
			}
			v.Longs = append(v.Longs, int64(raw))
		}
	default:
		return nil, fmt.Errorf("未知的 NBT 标签类型 %d", tagType)
	}
	return v, nil
}

// ---------- 编码 ----------

// encoder 是按大端序写 NBT 的编码器。
type encoder struct {
	w *bytes.Buffer
}

// writeTag 写出一个标签：类型字节、名字与载荷。
func (e *encoder) writeTag(v *Value) error {
	if v == nil {
		return errors.New("NBT 标签为空")
	}
	if v.Type == TagEnd {
		return errors.New("不能直接写出 TAG_End 标签")
	}
	if _, known := typeNames[v.Type]; !known {
		return fmt.Errorf("未知的 NBT 标签类型 %d", v.Type)
	}
	if len(v.Name) > maxStringBytes-1 {
		return fmt.Errorf("NBT 标签名过长（%d 字节）", len(v.Name))
	}
	e.w.WriteByte(v.Type)
	e.writeString(v.Name)
	return e.writePayload(v, 0)
}

// writePayload 写出一个标签的载荷。
func (e *encoder) writePayload(v *Value, depth int) error {
	if depth > MaxDepth {
		return fmt.Errorf("NBT 嵌套层数超过上限 %d", MaxDepth)
	}
	switch v.Type {
	case TagByte:
		if v.Int < math.MinInt8 || v.Int > math.MaxInt8 {
			return fmt.Errorf("byte 标签 %q 的取值 %d 超出范围（-128..127）", v.Name, v.Int)
		}
		e.w.WriteByte(byte(int8(v.Int)))
	case TagShort:
		if v.Int < math.MinInt16 || v.Int > math.MaxInt16 {
			return fmt.Errorf("short 标签 %q 的取值 %d 超出范围（-32768..32767）", v.Name, v.Int)
		}
		e.writeUint16(uint16(int16(v.Int)))
	case TagInt:
		if v.Int < math.MinInt32 || v.Int > math.MaxInt32 {
			return fmt.Errorf("int 标签 %q 的取值 %d 超出范围（-2147483648..2147483647）", v.Name, v.Int)
		}
		e.writeUint32(uint32(int32(v.Int)))
	case TagLong:
		e.writeUint64(uint64(v.Int))
	case TagFloat:
		e.writeUint32(math.Float32bits(float32(v.Float)))
	case TagDouble:
		e.writeUint64(math.Float64bits(v.Float))
	case TagByteArray:
		if len(v.Bytes) > MaxCollectionLength {
			return fmt.Errorf("byte_array 标签 %q 的元素个数 %d 超过上限 %d", v.Name, len(v.Bytes), MaxCollectionLength)
		}
		e.writeUint32(uint32(len(v.Bytes)))
		e.w.Write(v.Bytes)
	case TagString:
		if len(v.Str) > maxStringBytes-1 {
			return fmt.Errorf("字符串标签 %q 过长（%d 字节）", v.Name, len(v.Str))
		}
		e.writeString(v.Str)
	case TagList:
		return e.writeList(v, depth)
	case TagCompound:
		for i := range v.Compound {
			child := &v.Compound[i]
			if err := e.writeTag(child); err != nil {
				return err
			}
		}
		e.w.WriteByte(TagEnd)
	case TagIntArray:
		if len(v.Ints) > MaxCollectionLength {
			return fmt.Errorf("int_array 标签 %q 的元素个数 %d 超过上限 %d", v.Name, len(v.Ints), MaxCollectionLength)
		}
		e.writeUint32(uint32(len(v.Ints)))
		for _, item := range v.Ints {
			e.writeUint32(uint32(item))
		}
	case TagLongArray:
		if len(v.Longs) > MaxCollectionLength {
			return fmt.Errorf("long_array 标签 %q 的元素个数 %d 超过上限 %d", v.Name, len(v.Longs), MaxCollectionLength)
		}
		e.writeUint32(uint32(len(v.Longs)))
		for _, item := range v.Longs {
			e.writeUint64(uint64(item))
		}
	default:
		return fmt.Errorf("未知的 NBT 标签类型 %d", v.Type)
	}
	return nil
}

// writeList 写出列表：元素类型字节、长度与各元素载荷。
func (e *encoder) writeList(v *Value, depth int) error {
	elemType := v.ElemType
	if len(v.List) > 0 {
		first := v.List[0].Type
		if first == TagEnd {
			return fmt.Errorf("列表 %q 的元素不能是 TAG_End", v.Name)
		}
		if elemType != TagEnd && elemType != first {
			return fmt.Errorf("列表 %q 的元素类型（%s）与 element_type（%s）不一致",
				v.Name, TypeName(first), TypeName(elemType))
		}
		elemType = first
		for i := range v.List {
			if v.List[i].Type != elemType {
				return fmt.Errorf("列表 %q 的第 %d 个元素类型是 %s，与首元素（%s）不一致",
					v.Name, i, TypeName(v.List[i].Type), TypeName(elemType))
			}
		}
	}
	if elemType != TagEnd {
		if _, known := typeNames[elemType]; !known {
			return fmt.Errorf("列表 %q 的元素类型 %d 非法", v.Name, elemType)
		}
	}
	if len(v.List) > MaxCollectionLength {
		return fmt.Errorf("列表 %q 的元素个数 %d 超过上限 %d", v.Name, len(v.List), MaxCollectionLength)
	}
	e.w.WriteByte(elemType)
	e.writeUint32(uint32(len(v.List)))
	for i := range v.List {
		if err := e.writePayload(&v.List[i], depth+1); err != nil {
			return err
		}
	}
	return nil
}

// writeString 写出一个带 uint16 长度前缀的字符串。
func (e *encoder) writeString(s string) {
	e.writeUint16(uint16(len(s)))
	e.w.WriteString(s)
}

// writeUint16 写一个大端 uint16。
func (e *encoder) writeUint16(v uint16) {
	var buf [2]byte
	binary.BigEndian.PutUint16(buf[:], v)
	e.w.Write(buf[:])
}

// writeUint32 写一个大端 uint32。
func (e *encoder) writeUint32(v uint32) {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], v)
	e.w.Write(buf[:])
}

// writeUint64 写一个大端 uint64。
func (e *encoder) writeUint64(v uint64) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], v)
	e.w.Write(buf[:])
}

// ---------- 常用取值辅助 ----------

// Find 在 Compound 里按名字查找子标签；找不到时返回 nil。
func (v *Value) Find(name string) *Value {
	if v == nil || v.Type != TagCompound {
		return nil
	}
	for i := range v.Compound {
		if v.Compound[i].Name == name {
			return &v.Compound[i]
		}
	}
	return nil
}

// FormatFloat 返回浮点数的稳定文本（float 用 32 位精度，double 用 64 位精度）。
func FormatFloat(value float64, bits int) string {
	if bits == 32 {
		return strconv.FormatFloat(float64(float32(value)), 'g', -1, 32)
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}
