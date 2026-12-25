package main

// 本文件是「账号皮肤 / 头像 / 内容分类与更新检查」的对齐补充绑定。
//
// 这里的绑定全部只做参数校验与转发，具体逻辑在 internal/auth、internal/avatar、
// internal/content 里。与现有 app.go / app_avatar.go 的绑定不冲突（方法名都是新的）。

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/auth"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/avatar"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/content"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/download"
)

// 对齐补充绑定的超时。
const (
	// skinRequestTimeout 是皮肤/头像相关请求的超时。
	skinRequestTimeout = 30 * time.Second
)

// AccountSkin 是账号皮肤信息（给界面渲染皮肤预览用）。
type AccountSkin struct {
	// Model 皮肤模型："wide" 或 "slim"。
	Model string `json:"model"`
	// Source 皮肤来源：sessionserver（会话服务器）/ local（本地文件）/
	// little_skin / custom_skin_loader_api / builtin（内置角色）/ default（默认皮肤）。
	Source string `json:"source"`
	// DataURI 皮肤 PNG 的 data URI；没有具体皮肤文件时为空（界面用默认皮肤）。
	DataURI string `json:"data_uri,omitempty"`
	// Offline 是否是离线账号的自定义皮肤设置。
	Offline bool `json:"offline"`
}

// GetAccountSkin 读取账号的皮肤原图（不是裁剪后的头像），供界面展示与皮肤上传预览。
//
// 微软账号与外置账号走各自会话服务器的档案纹理；离线账号走它的皮肤设置（本地图片 /
// 皮肤站 / 内置角色）。取不到时返回错误，界面用默认皮肤。
func (a *App) GetAccountSkin(accountID string) (AccountSkin, error) {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return AccountSkin{}, errors.New("未指定账号")
	}
	account, err := auth.Find(a.dataDir, id)
	if err != nil {
		if errors.Is(err, auth.ErrAccountNotFound) {
			return AccountSkin{}, errors.New("未找到账号")
		}
		return AccountSkin{}, err
	}

	ctx, cancel := context.WithTimeout(a.baseCtx(), skinRequestTimeout)
	defer cancel()

	if account.Type == auth.TypeOffline {
		if account.Skin == nil {
			return AccountSkin{Model: auth.SkinModelWide, Source: "default", Offline: true}, nil
		}
		client := a.authlibClient()
		data, model, err := client.OfflineSkinPNG(ctx, account, *account.Skin)
		switch {
		case errors.Is(err, auth.ErrDefaultSkin), errors.Is(err, auth.ErrBuiltinSkin):
			return AccountSkin{Model: model, Source: "default", Offline: true}, nil
		case err != nil:
			return AccountSkin{}, err
		}
		return AccountSkin{
			Model:   model,
			Source:  account.Skin.Source,
			DataURI: pngDataURI(data),
			Offline: true,
		}, nil
	}

	client := a.avatarClient()
	texture, err := client.AccountTexture(ctx, account)
	if err != nil {
		return AccountSkin{}, err
	}
	model := texture.Model
	if model == "" {
		model = auth.SkinModelWide
	}
	return AccountSkin{
		Model:   model,
		Source:  "sessionserver",
		DataURI: pngDataURI(texture.Data),
	}, nil
}

// GetAccountAvatarOrFallback 读取账号头像；取不到时用按 UUID 选的默认头像。
//
// 与 GetAccountAvatar 的区别：失败不报错，而是返回默认头像（对齐 HMCL
// TexturesLoader.skinBinding 的 uuidFallback）。离线账号同样按 UUID 给默认头像。
func (a *App) GetAccountAvatarOrFallback(accountID string) (string, error) {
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

	ctx, cancel := context.WithTimeout(a.baseCtx(), skinRequestTimeout)
	defer cancel()

	// 离线账号的自定义皮肤：本地图片或皮肤站取到的皮肤都要裁成头像。
	if account.Type == auth.TypeOffline && account.Skin != nil {
		client := a.authlibClient()
		data, _, err := client.OfflineSkinPNG(ctx, account, *account.Skin)
		if err == nil && len(data) > 0 {
			if png, err := avatar.AvatarFromSkinPNG(data); err == nil {
				return pngDataURI(png), nil
			}
		}
	}

	if data, err := a.avatarClient().Avatar(ctx, account); err == nil && len(data) > 0 {
		return pngDataURI(data), nil
	}
	fallback, err := avatar.DefaultAvatar(account.UUID)
	if err != nil {
		return "", err
	}
	return pngDataURI(fallback), nil
}

// SetOfflineSkin 设置离线账号的皮肤（对齐 HMCL 的离线账号皮肤面板）。
//
// skin.Source 取值：default / steve / alex / local / little_skin / custom_skin_loader_api。
// 选本地图片时会把文件复制进 <dataDir>/skins 再保存，避免原文件被删后皮肤丢失。
func (a *App) SetOfflineSkin(accountID string, skin auth.OfflineSkin) (auth.Account, error) {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return auth.Account{}, errors.New("未指定账号")
	}
	if skin.Source == auth.SkinSourceLocal {
		path := strings.TrimSpace(skin.SkinPath)
		if path == "" {
			return auth.Account{}, errors.New("请选择本地皮肤图片文件")
		}
		copied, err := auth.CopySkinToDataDir(a.dataDir, path)
		if err != nil {
			return auth.Account{}, err
		}
		skin.SkinPath = copied
	}
	return auth.SetOfflineSkin(a.dataDir, id, skin)
}

// ClearOfflineSkin 清除离线账号的自定义皮肤设置（回到默认皮肤）。
func (a *App) ClearOfflineSkin(accountID string) (auth.Account, error) {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return auth.Account{}, errors.New("未指定账号")
	}
	return auth.ClearOfflineSkin(a.dataDir, id)
}

// UploadAccountSkin 把皮肤 PNG 上传到账号所在服务器（对齐 HMCL 的皮肤上传）。
//
// 微软账号 POST 到 api.minecraftservices.com 的 skins 接口；外置账号 PUT 到认证
// 服务器的 api/user/profile/<uuid>/skin。model 为空时由皮肤本身判断（纤细 / 宽型）。
// 离线账号不上传，改用 SetOfflineSkin。
func (a *App) UploadAccountSkin(accountID, skinPath, model string) error {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return errors.New("未指定账号")
	}
	account, err := auth.Find(a.dataDir, id)
	if err != nil {
		if errors.Is(err, auth.ErrAccountNotFound) {
			return errors.New("未找到账号")
		}
		return err
	}
	if strings.TrimSpace(skinPath) == "" {
		return errors.New("请选择皮肤图片文件")
	}

	// model 为空时用皮肤图片本身的判断结果（对齐 HMCL 上传前的 NormalizedSkin.isSlim）。
	resolvedModel := auth.SkinModel(model)
	if strings.TrimSpace(model) == "" {
		info, err := skinModelFromFile(skinPath)
		if err != nil {
			return err
		}
		resolvedModel = auth.SkinModelWide
		if info.Slim {
			resolvedModel = auth.SkinModelSlim
		}
	}

	switch account.Type {
	case auth.TypeMicrosoft:
		updated, err := a.ensureMicrosoftToken(account)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(a.baseCtx(), skinRequestTimeout)
		defer cancel()
		return a.microsoftClient().UploadMicrosoftSkin(ctx, updated.AccessToken, skinPath, resolvedModel)

	case auth.TypeAuthlib:
		updated, err := a.ensureAuthlibToken(account)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(a.baseCtx(), skinRequestTimeout)
		defer cancel()
		return a.authlibClient().UploadSkin(ctx, updated.AuthServer, updated.AccessToken, updated.UUID, skinPath, resolvedModel)

	default:
		return errors.New("离线账号请使用离线皮肤设置（本地图片 / 皮肤站），不支持向服务器上传皮肤")
	}
}

// CanUploadAccountSkin 判断账号能否上传皮肤。
//
// 微软账号总是可以；外置账号看认证服务器档案属性里的 uploadableTextures 是否含
// skin（对齐 HMCL AuthlibInjectorAccount.getUploadableTextures）；离线账号不能上传。
func (a *App) CanUploadAccountSkin(accountID string) (bool, error) {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return false, errors.New("未指定账号")
	}
	account, err := auth.Find(a.dataDir, id)
	if err != nil {
		if errors.Is(err, auth.ErrAccountNotFound) {
			return false, errors.New("未找到账号")
		}
		return false, err
	}
	switch account.Type {
	case auth.TypeMicrosoft:
		return true, nil
	case auth.TypeAuthlib:
		if strings.TrimSpace(account.AuthServer) == "" || strings.TrimSpace(account.UUID) == "" {
			return false, nil
		}
		ctx, cancel := context.WithTimeout(a.baseCtx(), skinRequestTimeout)
		defer cancel()
		return a.authlibClient().CanUploadSkin(ctx, account.AuthServer, account.UUID), nil
	default:
		return false, nil
	}
}

// ListContentCategories 返回某个来源某个内容类型的筛选分类（Modrinth 标签 / CurseForge 分类）。
func (a *App) ListContentCategories(req content.CategoriesRequest) ([]content.Category, error) {
	client, err := a.contentClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()
	categories, err := client.Categories(ctx, req)
	if err != nil {
		return nil, err
	}
	if categories == nil {
		categories = []content.Category{}
	}
	return categories, nil
}

// GetContentProject 查询一个远程项目的详情（正文、支持的版本与加载器）。
func (a *App) GetContentProject(source, kind, projectID string) (content.ProjectDetail, error) {
	client, err := a.contentClient()
	if err != nil {
		return content.ProjectDetail{}, err
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), authRequestTimeout)
	defer cancel()
	return client.Project(ctx, source, kind, projectID)
}

// CheckInstanceContentUpdates 检查实例内容目录里本地文件在远程来源上的可用更新。
//
// 对齐 HMCL 的「检查更新」：模组同时按 Modrinth 的 sha1 反查与 CurseForge 的
// 文件指纹匹配，资源包等只有 Modrinth 路径；按实例的游戏版本与加载器找更新的版本。
// 同一文件名只保留一条结果（先出现的来源优先）。dir 走实例内容目录（按版本隔离设置解析）。
func (a *App) CheckInstanceContentUpdates(instanceID, kind string, releaseOnly bool) ([]content.LocalFileUpdate, error) {
	client, err := a.contentClient()
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(instanceID)
	if id == "" {
		return nil, errors.New("未指定实例")
	}
	dir, err := a.instanceManager().ContentDir(id, kind)
	if err != nil {
		return nil, err
	}

	gameVersion, loader := a.instanceGameVersionAndLoader(id)
	ctx, cancel := context.WithTimeout(a.baseCtx(), 2*time.Minute)
	defer cancel()

	sources := []string{content.SourceModrinth}
	if strings.EqualFold(strings.TrimSpace(kind), "mod") {
		sources = append(sources, content.SourceCurseForge)
	}

	out := make([]content.LocalFileUpdate, 0, 4)
	seen := make(map[string]bool, 4)
	var firstErr error
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			break
		}
		updates, err := client.CheckLocalFileUpdates(ctx, content.UpdateCheckRequest{
			Source:      source,
			Kind:        kind,
			Dir:         dir,
			GameVersion: gameVersion,
			Loader:      loader,
			ReleaseOnly: releaseOnly,
		})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, update := range updates {
			key := strings.ToLower(strings.TrimSpace(update.FileName))
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, update)
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// SetContentMirrors 打开或关闭远程内容的国内镜像（mcimirror）。
func (a *App) SetContentMirrors(enabled bool) error {
	client, err := a.contentClient()
	if err != nil {
		return err
	}
	client.SetMirrors(enabled)
	return nil
}

// DownloadCacheInfo 是下载缓存目录的信息（对齐 HMCL 下载设置页的缓存展示）。
type DownloadCacheInfo struct {
	// Dir 缓存目录的绝对路径。
	Dir string `json:"dir"`
	// SizeBytes 缓存目录占用的字节数。
	SizeBytes int64 `json:"size_bytes"`
	// Files 缓存目录里的文件数。
	Files int `json:"files"`
}

// GetDownloadCacheInfo 返回下载缓存目录（<dataDir>/cache）的路径、占用与文件数。
func (a *App) GetDownloadCacheInfo() (DownloadCacheInfo, error) {
	dir := strings.TrimSpace(a.downloadCacheDir())
	if dir == "" {
		dir = filepath.Join(a.dataDir, "cache")
	}
	info := DownloadCacheInfo{Dir: dir}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return info, nil
		}
		return DownloadCacheInfo{}, err
	}
	for _, entry := range entries {
		full := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			_ = filepath.WalkDir(full, func(path string, d os.DirEntry, walkErr error) error {
				if walkErr != nil || d.IsDir() {
					return nil
				}
				if file, err := d.Info(); err == nil {
					info.SizeBytes += file.Size()
					info.Files++
				}
				return nil
			})
			continue
		}
		if file, err := entry.Info(); err == nil {
			info.SizeBytes += file.Size()
			info.Files++
		}
	}
	return info, nil
}

// ClearDownloadCache 清空下载缓存（对齐 HMCL 下载设置页的「清除缓存目录」）。
//
// 缓存目录固定是 <dataDir>/cache（与 initDownloadCache 配置的缺省仓库同一个目录），
// 因此这里直接按目录配置并清空，不依赖全局缺省仓库是否已经初始化。
func (a *App) ClearDownloadCache() error {
	dir := strings.TrimSpace(a.downloadCacheDir())
	if dir == "" {
		return errors.New("数据目录尚未就绪")
	}
	repo := download.ConfigureCache(dir)
	if repo == nil {
		return errors.New("下载缓存尚未就绪")
	}
	if dl := a.downloaderInstance(); dl != nil && dl.Cache() != repo {
		dl.SetCache(repo)
	}
	return repo.Clean()
}

// pngDataURI 把 PNG 字节包成 data URI。
func pngDataURI(data []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

// instanceGameVersionAndLoader 从实例详情取游戏版本与加载器（供更新检查过滤）。
//
// 取不到时返回空串（更新检查就不按版本过滤）。加载器取版本链上识别出的第一个
// （子版本在前），unsupported 的加载器（optifine 等）按空处理——它们的模组在
// Modrinth 上没有对应加载器标签。
func (a *App) instanceGameVersionAndLoader(instanceID string) (gameVersion, loader string) {
	detail, err := a.instanceManager().Detail(instanceID)
	if err != nil {
		return "", ""
	}
	version := strings.TrimSpace(detail.Instance.Version)
	loader = strings.ToLower(strings.TrimSpace(detail.Instance.Loader))
	if loader == "vanilla" || loader == "optifine" || loader == "cleanroom" {
		loader = ""
	}
	return version, loader
}

// skinModelFromFile 读取皮肤文件并判断它是不是纤细模型（用于上传时自动选模型）。
func skinModelFromFile(path string) (auth.SkinInfo, error) {
	data, err := os.ReadFile(strings.TrimSpace(path))
	if err != nil {
		return auth.SkinInfo{}, err
	}
	return auth.SkinInfoFromPNG(data)
}
