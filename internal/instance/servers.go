package instance

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/nbt"
)

// 服务器列表（servers.dat）相关的约定。
const (
	// serversListName 是根 Compound 里承载服务器列表的子标签名。
	serversListName = "servers"
	// maxServersDatSize 是读取 servers.dat 的大小上限。
	maxServersDatSize = 4 << 20
	// maxServerAddressLen 是服务器地址的长度上限。
	maxServerAddressLen = 128
	// maxServerNameLen 是服务器名称的长度上限。
	maxServerNameLen = 64
	// maxServerCount 是一次保存的服务器数量上限。
	maxServerCount = 1000
)

// InstanceServer 是 servers.dat 里的一台服务器。
//
// JSON 字段与前端契约一致：name / address / icon / accept_textures。
type InstanceServer struct {
	// Name 服务器名称（展示名）。
	Name string `json:"name"`
	// Address 服务器地址（host 或 host:port）。
	Address string `json:"address"`
	// Icon 服务器图标（base64 的 PNG 数据，空表示没有图标）。
	Icon string `json:"icon,omitempty"`
	// AcceptTextures 是否接受服务器资源包。
	AcceptTextures bool `json:"accept_textures"`
}

// normalizeServer 校验并规范化一条服务器记录。
//
// 地址必填且合法（无控制字符、有长度上限、通过 validateServerAddress 的格式校验）；
// 名称为空时用地址兜底。
func normalizeServer(s InstanceServer) (InstanceServer, error) {
	out := InstanceServer{
		Name:           strings.TrimSpace(s.Name),
		Address:        strings.TrimSpace(s.Address),
		Icon:           strings.TrimSpace(s.Icon),
		AcceptTextures: s.AcceptTextures,
	}
	if out.Address == "" {
		return InstanceServer{}, errors.New("服务器地址不能为空")
	}
	if len(out.Address) > maxServerAddressLen {
		return InstanceServer{}, fmt.Errorf("服务器地址过长（最多 %d 个字符）", maxServerAddressLen)
	}
	if hasControlChar(out.Address) {
		return InstanceServer{}, fmt.Errorf("服务器地址 %q 含非法字符", out.Address)
	}
	if err := validateServerAddress(out.Address); err != nil {
		return InstanceServer{}, err
	}
	if out.Name == "" {
		out.Name = out.Address
	}
	if len(out.Name) > maxServerNameLen {
		return InstanceServer{}, fmt.Errorf("服务器名称过长（最多 %d 个字符）", maxServerNameLen)
	}
	if hasControlChar(out.Name) {
		return InstanceServer{}, fmt.Errorf("服务器名称 %q 含非法字符", out.Name)
	}
	if hasControlChar(out.Icon) {
		return InstanceServer{}, errors.New("服务器图标数据含非法字符")
	}
	return out, nil
}

// hasControlChar 判断字符串里是否有控制字符（含换行、制表符）。
func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// serversDatPath 返回实例工作目录下 servers.dat 的路径（按版本隔离解析）。
func (m *Manager) serversDatPath(id string) (string, error) {
	root, err := m.contentRoot(id)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, datFileName), nil
}

// Servers 读取实例的服务器列表（servers.dat）。
//
// 文件不存在时返回空列表；文件损坏时返回错误（与 Content 扫描时的静默降级不同，
// 界面需要知道读不出来）。列表顺序与文件里的顺序一致。
func (m *Manager) Servers(id string) ([]InstanceServer, error) {
	id, err := m.checkID(id)
	if err != nil {
		return nil, err
	}
	path, err := m.serversDatPath(id)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []InstanceServer{}, nil
		}
		return nil, fmt.Errorf("读取服务器列表失败：%w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("servers.dat 不是普通文件")
	}
	if info.Size() > maxServersDatSize {
		return nil, fmt.Errorf("servers.dat 过大（%d 字节，上限 %d）", info.Size(), int64(maxServersDatSize))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取服务器列表失败：%w", err)
	}
	servers, err := decodeServersDat(data)
	if err != nil {
		return nil, fmt.Errorf("解析 servers.dat 失败：%w", err)
	}
	return servers, nil
}

// SaveServers 把服务器列表写回实例的 servers.dat（gzip 压缩的 NBT，原子写）。
//
// 空列表写成空的 servers 列表。列表顺序原样保留。
func (m *Manager) SaveServers(id string, servers []InstanceServer) error {
	id, err := m.checkID(id)
	if err != nil {
		return err
	}
	if len(servers) > maxServerCount {
		return fmt.Errorf("服务器数量过多（%d 台，上限 %d）", len(servers), maxServerCount)
	}
	normalized := make([]InstanceServer, 0, len(servers))
	for i, server := range servers {
		item, nerr := normalizeServer(server)
		if nerr != nil {
			return fmt.Errorf("第 %d 台服务器：%w", i+1, nerr)
		}
		normalized = append(normalized, item)
	}
	path, err := m.serversDatPath(id)
	if err != nil {
		return err
	}
	root := serversNBT(normalized)
	if err := nbt.WriteFile(path, root, true); err != nil {
		return fmt.Errorf("写入服务器列表失败：%w", err)
	}
	return nil
}

// serversNBT 把服务器列表组装成 servers.dat 的 NBT 根 Compound。
//
// 结构：根 Compound → servers: List<Compound>，每项含 name / ip（String）、
// 可选的 icon（String，空则省略）与 acceptTextures（Byte 1/0）。
func serversNBT(servers []InstanceServer) *nbt.Value {
	items := make([]nbt.Value, 0, len(servers))
	for _, server := range servers {
		fields := make([]nbt.Value, 0, 4)
		fields = append(fields,
			nbt.Value{Type: nbt.TagString, Name: "ip", Str: server.Address},
			nbt.Value{Type: nbt.TagString, Name: "name", Str: server.Name},
		)
		if server.Icon != "" {
			fields = append(fields, nbt.Value{Type: nbt.TagString, Name: "icon", Str: server.Icon})
		}
		fields = append(fields, nbt.Value{Type: nbt.TagByte, Name: "acceptTextures", Int: boolToByte(server.AcceptTextures)})
		items = append(items, nbt.Value{Type: nbt.TagCompound, Compound: fields})
	}
	return &nbt.Value{
		Type: nbt.TagCompound,
		Compound: []nbt.Value{{
			Type:     nbt.TagList,
			Name:     serversListName,
			ElemType: nbt.TagCompound,
			List:     items,
		}},
	}
}

// boolToByte 把布尔值转成 NBT 的 byte 取值。
func boolToByte(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

// decodeServersDat 解析 servers.dat 的内容（gzip 或不压缩的 NBT 根 Compound）。
//
// 缺少 servers 列表时返回空列表；数据损坏时返回错误。
func decodeServersDat(data []byte) ([]InstanceServer, error) {
	root, err := nbt.Decode(data)
	if err != nil {
		return nil, err
	}
	if root.Type != nbt.TagCompound {
		return nil, errors.New("NBT 根标签不是 compound")
	}
	list := root.Find(serversListName)
	if list == nil {
		return []InstanceServer{}, nil
	}
	if list.Type != nbt.TagList {
		return nil, errors.New("servers 标签不是 list")
	}
	out := make([]InstanceServer, 0, len(list.List))
	for i := range list.List {
		item := &list.List[i]
		if item.Type != nbt.TagCompound {
			continue
		}
		address := nbtValueString(item, "ip")
		name := nbtValueString(item, "name")
		if address == "" && name == "" {
			continue
		}
		out = append(out, InstanceServer{
			Name:           name,
			Address:        address,
			Icon:           nbtValueString(item, "icon"),
			AcceptTextures: nbtValueByte(item, "acceptTextures") != 0,
		})
	}
	return out, nil
}

// nbtValueString 从 Compound 里取字符串子标签，取不到时返回空串。
func nbtValueString(v *nbt.Value, name string) string {
	child := v.Find(name)
	if child == nil || child.Type != nbt.TagString {
		return ""
	}
	return child.Str
}

// nbtValueByte 从 Compound 里取 byte 子标签，取不到或类型不符时返回 0。
func nbtValueByte(v *nbt.Value, name string) int64 {
	child := v.Find(name)
	if child == nil {
		return 0
	}
	switch child.Type {
	case nbt.TagByte, nbt.TagShort, nbt.TagInt, nbt.TagLong:
		return child.Int
	default:
		return 0
	}
}
