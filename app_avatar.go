package main

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/avatar"
)

// avatarTimeout 是读取账号头像（查档案 + 下载皮肤）的超时。
const avatarTimeout = 20 * time.Second

// avatarClient 构造账号头像客户端：缓存放在 <dataDir>/cache/avatars，网络请求走网络代理设置。
func (a *App) avatarClient() *avatar.Client {
	httpClient := httpClientFor(a.GetSettings().Network)
	if a.avatarNewClient != nil {
		return a.avatarNewClient(httpClient)
	}
	return &avatar.Client{
		CacheDir: filepath.Join(a.dataDir, "cache", "avatars"),
		HTTP:     httpClient,
	}
}

// GetAccountAvatar 读取账号的 Minecraft 头像，返回 data:image/png;base64 形式的 data URI。
//
// 头像取自账号的会话服务器（微软账号走 Mojang 会话服务器，外置账号走认证服务器自己的
// 会话服务器）：下载皮肤后按 HMCL 的规则裁成 64×64 并缓存到 <dataDir>/cache/avatars。
// 离线账号、没有皮肤或取不到档案时返回中文错误，由界面退回名字首字母头像。
func (a *App) GetAccountAvatar(accountID string) (string, error) {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return "", errors.New("未指定账号")
	}
	account, err := auth.Find(a.dataDir, id)
	if err != nil {
		if errors.Is(err, auth.ErrAccountNotFound) {
			return "", errors.New("未找到账号")
		}
		return "", err
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), avatarTimeout)
	defer cancel()
	data, err := a.avatarClient().Avatar(ctx, account)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), nil
}
