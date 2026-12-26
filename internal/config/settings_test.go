package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// 验收口径：theme=dark，custom_cursor=true，use_mirrors=true，
// receive_prerelease_updates=false。
func TestDefault(t *testing.T) {
	dir := t.TempDir()
	s := Default(dir)

	if s.Theme != "dark" {
		t.Errorf("Theme = %q，期望 dark", s.Theme)
	}
	if !s.CustomCursor {
		t.Error("CustomCursor 缺省应为 true")
	}
	if want := runtime.GOOS == "windows"; s.LauncherGPUAcceleration != want {
		t.Errorf("LauncherGPUAcceleration = %t，期望 %t（Windows 默认开启，其余平台默认关闭）", s.LauncherGPUAcceleration, want)
	}
	if s.Background != "random" {
		t.Errorf("Background = %q，期望 random", s.Background)
	}
	if want := filepath.Join(filepath.Dir(dir), ".minecraft"); s.GameDir != want {
		t.Errorf("GameDir = %q，期望 %q", s.GameDir, want)
	}
	if s.JavaPath != "" {
		t.Errorf("JavaPath = %q，期望空（自动探测）", s.JavaPath)
	}
	if !s.AutoMemory {
		t.Error("AutoMemory 缺省应为 true（按设备内存自动分配）")
	}
	if s.MaxMemoryMB != 2048 {
		t.Errorf("MaxMemoryMB = %d，期望 2048", s.MaxMemoryMB)
	}
	if s.JVMArgs == nil || len(s.JVMArgs) != 0 {
		t.Errorf("JVMArgs = %#v，期望空且非 nil 的切片", s.JVMArgs)
	}
	if s.SelectedInstance != "" || s.SelectedAccount != "" {
		t.Errorf("选中项应为空，得到 instance=%q account=%q", s.SelectedInstance, s.SelectedAccount)
	}
	if s.Network.ProxyMode != "auto" {
		t.Errorf("ProxyMode = %q，期望 auto", s.Network.ProxyMode)
	}
	if s.Network.ProxyURL != "" {
		t.Errorf("ProxyURL = %q，期望空", s.Network.ProxyURL)
	}
	if !s.Network.UseMirrors {
		t.Error("UseMirrors 缺省应为 true")
	}
	if s.Network.ReceivePrereleaseUpdates {
		t.Error("ReceivePrereleaseUpdates 缺省应为 false（默认只接收正式版）")
	}
	if s.Download.GameFilter != GameFilterRelease {
		t.Errorf("Download.GameFilter = %q，期望 %q（默认只看正式版）", s.Download.GameFilter, GameFilterRelease)
	}
	if !s.Download.Enabled || s.Download.Threads != 8 || s.Download.Retries != 5 {
		t.Errorf("Download 缺省值不符: %+v", s.Download)
	}
	if s.Language != LanguageChinese {
		t.Errorf("Language = %q，期望 %q", s.Language, LanguageChinese)
	}
	if !s.Launch.Tuning || !s.Launch.UseJavaw || s.Launch.ProcessPriority != PriorityNormal {
		t.Errorf("Launch 缺省值不符: %+v", s.Launch)
	}
}

// 默认配置本身不应被 Normalize 改动，否则说明 Default 与 Normalize 口径不一致。
func TestDefaultIsAlreadyNormalized(t *testing.T) {
	dir := t.TempDir()
	want := Default(dir)

	got := Default(dir)
	got.Normalize(dir)

	if !reflect.DeepEqual(got, want) {
		t.Errorf("Normalize 改动了默认配置：\n got=%+v\nwant=%+v", got, want)
	}
}

func TestDataDir(t *testing.T) {
	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() 出错: %v", err)
	}
	if base := filepath.Base(dir); base != ".miyin" {
		t.Errorf("DataDir() 末级目录 = %q，期望 .miyin", base)
	}
	if !filepath.IsAbs(dir) {
		t.Errorf("DataDir() = %q，期望绝对路径", dir)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() 出错: %v", err)
	}
	if want := filepath.Join(filepath.Dir(exe), ".miyin"); dir != want {
		t.Errorf("DataDir() = %q，期望 %q", dir, want)
	}

	// 必须已经创建。
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("DataDir() 返回后目录不存在: %v", err)
	}
	if !info.IsDir() {
		t.Errorf("%q 不是目录", dir)
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "还没建好的目录")

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("文件不存在时不该报错: %v", err)
	}
	if want := Default(dir); !reflect.DeepEqual(got, want) {
		t.Errorf("缺文件时应返回默认值：\n got=%+v\nwant=%+v", got, want)
	}
	// Load 为只读操作，不应顺带创建目录。
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("Load 不应创建目录，stat 结果: %v", err)
	}
}

// 关键点：Go 的 bool 零值是 false，若直接 unmarshal 到零值结构体，
// 缺省的 custom_cursor / use_mirrors 会被静默置为 false。这里必须保住默认 true。
func TestLoadMissingFieldsKeepDefaults(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, `{"theme":"light"}`)

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if got.Theme != "light" {
		t.Errorf("Theme = %q，期望 light（文件里写了）", got.Theme)
	}
	if !got.CustomCursor {
		t.Error("custom_cursor 缺字段时应保留默认 true")
	}
	if want := runtime.GOOS == "windows"; got.LauncherGPUAcceleration != want {
		t.Errorf("launcher_gpu_acceleration 缺字段时应保留平台默认值 %t，实际 %t", want, got.LauncherGPUAcceleration)
	}
	if !got.Network.UseMirrors {
		t.Error("use_mirrors 缺字段时应保留默认 true")
	}
	if got.Network.ReceivePrereleaseUpdates {
		t.Error("receive_prerelease_updates 缺字段时应保留默认 false")
	}
	if got.Background != "random" {
		t.Errorf("Background = %q，期望缺省 random", got.Background)
	}
	if !got.AutoMemory {
		t.Error("auto_memory 缺字段时应保留默认 true")
	}
	if got.MaxMemoryMB != 2048 {
		t.Errorf("MaxMemoryMB = %d，期望缺省 2048", got.MaxMemoryMB)
	}
	if want := filepath.Join(filepath.Dir(dir), ".minecraft"); got.GameDir != want {
		t.Errorf("GameDir = %q，期望缺省 %q", got.GameDir, want)
	}
	if got.Network.ProxyMode != "auto" {
		t.Errorf("ProxyMode = %q，期望缺省 auto", got.Network.ProxyMode)
	}
	if len(got.JVMArgs) != 0 {
		t.Errorf("JVMArgs = %#v，期望空", got.JVMArgs)
	}
	if got.Download.GameFilter != "release" {
		t.Errorf("game_filter 缺字段时应回退 release，实际 %q", got.Download.GameFilter)
	}
}

// 文件里显式写了 false 必须保留成 false，不能被默认值盖回去。
func TestLoadExplicitFalseIsPreserved(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, `{"custom_cursor":false,"network":{"use_mirrors":false,"receive_prerelease_updates":false}}`)

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if got.CustomCursor {
		t.Error("显式 custom_cursor=false 被覆盖了")
	}
	if got.Network.UseMirrors {
		t.Error("显式 use_mirrors=false 被覆盖了")
	}
	if got.Network.ReceivePrereleaseUpdates {
		t.Error("receive_prerelease_updates 应为 false")
	}
}

// LauncherGPUAcceleration 显式写入 true / false 都要原样往返；缺字段的平台默认值
// 由 TestDefault 与 TestLoadMissingFieldsKeepDefaults 覆盖。
func TestLauncherGPUAccelerationRoundTrip(t *testing.T) {
	dir := t.TempDir()
	for _, want := range []bool{true, false} {
		raw := `{"launcher_gpu_acceleration":true}`
		if !want {
			raw = `{"launcher_gpu_acceleration":false}`
		}
		writeRaw(t, dir, raw)

		got, err := Load(dir)
		if err != nil {
			t.Fatalf("Load 出错: %v", err)
		}
		if got.LauncherGPUAcceleration != want {
			t.Fatalf("显式 launcher_gpu_acceleration=%t 被覆盖为 %t", want, got.LauncherGPUAcceleration)
		}

		if err := Save(dir, got); err != nil {
			t.Fatalf("Save 出错: %v", err)
		}
		back, err := Load(dir)
		if err != nil {
			t.Fatalf("Load 出错: %v", err)
		}
		if back.LauncherGPUAcceleration != want {
			t.Errorf("launcher_gpu_acceleration=%t 往返后变成 %t", want, back.LauncherGPUAcceleration)
		}
	}
}

// TestAutoMemoryRoundTrip 断言全局自动内存缺省开启、旧配置缺字段仍为 true、
// 显式 false 能往返保留，并且该字段总是写进 settings.json。
func TestAutoMemoryRoundTrip(t *testing.T) {
	dir := t.TempDir()

	if def := Default(dir); !def.AutoMemory {
		t.Error("auto_memory 缺省应为 true")
	}

	writeRaw(t, dir, `{"theme":"light","max_memory_mb":4096}`)
	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if !got.AutoMemory {
		t.Fatal("旧配置缺 auto_memory 时应保持 true")
	}

	got.AutoMemory = false
	if err := Save(dir, got); err != nil {
		t.Fatalf("Save 出错: %v", err)
	}
	data, err := os.ReadFile(SettingsPath(dir))
	if err != nil {
		t.Fatalf("读取设置文件失败: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("解析设置文件失败: %v", err)
	}
	if v := string(raw["auto_memory"]); v != "false" {
		t.Errorf("落盘的 auto_memory = %s，期望 false", v)
	}

	back, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if back.AutoMemory {
		t.Error("显式 auto_memory=false 往返后应保持 false")
	}
	if back.MaxMemoryMB != 4096 {
		t.Errorf("MaxMemoryMB = %d，期望保留手动的 4096", back.MaxMemoryMB)
	}

	// 再切回自动分配，同样往返保留。
	back.AutoMemory = true
	if err := Save(dir, back); err != nil {
		t.Fatalf("Save 出错: %v", err)
	}
	again, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if !again.AutoMemory {
		t.Error("显式 auto_memory=true 往返后应保持 true")
	}
}

func TestLoadExplicitPrereleaseTrue(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, `{"network":{"receive_prerelease_updates":true}}`)

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if !got.Network.ReceivePrereleaseUpdates {
		t.Error("显式 receive_prerelease_updates=true 应被保留")
	}
	if !got.CustomCursor || !got.Network.UseMirrors {
		t.Error("嵌套对象里的缺省字段应保留默认 true")
	}
}

func TestLoadInvalidJSONReturnsErrorAndDefaults(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, `{"theme":`)

	got, err := Load(dir)
	if err == nil {
		t.Fatal("非法 JSON 应返回错误")
	}
	if want := Default(dir); !reflect.DeepEqual(got, want) {
		t.Errorf("解析失败时应返回默认配置兜底：\n got=%+v\nwant=%+v", got, want)
	}
}

func TestLoadUnknownFieldsAreIgnored(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, `{"theme":"light","未来才有的字段":123}`)

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("未知字段不该导致失败: %v", err)
	}
	if got.Theme != "light" {
		t.Errorf("Theme = %q，期望 light", got.Theme)
	}
}

// TestLoadIgnoresRemovedMicrosoftClientID 断言旧配置里的 microsoft_client_id 读取时忽略，
// 再次保存后不再写出（微软登录使用内置的公共客户端 ID）。
func TestLoadIgnoresRemovedMicrosoftClientID(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, `{"theme":"light","microsoft_client_id":"legacy-id"}`)

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("旧字段不该导致失败: %v", err)
	}
	if got.Theme != "light" {
		t.Errorf("Theme = %q，期望 light", got.Theme)
	}
	if err := Save(dir, got); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	data, err := os.ReadFile(SettingsPath(dir))
	if err != nil {
		t.Fatalf("读取保存后的配置失败: %v", err)
	}
	if strings.Contains(string(data), "microsoft_client_id") {
		t.Errorf("保存后的配置不应包含 microsoft_client_id: %s", data)
	}
}

func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()

	want := Settings{
		Theme:            "light",
		Language:         LanguageEnglish,
		CustomCursor:     false,
		Background:       "wallpaper-2021",
		GameDir:          filepath.Join(dir, "custom-game"),
		JavaPath:         filepath.Join(dir, "jdk17", "bin", "java.exe"),
		AutoMemory:       true,
		MaxMemoryMB:      4096,
		JVMArgs:          []string{"-XX:+UseG1GC", "-Dsun.java2d.dpiaware=true"},
		SelectedInstance: "1.20.1-forge-47.2.0",
		SelectedAccount:  "b50ad385-829d-3141-a216-7e7d7539ba7f",
		Launch: LaunchSettings{
			Tuning:          true,
			MinMemoryMB:     512,
			MetaspaceMB:     128,
			PreCommand:      "echo pre",
			PostCommand:     "echo post",
			ProcessPriority: PriorityBelowNormal,
			UseJavaw:        false,
		},
		Network: Network{
			ProxyMode:                "manual",
			ProxyURL:                 "http://127.0.0.1:7890",
			UseMirrors:               false,
			ReceivePrereleaseUpdates: true,
		},
		Download: Download{
			Enabled:    false,
			Threads:    8,
			ChunkSize:  2 << 20,
			Retries:    0,
			GameFilter: GameFilterAprilFools,
		},
	}

	if err := Save(dir, want); err != nil {
		t.Fatalf("Save 出错: %v", err)
	}

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("往返不一致：\n got=%+v\nwant=%+v", got, want)
	}
}

func TestSaveCreatesMissingDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b", "c")

	if err := Save(dir, Default(dir)); err != nil {
		t.Fatalf("Save 应自动创建目录，出错: %v", err)
	}
	info, err := os.Stat(SettingsPath(dir))
	if err != nil {
		t.Fatalf("配置文件未生成: %v", err)
	}
	if info.IsDir() {
		t.Error("配置文件路径是目录")
	}
}

// Save 写前要 Normalize：非法值落盘后必须是纠正过的值。
func TestSaveNormalizesBeforeWriting(t *testing.T) {
	dir := t.TempDir()

	bad := Settings{
		Theme:       "赛博朋克",
		Background:  "",
		GameDir:     "   ",
		MaxMemoryMB: -1,
		JVMArgs:     nil,
		Network: Network{
			ProxyMode:  "挡板",
			ProxyURL:   "  http://127.0.0.1:1080  ",
			UseMirrors: true,
		},
	}
	if err := Save(dir, bad); err != nil {
		t.Fatalf("Save 出错: %v", err)
	}

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if got.Theme != "dark" {
		t.Errorf("Theme = %q，期望回退 dark", got.Theme)
	}
	if got.Background != "random" {
		t.Errorf("Background = %q，期望回退 random", got.Background)
	}
	if want := filepath.Join(filepath.Dir(dir), ".minecraft"); got.GameDir != want {
		t.Errorf("GameDir = %q，期望回退 %q", got.GameDir, want)
	}
	if got.MaxMemoryMB != 2048 {
		t.Errorf("MaxMemoryMB = %d，期望回退 2048", got.MaxMemoryMB)
	}
	if got.Network.ProxyMode != "auto" {
		t.Errorf("ProxyMode = %q，期望回退 auto", got.Network.ProxyMode)
	}
	if got.JVMArgs == nil {
		t.Error("JVMArgs 应被规范成非 nil 空切片")
	}
}

func TestSaveIsAtomicAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()

	first := Default(dir)
	first.SelectedInstance = "1.20.1"
	if err := Save(dir, first); err != nil {
		t.Fatalf("首次 Save 出错: %v", err)
	}

	// 覆盖写：第二次 Save 后目录里只应有 settings.json，且内容是第二次的。
	second := first
	second.SelectedInstance = "fabric-1.20.1"
	if err := Save(dir, second); err != nil {
		t.Fatalf("二次 Save 出错: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir 出错: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("目录内容 = %v，期望只有 settings.json（不应残留临时文件）", names)
	}

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if got.SelectedInstance != "fabric-1.20.1" {
		t.Errorf("SelectedInstance = %q，期望 fabric-1.20.1", got.SelectedInstance)
	}
}

func TestSaveWritesReadableJSON(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, Default(dir)); err != nil {
		t.Fatalf("Save 出错: %v", err)
	}

	data, err := os.ReadFile(SettingsPath(dir))
	if err != nil {
		t.Fatalf("读回文件出错: %v", err)
	}
	if !json.Valid(data) {
		t.Fatalf("落盘内容不是合法 JSON:\n%s", data)
	}
	text := string(data)
	for _, want := range []string{`"theme"`, `"custom_cursor"`, `"launcher_gpu_acceleration"`, `"auto_memory"`, `"max_memory_mb"`, `"use_mirrors"`, `"receive_prerelease_updates"`, `"game_filter"`} {
		if !strings.Contains(text, want) {
			t.Errorf("落盘 JSON 缺少字段 %s:\n%s", want, text)
		}
	}
	if !strings.HasSuffix(text, "\n") {
		t.Error("落盘 JSON 应以换行结尾")
	}
	// proxy_url 带 omitempty，空值时不应出现。
	if strings.Contains(text, `"proxy_url"`) {
		t.Errorf("proxy_url 为空时应省略:\n%s", text)
	}
}

// 五档筛选值都要能原样落盘读回；all / old 这些跟默认值不同的取值尤其要保住。
func TestGameFilterRoundTrip(t *testing.T) {
	for _, filter := range []string{
		GameFilterAll, GameFilterRelease, GameFilterSnapshot, GameFilterAprilFools, GameFilterOld,
	} {
		t.Run(filter, func(t *testing.T) {
			dir := t.TempDir()
			s := Default(dir)
			s.Download.GameFilter = filter

			if err := Save(dir, s); err != nil {
				t.Fatalf("Save 出错: %v", err)
			}
			got, err := Load(dir)
			if err != nil {
				t.Fatalf("Load 出错: %v", err)
			}
			if got.Download.GameFilter != filter {
				t.Errorf("GameFilter = %q，期望 %q", got.Download.GameFilter, filter)
			}
		})
	}
}

// 手工改坏的 game_filter 要回退到默认值，而不是把非法值带进界面。
func TestLoadInvalidGameFilterFallsBack(t *testing.T) {
	for _, raw := range []string{`""`, `"snapshots"`, `"1.20.1"`, `null`} {
		dir := t.TempDir()
		writeRaw(t, dir, `{"download":{"game_filter":`+raw+`}}`)

		got, err := Load(dir)
		if err != nil {
			t.Fatalf("Load 出错: %v", err)
		}
		if got.Download.GameFilter != GameFilterRelease {
			t.Errorf("game_filter=%s 应回退 release，实际 %q", raw, got.Download.GameFilter)
		}
		// 同段里的其它字段仍走默认值。
		if got.Download.Threads != 8 || !got.Download.Enabled {
			t.Errorf("download 其它字段应保留默认值，实际 %+v", got.Download)
		}
	}
}

func TestNormalize(t *testing.T) {
	dir := t.TempDir()
	def := Default(dir)

	tests := []struct {
		name  string
		in    Settings
		check func(t *testing.T, got Settings)
	}{
		{
			name: "主题大小写与空白会被规整",
			in:   Settings{Theme: "  LIGHT  "},
			check: func(t *testing.T, got Settings) {
				if got.Theme != "light" {
					t.Errorf("Theme = %q，期望 light", got.Theme)
				}
			},
		},
		{
			name: "非法主题回退 dark",
			in:   Settings{Theme: "hacker-green"},
			check: func(t *testing.T, got Settings) {
				if got.Theme != "dark" {
					t.Errorf("Theme = %q，期望 dark", got.Theme)
				}
			},
		},
		{
			name: "空主题回退 dark",
			in:   Settings{Theme: ""},
			check: func(t *testing.T, got Settings) {
				if got.Theme != "dark" {
					t.Errorf("Theme = %q，期望 dark", got.Theme)
				}
			},
		},
		{
			name: "合法背景全部保留",
			in:   Settings{Background: "wallpaper-2016"},
			check: func(t *testing.T, got Settings) {
				if got.Background != "wallpaper-2016" {
					t.Errorf("Background = %q，期望 wallpaper-2016", got.Background)
				}
			},
		},
		{
			name: "非法背景回退 miyin",
			in:   Settings{Background: "nonexistent"},
			check: func(t *testing.T, got Settings) {
				if got.Background != "random" {
					t.Errorf("Background = %q，期望 random", got.Background)
				}
			},
		},
		{
			name: "空 GameDir 补成 <dataDir 同级>/.minecraft",
			in:   Settings{GameDir: ""},
			check: func(t *testing.T, got Settings) {
				if want := filepath.Join(filepath.Dir(dir), ".minecraft"); got.GameDir != want {
					t.Errorf("GameDir = %q，期望 %q", got.GameDir, want)
				}
			},
		},
		{
			name: "GameDir 做 Clean 但不改指定位置",
			in:   Settings{GameDir: filepath.Join(dir, "我的游戏") + string(filepath.Separator) + "."},
			check: func(t *testing.T, got Settings) {
				if want := filepath.Join(dir, "我的游戏"); got.GameDir != want {
					t.Errorf("GameDir = %q，期望 %q", got.GameDir, want)
				}
			},
		},
		{
			name: "JavaPath 去首尾空白",
			in:   Settings{JavaPath: "  /opt/jdk17/bin/java  "},
			check: func(t *testing.T, got Settings) {
				if got.JavaPath != "/opt/jdk17/bin/java" {
					t.Errorf("JavaPath = %q", got.JavaPath)
				}
			},
		},
		{
			name: "MaxMemoryMB 为 0 回退默认",
			in:   Settings{MaxMemoryMB: 0},
			check: func(t *testing.T, got Settings) {
				if got.MaxMemoryMB != def.MaxMemoryMB {
					t.Errorf("MaxMemoryMB = %d，期望 %d", got.MaxMemoryMB, def.MaxMemoryMB)
				}
			},
		},
		{
			name: "MaxMemoryMB 为负数回退默认",
			in:   Settings{MaxMemoryMB: -512},
			check: func(t *testing.T, got Settings) {
				if got.MaxMemoryMB != def.MaxMemoryMB {
					t.Errorf("MaxMemoryMB = %d，期望 %d", got.MaxMemoryMB, def.MaxMemoryMB)
				}
			},
		},
		{
			name: "MaxMemoryMB 合法值保留",
			in:   Settings{MaxMemoryMB: 8192},
			check: func(t *testing.T, got Settings) {
				if got.MaxMemoryMB != 8192 {
					t.Errorf("MaxMemoryMB = %d，期望 8192", got.MaxMemoryMB)
				}
			},
		},
		{
			name: "JVMArgs 为 nil 时补成空切片",
			in:   Settings{JVMArgs: nil},
			check: func(t *testing.T, got Settings) {
				if got.JVMArgs == nil {
					t.Error("JVMArgs 不该是 nil")
				}
				if len(got.JVMArgs) != 0 {
					t.Errorf("JVMArgs = %#v，期望空", got.JVMArgs)
				}
			},
		},
		{
			name: "JVMArgs 原样保留",
			in:   Settings{JVMArgs: []string{"-XX:+UseZGC", ""}},
			check: func(t *testing.T, got Settings) {
				if want := []string{"-XX:+UseZGC", ""}; !reflect.DeepEqual(got.JVMArgs, want) {
					t.Errorf("JVMArgs = %#v，期望 %#v", got.JVMArgs, want)
				}
			},
		},
		{
			name: "ProxyMode 非法回退 auto",
			in:   Settings{Network: Network{ProxyMode: "socks5"}},
			check: func(t *testing.T, got Settings) {
				if got.Network.ProxyMode != "auto" {
					t.Errorf("ProxyMode = %q，期望 auto", got.Network.ProxyMode)
				}
			},
		},
		{
			name: "ProxyMode manual 保留，URL 去空白",
			in:   Settings{Network: Network{ProxyMode: "MANUAL", ProxyURL: "  http://127.0.0.1:7890  "}},
			check: func(t *testing.T, got Settings) {
				if got.Network.ProxyMode != "manual" {
					t.Errorf("ProxyMode = %q，期望 manual", got.Network.ProxyMode)
				}
				if got.Network.ProxyURL != "http://127.0.0.1:7890" {
					t.Errorf("ProxyURL = %q", got.Network.ProxyURL)
				}
			},
		},
		{
			name: "非 manual 模式下 ProxyURL 不清空（避免丢配置）",
			in:   Settings{Network: Network{ProxyMode: "auto", ProxyURL: "http://127.0.0.1:7890"}},
			check: func(t *testing.T, got Settings) {
				if got.Network.ProxyURL != "http://127.0.0.1:7890" {
					t.Errorf("ProxyURL = %q，期望保留", got.Network.ProxyURL)
				}
			},
		},
		{
			name: "game_filter 合法值保留",
			in:   Settings{Download: Download{GameFilter: "april_fools"}},
			check: func(t *testing.T, got Settings) {
				if got.Download.GameFilter != "april_fools" {
					t.Errorf("GameFilter = %q，期望 april_fools", got.Download.GameFilter)
				}
			},
		},
		{
			name: "game_filter 大小写与空白会被规整",
			in:   Settings{Download: Download{GameFilter: "  Snapshot  "}},
			check: func(t *testing.T, got Settings) {
				if got.Download.GameFilter != "snapshot" {
					t.Errorf("GameFilter = %q，期望 snapshot", got.Download.GameFilter)
				}
			},
		},
		{
			name: "game_filter 空串回退 release",
			in:   Settings{Download: Download{GameFilter: ""}},
			check: func(t *testing.T, got Settings) {
				if got.Download.GameFilter != "release" {
					t.Errorf("GameFilter = %q，期望 release", got.Download.GameFilter)
				}
			},
		},
		{
			name: "game_filter 非法值回退 release",
			in:   Settings{Download: Download{GameFilter: "beta"}},
			check: func(t *testing.T, got Settings) {
				if got.Download.GameFilter != "release" {
					t.Errorf("GameFilter = %q，期望 release", got.Download.GameFilter)
				}
			},
		},
		{
			name: "bool 默认值不会被 Normalize 改动",
			in:   Settings{Network: Network{UseMirrors: false, ReceivePrereleaseUpdates: false}},
			check: func(t *testing.T, got Settings) {
				if got.Network.UseMirrors || got.Network.ReceivePrereleaseUpdates {
					t.Error("Normalize 不应把显式 false 改为 true")
				}
			},
		},
		{
			name: "选中项去首尾空白",
			in:   Settings{SelectedInstance: " 1.20.1 ", SelectedAccount: " abc "},
			check: func(t *testing.T, got Settings) {
				if got.SelectedInstance != "1.20.1" || got.SelectedAccount != "abc" {
					t.Errorf("选中项 = %q / %q", got.SelectedInstance, got.SelectedAccount)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.in
			got.Normalize(dir)
			tc.check(t, got)
		})
	}
}

func TestNormalizeNilReceiverDoesNotPanic(t *testing.T) {
	var s *Settings
	s.Normalize(t.TempDir()) // 不应 panic
}

func TestSettingsPath(t *testing.T) {
	dir := t.TempDir()
	if want := filepath.Join(dir, "settings.json"); SettingsPath(dir) != want {
		t.Errorf("SettingsPath = %q，期望 %q", SettingsPath(dir), want)
	}
}

// dataDir 位置上是个普通文件时，Save 必须报错而不是静默失败。
func TestSaveFailsWhenDataDirIsAFile(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.WriteFile(dataDir, []byte("我不是目录"), 0o644); err != nil {
		t.Fatalf("准备测试文件失败: %v", err)
	}

	if err := Save(dataDir, Default(dataDir)); err == nil {
		t.Fatal("dataDir 是文件时 Save 应返回错误")
	}
}

// 目标路径被占成目录时 rename 会失败：要报错，并且不能残留临时文件。
func TestSaveFailsWhenTargetIsDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(SettingsPath(dir), 0o755); err != nil {
		t.Fatalf("创建同名目录失败: %v", err)
	}

	if err := Save(dir, Default(dir)); err == nil {
		t.Fatal("settings.json 是目录时 Save 应返回错误")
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
		t.Errorf("失败后目录内容 = %v，期望只剩 settings.json（临时文件应被清理）", names)
	}
}

// 配置文件位置是个目录（读不了）时：返回错误 + 默认配置兜底。
func TestLoadFailsWhenConfigIsDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(SettingsPath(dir), 0o755); err != nil {
		t.Fatalf("创建同名目录失败: %v", err)
	}

	got, err := Load(dir)
	if err == nil {
		t.Fatal("配置文件是目录时 Load 应返回错误")
	}
	if want := Default(dir); !reflect.DeepEqual(got, want) {
		t.Errorf("出错时应返回默认配置兜底：\n got=%+v\nwant=%+v", got, want)
	}
}

// writeRaw 把原始 JSON 文本写进 <dir>/settings.json，用于模拟手工改过的配置文件。
func writeRaw(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(SettingsPath(dir), []byte(content), 0o644); err != nil {
		t.Fatalf("写测试配置失败: %v", err)
	}
}

// 旧配置文件里没有 language 与 launch 段时应补齐默认值，且显式写的 false 要保住。
func TestLoadLaunchDefaultsWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, `{"theme":"dark","max_memory_mb":4096}`)

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if got.Language != LanguageChinese {
		t.Errorf("Language = %q，期望缺省 zh-CN", got.Language)
	}
	if !got.Launch.Tuning || !got.Launch.UseJavaw {
		t.Errorf("Tuning / UseJavaw 缺字段时应为 true: %+v", got.Launch)
	}
	if got.Launch.ProcessPriority != PriorityNormal {
		t.Errorf("ProcessPriority = %q，期望 normal", got.Launch.ProcessPriority)
	}
	if got.Launch.MinMemoryMB != 0 || got.Launch.MetaspaceMB != 0 {
		t.Errorf("内存上下限缺字段时应为 0: %+v", got.Launch)
	}

	// launch 段只写了部分字段时，其余字段仍保留默认 true。
	writeRaw(t, dir, `{"launch":{"min_memory_mb":512,"tuning":false}}`)
	got, err = Load(dir)
	if err != nil {
		t.Fatalf("Load 出错: %v", err)
	}
	if got.Launch.Tuning {
		t.Error("显式 tuning=false 应被保留")
	}
	if !got.Launch.UseJavaw {
		t.Error("launch 段缺少 use_javaw 时应保留默认 true")
	}
	if got.Launch.MinMemoryMB != 512 {
		t.Errorf("MinMemoryMB = %d，期望 512", got.Launch.MinMemoryMB)
	}
}

func TestNormalizeLaunchRanges(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name            string
		language        string
		maxMemoryMB     int
		minMemoryMB     int
		metaspaceMB     int
		priority        string
		wantLanguage    string
		wantMinMemory   int
		wantMetaspaceMB int
		wantProcessPrio string
	}{
		{"非法语言回退中文", "fr-FR", 2048, 0, 0, "normal", LanguageChinese, 0, 0, PriorityNormal},
		{"英文保留", "en-US", 2048, 0, 0, "low", LanguageEnglish, 0, 0, PriorityLow},
		{"初始内存过小归零", "zh-CN", 2048, 64, 0, "normal", LanguageChinese, 0, 0, PriorityNormal},
		{"初始内存超过上限归零", "zh-CN", 2048, 4096, 0, "normal", LanguageChinese, 0, 0, PriorityNormal},
		{"初始内存合法保留", "zh-CN", 4096, 2048, 0, "normal", LanguageChinese, 2048, 0, PriorityNormal},
		{"元空间过小归零", "zh-CN", 2048, 0, 8, "normal", LanguageChinese, 0, 0, PriorityNormal},
		{"元空间过大归零", "zh-CN", 2048, 0, 8192, "normal", LanguageChinese, 0, 0, PriorityNormal},
		{"元空间合法保留", "zh-CN", 2048, 0, 512, "normal", LanguageChinese, 0, 512, PriorityNormal},
		{"优先级非法回退", "zh-CN", 2048, 0, 0, "realtime", LanguageChinese, 0, 0, PriorityNormal},
		{"优先级 high 保留", "zh-CN", 2048, 0, 0, "high", LanguageChinese, 0, 0, PriorityHigh},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Default(dir)
			s.Language = c.language
			s.MaxMemoryMB = c.maxMemoryMB
			s.Launch.MinMemoryMB = c.minMemoryMB
			s.Launch.MetaspaceMB = c.metaspaceMB
			s.Launch.ProcessPriority = c.priority
			s.Normalize(dir)

			if s.Language != c.wantLanguage {
				t.Errorf("Language = %q，期望 %q", s.Language, c.wantLanguage)
			}
			if s.Launch.MinMemoryMB != c.wantMinMemory {
				t.Errorf("MinMemoryMB = %d，期望 %d", s.Launch.MinMemoryMB, c.wantMinMemory)
			}
			if s.Launch.MetaspaceMB != c.wantMetaspaceMB {
				t.Errorf("MetaspaceMB = %d，期望 %d", s.Launch.MetaspaceMB, c.wantMetaspaceMB)
			}
			if s.Launch.ProcessPriority != c.wantProcessPrio {
				t.Errorf("ProcessPriority = %q，期望 %q", s.Launch.ProcessPriority, c.wantProcessPrio)
			}
		})
	}
}

// TestSaveWritesPortableGameDir 断言默认游戏目录以相对值 .minecraft 写入配置，
// 复制启动器到新目录后仍解析到新目录下的 .minecraft。
func TestSaveWritesPortableGameDir(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, Default(dir)); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	data, err := os.ReadFile(SettingsPath(dir))
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	if raw["game_dir"] != ".minecraft" {
		t.Fatalf("写入的 game_dir = %v，期望 .minecraft", raw["game_dir"])
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if want := filepath.Join(filepath.Dir(dir), ".minecraft"); got.GameDir != want {
		t.Fatalf("Load GameDir = %q，期望 %q", got.GameDir, want)
	}
}

// TestLoadResolvesRelativeGameDir 断言相对 game_dir 相对启动器目录解析。
func TestLoadResolvesRelativeGameDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(SettingsPath(dir), []byte(`{"game_dir":"my-game"}`), 0o644); err != nil {
		t.Fatalf("写配置失败: %v", err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if want := filepath.Join(filepath.Dir(dir), "my-game"); got.GameDir != want {
		t.Fatalf("GameDir = %q，期望 %q", got.GameDir, want)
	}
}

// TestLoadMigratesLegacyAbsoluteDefault 断言旧版本写下的默认绝对路径（父目录带 .miyin）
// 在复制启动器后被迁移到当前目录的默认 .minecraft。
func TestLoadMigratesLegacyAbsoluteDefault(t *testing.T) {
	root := t.TempDir()
	oldData := filepath.Join(root, "old-launcher", ".miyin")
	newData := filepath.Join(root, "new-launcher", ".miyin")
	for _, dir := range []string{oldData, newData} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("创建目录失败: %v", err)
		}
	}
	legacy := filepath.Join(filepath.Dir(oldData), ".minecraft")
	body, _ := json.Marshal(map[string]any{"game_dir": legacy})
	if err := os.WriteFile(SettingsPath(newData), body, 0o644); err != nil {
		t.Fatalf("写配置失败: %v", err)
	}
	got, err := Load(newData)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if want := filepath.Join(filepath.Dir(newData), ".minecraft"); got.GameDir != want {
		t.Fatalf("GameDir = %q，期望迁移到 %q", got.GameDir, want)
	}
}

// TestLoadKeepsCustomAbsoluteGameDir 断言自定义绝对目录不会被迁移成默认目录。
func TestLoadKeepsCustomAbsoluteGameDir(t *testing.T) {
	dir := t.TempDir()
	custom := filepath.Join(t.TempDir(), "games", "my-pack")
	if err := os.MkdirAll(filepath.Dir(custom), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	body, _ := json.Marshal(map[string]any{"game_dir": custom})
	if err := os.WriteFile(SettingsPath(dir), body, 0o644); err != nil {
		t.Fatalf("写配置失败: %v", err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if got.GameDir != filepath.Clean(custom) {
		t.Fatalf("GameDir = %q，期望保留自定义目录 %q", got.GameDir, custom)
	}
	if err := Save(dir, got); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	data, _ := os.ReadFile(SettingsPath(dir))
	var raw map[string]any
	_ = json.Unmarshal(data, &raw)
	if raw["game_dir"] != filepath.Clean(custom) {
		t.Fatalf("保存后的 game_dir = %v，期望保持绝对路径", raw["game_dir"])
	}
}
