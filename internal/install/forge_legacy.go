package install

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// forgeLegacyProfile 是旧版 Forge 安装器的 install_profile.json：
// 形如 { "install": {...}, "versionInfo": {...} }，没有 spec 字段。
type forgeLegacyProfile struct {
	Install struct {
		Path        string `json:"path"`
		FilePath    string `json:"filePath"`
		Minecraft   string `json:"minecraft"`
		ProfileName string `json:"profileName"`
	} `json:"install"`
	VersionInfo json.RawMessage `json:"versionInfo"`
}

// installLegacyForgeInstaller 处理旧格式 Forge 安装器（1.7.10、1.12.2 等）：
// 不需要执行安装器，直接解出通用包并写入 versionInfo（对齐 HMCL ForgeOldInstallTask）。
//
// 返回值 handled 为 false 表示安装器不是旧格式，调用方继续走 CLI 安装流程。
func (i *Installer) installLegacyForgeInstaller(ctx context.Context, p *progressEmitter, req InstallGameRequest, instanceID, jarPath string) (bool, error) {
	profile, ok, err := readForgeLegacyProfile(jarPath)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	label := loaderLabel(req.normalizedLoader())

	path := strings.TrimSpace(profile.Install.Path)
	filePath := strings.TrimSpace(profile.Install.FilePath)
	if path == "" || filePath == "" {
		return true, errors.New("install: 旧版 Forge 安装器缺少 install.path 或 install.filePath")
	}
	libRel := mavenPath(path)
	if libRel == "" {
		return true, fmt.Errorf("install: 旧版 Forge 通用包坐标 %q 无法解析", path)
	}
	librariesDir := filepath.Join(i.GameDir, "libraries")
	libDest, err := resolveUnder(librariesDir, libRel)
	if err != nil {
		return true, fmt.Errorf("install: 旧版 Forge 通用包路径非法: %w", err)
	}
	if err := extractInstallerEntry(jarPath, filePath, libDest); err != nil {
		return true, fmt.Errorf("install: 解出 %s 通用包失败: %w", label, err)
	}

	// 实例版本 JSON：沿用 versionInfo，改写 id 与继承的游戏版本。
	version := strings.TrimSpace(req.Version)
	if version == "" {
		version = strings.TrimSpace(profile.Install.Minecraft)
	}
	instanceJSON, err := forgeLegacyInstanceJSON(profile.VersionInfo, instanceID, version)
	if err != nil {
		return true, err
	}
	dir := filepath.Join(i.GameDir, "versions", instanceID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return true, fmt.Errorf("install: 创建实例目录失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, instanceID+".json"), instanceJSON, 0o644); err != nil {
		return true, fmt.Errorf("install: 写入实例版本描述失败: %w", err)
	}

	// 安装 versionInfo 声明的依赖库。
	var v versionJSON
	if err := json.Unmarshal(profile.VersionInfo, &v); err != nil {
		return true, fmt.Errorf("install: 解析 %s 版本描述失败: %w", label, err)
	}
	targetRel := strings.Trim(filepath.ToSlash(libRel), "/")
	libs := make([]library, 0, len(v.Libraries))
	for _, lib := range v.Libraries {
		if strings.Trim(filepath.ToSlash(mavenPath(lib.Name)), "/") == targetRel {
			// 通用包已经解出到本地。
			continue
		}
		libs = append(libs, lib)
	}
	plan, err := i.libraryPlan(versionJSON{Libraries: libs})
	if err != nil {
		return true, err
	}
	if len(plan) > 0 {
		total := int64(len(plan))
		for _, item := range plan {
			p.addTotal(item.dest, item.size)
		}
		if err := downloadAll(ctx, plan, func(ctx context.Context, _ int, item libraryDownload) error {
			if err := i.fetchWithFallback(ctx, item.url, item.dest, item.sha1, p.progress(nil)); err != nil {
				return fmt.Errorf("install: 下载 %s 依赖库 %s 失败: %w", label, item.lib.Name, err)
			}
			p.advance(StageLoader, "下载 "+label+" 依赖库", total)
			return nil
		}); err != nil {
			return true, err
		}
		p.emit(StageLoader, fmt.Sprintf("下载 %s 依赖库 %d/%d", label, total, total), total, total)
	}
	return true, nil
}

// readForgeLegacyProfile 读取并识别旧格式 Forge 安装器。
//
// 第三个返回值是识别结果：false 表示没有 install_profile.json 或属于新版格式（spec）。
func readForgeLegacyProfile(jarPath string) (forgeLegacyProfile, bool, error) {
	var profile forgeLegacyProfile
	zr, err := zip.OpenReader(jarPath)
	if err != nil {
		return profile, false, nil
	}
	defer zr.Close()
	var data []byte
	for _, file := range zr.File {
		if file.Name == "install_profile.json" {
			rc, err := file.Open()
			if err != nil {
				return profile, false, fmt.Errorf("install: 读取 Forge 安装器配置失败: %w", err)
			}
			data, err = io.ReadAll(io.LimitReader(rc, 16<<20))
			rc.Close()
			if err != nil {
				return profile, false, fmt.Errorf("install: 读取 Forge 安装器配置失败: %w", err)
			}
			break
		}
	}
	if len(data) == 0 {
		return profile, false, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return profile, false, nil
	}
	if _, hasSpec := fields["spec"]; hasSpec {
		return profile, false, nil
	}
	rawVersion, hasVersion := fields["versionInfo"]
	if !hasVersion {
		return profile, false, nil
	}
	if err := json.Unmarshal(data, &profile); err != nil {
		return profile, false, fmt.Errorf("install: 解析 Forge 安装器配置失败: %w", err)
	}
	profile.VersionInfo = rawVersion
	return profile, true, nil
}

// forgeLegacyInstanceJSON 把 versionInfo 改写成实例版本描述：id 与 inheritsFrom 按实例设置。
func forgeLegacyInstanceJSON(versionInfo []byte, instanceID, baseVersion string) ([]byte, error) {
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(versionInfo, &fields); err != nil {
		return nil, fmt.Errorf("install: 解析 Forge 版本描述失败: %w", err)
	}
	idJSON, err := json.Marshal(instanceID)
	if err != nil {
		return nil, err
	}
	baseJSON, err := json.Marshal(baseVersion)
	if err != nil {
		return nil, err
	}
	fields["id"] = idJSON
	fields["inheritsFrom"] = baseJSON
	data, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("install: 写入 Forge 版本描述失败: %w", err)
	}
	return append(data, '\n'), nil
}

// extractInstallerEntry 把安装器 zip 里的一个条目解到指定路径（覆盖写入）。
func extractInstallerEntry(zipPath, entryName, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	want := strings.TrimLeft(strings.ReplaceAll(entryName, "\\", "/"), "/")
	for _, file := range zr.File {
		if strings.TrimLeft(strings.ReplaceAll(file.Name, "\\", "/"), "/") != want {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		rc, err := file.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(dest)
		if err != nil {
			rc.Close()
			return err
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			rc.Close()
			return err
		}
		if err := out.Close(); err != nil {
			rc.Close()
			return err
		}
		rc.Close()
		return nil
	}
	return fmt.Errorf("安装器内缺少条目 %s", entryName)
}
