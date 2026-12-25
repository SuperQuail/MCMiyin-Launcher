package auth

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// OfflineUUID 必须与 Java 侧
// UUID.nameUUIDFromBytes(("OfflinePlayer:" + name).getBytes(UTF_8))
// 完全一致。下面的期望值用独立脚本（crypto/md5 + 手工改 bit）算出来核对过。
func TestOfflineUUIDKnownValues(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"Notch", "b50ad385-829d-3141-a216-7e7d7539ba7f"},
		{"Steve", "5627dd98-e6be-3c21-b8a8-e92344183641"},
		{"Alex", "36532b5e-c442-3dbb-a24c-c7e55d0f979a"},
		{"jeb_", "a762f560-4fce-3236-812a-b80efff0b62b"},
		{"玩家一号", "563807d4-80f7-3b64-9ebb-4dbce5bc9f41"},
		{"", "fc5bc365-aedf-30a8-8b89-04e462e29bde"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := OfflineUUID(tc.name); got != tc.want {
				t.Errorf("OfflineUUID(%q) = %q，期望 %q", tc.name, got, tc.want)
			}
		})
	}
}

// referenceJavaOfflineUUID 是测试里独立写一遍的参考实现（走十六进制字符串 + 半字节
// 算术的路线，与 OfflineUUID 的字节切片路线不同），用来交叉核对。
func referenceJavaOfflineUUID(name string) string {
	const hexDigits = "0123456789abcdef"

	sum := md5.Sum([]byte("OfflinePlayer:" + name))
	h := hex.EncodeToString(sum[:])

	// 版本位：第 7 个字节（h[12:14]）的高半字节置为 3，低半字节原样保留；
	// 第三组一共 4 个十六进制字符 = 改写后的字节 6 加原样的字节 7。
	version := "3" + h[13:16]

	// variant 位：第 9 个字节（h[16:18]）的高 2 bit 置为 10，低半字节原样保留；
	// 第四组一共 4 个十六进制字符 = 改写后的字节 8 加原样的字节 9。
	hi := sum[8] >> 4
	variant := string(hexDigits[(hi&0x3)|0x8]) + h[17:20]

	return h[0:8] + "-" + h[8:12] + "-" + version + "-" + variant + "-" + h[20:32]
}

func TestOfflineUUIDMatchesReferenceImplementation(t *testing.T) {
	names := []string{
		"Notch", "Steve", "Alex", "jeb_", "Player", "a", "0123456789abcdef",
		"中文名", "名字带空格 的名字", "MiYin", "AAAAAAAAAAAAAAAA",
	}
	for _, name := range names {
		got := OfflineUUID(name)
		if want := referenceJavaOfflineUUID(name); got != want {
			t.Errorf("OfflineUUID(%q) = %q，参考实现给出 %q", name, got, want)
		}
	}
}

func TestOfflineUUIDFormat(t *testing.T) {
	for _, name := range []string{"Notch", "Steve", "玩家一号"} {
		got := OfflineUUID(name)
		if len(got) != 36 {
			t.Errorf("OfflineUUID(%q) = %q，长度 %d，期望 36", name, got, len(got))
		}
		if got != strings.ToLower(got) {
			t.Errorf("OfflineUUID(%q) = %q，应为小写", name, got)
		}
		parts := strings.Split(got, "-")
		wantLens := []int{8, 4, 4, 4, 12}
		if len(parts) != len(wantLens) {
			t.Fatalf("OfflineUUID(%q) = %q，分组数 %d，期望 %d", name, got, len(parts), len(wantLens))
		}
		for i, l := range wantLens {
			if len(parts[i]) != l {
				t.Errorf("OfflineUUID(%q) = %q，第 %d 组长度 %d，期望 %d", name, got, i+1, len(parts[i]), l)
			}
		}
		// 版本位：第三组首位必须是 3（MD5 版 UUID）。
		if parts[2][0] != '3' {
			t.Errorf("OfflineUUID(%q) = %q，版本位应为 3，得到 %c", name, got, parts[2][0])
		}
		// variant：第四组首位必须是 8/9/a/b。
		if !strings.ContainsRune("89ab", rune(parts[3][0])) {
			t.Errorf("OfflineUUID(%q) = %q，variant 位应为 8/9/a/b，得到 %c", name, got, parts[3][0])
		}
		if _, err := hex.DecodeString(strings.ReplaceAll(got, "-", "")); err != nil {
			t.Errorf("OfflineUUID(%q) = %q 不是合法十六进制: %v", name, got, err)
		}
	}
}

// 大小写不同的名字必须算出不同 UUID（Minecraft 的离线 UUID 是逐字节算的）。
func TestOfflineUUIDIsCaseSensitive(t *testing.T) {
	if OfflineUUID("Steve") == OfflineUUID("steve") {
		t.Error("OfflineUUID 应对大小写敏感")
	}
}

func TestListMissingFileReturnsEmptySlice(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "还没有的目录")

	got, err := List(dir)
	if err != nil {
		t.Fatalf("账号文件不存在时不该报错: %v", err)
	}
	if got == nil {
		t.Fatal("期望空切片而不是 nil")
	}
	if len(got) != 0 {
		t.Errorf("期望空列表，得到 %d 项", len(got))
	}
	// List 为只读操作，不应顺带创建目录。
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("List 不应创建目录，stat 结果: %v", err)
	}
}

func TestAddOfflineValidation(t *testing.T) {
	dir := t.TempDir()

	if _, err := AddOffline(dir, ""); !errors.Is(err, ErrEmptyName) {
		t.Errorf("空名字的错误 = %v，期望 ErrEmptyName", err)
	}
	if _, err := AddOffline(dir, "   \t\n "); !errors.Is(err, ErrEmptyName) {
		t.Errorf("纯空白名字的错误 = %v，期望 ErrEmptyName", err)
	}
	if _, err := AddOffline(dir, "12345678901234567"); !errors.Is(err, ErrNameTooLong) {
		t.Errorf("17 个字符的错误 = %v，期望 ErrNameTooLong", err)
	}
	// 16 个字符是上限，应该通过。
	if _, err := AddOffline(dir, "1234567890123456"); err != nil {
		t.Errorf("16 个字符应被接受，得到错误: %v", err)
	}
	// 长度按「字符」而不是字节数算：16 个非 ASCII 字符先按字符集拦下，17 个按长度拦下。
	if _, err := AddOffline(dir, strings.Repeat("字", 16)); !errors.Is(err, ErrNameCharset) {
		t.Errorf("16 个中文字符的错误 = %v，期望 ErrNameCharset", err)
	}
	if _, err := AddOffline(dir, strings.Repeat("字", 17)); !errors.Is(err, ErrNameTooLong) {
		t.Errorf("17 个中文字符的错误 = %v，期望 ErrNameTooLong", err)
	}
	// 字符集：只接受字母、数字与下划线。
	for _, bad := range []string{"Steve Jobs", "steve@test.com", "史蒂夫", "a-b", "名字1"} {
		if _, err := AddOffline(dir, bad); !errors.Is(err, ErrNameCharset) {
			t.Errorf("%q 的错误 = %v，期望 ErrNameCharset", bad, err)
		}
	}
	// 字母、数字与下划线混写应当通过。
	if _, err := AddOffline(dir, "Steve_2024"); err != nil {
		t.Errorf("合法玩家名应被接受，得到错误: %v", err)
	}

	// 失败的 Add 不能写坏文件：此时文件里应该只有成功的那两个账号。
	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 出错: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("账号数量 = %d，期望 2", len(accounts))
	}
}

func TestAddOfflineTrimsAndRejectsDuplicate(t *testing.T) {
	dir := t.TempDir()

	acc, err := AddOffline(dir, "  Steve  ")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	if acc.Name != "Steve" {
		t.Errorf("Name = %q，期望去空白后的 Steve", acc.Name)
	}

	// 同名（含大小写不同）都要拒绝。
	for _, dup := range []string{"Steve", "steve", "  STEVE "} {
		if _, err := AddOffline(dir, dup); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("重复添加 %q 的错误 = %v，期望 ErrDuplicateName", dup, err)
		}
	}

	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 出错: %v", err)
	}
	if len(accounts) != 1 {
		t.Errorf("重复添加后账号数量 = %d，期望 1", len(accounts))
	}
}

func TestAddOfflineFillsIDTypeAndUUID(t *testing.T) {
	dir := t.TempDir()

	acc, err := AddOffline(dir, "Notch")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}

	const wantUUID = "b50ad385-829d-3141-a216-7e7d7539ba7f"
	if acc.UUID != wantUUID {
		t.Errorf("UUID = %q，期望 %q", acc.UUID, wantUUID)
	}
	if acc.ID != wantUUID {
		t.Errorf("ID = %q，期望与离线 UUID 相同（%q）", acc.ID, wantUUID)
	}
	if acc.Type != "offline" {
		t.Errorf("Type = %q，期望 offline", acc.Type)
	}
	if acc.Name != "Notch" {
		t.Errorf("Name = %q，期望 Notch", acc.Name)
	}
	if !acc.Selected {
		t.Error("第一个账号应被自动设为选中")
	}
}

func TestAddOfflineAutoSelectsOnlyWhenNoneSelected(t *testing.T) {
	dir := t.TempDir()

	first, err := AddOffline(dir, "Steve")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	if !first.Selected {
		t.Error("第一个账号应自动选中")
	}

	second, err := AddOffline(dir, "Alex")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	if second.Selected {
		t.Error("已有选中账号时，新账号不该抢走选中状态")
	}

	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 出错: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("账号数量 = %d，期望 2", len(accounts))
	}
	if !accounts[0].Selected || accounts[1].Selected {
		t.Errorf("选中状态 = [%v, %v]，期望 [true, false]", accounts[0].Selected, accounts[1].Selected)
	}
}

// 选中状态被手工清空后，下一个新账号要补上选中。
func TestAddOfflineSelectsWhenNoSelectedInFile(t *testing.T) {
	dir := t.TempDir()
	writeAccountsRaw(t, dir, `[{"id":"x","type":"offline","name":"Steve","uuid":"x","selected":false}]`)

	acc, err := AddOffline(dir, "Alex")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	if !acc.Selected {
		t.Error("列表里没有选中账号时，新账号应自动选中")
	}
}

func TestSelect(t *testing.T) {
	dir := t.TempDir()

	steve, err := AddOffline(dir, "Steve")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	alex, err := AddOffline(dir, "Alex")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}

	if err := Select(dir, alex.ID); err != nil {
		t.Fatalf("Select 出错: %v", err)
	}

	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 出错: %v", err)
	}
	selected := 0
	for _, acc := range accounts {
		if acc.Selected {
			selected++
			if acc.ID != alex.ID {
				t.Errorf("选中的是 %q，期望 %q", acc.Name, alex.Name)
			}
		}
	}
	if selected != 1 {
		t.Errorf("选中账号数量 = %d，期望恰好 1", selected)
	}
	if accounts[0].ID != steve.ID {
		t.Errorf("切换选中不该改变列表顺序")
	}

	if err := Select(dir, "不存在的-id"); !errors.Is(err, ErrAccountNotFound) {
		t.Errorf("Select 不存在的 id 的错误 = %v，期望 ErrAccountNotFound", err)
	}
}

func TestRemove(t *testing.T) {
	dir := t.TempDir()

	steve, err := AddOffline(dir, "Steve")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	alex, err := AddOffline(dir, "Alex")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}

	// 删掉未选中的 Alex：选中状态应保持在 Steve 身上。
	if err := Remove(dir, alex.ID); err != nil {
		t.Fatalf("Remove 出错: %v", err)
	}
	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 出错: %v", err)
	}
	if len(accounts) != 1 || accounts[0].ID != steve.ID {
		t.Fatalf("删除后账号列表 = %+v，期望只剩 Steve", accounts)
	}
	if !accounts[0].Selected {
		t.Error("删掉未选中的账号不该影响选中状态")
	}

	if err := Remove(dir, alex.ID); !errors.Is(err, ErrAccountNotFound) {
		t.Errorf("删除不存在的账号的错误 = %v，期望 ErrAccountNotFound", err)
	}
}

func TestRemoveSelectedTransfersSelection(t *testing.T) {
	dir := t.TempDir()

	steve, err := AddOffline(dir, "Steve")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	alex, err := AddOffline(dir, "Alex")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	notch, err := AddOffline(dir, "Notch")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}

	// Steve 是当前选中项，删掉它之后选中状态应交给剩下的第一个账号（Alex）。
	if err := Remove(dir, steve.ID); err != nil {
		t.Fatalf("Remove 出错: %v", err)
	}

	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 出错: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("账号数量 = %d，期望 2", len(accounts))
	}
	if accounts[0].ID != alex.ID || accounts[1].ID != notch.ID {
		t.Fatalf("剩余账号 = [%s, %s]，期望 [Alex, Notch]", accounts[0].Name, accounts[1].Name)
	}
	if !accounts[0].Selected {
		t.Error("删掉选中账号后，剩下的第一个账号应接替选中")
	}
	if accounts[1].Selected {
		t.Error("只应有一个账号被选中")
	}
}

func TestRemoveLastAccountClearsSelection(t *testing.T) {
	dir := t.TempDir()

	steve, err := AddOffline(dir, "Steve")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	if err := Remove(dir, steve.ID); err != nil {
		t.Fatalf("Remove 出错: %v", err)
	}

	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 出错: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("删完最后一个账号后列表应为空，得到 %+v", accounts)
	}
	if accounts == nil {
		t.Error("期望空切片而不是 nil")
	}

	// 文件应该还在，内容是一个空数组。
	data, err := os.ReadFile(AccountsPath(dir))
	if err != nil {
		t.Fatalf("读账号文件失败: %v", err)
	}
	if strings.TrimSpace(string(data)) != "[]" {
		t.Errorf("账号文件内容 = %q，期望 []]", strings.TrimSpace(string(data)))
	}
}

func TestPersistenceRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")

	steve, err := AddOffline(dir, "Steve")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	alex, err := AddOffline(dir, "Alex")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	if err := Select(dir, alex.ID); err != nil {
		t.Fatalf("Select 出错: %v", err)
	}

	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 出错: %v", err)
	}

	want := []Account{
		{ID: steve.ID, Type: "offline", Name: "Steve", UUID: steve.UUID, Selected: false},
		{ID: alex.ID, Type: "offline", Name: "Alex", UUID: alex.UUID, Selected: true},
	}
	if !reflect.DeepEqual(accounts, want) {
		t.Errorf("往返结果不一致：\n got=%+v\nwant=%+v", accounts, want)
	}
}

// accounts.json 必须是「直接数组」，不是 {"accounts": [...]} 之类的包装。
func TestAccountsFileIsPlainJSONArray(t *testing.T) {
	dir := t.TempDir()

	if _, err := AddOffline(dir, "Steve"); err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	if _, err := AddOffline(dir, "Alex"); err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}

	data, err := os.ReadFile(AccountsPath(dir))
	if err != nil {
		t.Fatalf("读账号文件失败: %v", err)
	}
	text := strings.TrimSpace(string(data))
	if !strings.HasPrefix(text, "[") || !strings.HasSuffix(text, "]") {
		t.Fatalf("账号文件不是 JSON 数组:\n%s", text)
	}
	if !json.Valid(data) {
		t.Fatalf("账号文件不是合法 JSON:\n%s", text)
	}

	var raw []map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("按数组解析失败: %v", err)
	}
	if len(raw) != 2 {
		t.Fatalf("数组长度 = %d，期望 2", len(raw))
	}
	for _, key := range []string{"id", "type", "name", "uuid", "selected"} {
		if _, ok := raw[0][key]; !ok {
			t.Errorf("账号对象缺少字段 %q：%v", key, raw[0])
		}
	}
	// 期望是 2 空格缩进的可读 JSON。
	if !strings.Contains(text, "\n  {") {
		t.Errorf("期望缩进过的 JSON:\n%s", text)
	}
}

func TestSaveLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()

	if _, err := AddOffline(dir, "Steve"); err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	alex, err := AddOffline(dir, "Alex")
	if err != nil {
		t.Fatalf("AddOffline 出错: %v", err)
	}
	if err := Select(dir, alex.ID); err != nil {
		t.Fatalf("Select 出错: %v", err)
	}
	if err := Remove(dir, alex.ID); err != nil {
		t.Fatalf("Remove 出错: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir 出错: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "accounts.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("目录内容 = %v，期望只有 accounts.json（不残留临时文件）", names)
	}
}

func TestListRepairsMultipleSelected(t *testing.T) {
	dir := t.TempDir()
	writeAccountsRaw(t, dir, `[
	  {"id":"a","type":"offline","name":"Steve","uuid":"a","selected":true},
	  {"id":"b","type":"offline","name":"Alex","uuid":"b","selected":true}
	]`)

	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 出错: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("账号数量 = %d，期望 2", len(accounts))
	}
	if !accounts[0].Selected {
		t.Error("应保留列表里第一个选中项")
	}
	if accounts[1].Selected {
		t.Error("多余的选中项应被清掉")
	}
}

func TestListErrorsOnBrokenFile(t *testing.T) {
	dir := t.TempDir()
	writeAccountsRaw(t, dir, `[{"id":"a"`)

	got, err := List(dir)
	if err == nil {
		t.Fatal("损坏的账号文件应返回错误")
	}
	if got != nil {
		t.Errorf("出错时应返回 nil，得到 %#v", got)
	}
}

func TestListAcceptsNullFile(t *testing.T) {
	dir := t.TempDir()
	writeAccountsRaw(t, dir, `null`)

	got, err := List(dir)
	if err != nil {
		t.Fatalf("null 内容不该报错: %v", err)
	}
	if got == nil {
		t.Error("期望空切片而不是 nil")
	}
	if len(got) != 0 {
		t.Errorf("期望空列表，得到 %+v", got)
	}
}

// Account 的 JSON 字段名是对前端的契约，改动要谨慎。
func TestAccountJSONTags(t *testing.T) {
	want := map[string]string{
		"ID":             "id",
		"Type":           "type",
		"Name":           "name",
		"UUID":           "uuid",
		"Selected":       "selected",
		"AccessToken":    "access_token,omitempty",
		"RefreshToken":   "refresh_token,omitempty",
		"ExpiresAt":      "expires_at,omitempty",
		"AuthServer":     "auth_server,omitempty",
		"ClientToken":    "client_token,omitempty",
		"LoginName":      "login_name,omitempty",
		"UserProperties": "user_properties,omitempty",
		"Skin":           "skin,omitempty",
	}

	typ := reflect.TypeOf(Account{})
	if typ.NumField() != len(want) {
		t.Fatalf("Account 有 %d 个字段，期望 %d 个", typ.NumField(), len(want))
	}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if tag := f.Tag.Get("json"); tag != want[f.Name] {
			t.Errorf("Account.%s 的 json 标签 = %q，期望 %q", f.Name, tag, want[f.Name])
		}
	}
}

// 账号文件损坏时，所有写操作都要把错误抛出来，而不是当作空列表覆盖掉用户数据。
func TestWritesPropagateBrokenFileError(t *testing.T) {
	dir := t.TempDir()
	writeAccountsRaw(t, dir, `[{"id":"a"`)

	if _, err := AddOffline(dir, "Steve"); err == nil {
		t.Error("账号文件损坏时 AddOffline 应报错")
	}
	if err := Select(dir, "a"); err == nil {
		t.Error("账号文件损坏时 Select 应报错")
	}
	if err := Remove(dir, "a"); err == nil {
		t.Error("账号文件损坏时 Remove 应报错")
	}

	// 关键：坏文件必须原样留着，不能被空列表覆盖。
	data, err := os.ReadFile(AccountsPath(dir))
	if err != nil {
		t.Fatalf("读账号文件失败: %v", err)
	}
	if string(data) != `[{"id":"a"` {
		t.Errorf("账号文件被改写了：%q", string(data))
	}
}

func TestAddOfflineFailsWhenDataDirIsAFile(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.WriteFile(dataDir, []byte("我不是目录"), 0o644); err != nil {
		t.Fatalf("准备测试文件失败: %v", err)
	}

	if _, err := AddOffline(dataDir, "Steve"); err == nil {
		t.Fatal("dataDir 是文件时 AddOffline 应返回错误")
	}
}

// 目标路径被占成目录时 rename 会失败：要报错，并且不能残留临时文件。
func TestSaveFailsWhenAccountsFileIsDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(AccountsPath(dir), 0o755); err != nil {
		t.Fatalf("创建同名目录失败: %v", err)
	}

	if _, err := AddOffline(dir, "Steve"); err == nil {
		t.Fatal("accounts.json 是目录时 AddOffline 应返回错误")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir 出错: %v", err)
	}
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("失败后目录内容 = %v，期望只剩 accounts.json（临时文件应被清理）", names)
	}
}

// writeAccountsRaw 直接写原始内容，用于模拟手工改过的 accounts.json。
func writeAccountsRaw(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(AccountsPath(dir), []byte(content), 0o644); err != nil {
		t.Fatalf("写账号文件失败: %v", err)
	}
}
