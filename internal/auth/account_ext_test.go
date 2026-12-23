package auth

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestUpsertSelectsAccount 断言 Upsert 覆盖同 id 账号并把它设为唯一选中项。
func TestUpsertSelectsAccount(t *testing.T) {
	dir := t.TempDir()
	if _, err := AddOffline(dir, "Steve"); err != nil {
		t.Fatalf("AddOffline 失败: %v", err)
	}

	ms := Account{
		ID:           "069a79f444e94726a5befca90e38aaf5",
		Type:         TypeMicrosoft,
		Name:         "Alex",
		UUID:         "069a79f444e94726a5befca90e38aaf5",
		AccessToken:  "mc-token",
		RefreshToken: "ms-refresh",
		ExpiresAt:    1700000000000,
	}
	saved, err := Upsert(dir, ms)
	if err != nil {
		t.Fatalf("Upsert 失败: %v", err)
	}
	if !saved.Selected {
		t.Error("Upsert 保存的账号应被选中")
	}

	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("应有 2 个账号，实际 %d 个", len(accounts))
	}
	selected := 0
	for _, acc := range accounts {
		if acc.Selected {
			selected++
			if acc.ID != ms.ID {
				t.Errorf("选中的应是新账号，实际 %s", acc.ID)
			}
		}
	}
	if selected != 1 {
		t.Errorf("只能有一个选中账号，实际 %d 个", selected)
	}

	// 重新登录同一账号：覆盖而不是新增，令牌更新。
	ms.AccessToken = "mc-token-2"
	if _, err := Upsert(dir, ms); err != nil {
		t.Fatalf("第二次 Upsert 失败: %v", err)
	}
	accounts, _ = List(dir)
	if len(accounts) != 2 {
		t.Errorf("同 id 账号应覆盖，实际 %d 个账号", len(accounts))
	}
	found, err := Find(dir, ms.ID)
	if err != nil {
		t.Fatalf("Find 失败: %v", err)
	}
	if found.AccessToken != "mc-token-2" {
		t.Errorf("令牌未更新: %+v", found)
	}
}

// TestUpdateKeepsSelection 断言 Update 只更新内容，不改变选中状态。
func TestUpdateKeepsSelection(t *testing.T) {
	dir := t.TempDir()
	offline, err := AddOffline(dir, "Steve")
	if err != nil {
		t.Fatalf("AddOffline 失败: %v", err)
	}

	ms := Account{
		ID:          "microsoft-id",
		Type:        TypeMicrosoft,
		Name:        "Alex",
		UUID:        "microsoft-id",
		AccessToken: "old",
	}
	if _, err := Update(dir, ms); err != nil {
		t.Fatalf("Update 失败: %v", err)
	}

	accounts, _ := List(dir)
	if len(accounts) != 2 {
		t.Fatalf("应有 2 个账号，实际 %d 个", len(accounts))
	}
	for _, acc := range accounts {
		if acc.ID == ms.ID && acc.Selected {
			t.Error("Update 新增账号不应抢走选中状态")
		}
		if acc.ID == offline.ID && !acc.Selected {
			t.Error("原选中账号应保持选中")
		}
	}

	ms.AccessToken = "new"
	if _, err := Update(dir, ms); err != nil {
		t.Fatalf("第二次 Update 失败: %v", err)
	}
	found, err := Find(dir, ms.ID)
	if err != nil {
		t.Fatalf("Find 失败: %v", err)
	}
	if found.AccessToken != "new" {
		t.Errorf("令牌未更新: %+v", found)
	}
}

// TestLoadNormalizesLegacyAccounts 断言旧账号文件（没有 type 字段）按离线账号读取。
func TestLoadNormalizesLegacyAccounts(t *testing.T) {
	dir := t.TempDir()
	legacy := `[{"id":"b50ad385-829d-3141-a216-7e7d7539ba7f","name":"Notch","uuid":"b50ad385-829d-3141-a216-7e7d7539ba7f","selected":true}]`
	if err := os.WriteFile(AccountsPath(dir), []byte(legacy), 0o644); err != nil {
		t.Fatalf("写账号文件失败: %v", err)
	}

	accounts, err := List(dir)
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if len(accounts) != 1 || accounts[0].Type != TypeOffline {
		t.Fatalf("旧账号应按离线账号读取: %+v", accounts)
	}
}

// TestAccountOmitsEmptyTokens 断言离线账号落盘时不写出空令牌字段。
func TestAccountOmitsEmptyTokens(t *testing.T) {
	dir := t.TempDir()
	if _, err := AddOffline(dir, "Steve"); err != nil {
		t.Fatalf("AddOffline 失败: %v", err)
	}
	data, err := os.ReadFile(AccountsPath(dir))
	if err != nil {
		t.Fatalf("读账号文件失败: %v", err)
	}
	text := string(data)
	for _, field := range []string{"access_token", "refresh_token", "expires_at", "auth_server", "client_token"} {
		if strings.Contains(text, field) {
			t.Errorf("离线账号不应写出 %s 字段: %s", field, text)
		}
	}

	// 账号结构里的令牌字段在 JSON 往返后保持不变。
	ms := Account{ID: "id", Type: TypeAuthlib, Name: "Alex", UUID: "uuid", AccessToken: "a", ClientToken: "c", AuthServer: "https://a.test/"}
	raw, err := json.Marshal(ms)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var back Account
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if back.AuthServer != ms.AuthServer || back.ClientToken != ms.ClientToken || back.AccessToken != ms.AccessToken {
		t.Errorf("往返后字段不一致: %+v", back)
	}
}
