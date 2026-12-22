package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// resolveUnder 把 Maven / 资源相对路径拼到 root 之下，并拒绝绝对路径与
// 「..」穿越（版本 JSON 与资源索引都来自网络，不能无条件信任）。
//
// 返回的是本地文件系统路径。
func resolveUnder(root, rel string) (string, error) {
	slash := strings.ReplaceAll(rel, "\\", "/")
	// Windows 上 "/etc/passwd" 不算绝对路径（缺盘符），所以先按 '/' 分隔单独拦一道。
	if strings.HasPrefix(slash, "/") {
		return "", errors.New("不允许绝对路径")
	}
	clean := filepath.Clean(filepath.FromSlash(slash))
	if clean == "." || clean == "" || clean == string(os.PathSeparator) {
		return "", errors.New("路径为空")
	}
	if filepath.IsAbs(clean) || hasDrivePrefix(clean) {
		return "", errors.New("不允许绝对路径")
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", errors.New("不允许 .. 穿越")
	}
	rootClean := filepath.Clean(root)
	target := filepath.Join(rootClean, clean)
	if !strings.HasPrefix(target, rootClean+string(os.PathSeparator)) {
		return "", errors.New("路径超出了目标目录")
	}
	return target, nil
}

// hasDrivePrefix 判断路径是否带 Windows 盘符（如 C:foo）。
// 单独判断是为了让这个检查在非 Windows 平台上同样有效。
func hasDrivePrefix(path string) bool {
	if len(path) < 2 || path[1] != ':' {
		return false
	}
	c := path[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// validVersionID 校验版本 id：它会被直接当作目录名 / 文件名，
// 因此不允许路径分隔符、..、盘符与控制字符。
func validVersionID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	if strings.ContainsAny(id, `/\:`) || hasDrivePrefix(id) {
		return false
	}
	if strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// validAssetHash 校验资源对象的 hash：至少两位的十六进制串（首两位要当子目录名）。
func validAssetHash(hash string) bool {
	if len(hash) < 2 || len(hash) > 64 {
		return false
	}
	for _, r := range hash {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// mavenPath 把 Maven 坐标转成仓库相对路径，用于 downloads 里缺少 url / path 的库。
//
// 坐标格式：group:artifact:version[:classifier][@ext]，例如
// com.example:lib:1.0 → com/example/lib/1.0/lib-1.0.jar，
// com.example:lib:1.0:natives-windows → com/example/lib/1.0/lib-1.0-natives-windows.jar。
//
// 坐标不合法时返回空串，调用方据此跳过该库。
func mavenPath(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	ext := ".jar"
	if at := strings.LastIndex(name, "@"); at >= 0 {
		got := strings.Trim(strings.TrimSpace(name[at+1:]), ".")
		if got != "" {
			ext = "." + got
		}
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return ""
	}
	group, artifact, version := parts[0], parts[1], parts[2]
	if group == "" || artifact == "" || version == "" {
		return ""
	}
	file := artifact + "-" + version
	if len(parts) >= 4 && parts[3] != "" {
		file += "-" + parts[3]
	}
	return strings.ReplaceAll(group, ".", "/") + "/" + artifact + "/" + version + "/" + file + ext
}

// mavenClassifier 取 Maven 坐标里的分类器（第 4 段），
// 如 org.lwjgl:lwjgl:3.3.3:natives-windows → natives-windows；没有分类器时返回空串。
func mavenClassifier(name string) string {
	name = strings.TrimSpace(name)
	if at := strings.LastIndex(name, "@"); at >= 0 {
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 4 {
		return ""
	}
	return strings.TrimSpace(parts[3])
}

// mavenPathWithClassifier 在 Maven 坐标上追加一个分类器再推导仓库路径
// （natives 分类器包缺少 downloads.classifiers 条目时用得上）。
// classifier 为空或坐标不合法时返回空串。
func mavenPathWithClassifier(name, classifier string) string {
	name = strings.TrimSpace(name)
	if name == "" || classifier == "" {
		return ""
	}
	ext := ""
	if at := strings.LastIndex(name, "@"); at >= 0 {
		ext = name[at:]
		name = name[:at]
	}
	parts := strings.Split(name, ":")
	if len(parts) < 3 {
		return ""
	}
	return mavenPath(parts[0] + ":" + parts[1] + ":" + parts[2] + ":" + classifier + ext)
}
