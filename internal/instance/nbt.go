package instance

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

// 这一组是最小 NBT 读取器：只够解析 servers.dat（服务器列表）与 level.dat
// （存档名）。NBT 是「标签类型 + 名字 + 载荷」的二进制树，Minecraft 把它们
// 写成 gzip 压缩的根 Compound。
//
// 读出的值按下面的对应关系表示：
//
//	TAG_Byte/Short/Int/Long/Float/Double → int64 / float64
//	TAG_String                           → string
//	TAG_List                             → []any
//	TAG_Compound                         → map[string]any
//	TAG_ByteArray/IntArray/LongArray     → 原始字节数（[]byte / []int32 / []int64）
//
// 只需要读，不实现写；任何越界或类型不符都返回错误，不会 panic。

// NBT 标签类型。
const (
	tagEnd       = 0
	tagByte      = 1
	tagShort     = 2
	tagInt       = 3
	tagLong      = 4
	tagFloat     = 5
	tagDouble    = 6
	tagByteArray = 7
	tagString    = 8
	tagList      = 9
	tagCompound  = 10
	tagIntArray  = 11
	tagLongArray = 12
)

// maxNBTDepth 限制嵌套深度，避免畸形数据把递归栈打爆。
const maxNBTDepth = 64

// maxNBTListLength 限制列表长度，避免畸形数据要求分配超大切片。
const maxNBTListLength = 1 << 20

// nbtReader 是按字节游标读取 NBT 的读取器。
type nbtReader struct {
	data []byte
	pos  int
}

// readNBT 解析 gzip 压缩（或未压缩）的 NBT 数据，返回根 Compound。
func readNBT(data []byte) (map[string]any, error) {
	raw := data
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("解压 NBT 失败：%w", err)
		}
		defer zr.Close()
		unzipped, err := io.ReadAll(io.LimitReader(zr, 64<<20))
		if err != nil {
			return nil, fmt.Errorf("解压 NBT 失败：%w", err)
		}
		raw = unzipped
	}

	r := &nbtReader{data: raw}
	tagType, err := r.readByte()
	if err != nil {
		return nil, err
	}
	if tagType != tagCompound {
		return nil, fmt.Errorf("NBT 根标签不是 Compound（类型 %d）", tagType)
	}
	if _, err := r.readString(); err != nil {
		return nil, err
	}
	value, err := r.readPayload(tagCompound, 0)
	if err != nil {
		return nil, err
	}
	root, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("NBT 根标签解析失败")
	}
	return root, nil
}

// readNBTFile 读取并解析一个 NBT 文件。
func readNBTFile(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return readNBT(data)
}

// readByte 读一个字节。
func (r *nbtReader) readByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, io.ErrUnexpectedEOF
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

// take 读 n 个字节。
func (r *nbtReader) take(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.data) {
		return nil, io.ErrUnexpectedEOF
	}
	out := r.data[r.pos : r.pos+n]
	r.pos += n
	return out, nil
}

// readUint16 读一个大端 uint16。
func (r *nbtReader) readUint16() (uint16, error) {
	b, err := r.take(2)
	if err != nil {
		return 0, err
	}
	return uint16(b[0])<<8 | uint16(b[1]), nil
}

// readUint32 读一个大端 uint32。
func (r *nbtReader) readUint32() (uint32, error) {
	b, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]), nil
}

// readUint64 读一个大端 uint64。
func (r *nbtReader) readUint64() (uint64, error) {
	b, err := r.take(8)
	if err != nil {
		return 0, err
	}
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v, nil
}

// readString 读一个带长度前缀的字符串。
func (r *nbtReader) readString() (string, error) {
	length, err := r.readUint16()
	if err != nil {
		return "", err
	}
	b, err := r.take(int(length))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// readPayload 按标签类型读载荷。
func (r *nbtReader) readPayload(tagType byte, depth int) (any, error) {
	if depth > maxNBTDepth {
		return nil, errors.New("NBT 嵌套层数过多")
	}
	switch tagType {
	case tagByte:
		b, err := r.readByte()
		return int64(int8(b)), err
	case tagShort:
		v, err := r.readUint16()
		return int64(int16(v)), err
	case tagInt:
		v, err := r.readUint32()
		return int64(int32(v)), err
	case tagLong:
		v, err := r.readUint64()
		return int64(v), err
	case tagFloat:
		v, err := r.readUint32()
		if err != nil {
			return nil, err
		}
		return float64(math.Float32frombits(v)), nil
	case tagDouble:
		v, err := r.readUint64()
		if err != nil {
			return nil, err
		}
		return math.Float64frombits(v), nil
	case tagByteArray:
		length, err := r.readUint32()
		if err != nil {
			return nil, err
		}
		b, err := r.take(int(length))
		if err != nil {
			return nil, err
		}
		out := make([]byte, len(b))
		copy(out, b)
		return out, nil
	case tagString:
		return r.readString()
	case tagList:
		elemType, err := r.readByte()
		if err != nil {
			return nil, err
		}
		length, err := r.readUint32()
		if err != nil {
			return nil, err
		}
		if length > maxNBTListLength {
			return nil, errors.New("NBT 列表过长")
		}
		list := make([]any, 0, int(length))
		for i := 0; i < int(length); i++ {
			v, err := r.readPayload(elemType, depth+1)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		return list, nil
	case tagCompound:
		out := map[string]any{}
		for {
			childType, err := r.readByte()
			if err != nil {
				return nil, err
			}
			if childType == tagEnd {
				return out, nil
			}
			name, err := r.readString()
			if err != nil {
				return nil, err
			}
			value, err := r.readPayload(childType, depth+1)
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
	case tagIntArray:
		length, err := r.readUint32()
		if err != nil {
			return nil, err
		}
		if length > maxNBTListLength {
			return nil, errors.New("NBT 数组过长")
		}
		out := make([]int32, 0, int(length))
		for i := 0; i < int(length); i++ {
			v, err := r.readUint32()
			if err != nil {
				return nil, err
			}
			out = append(out, int32(v))
		}
		return out, nil
	case tagLongArray:
		length, err := r.readUint32()
		if err != nil {
			return nil, err
		}
		if length > maxNBTListLength {
			return nil, errors.New("NBT 数组过长")
		}
		out := make([]int64, 0, int(length))
		for i := 0; i < int(length); i++ {
			v, err := r.readUint64()
			if err != nil {
				return nil, err
			}
			out = append(out, int64(v))
		}
		return out, nil
	default:
		return nil, fmt.Errorf("未知的 NBT 标签类型 %d", tagType)
	}
}

// serverEntry 是 servers.dat 里的一条服务器记录。
type serverEntry struct {
	Name string
	IP   string
}

// parseServersDat 解析 servers.dat，返回服务器列表。
//
// 结构：根 Compound → 名为 servers 的 List<Compound>，每项有 name 与 ip 两个
// String 标签。缺少列表时返回空列表；数据损坏时返回错误，由调用方降级成空列表。
func parseServersDat(data []byte) ([]serverEntry, error) {
	root, err := readNBT(data)
	if err != nil {
		return nil, err
	}
	list, ok := root["servers"].([]any)
	if !ok {
		return []serverEntry{}, nil
	}
	out := make([]serverEntry, 0, len(list))
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := entry["name"].(string)
		ip, _ := entry["ip"].(string)
		if name == "" && ip == "" {
			continue
		}
		out = append(out, serverEntry{Name: name, IP: ip})
	}
	return out, nil
}

// worldLevelName 从 level.dat 的内容里取存档名（Data.LevelName）。
func worldLevelName(data []byte) (string, bool) {
	root, err := readNBT(data)
	if err != nil {
		return "", false
	}
	data0, ok := root["Data"].(map[string]any)
	if !ok {
		return "", false
	}
	name, _ := data0["LevelName"].(string)
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	return name, true
}
