// Package auth 管理启动器账号（离线、微软、authlib-injector 外置登录）。
//
// 账号以 JSON 数组的形式存在 <dataDir>/accounts.json 里，写入走
// 「临时文件 + rename」的原子替换。离线账号的 UUID 完全按 Mojang 的规则计算：
//
//	UUID = UUID.nameUUIDFromBytes(("OfflinePlayer:" + name).getBytes(UTF_8))
//
// 也就是 MD5("OfflinePlayer:" + name) 的 16 字节，再把版本位置为 3（MD5 版 UUID）、
// variant 位置为 RFC 4122 的 10xx。这样离线账号进入服务器后与「服务端按同样规则算出的
// 离线 UUID」一致，不会被当作新玩家。
//
// 微软登录与 authlib-injector 外置登录分别在 microsoft.go、authlib.go 里实现，
// 两者都会把登录结果以 Account 的形式写回 accounts.json。
package auth

import (
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// 账号类型取值（Account.Type）。
const (
	// TypeOffline 离线账号（不联网验证）。
	TypeOffline = "offline"
	// TypeMicrosoft 微软账号（Xbox Live 认证）。
	TypeMicrosoft = "microsoft"
	// TypeAuthlib authlib-injector 外置登录账号（Yggdrasil 认证服务器）。
	TypeAuthlib = "authlib"
)

// 存储与校验相关的常量。
const (
	accountsFileName = "accounts.json"
	// maxNameLength 是 Minecraft 玩家名上限（字符数）。
	maxNameLength = 16
	// offlinePrefix 是 Mojang 计算离线 UUID 时拼在玩家名前面的前缀。
	offlinePrefix = "OfflinePlayer:"
)

// 属于调用方需要区分的错误，均可用 errors.Is 判断（返回时都做了 %w 包装）。
var (
	// ErrEmptyName 玩家名为空（或只有空白）。
	ErrEmptyName = errors.New("玩家名不能为空")
	// ErrNameTooLong 玩家名超过 16 个字符。
	ErrNameTooLong = errors.New("玩家名最长 16 个字符")
	// ErrNameCharset 玩家名含字母、数字与下划线之外的字符。
	ErrNameCharset = errors.New("玩家名只能包含字母、数字与下划线")
	// ErrDuplicateName 已存在同名账号（比较时不区分大小写）。
	ErrDuplicateName = errors.New("同名账号已存在")
	// ErrAccountNotFound 按 id 找不到账号。
	ErrAccountNotFound = errors.New("找不到账号")
)

// Account 是一个启动器账号。
type Account struct {
	// ID 账号在启动器内的唯一标识，用 UUID 字符串。
	// 离线账号直接用离线 UUID（见 OfflineUUID），因此同名账号的 id 必然相同，
	// 重名情形已由 AddOffline 拦截。
	ID string `json:"id"`
	// Type 账号类型："offline" | "microsoft" | "authlib"；旧文件里缺该字段时按离线处理。
	Type string `json:"type"`
	// Name 玩家名。
	Name string `json:"name"`
	// UUID 账号的玩家 UUID，8-4-4-4-12 小写带连字符。离线账号是
	// MD5("OfflinePlayer:"+name) 按 RFC 4122 v3 规则改写版本位与 variant 位的结果。
	UUID string `json:"uuid"`
	// Selected 是否是当前选中的账号（全列表最多一个）。
	Selected bool `json:"selected"`
	// AccessToken 登录令牌：微软账号是 Minecraft 访问令牌，外置账号是
	// Yggdrasil 的 accessToken；离线账号为空。
	AccessToken string `json:"access_token,omitempty"`
	// RefreshToken 微软账号的 OAuth refresh_token；其它类型为空。
	RefreshToken string `json:"refresh_token,omitempty"`
	// ExpiresAt Minecraft 访问令牌的过期时间（unix 毫秒）；0 表示未知。
	ExpiresAt int64 `json:"expires_at,omitempty"`
	// AuthServer 外置账号所属的认证服务器根地址（带结尾斜杠）。
	AuthServer string `json:"auth_server,omitempty"`
	// ClientToken 外置账号的 Yggdrasil clientToken（刷新令牌时带上）。
	ClientToken string `json:"client_token,omitempty"`
	// LoginName 外置账号的登录名（邮箱或用户名，对齐 HMCL 的 loginName）；其它类型为空。
	LoginName string `json:"login_name,omitempty"`
	// UserProperties 外置账号的用户属性（Yggdrasil 响应 user.properties 的 name → value）；
	// 其它类型为空。
	UserProperties map[string]string `json:"user_properties,omitempty"`
	// Skin 离线账号的皮肤设置（本地图片 / 皮肤站 / 内置角色）；其它类型为空。
	Skin *OfflineSkin `json:"skin,omitempty"`
}

// validPlayerName 判断玩家名是否只由字母、数字与下划线组成（对齐 HMCL 的
// `^[A-Za-z0-9_]+$`）。其它字符在进服或写日志时容易被服务器或模组判为非法名。
func validPlayerName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return true
}

// OfflineUUID 计算玩家名对应的离线 UUID。
//
// 等价于 Java 的
//
//	UUID.nameUUIDFromBytes(("OfflinePlayer:" + name).getBytes(UTF_8)).toString()
//
// 即 MD5 摘要后把第 7 字节高 4 位置为版本号 3、第 9 字节高 2 位置为 10，
// 再按 8-4-4-4-12 输出小写十六进制。例如 "Notch" →
// b50ad385-829d-3141-a216-7e7d7539ba7f。
func OfflineUUID(name string) string {
	sum := md5.Sum([]byte(offlinePrefix + name))

	// 版本位：byte[6] 的高 4 位写成 0011（版本 3 = MD5）。
	sum[6] = (sum[6] & 0x0f) | 0x30
	// variant 位：byte[8] 的高 2 位写成 10（RFC 4122）。
	sum[8] = (sum[8] & 0x3f) | 0x80

	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// AccountsPath 返回账号文件路径 <dataDir>/accounts.json。
func AccountsPath(dataDir string) string {
	return filepath.Join(dataDir, accountsFileName)
}

// List 读取 <dataDir>/accounts.json 里的账号列表。
//
// 文件不存在时返回空切片（不是 nil）且不报错，便于前端直接当作 [] 使用。
// 若文件被手工改坏（例如同时勾了两个 selected），返回前会只保留第一个选中项，
// 保证调用方拿到的列表始终自洽。
func List(dataDir string) ([]Account, error) {
	return load(dataDir)
}

// AddOffline 新建一个离线账号并落盘，返回新建出来的账号。
//
// 校验（对齐 HMCL 新建离线账号时的检查）：玩家名去掉首尾空白后不能为空、最长 16 个字符、
// 只能由字母、数字与下划线组成、不能与已有账号重名（比较时忽略大小写）。若当前没有任何
// 选中的账号，新账号会被自动设为选中。
func AddOffline(dataDir, name string) (Account, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Account{}, fmt.Errorf("auth: 新建离线账号失败: %w", ErrEmptyName)
	}
	if utf8.RuneCountInString(name) > maxNameLength {
		return Account{}, fmt.Errorf("auth: 新建离线账号 %q 失败: %w", name, ErrNameTooLong)
	}
	if !validPlayerName(name) {
		return Account{}, fmt.Errorf("auth: 新建离线账号 %q 失败: %w", name, ErrNameCharset)
	}

	accounts, err := load(dataDir)
	if err != nil {
		return Account{}, err
	}

	for _, acc := range accounts {
		if strings.EqualFold(acc.Name, name) {
			return Account{}, fmt.Errorf("auth: 新建离线账号 %q 失败: %w", name, ErrDuplicateName)
		}
	}

	uuid := OfflineUUID(name)
	acc := Account{
		ID:       uuid,
		Type:     TypeOffline,
		Name:     name,
		UUID:     uuid,
		Selected: !hasSelected(accounts),
	}

	accounts = append(accounts, acc)
	if err := save(dataDir, accounts); err != nil {
		return Account{}, err
	}
	return acc, nil
}

// Remove 删除指定 id 的账号。
//
// 若删掉的正是当前选中的账号，选中状态会交给剩余列表里的第一个账号；
// 全部删除后没有选中账号。id 不存在时返回包装了 ErrAccountNotFound 的错误。
func Remove(dataDir, id string) error {
	accounts, err := load(dataDir)
	if err != nil {
		return err
	}

	idx := indexOf(accounts, id)
	if idx < 0 {
		return fmt.Errorf("auth: 删除账号失败: %w: %s", ErrAccountNotFound, id)
	}

	wasSelected := accounts[idx].Selected
	accounts = append(accounts[:idx], accounts[idx+1:]...)

	if wasSelected {
		// 选中项被删了：先全部清掉，再把选中状态交给剩下的第一个账号。
		for i := range accounts {
			accounts[i].Selected = false
		}
		if len(accounts) > 0 {
			accounts[0].Selected = true
		}
	}

	return save(dataDir, accounts)
}

// RemoveAuthlibAccountsForServer 删除属于指定认证服务器的外置账号。
//
// 认证服务器被移除后，它名下已保存的账号无法再刷新令牌（对齐 HMCL
// removeDanglingAuthlibInjectorAccounts 清理悬空账号）。被删账号里有当前选中项时，
// 按「删除账号」的规则把选中状态交给剩余列表的第一个账号；没有匹配账号时不改动文件。
func RemoveAuthlibAccountsForServer(dataDir, serverURL string) error {
	accounts, err := load(dataDir)
	if err != nil {
		return err
	}

	out := make([]Account, 0, len(accounts))
	removed := false
	removedSelected := false
	for _, acc := range accounts {
		if acc.Type == TypeAuthlib && sameAuthServer(acc.AuthServer, serverURL) {
			removed = true
			if acc.Selected {
				removedSelected = true
			}
			continue
		}
		out = append(out, acc)
	}
	if !removed {
		return nil
	}

	if removedSelected {
		for i := range out {
			out[i].Selected = false
		}
		if len(out) > 0 {
			out[0].Selected = true
		}
	}
	return save(dataDir, out)
}

// Select 把指定 id 的账号设为唯一选中项。
// id 不存在时返回包装了 ErrAccountNotFound 的错误。
func Select(dataDir, id string) error {
	accounts, err := load(dataDir)
	if err != nil {
		return err
	}

	idx := indexOf(accounts, id)
	if idx < 0 {
		return fmt.Errorf("auth: 切换账号失败: %w: %s", ErrAccountNotFound, id)
	}

	for i := range accounts {
		accounts[i].Selected = i == idx
	}

	return save(dataDir, accounts)
}

// load 读出账号列表，文件不存在时返回空切片。
func load(dataDir string) ([]Account, error) {
	path := AccountsPath(dataDir)

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []Account{}, nil
		}
		return nil, fmt.Errorf("auth: 读取账号文件 %q 失败: %w", path, err)
	}

	var accounts []Account
	if err := json.Unmarshal(data, &accounts); err != nil {
		return nil, fmt.Errorf("auth: 解析账号文件 %q 失败: %w", path, err)
	}
	if accounts == nil {
		// 文件内容为 "null" 时 Unmarshal 会得到 nil，这里统一成空切片。
		accounts = []Account{}
	}

	for i := range accounts {
		// 旧文件里的账号没有 type 字段：按离线账号补齐。
		accounts[i].Type = normalizeType(accounts[i].Type)
	}
	keepFirstSelected(accounts)
	return accounts, nil
}

// normalizeType 规整账号类型：无法识别（含空串）时按离线账号处理。
func normalizeType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case TypeMicrosoft:
		return TypeMicrosoft
	case TypeAuthlib:
		return TypeAuthlib
	default:
		return TypeOffline
	}
}

// Find 按 id 取账号；找不到时返回包装了 ErrAccountNotFound 的错误。
func Find(dataDir, id string) (Account, error) {
	accounts, err := load(dataDir)
	if err != nil {
		return Account{}, err
	}
	idx := indexOf(accounts, strings.TrimSpace(id))
	if idx < 0 {
		return Account{}, fmt.Errorf("auth: 读取账号失败: %w: %s", ErrAccountNotFound, id)
	}
	return accounts[idx], nil
}

// Update 按 id 覆盖已有账号（找不到时追加到列表末尾），不改动选中状态。
//
// 用于登录令牌刷新：只更新令牌与过期时间，当前选中的账号仍然是原来那个。
func Update(dataDir string, acc Account) (Account, error) {
	acc.ID = strings.TrimSpace(acc.ID)
	if acc.ID == "" {
		return Account{}, errors.New("auth: 保存账号失败: 缺少账号 id")
	}
	acc.Type = normalizeType(acc.Type)
	acc.Name = strings.TrimSpace(acc.Name)

	accounts, err := load(dataDir)
	if err != nil {
		return Account{}, err
	}

	if idx := indexOf(accounts, acc.ID); idx >= 0 {
		acc.Selected = accounts[idx].Selected
		accounts[idx] = acc
	} else {
		acc.Selected = false
		accounts = append(accounts, acc)
	}
	if err := save(dataDir, accounts); err != nil {
		return Account{}, err
	}
	return acc, nil
}

// Upsert 保存账号并把它设为当前选中的唯一账号。
//
// 按 id 覆盖已有账号（重新登录同一账号只更新令牌），没有则追加；返回落盘后的账号。
func Upsert(dataDir string, acc Account) (Account, error) {
	acc.ID = strings.TrimSpace(acc.ID)
	if acc.ID == "" {
		return Account{}, errors.New("auth: 保存账号失败: 缺少账号 id")
	}
	acc.Type = normalizeType(acc.Type)
	acc.Name = strings.TrimSpace(acc.Name)

	accounts, err := load(dataDir)
	if err != nil {
		return Account{}, err
	}

	acc.Selected = true
	idx := indexOf(accounts, acc.ID)
	if idx < 0 {
		accounts = append(accounts, acc)
		idx = len(accounts) - 1
	} else {
		accounts[idx] = acc
	}
	for i := range accounts {
		accounts[i].Selected = i == idx
	}
	if err := save(dataDir, accounts); err != nil {
		return Account{}, err
	}
	return accounts[idx], nil
}

// save 以直接数组的形式把账号列表原子写入 <dataDir>/accounts.json。
func save(dataDir string, accounts []Account) error {
	if accounts == nil {
		accounts = []Account{}
	}

	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("auth: 创建账号目录 %q 失败: %w", dataDir, err)
	}

	data, err := json.MarshalIndent(accounts, "", "  ")
	if err != nil {
		return fmt.Errorf("auth: 序列化账号列表失败: %w", err)
	}
	data = append(data, '\n')

	if err := writeFileAtomic(AccountsPath(dataDir), data); err != nil {
		return err
	}
	return nil
}

// writeFileAtomic 用「同目录临时文件 + rename」写文件：rename 在同一分区上是原子的，
// 崩溃时目标文件要么是旧内容，要么是完整的新内容。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)

	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("auth: 创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()

	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}

	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("auth: 写入临时文件失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("auth: 刷盘失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("auth: 关闭临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("auth: 替换账号文件 %q 失败: %w", path, err)
	}
	return nil
}

// indexOf 按 id 找账号下标，找不到返回 -1。
func indexOf(accounts []Account, id string) int {
	for i, acc := range accounts {
		if acc.ID == id {
			return i
		}
	}
	return -1
}

// hasSelected 判断列表里是否已经有选中的账号。
func hasSelected(accounts []Account) bool {
	for _, acc := range accounts {
		if acc.Selected {
			return true
		}
	}
	return false
}

// keepFirstSelected 保证最多只有一个账号处于选中状态（保留列表里最先出现的那个），
// 用于修正被手工改过的 accounts.json。
func keepFirstSelected(accounts []Account) {
	seen := false
	for i := range accounts {
		if !accounts[i].Selected {
			continue
		}
		if seen {
			accounts[i].Selected = false
			continue
		}
		seen = true
	}
}
