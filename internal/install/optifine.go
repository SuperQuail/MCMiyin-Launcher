package install

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/game"
	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// OptiFine 补丁相关的固定取值。
const (
	// optiFineTweaker 是 OptiFine 的 tweakClass（对齐 HMCL OptiFineInstallTask）。
	optiFineTweaker = "optifine.OptiFineTweaker"
	// optiFineForgeTweaker 是 OptiFine 与 Forge 组合时的 tweakClass；判断继承链里
	// 是否已经写过 OptiFine 的 tweaker 时一并考虑。
	optiFineForgeTweaker = "optifine.OptiFineForgeTweaker"
	// launchWrapperMain 是 LaunchWrapper 的主类，OptiFine 通过它加载 tweakClass。
	launchWrapperMain = "net.minecraft.launchwrapper.Launch"
	// launchWrapperLibrary 是安装器既没带 launchwrapper-2.0 也没带 launchwrapper-of
	// 时使用的库。
	launchWrapperLibrary = "net.minecraft:launchwrapper:1.12"
	// launchWrapperPath 是 net.minecraft:launchwrapper:1.12 的 Maven 相对路径。
	launchWrapperPath = "net/minecraft/launchwrapper/1.12/launchwrapper-1.12.jar"
	// optiFinePatcherEntry 是旧版 OptiFine 安装器里的补丁入口。
	optiFinePatcherEntry = "optifine/Patcher.class"
	// optiFineModsToml 是 OptiFine 库里的 Forge 模组描述，写入后要去掉。
	optiFineModsToml = "META-INF/mods.toml"
)

// PatcherRunner 运行 OptiFine 安装器的 Patcher（旧版安装器）。
//
// 命令形如 `java -cp <安装器> optifine.Patcher <基础版本客户端 jar> <安装器> <输出 jar>`；
// 返回进程输出的最后几行（tail），失败时带进错误信息里。
type PatcherRunner func(ctx context.Context, javaPath, installerJar, baseJar, destJar string) (tail string, err error)

// installOptiFine 安装 OptiFine 补丁。
//
// 流程对齐 HMCL OptiFineInstallTask：下载安装器 → 生成 OptiFine 库（旧版安装器用
// Patcher 打补丁，新版直接复制安装器）→ 去掉库里的 META-INF/mods.toml → 安装
// launchwrapper → 把补丁（主类、库、tweakClass）写进实例的版本描述文件。
func (i *Installer) installOptiFine(ctx context.Context, p *progressEmitter, req InstallGameRequest, instanceID string) error {
	version := strings.TrimSpace(req.Version)
	optifine := req.normalizedOptiFine()

	urls, err := i.loaderClient().OptiFineInstallerURLs(ctx, version, optifine)
	if err != nil {
		return fmt.Errorf("install: %w", err)
	}
	tmpDir, err := os.MkdirTemp("", "miyin-optifine-")
	if err != nil {
		return fmt.Errorf("install: 创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	installerJar := filepath.Join(tmpDir, "OptiFine-"+optifine+"-installer.jar")

	p.emit(StageLoader, "下载 OptiFine 安装器", 0, 1)
	var downloadErr error
	for _, url := range urls {
		if err := i.fetchWithFallback(ctx, url, installerJar, "", nil); err != nil {
			downloadErr = err
			_ = os.Remove(installerJar)
			continue
		}
		downloadErr = nil
		break
	}
	if downloadErr != nil {
		return fmt.Errorf("install: 下载 OptiFine 安装器失败: %w", downloadErr)
	}
	if err := checkOptiFineInstaller(installerJar); err != nil {
		return err
	}
	p.emit(StageLoader, "OptiFine 安装器已就绪", 1, 1)

	mavenVersion := version + "_" + optifine
	librariesDir := filepath.Join(i.GameDir, "libraries")
	libPath, err := resolveUnder(librariesDir, "optifine/OptiFine/"+mavenVersion+"/OptiFine-"+mavenVersion+".jar")
	if err != nil {
		return fmt.Errorf("install: OptiFine 库路径非法: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(libPath), 0o755); err != nil {
		return fmt.Errorf("install: 创建 OptiFine 库目录失败: %w", err)
	}

	p.emit(StageLoader, "安装 OptiFine", 0, 0)
	hasPatcher, err := zipHasEntry(installerJar, optiFinePatcherEntry)
	if err != nil {
		return fmt.Errorf("install: 读取 OptiFine 安装器失败: %w", err)
	}
	if hasPatcher {
		if err := i.patchOptiFineClient(ctx, version, installerJar, libPath); err != nil {
			return err
		}
	} else if err := copyFile(installerJar, libPath); err != nil {
		return fmt.Errorf("install: 写入 OptiFine 库失败: %w", err)
	}
	// 去掉 META-INF/mods.toml：Forge 1.17+ 会把它当成一个模组加载，与补丁后的客户端冲突。
	if err := removeZipEntry(libPath, optiFineModsToml); err != nil {
		return fmt.Errorf("install: 处理 OptiFine 库失败: %w", err)
	}

	libraries := []string{"optifine:OptiFine:" + mavenVersion}
	wrapper, err := i.installOptiFineLaunchWrapper(ctx, p, installerJar)
	if err != nil {
		return err
	}
	libraries = append(libraries, wrapper...)

	if err := i.writeOptiFinePatch(instanceID, version, libraries); err != nil {
		return err
	}
	p.emit(StageLoader, "OptiFine 已安装", 1, 1)
	return nil
}

// patchOptiFineClient 用旧版安装器的 Patcher 生成打过补丁的客户端 jar。
//
// 命令对齐 HMCL：`java -cp <安装器> optifine.Patcher <基础版本客户端 jar> <安装器> <输出 jar>`。
func (i *Installer) patchOptiFineClient(ctx context.Context, version, installerJar, destJar string) error {
	baseJar := filepath.Join(i.GameDir, "versions", version, version+".jar")
	if !isRegularFile(baseJar) {
		return fmt.Errorf("install: 缺少基础版本 %s 的客户端 jar，无法安装 OptiFine", version)
	}
	javaPath, err := i.chooseInstallerJava(java.RequiredMajorForGameVersion(version))
	if err != nil {
		return err
	}
	absInstaller, err := filepath.Abs(installerJar)
	if err != nil {
		absInstaller = installerJar
	}
	absBase, err := filepath.Abs(baseJar)
	if err != nil {
		absBase = baseJar
	}
	absDest, err := filepath.Abs(destJar)
	if err != nil {
		absDest = destJar
	}

	tail, err := i.runPatcher(ctx, javaPath, absInstaller, absBase, absDest)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if tail != "" {
			return fmt.Errorf("install: 运行 OptiFine Patcher 失败: %v（输出：%s）", err, tail)
		}
		return fmt.Errorf("install: 运行 OptiFine Patcher 失败: %w", err)
	}
	return nil
}

// runPatcher 运行 OptiFine Patcher（默认执行 java 命令，测试里可注入）。
func (i *Installer) runPatcher(ctx context.Context, javaPath, installerJar, baseJar, destJar string) (string, error) {
	runner := i.Options.RunPatcher
	if runner == nil {
		runner = runPatcherProcess
	}
	return runner(ctx, javaPath, installerJar, baseJar, destJar)
}

// installOptiFineLaunchWrapper 安装 OptiFine 附带的 launchwrapper，返回要写进版本
// 描述文件的库坐标。
//
// 顺序对齐 HMCL：安装器自带 launchwrapper-2.0.jar 就用它；否则看 launchwrapper-of.txt
// 并复制对应的 launchwrapper-of-<版本>.jar；两者都没有时退回 net.minecraft:launchwrapper:1.12
// （缺失时从官方 Maven 仓库下载，开启镜像时优先走镜像）。
func (i *Installer) installOptiFineLaunchWrapper(ctx context.Context, p *progressEmitter, installerJar string) ([]string, error) {
	zr, err := zip.OpenReader(installerJar)
	if err != nil {
		return nil, fmt.Errorf("install: 读取 OptiFine 安装器失败: %w", err)
	}
	defer zr.Close()

	librariesDir := filepath.Join(i.GameDir, "libraries")
	out := make([]string, 0, 2)

	if entry := findZipEntry(zr, "launchwrapper-2.0.jar"); entry != nil {
		dest, err := resolveUnder(librariesDir, "optifine/launchwrapper/2.0/launchwrapper-2.0.jar")
		if err != nil {
			return nil, fmt.Errorf("install: launchwrapper 库路径非法: %w", err)
		}
		if err := extractZipEntry(entry, dest); err != nil {
			return nil, fmt.Errorf("install: 写入 launchwrapper 库失败: %w", err)
		}
		out = append(out, "optifine:launchwrapper:2.0")
	}
	if entry := findZipEntry(zr, "launchwrapper-of.txt"); entry != nil {
		version := readZipEntryText(entry)
		if version != "" {
			if jar := findZipEntry(zr, "launchwrapper-of-"+version+".jar"); jar != nil {
				rel := "optifine/launchwrapper-of/" + version + "/launchwrapper-of-" + version + ".jar"
				dest, err := resolveUnder(librariesDir, rel)
				if err != nil {
					return nil, fmt.Errorf("install: launchwrapper 库路径非法: %w", err)
				}
				if err := extractZipEntry(jar, dest); err != nil {
					return nil, fmt.Errorf("install: 写入 launchwrapper 库失败: %w", err)
				}
				out = append(out, "optifine:launchwrapper-of:"+version)
			}
		}
	}
	if len(out) > 0 {
		return out, nil
	}

	dest, err := resolveUnder(librariesDir, launchWrapperPath)
	if err != nil {
		return nil, fmt.Errorf("install: launchwrapper 库路径非法: %w", err)
	}
	if !isRegularFile(dest) {
		p.emit(StageLoader, "下载 launchwrapper", 0, 1)
		if err := i.fetchWithFallback(ctx, DefaultLibraryBase+launchWrapperPath, dest, "", nil); err != nil {
			return nil, fmt.Errorf("install: 下载 launchwrapper 失败: %w", err)
		}
	}
	return []string{launchWrapperLibrary}, nil
}

// writeOptiFinePatch 把 OptiFine 补丁写进实例的版本描述文件。
//
// 已有实例描述文件（Forge / NeoForge 生成的）时保留它的全部字段，只补上库、
// mainClass 与 tweakClass；没有时（只装原版加 OptiFine）新建一份只写补丁字段的
// 描述文件，通过 inheritsFrom 继承原版，基础版本的版本 JSON 不被改动。
func (i *Installer) writeOptiFinePatch(instanceID, baseVersion string, libraries []string) error {
	dir := filepath.Join(i.GameDir, "versions", instanceID)
	jsonPath := filepath.Join(dir, instanceID+".json")

	fields := map[string]json.RawMessage{}
	data, err := os.ReadFile(jsonPath)
	switch {
	case err == nil:
		// HMCL 3.17 风格的清单（patches 数组）先重建为标准版本描述再打补丁：
		// 根清单只认 patches 里的字段，直接写顶层字段会被忽略。
		resolved, _, resolveErr := game.ResolveVersionPatches(data)
		if resolveErr != nil {
			return fmt.Errorf("install: 解析实例版本描述文件失败: %w", resolveErr)
		}
		if err := json.Unmarshal(resolved, &fields); err != nil {
			return fmt.Errorf("install: 解析实例版本描述文件失败: %w", err)
		}
	case errors.Is(err, fs.ErrNotExist):
		fields = map[string]json.RawMessage{}
	default:
		return fmt.Errorf("install: 读取实例版本描述文件失败: %w", err)
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	if _, ok := fields["id"]; !ok {
		fields["id"] = marshalRaw(instanceID)
	}
	if _, ok := fields["inheritsFrom"]; !ok {
		fields["inheritsFrom"] = marshalRaw(baseVersion)
	}
	fields["mainClass"] = marshalRaw(launchWrapperMain)

	libs, err := appendLibraryEntries(fields["libraries"], libraries)
	if err != nil {
		return err
	}
	fields["libraries"] = libs

	// 继承链上已经有 OptiFine 的 tweaker 时不重复追加。
	if !i.chainHasOptiFineTweaker(instanceID, baseVersion) {
		args, err := appendGameArguments(fields["arguments"], []string{"--tweakClass", optiFineTweaker})
		if err != nil {
			return err
		}
		fields["arguments"] = args
	}

	out, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return fmt.Errorf("install: 生成实例版本描述文件失败: %w", err)
	}
	out = append(out, '\n')
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("install: 创建实例目录 %q 失败: %w", dir, err)
	}
	if err := os.WriteFile(jsonPath, out, 0o644); err != nil {
		return fmt.Errorf("install: 写入实例版本描述文件失败: %w", err)
	}
	return nil
}

// marshalRaw 把值序列化成 JSON 片段。
func marshalRaw(v any) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return data
}

// appendLibraryEntries 把库坐标追加进 libraries 数组（已有同名的库不重复添加）。
func appendLibraryEntries(raw json.RawMessage, names []string) (json.RawMessage, error) {
	entries := make([]json.RawMessage, 0, len(names)+4)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, fmt.Errorf("install: 解析实例版本描述文件的 libraries 失败: %w", err)
		}
	}
	existing := make(map[string]bool, len(entries))
	for _, entry := range entries {
		var lib struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(entry, &lib); err != nil {
			continue
		}
		if name := strings.TrimSpace(lib.Name); name != "" {
			existing[strings.ToLower(name)] = true
		}
	}
	for _, name := range names {
		if existing[strings.ToLower(name)] {
			continue
		}
		existing[strings.ToLower(name)] = true
		entries = append(entries, marshalRaw(map[string]string{"name": name}))
	}
	return marshalRaw(entries), nil
}

// appendGameArguments 把参数追加进 arguments.game 数组，保留原有的条目（含带 rules 的对象）。
func appendGameArguments(raw json.RawMessage, extra []string) (json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, fmt.Errorf("install: 解析实例版本描述文件的 arguments 失败: %w", err)
		}
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	game := make([]json.RawMessage, 0, len(extra)+4)
	if existing, ok := fields["game"]; ok && len(existing) > 0 {
		if err := json.Unmarshal(existing, &game); err != nil {
			return nil, fmt.Errorf("install: 解析实例版本描述文件的 arguments.game 失败: %w", err)
		}
	}
	for _, arg := range extra {
		game = append(game, marshalRaw(arg))
	}
	fields["game"] = marshalRaw(game)
	return marshalRaw(fields), nil
}

// chainHasOptiFineTweaker 判断实例与它继承的基础版本的版本描述文件里是否已经写了
// OptiFine 的 tweakClass。
func (i *Installer) chainHasOptiFineTweaker(instanceID, baseVersion string) bool {
	versionsDir := filepath.Join(i.GameDir, "versions")
	for _, id := range []string{instanceID, baseVersion} {
		path, ok := versionJSONPath(versionsDir, id)
		if !ok {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		// HMCL 3.17 风格的 patches 清单先把参数合并到顶层再检查。
		if resolved, _, resolveErr := game.ResolveVersionPatches(data); resolveErr == nil {
			data = resolved
		}
		for _, arg := range versionArgumentStrings(data) {
			if arg == optiFineTweaker || arg == optiFineForgeTweaker {
				return true
			}
		}
	}
	return false
}

// versionArgumentStrings 取出版本描述文件里 minecraftArguments 与 arguments.game 的
// 字符串参数（用于判断某个 tweakClass 是否已经写过）。
func versionArgumentStrings(data []byte) []string {
	var doc struct {
		MinecraftArguments string `json:"minecraftArguments"`
		Arguments          *struct {
			Game []json.RawMessage `json:"game"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil
	}
	out := make([]string, 0, 16)
	if args := strings.TrimSpace(doc.MinecraftArguments); args != "" {
		out = append(out, tokenizeArguments(args)...)
	}
	if doc.Arguments == nil {
		return out
	}
	for _, item := range doc.Arguments.Game {
		trimmed := strings.TrimSpace(string(item))
		if trimmed == "" {
			continue
		}
		if trimmed[0] == '"' {
			var s string
			if err := json.Unmarshal(item, &s); err == nil {
				out = append(out, s)
			}
			continue
		}
		var obj struct {
			Value  json.RawMessage `json:"value"`
			Values json.RawMessage `json:"values"`
		}
		if err := json.Unmarshal(item, &obj); err != nil {
			continue
		}
		raw := obj.Value
		if len(raw) == 0 {
			raw = obj.Values
		}
		raw = json.RawMessage(strings.TrimSpace(string(raw)))
		if len(raw) == 0 {
			continue
		}
		if raw[0] == '[' {
			var list []string
			if err := json.Unmarshal(raw, &list); err == nil {
				out = append(out, list...)
			}
			continue
		}
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			out = append(out, s)
		}
	}
	return out
}

// tokenizeArguments 按空白切分 legacy 的 minecraftArguments（引号内的空白不切）。
func tokenizeArguments(s string) []string {
	out := make([]string, 0, 32)
	var cur strings.Builder
	inToken := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			inToken = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inToken {
				out = append(out, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		out = append(out, cur.String())
	}
	return out
}

// isOptiFineGroup 判断库坐标是否属于 OptiFine（optifine / net.optifine 组）。
func isOptiFineGroup(name string) bool {
	group := strings.TrimSpace(name)
	if idx := strings.Index(group, ":"); idx >= 0 {
		group = group[:idx]
	}
	switch strings.ToLower(group) {
	case "optifine", "net.optifine":
		return true
	}
	return false
}

// checkOptiFineInstaller 确认下载到的 OptiFine 安装器非空且是合法的 zip。
func checkOptiFineInstaller(path string) error {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("OptiFine 安装器下载失败：文件为空")
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("OptiFine 安装器下载失败：不是有效的 jar 文件（%v）", err)
	}
	defer zr.Close()
	if len(zr.File) == 0 {
		return errors.New("OptiFine 安装器下载失败：jar 里没有任何文件")
	}
	return nil
}

// zipHasEntry 判断 zip 里是否存在某个条目。
func zipHasEntry(path, name string) (bool, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return false, err
	}
	defer zr.Close()
	return findZipEntry(zr, name) != nil, nil
}

// findZipEntry 在已打开的 zip 里找某个条目（找不到返回 nil）。
func findZipEntry(zr *zip.ReadCloser, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// readZipEntryText 读出 zip 条目里的文本（去掉首尾空白），读取失败返回空串。
func readZipEntryText(f *zip.File) string {
	rc, err := f.Open()
	if err != nil {
		return ""
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, 1<<10))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// extractZipEntry 把 zip 条目解到 dest（覆盖已有文件）。
func extractZipEntry(f *zip.File, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// removeZipEntry 从 zip 里删掉指定条目（其余条目原样保留）。
//
// 条目不存在时不做任何改动。
func removeZipEntry(path, name string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	found := false
	tmpPath := path + ".tmp"
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		zr.Close()
		return err
	}
	zw := zip.NewWriter(out)
	for _, f := range zr.File {
		if f.Name == name {
			found = true
			continue
		}
		hdr := f.FileHeader
		hdr.Extra = nil
		hdr.CRC32 = 0
		hdr.CompressedSize = 0
		hdr.CompressedSize64 = 0
		hdr.UncompressedSize = 0
		hdr.UncompressedSize64 = 0
		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			zw.Close()
			out.Close()
			zr.Close()
			_ = os.Remove(tmpPath)
			return err
		}
		rc, err := f.Open()
		if err != nil {
			zw.Close()
			out.Close()
			zr.Close()
			_ = os.Remove(tmpPath)
			return err
		}
		_, copyErr := io.Copy(w, rc)
		rc.Close()
		if copyErr != nil {
			zw.Close()
			out.Close()
			zr.Close()
			_ = os.Remove(tmpPath)
			return copyErr
		}
	}
	if err := zw.Close(); err != nil {
		out.Close()
		zr.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	zr.Close()
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if !found {
		_ = os.Remove(tmpPath)
		return nil
	}
	return os.Rename(tmpPath, path)
}

// copyFile 把 src 复制到 dst（覆盖已有文件）。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
