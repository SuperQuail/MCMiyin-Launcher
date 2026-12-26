package java

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeRuntimeZip 打一个最小的运行时 zip：bin/java(.exe) 与 release 文件。
func fakeRuntimeZip(t *testing.T, major int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries := map[string]string{
		"jdk-" + itoa(major) + "/release":              "JAVA_VERSION=\"" + itoa(major) + ".0.11\"\nOS_ARCH=\"x86_64\"\n",
		"jdk-" + itoa(major) + "/bin/" + javaExeName(): "#!/bin/sh\nexit 0\n",
	}
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("创建 zip 条目失败：%v", err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("写入 zip 条目失败：%v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败：%v", err)
	}
	return buf.Bytes()
}

// fakeRuntimeTarGz 打一个最小的运行时 tar.gz（与 Windows 布局相同，便于统一断言）。
func fakeRuntimeTarGz(t *testing.T, major int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	files := map[string]string{
		"jdk-" + itoa(major) + "/release":              "JAVA_VERSION=\"" + itoa(major) + ".0.11\"\nOS_ARCH=\"x86_64\"\n",
		"jdk-" + itoa(major) + "/bin/" + javaExeName(): "#!/bin/sh\nexit 0\n",
	}
	for name, body := range files {
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("写 tar 头失败：%v", err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatalf("写 tar 内容失败：%v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("关闭 tar 失败：%v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 gzip 失败：%v", err)
	}
	return buf.Bytes()
}

// adoptiumResponse 构造 Adoptium 接口的响应体。
func adoptiumResponse(major int, link, name string, size int64, checksum string) []byte {
	payload := []map[string]any{{
		"binary": map[string]any{
			"os":         "windows",
			"image_type": "jre",
			"package": map[string]any{
				"checksum": checksum,
				"link":     link,
				"name":     name,
				"size":     size,
			},
			"version": map[string]any{
				"major":           major,
				"openjdk_version": itoa(major) + ".0.11+9",
			},
		},
		"release_name": "jdk-" + itoa(major) + ".0.11+9",
		"version": map[string]any{
			"openjdk_version": itoa(major) + ".0.11+9",
			"semver":          itoa(major) + ".0.11+9",
		},
	}}
	data, err := json.Marshal(payload)
	if err != nil {
		return []byte("[]")
	}
	return data
}

// fakeAdoptium 是一个假的 Adoptium 服务：按主版本返回预设的包。
type fakeAdoptium struct {
	server *httptest.Server
	// bodies 是各主版本的压缩包内容。
	bodies map[int][]byte
	// names 是各主版本的压缩包文件名。
	names map[int]string

	mu       sync.Mutex
	requests []string
}

// newFakeAdoptium 启动假服务。
func newFakeAdoptium(t *testing.T, bodies map[int][]byte, names map[int]string) *fakeAdoptium {
	t.Helper()
	f := &fakeAdoptium{bodies: bodies, names: names}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeAdoptium) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r.URL.Path+"?"+r.URL.RawQuery)
	f.mu.Unlock()

	if path, ok := strings.CutPrefix(r.URL.Path, "/files/"); ok {
		major := atoiOrZero(strings.TrimSuffix(path, ".bin"))
		body, exists := f.bodies[major]
		if !exists {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", itoa(len(body)))
		_, _ = w.Write(body)
		return
	}

	// /v3/assets/latest/<major>/hotspot
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) != 5 || parts[0] != "v3" || parts[1] != "assets" || parts[2] != "latest" {
		http.NotFound(w, r)
		return
	}
	major := atoiOrZero(parts[3])
	body, ok := f.bodies[major]
	if !ok {
		_, _ = w.Write([]byte("[]"))
		return
	}
	sum := sha256.Sum256(body)
	name := f.names[major]
	if name == "" {
		name = "java-" + itoa(major) + ".zip"
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(adoptiumResponse(major, f.server.URL+"/files/"+itoa(major)+".bin", name, int64(len(body)), hex.EncodeToString(sum[:])))
}

// installerFor 构造指向假服务的安装器：平台固定为 windows/x86_64，校验函数是假的。
func (f *fakeAdoptium) installerFor(root string) *Installer {
	return &Installer{
		Root:    root,
		HTTP:    f.server.Client(),
		BaseURL: f.server.URL,
		OS:      "windows",
		Arch:    "x86_64",
		Verify: func(path string) (Java, error) {
			version, _, _ := versionFromRelease(javaHomeOf(path))
			major, err := ParseMajor(version)
			if err != nil {
				return Java{}, err
			}
			return Java{Path: path, Version: version, Major: major, Arch: "x86_64"}, nil
		},
	}
}

// TestInstallJavaFromZip 验证查询、下载、解压、校验与落盘的全流程（zip）。
func TestInstallJavaFromZip(t *testing.T) {
	zipBody := fakeRuntimeZip(t, 17)
	fake := newFakeAdoptium(t, map[int][]byte{17: zipBody}, map[int]string{17: "OpenJDK17U-jre_x64_windows_hotspot.zip"})
	root := filepath.Join(t.TempDir(), "java")
	ins := fake.installerFor(root)

	var phases []string
	runtime, err := ins.Install(context.Background(), 17, "jre", func(p Progress) {
		if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
			phases = append(phases, p.Phase)
		}
	})
	if err != nil {
		t.Fatalf("安装 Java 17 失败：%v", err)
	}

	want := []string{PhaseQuery, PhaseDownload, PhaseExtract, PhaseVerify}
	if strings.Join(phases, ",") != strings.Join(want, ",") {
		t.Errorf("进度阶段 = %v，期望 %v", phases, want)
	}
	if runtime.Major != 17 || runtime.Version != "17.0.11" || runtime.Arch != "x86_64" || runtime.Vendor != vendorTemurin {
		t.Fatalf("运行时信息不对：%+v", runtime)
	}
	if !strings.HasPrefix(runtime.Path, root) || !strings.HasSuffix(runtime.Path, "bin"+string(os.PathSeparator)+javaExeName()) {
		t.Fatalf("java 可执行文件路径不对：%s", runtime.Path)
	}
	if _, err := os.Stat(runtime.Path); err != nil {
		t.Fatalf("安装后 java 可执行文件应当存在：%v", err)
	}
	if runtime.Home != javaHomeOf(runtime.Path) || filepath.Base(runtime.Home) != "jdk-17" {
		t.Errorf("JAVA_HOME 不对：%s", runtime.Home)
	}
	// 管理目录下不应残留临时目录。
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("读取管理目录失败：%v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), tempPrefix) {
			t.Errorf("安装完成后不应留下临时目录：%s", entry.Name())
		}
	}
	// 查询地址带上了平台与镜像参数。
	fake.mu.Lock()
	first := fake.requests[0]
	fake.mu.Unlock()
	for _, want := range []string{"architecture=x64", "image_type=jre", "os=windows", "vendor=eclipse"} {
		if !strings.Contains(first, want) {
			t.Errorf("查询地址 %q 缺少参数 %q", first, want)
		}
	}
}

// TestInstallJavaFromTarGz 验证 tar.gz 包（Linux / macOS）同样能安装。
func TestInstallJavaFromTarGz(t *testing.T) {
	tarBody := fakeRuntimeTarGz(t, 21)
	fake := newFakeAdoptium(t, map[int][]byte{21: tarBody}, map[int]string{21: "OpenJDK21U-jre_x64_linux_hotspot.tar.gz"})
	root := filepath.Join(t.TempDir(), "java")
	ins := fake.installerFor(root)
	ins.OS = "linux"

	runtime, err := ins.Install(context.Background(), 21, "jdk", nil)
	if err != nil {
		t.Fatalf("安装 Java 21 失败：%v", err)
	}
	if runtime.Major != 21 || runtime.Version != "21.0.11" {
		t.Fatalf("运行时信息不对：%+v", runtime)
	}
	if _, err := os.Stat(runtime.Path); err != nil {
		t.Fatalf("安装后 java 可执行文件应当存在：%v", err)
	}
	fake.mu.Lock()
	first := fake.requests[0]
	fake.mu.Unlock()
	if !strings.Contains(first, "image_type=jdk") || !strings.Contains(first, "os=linux") {
		t.Errorf("查询地址应带 jdk 与 linux 参数：%q", first)
	}
}

// TestInstallJavaRejectsBadRequest 校验非法主版本与镜像类型在发请求前就被拒绝。
func TestInstallJavaRejectsBadRequest(t *testing.T) {
	fake := newFakeAdoptium(t, map[int][]byte{}, nil)
	ins := fake.installerFor(filepath.Join(t.TempDir(), "java"))

	for _, major := range []int{0, 7, 31, -1} {
		if _, err := ins.Install(context.Background(), major, "jre", nil); err == nil {
			t.Errorf("主版本 %d 应当被拒绝", major)
		}
	}
	if _, err := ins.Install(context.Background(), 17, "jre-full", nil); err == nil {
		t.Error("非法镜像类型应当被拒绝")
	}
	if len(fake.requests) != 0 {
		t.Errorf("参数非法时不应发出请求，实际 %d 个：%v", len(fake.requests), fake.requests)
	}
	if ValidMajor(8) != true || ValidMajor(30) != true || ValidMajor(31) != false || ValidMajor(7) != false {
		t.Error("ValidMajor 的范围应为 8–30")
	}
}

// TestInstallJavaWithoutPackage 验证接口没有可用包时返回中文错误。
func TestInstallJavaWithoutPackage(t *testing.T) {
	fake := newFakeAdoptium(t, map[int][]byte{}, nil)
	ins := fake.installerFor(filepath.Join(t.TempDir(), "java"))
	if _, err := ins.Install(context.Background(), 17, "jre", nil); err == nil {
		t.Fatal("没有可用包时应当返回错误")
	}
}

// TestInstallJavaChecksumMismatch 验证下载包的 sha256 不符时报错且不落盘。
func TestInstallJavaChecksumMismatch(t *testing.T) {
	body := fakeRuntimeZip(t, 17)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v3/assets/latest/") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(adoptiumResponse(17, "http://"+r.Host+"/files/17.bin", "java-17.zip", int64(len(body)), strings.Repeat("0", 64)))
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	root := filepath.Join(t.TempDir(), "java")
	ins := &Installer{
		Root:    root,
		HTTP:    srv.Client(),
		BaseURL: srv.URL,
		OS:      "windows",
		Arch:    "x86_64",
		Verify: func(path string) (Java, error) {
			return Java{Path: path, Version: "17.0.11", Major: 17, Arch: "x86_64"}, nil
		},
	}
	_, err := ins.Install(context.Background(), 17, "jre", nil)
	if err == nil {
		t.Fatal("sha256 不符时应当返回错误")
	}
	if !strings.Contains(err.Error(), "sha256") {
		t.Errorf("错误信息应说明 sha256 校验失败：%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "17")); !os.IsNotExist(statErr) {
		t.Errorf("校验失败时不应安装出 %s", filepath.Join(root, "17"))
	}
}

// TestInstallJavaCanceled 验证取消安装：返回 ctx 错误、不留下临时目录与目标目录。
func TestInstallJavaCanceled(t *testing.T) {
	body := fakeRuntimeZip(t, 17)
	fake := newFakeAdoptium(t, map[int][]byte{17: body}, map[int]string{17: "java-17.zip"})
	root := filepath.Join(t.TempDir(), "java")
	ins := fake.installerFor(root)

	ctx, cancel := context.WithCancel(context.Background())
	// 第一阶段进度回调里取消：此时查询已完成、临时目录已建。
	_, err := ins.Install(ctx, 17, "jre", func(p Progress) {
		if p.Phase == PhaseDownload {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("取消后应当返回错误")
	}
	if !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("取消后应返回 ctx 错误，实际 %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "17")); !os.IsNotExist(statErr) {
		t.Errorf("取消后不应留下目标目录：%v", statErr)
	}
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), tempPrefix) {
			t.Errorf("取消后不应留下临时目录：%s", entry.Name())
		}
	}
}

// TestScanAndRemoveManagedRuntimes 验证扫描管理目录与删除已下载运行时。
func TestScanAndRemoveManagedRuntimes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "java")
	for _, major := range []int{17, 21} {
		dir := filepath.Join(root, itoa(major), "jdk-"+itoa(major), "bin")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("准备目录失败：%v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, javaExeName()), []byte("fake"), 0o644); err != nil {
			t.Fatalf("写假可执行文件失败：%v", err)
		}
		release := "JAVA_VERSION=\"" + itoa(major) + ".0.11\"\nOS_ARCH=\"x86_64\"\n"
		if err := os.WriteFile(filepath.Join(root, itoa(major), "jdk-"+itoa(major), "release"), []byte(release), 0o644); err != nil {
			t.Fatalf("写 release 文件失败：%v", err)
		}
	}
	// 无关目录与小写版本号目录都应被跳过。
	if err := os.MkdirAll(filepath.Join(root, "not-a-major"), 0o755); err != nil {
		t.Fatalf("准备目录失败：%v", err)
	}

	ins := &Installer{Root: root}
	runtimes := ins.Scan()
	if len(runtimes) != 2 {
		t.Fatalf("应当扫描到 2 个运行时，实际 %d 个：%+v", len(runtimes), runtimes)
	}
	if runtimes[0].Major != 17 || runtimes[1].Major != 21 {
		t.Fatalf("扫描结果应按主版本升序：%+v", runtimes)
	}
	if runtimes[0].Version != "17.0.11" || runtimes[0].Arch != "x86_64" || runtimes[0].Vendor != vendorTemurin {
		t.Errorf("扫描出的运行时信息不对：%+v", runtimes[0])
	}
	if runtime, ok := ins.Runtime(runtimes[0].Path); !ok || runtime.Major != 17 {
		t.Errorf("Runtime 按路径识别失败：%+v (ok=%v)", runtime, ok)
	}
	if _, ok := ins.Runtime(filepath.Join(t.TempDir(), "outside", "bin", "java")); ok {
		t.Error("管理目录之外的路径不应识别为已下载运行时")
	}

	if err := ins.Remove(17); err != nil {
		t.Fatalf("删除 Java 17 失败：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "17")); !os.IsNotExist(err) {
		t.Errorf("删除后目录应当不存在：%v", err)
	}
	if got := ins.Scan(); len(got) != 1 || got[0].Major != 21 {
		t.Errorf("删除后应只剩 Java 21：%+v", got)
	}
	if err := ins.Remove(17); err == nil {
		t.Error("删除不存在的运行时应报错")
	}
}

// TestCustomPaths 验证自定义 Java 路径列表的增删与去重。
func TestCustomPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "java")
	ins := &Installer{Root: root}

	dir := t.TempDir()
	javaPath := filepath.Join(dir, "bin", javaExeName())
	if err := os.MkdirAll(filepath.Dir(javaPath), 0o755); err != nil {
		t.Fatalf("准备目录失败：%v", err)
	}
	if err := os.WriteFile(javaPath, []byte("fake"), 0o644); err != nil {
		t.Fatalf("写文件失败：%v", err)
	}

	if err := ins.AddCustomPath(javaPath); err != nil {
		t.Fatalf("添加自定义路径失败：%v", err)
	}
	if err := ins.AddCustomPath(javaPath); err != nil {
		t.Fatalf("重复添加不应报错：%v", err)
	}
	paths := ins.CustomPaths()
	if len(paths) != 1 {
		t.Fatalf("重复路径应当去重，实际 %v", paths)
	}
	if !samePath(paths[0], normalizePath(javaPath)) {
		t.Errorf("自定义路径应规范化保存：%q", paths[0])
	}

	// 重新建一个安装器，确认列表已持久化。
	again := &Installer{Root: root}
	if got := again.CustomPaths(); len(got) != 1 {
		t.Fatalf("自定义路径应写入 custom.json：%v", got)
	}

	if err := again.RemoveCustomPath(javaPath); err != nil {
		t.Fatalf("移除自定义路径失败：%v", err)
	}
	if got := again.CustomPaths(); len(got) != 0 {
		t.Errorf("移除后列表应为空：%v", got)
	}
	if _, err := os.Stat(javaPath); err != nil {
		t.Errorf("移除自定义路径不应删除磁盘上的文件：%v", err)
	}
	if err := again.AddCustomPath("  "); err == nil {
		t.Error("空路径应当被拒绝")
	}
}

// TestExtractZipRejectsSlip 验证解压拒绝越出目标目录的条目（zip-slip）。
func TestExtractZipRejectsSlip(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "slip.zip")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("../../evil.txt")
	if err != nil {
		t.Fatalf("创建条目失败：%v", err)
	}
	if _, err := w.Write([]byte("evil")); err != nil {
		t.Fatalf("写条目失败：%v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败：%v", err)
	}
	if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("写压缩包失败：%v", err)
	}

	out := filepath.Join(dir, "out")
	if err := extractZip(archive, out, nil); err == nil {
		t.Fatal("包含越界条目的压缩包应当被拒绝")
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "evil.txt")); !os.IsNotExist(err) {
		t.Errorf("不应在解压目录之外写文件：%v", err)
	}
}

// TestExtractTarGzRejectsSymlinkEscape 验证 tar.gz 里指向目录之外的符号链接被拒绝。
func TestExtractTarGzRejectsSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "slip.tar.gz")

	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	if err := tw.WriteHeader(&tar.Header{
		Name:     "runtime/bin/escape",
		Typeflag: tar.TypeSymlink,
		Linkname: "../../../outside",
		Mode:     0o777,
	}); err != nil {
		t.Fatalf("写 tar 头失败：%v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("关闭 tar 失败：%v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 gzip 失败：%v", err)
	}
	if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("写压缩包失败：%v", err)
	}

	if err := extractTarGz(archive, filepath.Join(dir, "out"), nil); err == nil {
		t.Fatal("指向解压目录之外的符号链接应当被拒绝")
	}
}

// TestSafeExtractPath 直接校验条目路径的安全判定。
func TestSafeExtractPath(t *testing.T) {
	root := t.TempDir()
	if _, err := safeExtractPath(root, "jdk-17/bin/java"); err != nil {
		t.Errorf("正常条目不应报错：%v", err)
	}
	for _, name := range []string{"../evil.txt", "/etc/passwd", "a/../../evil.txt", `..\evil.txt`, ".", ""} {
		if _, err := safeExtractPath(root, name); err == nil {
			t.Errorf("条目 %q 应当被拒绝", name)
		}
	}
}

// TestArchiveName 验证压缩包文件名的兜底取值：接口给名字、从地址推断、按平台推断。
func TestArchiveName(t *testing.T) {
	if got := archiveName(Asset{Major: 17, ImageType: ImageTypeJRE, Name: "OpenJDK17U-jre_x64_windows_hotspot.zip"}); got != "OpenJDK17U-jre_x64_windows_hotspot.zip" {
		t.Errorf("接口给的名字应当原样使用：%q", got)
	}
	fromURL := Asset{Major: 21, ImageType: ImageTypeJRE, URL: "https://example.test/files/OpenJDK21U-jre_x64_linux_hotspot.tar.gz"}
	if got := archiveName(fromURL); got != "OpenJDK21U-jre_x64_linux_hotspot.tar.gz" {
		t.Errorf("应当从下载地址推断文件名：%q", got)
	}
	unknown := Asset{Major: 25, ImageType: ImageTypeJDK, Name: "noext", URL: "https://example.test/download?id=1"}
	got := archiveName(unknown)
	if !isArchiveName(got) {
		t.Errorf("推断出的文件名应当带支持的扩展名：%q", got)
	}
	if !strings.HasPrefix(got, "java-25-jdk") {
		t.Errorf("推断出的文件名应以 java-<major>-<image> 开头：%q", got)
	}
}

// TestAdoptiumAssetFallbackFields 验证接口响应字段缺失时的兜底取值。
func TestAdoptiumAssetFallbackFields(t *testing.T) {
	var payload struct {
		Data []adoptiumAsset `json:"data"`
	}
	raw := `{"data":[
		{"release_name":"jdk-17.0.11+9","binary":{"package":{"link":"https://example.test/a.zip","name":"a.zip","size":10,"checksum":"ABC"}}},
		{"binary":{"version":{"openjdk_version":"21.0.1"},"package":{"name":"b.zip"}}},
		{"release_name":"jdk-25+1","binary":{"package":{"link":"https://example.test/c.zip"}}}
	]}`
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if got := payload.Data[0].versionText(); got != "jdk-17.0.11+9" {
		t.Errorf("release_name 兜底取值不对：%q", got)
	}
	if got := payload.Data[1].versionText(); got != "21.0.1" {
		t.Errorf("binary.version.openjdk_version 兜底取值不对：%q", got)
	}
	if got := payload.Data[2].versionText(); got != "jdk-25+1" {
		t.Errorf("release_name 取值不对：%q", got)
	}
}

// itoa 把整数转成十进制字符串。
func itoa(n int) string {
	return strconv.Itoa(n)
}

// atoiOrZero 解析十进制整数，失败时返回 0。
func atoiOrZero(value string) int {
	n := 0
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0
		}
		n = n*10 + int(value[i]-'0')
	}
	return n
}
