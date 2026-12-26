package game

import (
	"archive/zip"
	"encoding/binary"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
)

// 这一组实现客户端 jar 的 Minecraft 版本探测（对齐 HMCL JarVersionDetector）：
// 先读 jar 根目录的 version.json，旧版客户端没有该文件时再从 Minecraft.class
// 的字符串常量里取版本，最后才让调用方退回版本 JSON 的继承链。
//
// 不能只依赖版本 JSON 的 id：重命名原版实例会把 id 同步成新名称，沿用 id
// 会让副标题变成实例名而不是真实的游戏版本。

const (
	jarVersionJSONEntry    = "version.json"
	minecraftClassEntry    = "net/minecraft/client/Minecraft.class"
	minecraftServerEntry   = "net/minecraft/server/MinecraftServer.class"
	javaClassMagic         = 0xCAFEBABE
	classVersionPrefix     = "Minecraft Minecraft "
	serverLagWarningPrefix = "Can't keep up!"

	// 限制单个条目的读取上限，避免异常 jar 的解压炸弹拖垮扫描。
	maxVersionJSONBytes = 1 << 20
	maxClassFileBytes   = 32 << 20
)

// detectGameVersion 返回实例的游戏版本号。
//
// 优先从实际使用的客户端 jar 识别（HMCL 的做法），识别失败时退回继承链最底层
// 的版本 id / game patch，最后退回实例目录名，保证空实例也有可展示的取值。
func detectGameVersion(versionsDir, instanceID string, chain []versionFile) string {
	if jar := instanceClientJar(versionsDir, instanceID, chain); jar != "" {
		if version := detectJarGameVersion(jar); version != "" {
			return version
		}
	}
	return firstNonEmpty(rootVersionID(chain), instanceID)
}

// instanceClientJar 找出实例实际使用的客户端 jar；找不到时返回空串。
//
// 候选顺序与启动时的 resolveClientJar 一致：版本描述里的 jar 字段、实例自身
// 的 <实例名>.jar、继承链根版本的 <根版本>.jar。
func instanceClientJar(versionsDir, instanceID string, chain []versionFile) string {
	candidates := make([]string, 0, 3)
	for _, vf := range chain {
		if jar := strings.TrimSpace(vf.Jar); jar != "" && ValidInstanceID(jar) {
			candidates = append(candidates, jar)
			break
		}
	}
	if ValidInstanceID(instanceID) {
		candidates = append(candidates, instanceID)
	}
	if root := rootVersionID(chain); root != "" && root != instanceID && ValidInstanceID(root) {
		candidates = append(candidates, root)
	}

	seen := make(map[string]bool, len(candidates))
	for _, id := range candidates {
		if seen[id] {
			continue
		}
		seen[id] = true
		path := filepath.Join(versionsDir, id, id+jarExt)
		if isRegularFile(path) {
			return path
		}
	}
	return ""
}

// detectJarGameVersion 从客户端 jar 提取 Minecraft 版本号；识别不出时返回空串。
//
// 顺序对齐 HMCL：version.json 的 id → Minecraft.class 的
// "Minecraft Minecraft <版本>" 字符串 → MinecraftServer.class 的版本字符串。
func detectJarGameVersion(path string) string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return ""
	}
	defer zr.Close()

	if entry := zipEntry(zr.File, jarVersionJSONEntry); entry != nil {
		if data, err := readZipEntry(entry, maxVersionJSONBytes); err == nil {
			if version := versionFromVersionJSON(data); version != "" {
				return version
			}
		}
	}

	if entry := zipEntry(zr.File, minecraftClassEntry); entry != nil {
		if data, err := readZipEntry(entry, maxClassFileBytes); err == nil {
			if version := minecraftClassVersion(data); version != "" {
				return version
			}
		}
	}

	if entry := zipEntry(zr.File, minecraftServerEntry); entry != nil {
		if data, err := readZipEntry(entry, maxClassFileBytes); err == nil {
			return minecraftServerVersion(data)
		}
	}
	return ""
}

// zipEntry 按名称找 jar 条目。
func zipEntry(files []*zip.File, name string) *zip.File {
	for _, file := range files {
		if file.Name == name {
			return file
		}
	}
	return nil
}

// readZipEntry 读取一个 jar 条目，最多 limit 字节。
func readZipEntry(file *zip.File, limit int64) ([]byte, error) {
	if file.UncompressedSize64 > uint64(limit) {
		return nil, io.ErrShortBuffer
	}
	rc, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limit))
}

// versionFromVersionJSON 从 jar 内 version.json 的 id 取版本号。
//
// 与 HMCL 一致，id 里带 " / " 后缀时只取前半段（如 "1.20.4 / 1.20.4"）。
func versionFromVersionJSON(data []byte) string {
	var doc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return ""
	}
	version := strings.TrimSpace(doc.ID)
	if idx := strings.Index(version, " / "); idx >= 0 {
		version = strings.TrimSpace(version[:idx])
	}
	return version
}

// minecraftClassVersion 从客户端的 Minecraft.class 常量池取版本号。
//
// 旧版客户端把 "Minecraft Minecraft <版本>" 写在字符串常量里；Beta / Alpha 的
// 前缀按 HMCL 的规则改写成 b / a 记法。RC1 / RC2 无法区分具体版本，返回空串。
func minecraftClassVersion(data []byte) string {
	for _, constant := range classStringConstants(data) {
		if !strings.HasPrefix(constant, classVersionPrefix) {
			continue
		}
		version := strings.TrimSpace(strings.TrimPrefix(constant, classVersionPrefix))
		switch {
		case version == "" || version == "RC1" || version == "RC2":
			return ""
		case strings.HasPrefix(version, "Beta "):
			return "b" + strings.TrimPrefix(version, "Beta ")
		case strings.HasPrefix(version, "Alpha v"):
			return "a" + strings.TrimPrefix(version, "Alpha v")
		default:
			return version
		}
	}
	return ""
}

// minecraftServerVersion 从服务端 MinecraftServer.class 常量池取版本号。
//
// 对齐 HMCL：先找 "Can't keep up!" 字符串，再向前找第一个含数字的字符串。
func minecraftServerVersion(data []byte) string {
	constants := classStringConstants(data)
	warning := -1
	for i, value := range constants {
		if strings.HasPrefix(value, serverLagWarningPrefix) {
			warning = i
			break
		}
	}
	if warning < 0 {
		return ""
	}
	for i := warning - 1; i >= 0; i-- {
		if strings.ContainsAny(constants[i], "0123456789") {
			return strings.TrimSpace(constants[i])
		}
	}
	return ""
}

// classStringConstants 解析 Java class 文件的常量池，按顺序返回所有
// CONSTANT_Utf8 字符串。解析失败或不是 class 文件时返回 nil。
func classStringConstants(data []byte) []string {
	if len(data) < 10 || binary.BigEndian.Uint32(data[:4]) != javaClassMagic {
		return nil
	}
	count := int(binary.BigEndian.Uint16(data[8:10]))
	pos := 10
	constants := make([]string, 0, 64)
	for index := 1; index < count; index++ {
		if pos >= len(data) {
			return nil
		}
		tag := data[pos]
		pos++
		switch tag {
		case 1: // CONSTANT_Utf8
			if pos+2 > len(data) {
				return nil
			}
			length := int(binary.BigEndian.Uint16(data[pos : pos+2]))
			pos += 2
			if length < 0 || pos+length > len(data) {
				return nil
			}
			constants = append(constants, string(data[pos:pos+length]))
			pos += length
		case 3, 4: // Integer / Float
			pos += 4
		case 5, 6: // Long / Double，占两个常量池槽位
			pos += 8
			index++
		case 7, 8, 16, 19, 20: // Class / String / MethodType / Module / Package
			pos += 2
		case 9, 10, 11, 12, 17, 18: // Fieldref / Methodref / ... / InvokeDynamic
			pos += 4
		case 15: // MethodHandle
			pos += 3
		default:
			return nil
		}
		if pos > len(data) {
			return nil
		}
	}
	return constants
}
