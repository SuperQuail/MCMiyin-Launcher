package launch

import (
	"strings"
	"testing"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// stubHost 固定主机探测结果（系统版本与物理内存），让参数装配不依赖跑测试的机器。
func stubHost(t *testing.T, osVersion string, memoryBytes uint64) {
	t.Helper()
	oldVersion, oldMemory := systemVersionOf, physicalMemoryOf
	systemVersionOf = func() string { return osVersion }
	physicalMemoryOf = func() uint64 { return memoryBytes }
	t.Cleanup(func() {
		systemVersionOf, physicalMemoryOf = oldVersion, oldMemory
	})
}

// prepareModernWithOptions 用 1.20.1 的现代版本 JSON 装配一次启动方案。
func prepareModernWithOptions(t *testing.T, j java.Java, opts Options) *Plan {
	t.Helper()
	g := prepareModernGame(t, modernVersion1201())
	stubJava(t, j)
	stubHost(t, "10.0.22631", 16<<30)
	opts.GameDir = g.root
	opts.InstanceID = "1.20.1"
	if opts.Account.Name == "" {
		opts.Account = Account{Name: "Alex"}
	}
	if opts.OS == "" {
		opts.OS = "windows"
	}
	if opts.Arch == "" {
		opts.Arch = "x86_64"
	}
	plan, err := Prepare(&opts)
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	return plan
}

// java17 是 64 位 Java 17。
func java17() java.Java {
	return java.Java{Path: `C:\jdk17\bin\java.exe`, Version: "17.0.9", Major: 17, Arch: "x86_64"}
}

// TestPrepareTuningArgs 断言调优开启时追加 HMCL 的优化参数组。
func TestPrepareTuningArgs(t *testing.T) {
	plan := prepareModernWithOptions(t, java17(), Options{Tuning: true})

	for _, want := range []string{
		"-XX:+UnlockExperimentalVMOptions",
		"-XX:+UnlockDiagnosticVMOptions",
		"-XX:+UseG1GC",
		"-XX:G1MixedGCCountTarget=5",
		"-XX:G1NewSizePercent=20",
		"-XX:G1ReservePercent=20",
		"-XX:MaxGCPauseMillis=50",
		"-XX:G1HeapRegionSize=32m",
		"-XX:-DontCompileHugeMethods",
		"-XX:MaxNodeLimit=240000",
		"-XX:NodeLimitFudgeFactor=8000",
		"-XX:TieredCompileTaskTimeout=10000",
		"-XX:ReservedCodeCacheSize=400M",
		"-XX:NonNMethodCodeHeapSize=12M",
		"-XX:ProfiledCodeHeapSize=194M",
		"-XX:NmethodSweepActivity=1",
	} {
		if !containsArg(plan.Arguments, want) {
			t.Errorf("调优开启时参数里应包含 %q", want)
		}
	}
	// Java 17 不追加只对老版本 / 新版本生效的项。
	for _, notWant := range []string{"-XX:MaxInlineLevel=15", "--illegal-access=permit", "-XX:+UseCompactObjectHeaders"} {
		if containsArg(plan.Arguments, notWant) {
			t.Errorf("Java 17 不该出现 %q", notWant)
		}
	}
	if containsArg(plan.Arguments, "-Xss") {
		t.Errorf("64 位 Java 不该追加 -Xss")
	}
	// 调优参数排在主类之前。
	mainIdx := indexOfArg(plan.Arguments, plan.MainClass)
	if idx := indexOfArg(plan.Arguments, "-XX:+UseG1GC"); idx < 0 || idx > mainIdx {
		t.Errorf("-XX:+UseG1GC 应排在主类之前，实际位置 %d（主类 %d）", idx, mainIdx)
	}
}

// TestPrepareTuningDisabled 断言关闭调优时不追加优化组，但基础参数照旧。
func TestPrepareTuningDisabled(t *testing.T) {
	plan := prepareModernWithOptions(t, java17(), Options{Tuning: false})

	for _, notWant := range []string{
		"-XX:+UnlockExperimentalVMOptions",
		"-XX:+UseG1GC",
		"-XX:ReservedCodeCacheSize=400M",
		"-XX:NmethodSweepActivity=1",
	} {
		if containsArg(plan.Arguments, notWant) {
			t.Errorf("调优关闭时不该追加 %q", notWant)
		}
	}
	for _, want := range []string{
		"-XX:-OmitStackTraceInFastThrow",
		"-Dminecraft.client.jar=" + plan.ClientJar,
		"-Dfile.encoding=UTF-8",
		"-Dlog4j2.formatMsgNoLookups=true",
		"-Djava.rmi.server.useCodebaseOnly=true",
		"-Dcom.sun.jndi.rmi.object.trustURLCodebase=false",
		"-Dcom.sun.jndi.cosnaming.object.trustURLCodebase=false",
	} {
		if !containsArg(plan.Arguments, want) {
			t.Errorf("调优关闭时基础参数 %q 仍应存在", want)
		}
	}
}

// TestPrepareTuningJava8And32Bit 断言 Java 8 的调优项与 32 位 JVM 的 -Xss。
func TestPrepareTuningJava8And32Bit(t *testing.T) {
	stubHost(t, "10.0.22631", 2<<30) // 物理内存 2 GiB：不追加代码缓存一组
	plan := prepareModernWithOptions(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86"}, Options{Tuning: true})

	if !containsArg(plan.Arguments, "-XX:MaxInlineLevel=15") {
		t.Error("Java 8 应追加 -XX:MaxInlineLevel=15")
	}
	if containsArg(plan.Arguments, "-XX:ReservedCodeCacheSize=400M") {
		t.Error("物理内存不足 4 GiB 时不该追加代码缓存参数")
	}
	// 32 位 JVM：线程栈上限写成 -Xss1m（与 HMCL 的 addDefault("-Xss","1m") 一致）。
	if !containsArg(plan.Arguments, "-Xss1m") {
		t.Errorf("32 位 Java 应追加 -Xss1m，实际: %v", plan.Arguments)
	}
}

// TestPrepareTuningVersionSpecific 断言按 Java 版本追加的兼容参数。
func TestPrepareTuningVersionSpecific(t *testing.T) {
	cases := []struct {
		name    string
		java    java.Java
		want    []string
		notWant []string
	}{
		{
			name:    "Java 16 允许 illegal access",
			java:    java.Java{Path: `C:\jdk16\bin\java.exe`, Version: "16.0.2", Major: 16, Arch: "x86_64"},
			want:    []string{"--illegal-access=permit"},
			notWant: []string{"-XX:+UseCompactObjectHeaders"},
		},
		{
			name:    "Java 24 允许 sun.misc.unsafe",
			java:    java.Java{Path: `C:\jdk24\bin\java.exe`, Version: "24.0.1", Major: 24, Arch: "x86_64"},
			want:    []string{"--sun-misc-unsafe-memory-access=allow"},
			notWant: []string{"-XX:+UseCompactObjectHeaders"},
		},
		{
			name: "Java 25 开启紧凑对象头",
			java: java.Java{Path: `C:\jdk25\bin\java.exe`, Version: "25", Major: 25, Arch: "x86_64"},
			want: []string{"-XX:+UseCompactObjectHeaders", "--sun-misc-unsafe-memory-access=allow"},
		},
		{
			name:    "Java 21 关闭 Base64 内联（21.0.5 在受影响区间内）",
			java:    java.Java{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.5", Major: 21, Arch: "x86_64"},
			want:    []string{"-XX:-UseBASE64Intrinsics"},
			notWant: []string{"-XX:+UseCompactObjectHeaders"},
		},
		{
			name:    "Java 21 新版本不再关闭 Base64 内联",
			java:    java.Java{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.13.1+1", Major: 21, Arch: "x86_64"},
			want:    nil,
			notWant: []string{"-XX:-UseBASE64Intrinsics"},
		},
		{
			name:    "非 x86_64 不关闭 Base64 内联",
			java:    java.Java{Path: `C:\jdk21\bin\java.exe`, Version: "21.0.5", Major: 21, Arch: "arm64"},
			want:    nil,
			notWant: []string{"-XX:-UseBASE64Intrinsics"},
		},
		{
			name:    "调优关闭时不追加版本兼容参数",
			java:    java.Java{Path: `C:\jdk16\bin\java.exe`, Version: "16.0.2", Major: 16, Arch: "x86_64"},
			want:    nil,
			notWant: []string{"--illegal-access=permit"},
		},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tuning := i != len(cases)-1 // 最后一个用例验证调优关闭
			plan := prepareModernWithOptions(t, c.java, Options{Tuning: tuning})
			for _, want := range c.want {
				if !containsArg(plan.Arguments, want) {
					t.Errorf("参数里应包含 %q: %v", want, plan.Arguments)
				}
			}
			for _, notWant := range c.notWant {
				if containsArg(plan.Arguments, notWant) {
					t.Errorf("参数里不该出现 %q", notWant)
				}
			}
		})
	}
}

// TestPrepareTuningRespectsUserChoice 断言用户自己写过的选项不被默认值覆盖。
func TestPrepareTuningRespectsUserChoice(t *testing.T) {
	plan := prepareModernWithOptions(t, java17(), Options{
		Tuning:  true,
		JVMArgs: []string{"-XX:+UseZGC", "-XX:MaxNodeLimit=100000"},
	})

	if containsArg(plan.Arguments, "-XX:+UseG1GC") {
		t.Error("用户已选 ZGC 时不该再追加 G1GC")
	}
	if containsArg(plan.Arguments, "-XX:G1HeapRegionSize=32m") {
		t.Error("用户已选其它 GC 时不该追加 G1GC 参数组")
	}
	if containsArg(plan.Arguments, "-XX:MaxNodeLimit=240000") {
		t.Error("用户已指定 MaxNodeLimit 时不该再追加默认值")
	}
	if countArg(plan.Arguments, "-XX:MaxNodeLimit=100000") != 1 {
		t.Error("用户指定的 MaxNodeLimit 应原样保留")
	}
}

// TestPrepareMemoryLimits 断言内存上下限与元空间参数的写法按 Java 版本区分。
func TestPrepareMemoryLimits(t *testing.T) {
	plan := prepareModernWithOptions(t, java17(), Options{Tuning: true, MaxMemoryMB: 4096, MinMemoryMB: 1024, MetaspaceMB: 256})
	if !containsArg(plan.Arguments, "-Xms1024m") {
		t.Errorf("应追加 -Xms1024m: %v", plan.Arguments)
	}
	if !containsArg(plan.Arguments, "-XX:MetaspaceSize=256m") {
		t.Errorf("Java 8 之后应追加 -XX:MetaspaceSize=256m: %v", plan.Arguments)
	}
	if plan.Arguments[0] != "-Xmx4096m" {
		t.Errorf("第一个参数应是 -Xmx4096m，实际 %q", plan.Arguments[0])
	}

	// Java 7 用永久代：-XX:PermSize。
	plan = prepareModernWithOptions(t, java.Java{Path: `C:\jdk7\bin\java.exe`, Version: "1.7.0_80", Major: 7, Arch: "x86_64"},
		Options{Tuning: true, MaxMemoryMB: 2048, MinMemoryMB: 512, MetaspaceMB: 128})
	if !containsArg(plan.Arguments, "-XX:PermSize=128m") {
		t.Errorf("Java 8 之前应追加 -XX:PermSize=128m: %v", plan.Arguments)
	}
	if containsArg(plan.Arguments, "-XX:MetaspaceSize=128m") {
		t.Error("Java 8 之前不该追加 -XX:MetaspaceSize")
	}

	// 初始内存大于最大内存时不追加 -Xms。
	plan = prepareModernWithOptions(t, java17(), Options{MaxMemoryMB: 1024, MinMemoryMB: 2048})
	if containsArg(plan.Arguments, "-Xms2048m") {
		t.Error("初始内存超过上限时不该追加 -Xms")
	}
}

// TestPrepareProxyArgs 断言代理设置转成 JVM 代理参数。
func TestPrepareProxyArgs(t *testing.T) {
	cases := []struct {
		name    string
		proxy   ProxySettings
		want    []string
		notWant []string
	}{
		{
			name:  "auto 交给系统代理",
			proxy: ProxySettings{Mode: "auto"},
			want:  []string{"-Djava.net.useSystemProxies=true"},
		},
		{
			name:    "off 不追加",
			proxy:   ProxySettings{Mode: "off"},
			want:    nil,
			notWant: []string{"-Djava.net.useSystemProxies=true"},
		},
		{
			name:  "manual http 带用户名密码",
			proxy: ProxySettings{Mode: "manual", URL: "http://user:secret@127.0.0.1:7890"},
			want: []string{
				"-Dhttp.proxyHost=127.0.0.1",
				"-Dhttp.proxyPort=7890",
				"-Dhttps.proxyHost=127.0.0.1",
				"-Dhttps.proxyPort=7890",
				"-Dhttp.proxyUser=user",
				"-Dhttp.proxyPassword=secret",
				"-Dhttps.proxyUser=user",
				"-Dhttps.proxyPassword=secret",
			},
		},
		{
			name:  "manual socks5",
			proxy: ProxySettings{Mode: "manual", URL: "socks5://127.0.0.1:1080"},
			want: []string{
				"-DsocksProxyHost=127.0.0.1",
				"-DsocksProxyPort=1080",
			},
			notWant: []string{"-Dhttp.proxyHost=127.0.0.1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := prepareModernWithOptions(t, java17(), Options{Proxy: c.proxy})
			for _, want := range c.want {
				if !containsArg(plan.Arguments, want) {
					t.Errorf("参数里应包含 %q", want)
				}
			}
			for _, notWant := range c.notWant {
				if containsArg(plan.Arguments, notWant) {
					t.Errorf("参数里不该出现 %q", notWant)
				}
			}
		})
	}
}

// TestPrepareProxySuppressedByUser 断言用户 / 版本 JSON 已写代理参数时不再追加。
func TestPrepareProxySuppressedByUser(t *testing.T) {
	plan := prepareModernWithOptions(t, java17(), Options{
		Proxy:   ProxySettings{Mode: "auto"},
		JVMArgs: []string{"-Dhttp.proxyHost=10.0.0.1", "-Dhttp.proxyPort=8080"},
	})
	if containsArg(plan.Arguments, "-Djava.net.useSystemProxies=true") {
		t.Error("已有代理参数时不该再追加 -Djava.net.useSystemProxies")
	}
}

// TestPreparePlatformDefaults 断言 legacy 版本的平台默认参数与 user.home / dock 参数。
func TestPreparePlatformDefaults(t *testing.T) {
	t.Run("Windows 10 的 legacy 版本", func(t *testing.T) {
		g := prepareLegacyGame(t)
		stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})
		stubHost(t, "10.0.22631", 8<<30)
		plan, err := Prepare(&Options{
			GameDir: g.root, InstanceID: "1.7.10", Account: Account{Name: "Steve"},
			OS: "windows", Arch: "x86_64",
		})
		if err != nil {
			t.Fatalf("Prepare 失败: %v", err)
		}
		for _, want := range []string{
			"-XX:HeapDumpPath=MojangTricksIntelDriversForPerformance_javaw.exe_minecraft.exe.heapdump",
			"-Dos.name=Windows 10",
			"-Dos.version=10.0",
		} {
			if !containsArg(plan.Arguments, want) {
				t.Errorf("Windows 10 的 legacy 版本应追加 %q", want)
			}
		}
	})

	t.Run("Windows 7 不加 os 参数", func(t *testing.T) {
		g := prepareLegacyGame(t)
		stubJava(t, java.Java{Path: `C:\jdk8\bin\java.exe`, Version: "1.8.0_392", Major: 8, Arch: "x86_64"})
		stubHost(t, "6.1.7601", 8<<30)
		plan, err := Prepare(&Options{
			GameDir: g.root, InstanceID: "1.7.10", Account: Account{Name: "Steve"},
			OS: "windows", Arch: "x86_64",
		})
		if err != nil {
			t.Fatalf("Prepare 失败: %v", err)
		}
		if containsArg(plan.Arguments, "-Dos.name=Windows 10") {
			t.Error("Windows 7 不该追加 -Dos.name=Windows 10")
		}
	})

	t.Run("Linux 追加 user.home", func(t *testing.T) {
		g := prepareModernGame(t, modernVersion1201())
		g.writeZip("libraries/org/lwjgl/lwjgl/3.3.3/lwjgl-3.3.3-natives-linux.jar", map[string]string{"linux/x64/liblwjgl.so": "fake so"})
		stubJava(t, java17())
		stubHost(t, "6.8.0-45-generic", 8<<30)
		plan, err := Prepare(&Options{
			GameDir: g.root, InstanceID: "1.20.1", Account: Account{Name: "Alex"},
			OS: "linux", Arch: "x86_64",
		})
		if err != nil {
			t.Fatalf("Prepare 失败: %v", err)
		}
		found := false
		for _, a := range plan.Arguments {
			if strings.HasPrefix(a, "-Duser.home=") {
				found = true
			}
		}
		if !found {
			t.Errorf("非 Windows 平台应追加 -Duser.home: %v", plan.Arguments)
		}
	})

	t.Run("macOS 追加 dock 名称", func(t *testing.T) {
		plan := prepareModernWithOptions(t, java17(), Options{OS: "osx", Arch: "x86_64", InstanceName: "我的世界"})
		if !containsArg(plan.Arguments, "-Xdock:name=Minecraft 我的世界") {
			t.Errorf("macOS 应追加 -Xdock:name: %v", plan.Arguments)
		}
	})
}

// baseName 返回路径最后一段（用于测试里构造期望值）。
func baseName(path string) string {
	idx := strings.LastIndexAny(path, `/\`)
	if idx < 0 {
		return path
	}
	return path[idx+1:]
}

// TestPrepareOSVersionRules 断言 os.version 规则按探测到的系统版本求值。
func TestPrepareOSVersionRules(t *testing.T) {
	t.Run("Windows 10 命中 ^10\\. 规则", func(t *testing.T) {
		plan := prepareModernWithOptions(t, java17(), Options{})
		if countArg(plan.Arguments, "-Dos.name=Windows 10") != 1 {
			t.Errorf("Windows 10 上应命中版本规则并追加一次 -Dos.name=Windows 10: %v", plan.Arguments)
		}
	})

	t.Run("Windows 8.1 不命中", func(t *testing.T) {
		g := prepareModernGame(t, modernVersion1201())
		stubJava(t, java17())
		stubHost(t, "6.3.9600", 8<<30)
		plan, err := Prepare(&Options{
			GameDir: g.root, InstanceID: "1.20.1", Account: Account{Name: "Alex"},
			OS: "windows", Arch: "x86_64",
		})
		if err != nil {
			t.Fatalf("Prepare 失败: %v", err)
		}
		if containsArg(plan.Arguments, "-Dos.name=Windows 10") {
			t.Error("Windows 8.1 不该命中 ^10\\. 规则")
		}
	})

	t.Run("显式传入的系统版本优先", func(t *testing.T) {
		g := prepareModernGame(t, modernVersion1201())
		stubJava(t, java17())
		stubHost(t, "10.0.22631", 8<<30)
		plan, err := Prepare(&Options{
			GameDir: g.root, InstanceID: "1.20.1", Account: Account{Name: "Alex"},
			OS: "windows", Arch: "x86_64", OSVersion: "6.3.9600",
		})
		if err != nil {
			t.Fatalf("Prepare 失败: %v", err)
		}
		if containsArg(plan.Arguments, "-Dos.name=Windows 10") {
			t.Error("OSVersion 显式给出 6.3 时不该命中 Windows 10 规则")
		}
	})
}
