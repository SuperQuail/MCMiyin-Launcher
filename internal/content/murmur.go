package content

import (
	"errors"
	"io"
	"os"
	"strings"
)

// MurmurHash2 是 Austin Appleby 的公有领域哈希算法。这里按算法说明独立实现它的
// 32 位变体，用来复刻 CurseForge 的文件指纹：先跳过文件里的空白字节，再对剩下的
// 字节序列做 seed=1 的 MurmurHash2 32 位哈希。
const (
	// murmurM 是 MurmurHash2 的混合常数。
	murmurM uint32 = 0x5bd1e995
	// murmurR 是每块混合时参与异或的右移位数。
	murmurR = 24
)

// murmurHash32 计算 data 的 MurmurHash2 32 位哈希，seed 会与长度一起放进初值。
//
// 逐块处理并沿用「长度参与初值 + 尾部按低位先行」的规则。
func murmurHash32(data []byte, seed uint32) uint32 {
	length := len(data)
	h := seed ^ uint32(length)

	blocks := length >> 2
	for i := 0; i < blocks; i++ {
		base := i * 4
		k := uint32(data[base]) |
			uint32(data[base+1])<<8 |
			uint32(data[base+2])<<16 |
			uint32(data[base+3])<<24
		k *= murmurM
		k ^= k >> murmurR
		k *= murmurM
		h *= murmurM
		h ^= k
	}

	base := blocks << 2
	switch length & 3 {
	case 3:
		h ^= uint32(data[base+2]) << 16
		h ^= uint32(data[base+1]) << 8
		h ^= uint32(data[base])
		h *= murmurM
	case 2:
		h ^= uint32(data[base+1]) << 8
		h ^= uint32(data[base])
		h *= murmurM
	case 1:
		h ^= uint32(data[base])
		h *= murmurM
	}

	h ^= h >> 13
	h *= murmurM
	h ^= h >> 15
	return h
}

// murmur32 是「长度已知」的流式 MurmurHash2 32 位哈希器。
//
// 长度在构造时就固定（它参与初值），之后可以按任意粒度追加字节：不足 4 字节的
// 尾巴会缓存起来，等攒够 4 字节再混合，因此跨块边界的 4 字节分组不会算错。
type murmur32 struct {
	h          uint32
	tail       uint32
	tailLength int
}

// newMurmur32 创建长度为 length、seed 为 seed 的流式哈希器。
func newMurmur32(length, seed uint32) *murmur32 {
	return &murmur32{h: seed ^ length}
}

// writeAll 追加一段输入，返回自身方便链式调用。
func (m *murmur32) writeAll(data []byte) *murmur32 {
	index := 0
	end := len(data)

	for m.tailLength != 0 && index < end {
		m.appendByte(data[index])
		index++
	}
	for index+4 <= end {
		block := uint32(data[index]) |
			uint32(data[index+1])<<8 |
			uint32(data[index+2])<<16 |
			uint32(data[index+3])<<24
		m.mixBlock(block)
		index += 4
	}
	for index < end {
		m.appendByte(data[index])
		index++
	}
	return m
}

// appendByte 缓存一个字节，攒满 4 字节就混合一块。
func (m *murmur32) appendByte(value byte) {
	m.tail |= uint32(value) << (m.tailLength * 8)
	m.tailLength++
	if m.tailLength == 4 {
		m.mixBlock(m.tail)
		m.tail = 0
		m.tailLength = 0
	}
}

// mixBlock 把一个小端 4 字节块混入当前状态。
func (m *murmur32) mixBlock(block uint32) {
	k := block
	k *= murmurM
	k ^= k >> murmurR
	k *= murmurM
	m.h *= murmurM
	m.h ^= k
}

// sum32 取出最终哈希值（不改变状态，可以多次调用）。
func (m *murmur32) sum32() uint32 {
	result := m.h
	if m.tailLength != 0 {
		result ^= m.tail
		result *= murmurM
	}
	result ^= result >> 13
	result *= murmurM
	result ^= result >> 15
	return result
}

// CurseForge 指纹的固定参数与上限。
const (
	// curseForgeFingerprintSeed 是 CurseForge 指纹使用的 seed。
	curseForgeFingerprintSeed uint32 = 1
	// maxFingerprintFileSize 是允许计算指纹的文件大小上限（4 GiB）。
	//
	// 去掉空白字节后的长度会作为 32 位整数参与初值，超过 32 位就无法表示。
	maxFingerprintFileSize = 4 << 30
	// fingerprintBufferSize 是流式扫描使用的缓冲大小。
	fingerprintBufferSize = 1 << 20
)

// ErrFileTooLarge 表示文件大到无法计算 CurseForge 指纹。
var ErrFileTooLarge = errors.New("文件过大，无法计算 CurseForge 指纹")

// CurseForgeFileFingerprint 计算本地文件的 CurseForge 指纹（对齐 HMCL 的
// CurseForgeRemoteAddonRepository.calculateFingerprint）：
//
//  1. 去掉文件里的空白字节（0x09 制表、0x0A 换行、0x0D 回车、0x20 空格）；
//  2. 对剩下的字节序列做 seed=1 的 MurmurHash2 32 位哈希。
//
// 实现分两遍流式扫描：第一遍只统计过滤后的长度（MurmurHash2 需要把长度放进初值），
// 第二遍把过滤后的数据按块喂给哈希器。这样不会把整个文件读进内存，跨块边界的 4
// 字节分组也不会被拆错。
func CurseForgeFileFingerprint(path string) (uint32, error) {
	file, err := os.Open(strings.TrimSpace(path))
	if err != nil {
		return 0, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	if info.Size() > maxFingerprintFileSize {
		return 0, ErrFileTooLarge
	}

	filteredLength, err := filteredLengthOf(file)
	if err != nil {
		return 0, err
	}
	if filteredLength > maxFingerprintFileSize {
		return 0, ErrFileTooLarge
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}

	sum := newMurmur32(uint32(filteredLength), curseForgeFingerprintSeed)
	if err := feedFiltered(file, sum); err != nil {
		return 0, err
	}
	return sum.sum32(), nil
}

// filteredLengthOf 统计 r 里去掉空白字节后还剩多少字节。
func filteredLengthOf(r io.Reader) (int64, error) {
	buffer := make([]byte, fingerprintBufferSize)
	var total int64
	for {
		n, err := r.Read(buffer)
		for i := 0; i < n; i++ {
			if !isFingerprintWhitespace(buffer[i]) {
				total++
			}
		}
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			return 0, err
		}
		if n == 0 {
			// Read 没有进展也没有错误：按结束处理，避免死循环。
			return total, nil
		}
	}
}

// feedFiltered 把 r 里的字节过滤掉空白后喂给哈希器。
func feedFiltered(r io.Reader, sum *murmur32) error {
	buffer := make([]byte, fingerprintBufferSize)
	filtered := make([]byte, 0, fingerprintBufferSize)
	for {
		n, err := r.Read(buffer)
		if n > 0 {
			filtered = filtered[:0]
			for i := 0; i < n; i++ {
				if !isFingerprintWhitespace(buffer[i]) {
					filtered = append(filtered, buffer[i])
				}
			}
			sum.writeAll(filtered)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
	}
}

// isFingerprintWhitespace 判断字节是否属于 CurseForge 指纹要跳过的空白字节。
func isFingerprintWhitespace(b byte) bool {
	return b == 0x09 || b == 0x0a || b == 0x0d || b == 0x20
}
