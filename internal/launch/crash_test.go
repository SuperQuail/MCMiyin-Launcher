package launch

import (
	"strings"
	"testing"
)

func TestAnalyzeCrash(t *testing.T) {
	cases := []struct {
		name     string
		report   string
		logTail  string
		exitCode int
		want     string // 期望的 reason 子串
	}{
		{
			name:     "Java 版本不兼容",
			report:   "java.lang.UnsupportedClassVersionError: net/minecraft/client/main/Main has been compiled by a more recent version of the Java Runtime (class file version 61.0)",
			exitCode: 1,
			want:     "Java 版本与游戏不兼容",
		},
		{
			name:     "内存不足",
			report:   "java.lang.OutOfMemoryError: Java heap space",
			exitCode: 1,
			want:     "内存不足，请调大最大内存或关闭其他程序",
		},
		{
			name:     "缺少依赖类（crash-report）",
			report:   "java.lang.NoClassDefFoundError: org/lwjgl/glfw/GLFW\n\tat net.minecraft.client.Main.main(Main.java:10)",
			exitCode: 1,
			want:     "缺少依赖类：org/lwjgl/glfw/GLFW（游戏文件不完整或加载器安装不完整）",
		},
		{
			name:     "缺少依赖类（日志）",
			logTail:  "Exception in thread \"main\" java.lang.ClassNotFoundException: com.example.Missing",
			exitCode: 1,
			want:     "缺少依赖类：com.example.Missing",
		},
		{
			name:     "缺少依赖类（Could not initialize class）",
			report:   "java.lang.NoClassDefFoundError: Could not initialize class com.example.Foo",
			exitCode: 1,
			want:     "缺少依赖类：com.example.Foo",
		},
		{
			name:     "Mixin 应用失败",
			report:   "org.spongepowered.asm.mixin.throwables.MixinApplyError: Mixin apply failed",
			exitCode: 1,
			want:     "模组或加载器问题",
		},
		{
			name:     "模组依赖解析失败",
			report:   "net.fabricmc.loader.impl.FormattedException: ModResolutionException: mod 'a' requires 'b'",
			exitCode: 1,
			want:     "ModResolutionException",
		},
		{
			name:     "模块解析失败",
			report:   "java.lang.module.ResolutionException: ModuleResolutionException: ...",
			exitCode: 1,
			want:     "ModuleResolutionException",
		},
		{
			name:     "GLFW 初始化失败",
			report:   "GLFW error 65542: WGL: The driver does not appear to support OpenGL",
			exitCode: 1,
			want:     "显卡驱动初始化失败",
		},
		{
			name:     "其它退出码",
			report:   "",
			logTail:  "something weird happened",
			exitCode: 137,
			want:     "游戏异常退出（退出码 137）",
		},
		{
			name:     "Java 版本过高（类文件版本）",
			report:   "java.lang.IllegalArgumentException: Unsupported class file major version 65",
			exitCode: 1,
			want:     "Java 版本过高",
		},
		{
			name:     "Java 版本过高（模块不导出内部包）",
			report:   "java.lang.IllegalAccessError: because module java.base does not export sun.nio.ch to unnamed module",
			exitCode: 1,
			want:     "Java 版本过高",
		},
		{
			name:     "堆大小被 JVM 拒绝",
			logTail:  "Invalid maximum heap size: -Xmx32768m\nThe specified size exceeds the maximum representable size.",
			exitCode: 1,
			want:     "内存设置超出 Java 可用范围",
		},
		{
			name:     "缺少本地库",
			report:   "java.lang.UnsatisfiedLinkError: Failed to locate library: lwjgl.dll",
			exitCode: 1,
			want:     "缺少本地库文件",
		},
		{
			name:     "客户端 jar 校验失败",
			report:   "java.lang.SecurityException: SHA1 digest error for net/minecraft/client/main/Main.class",
			exitCode: 1,
			want:     "游戏文件校验失败",
		},
		{
			name:     "重复的模组",
			report:   "Found a duplicate mod jei at D:\\minecraft\\mods\\jei-1.jar",
			exitCode: 1,
			want:     "重复的模组文件",
		},
		{
			name:     "mods 目录里有被解压的模组",
			report:   "Extracted mod jars found, loading will NOT continue",
			exitCode: 1,
			want:     "被解压的模组 jar",
		},
		{
			name:     "手动触发的调试崩溃",
			report:   "Manually triggered debug crash",
			exitCode: 1,
			want:     "手动触发的调试崩溃",
		},
		{
			name:     "优先看 crash-report",
			report:   "java.lang.OutOfMemoryError: Java heap space",
			logTail:  "java.lang.NoClassDefFoundError: foo/bar",
			exitCode: 1,
			want:     "内存不足",
		},
	}

	for _, c := range cases {
		got := AnalyzeCrash(c.report, c.logTail, c.exitCode)
		if got == "" {
			t.Errorf("%s: reason 不该为空", c.name)
			continue
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: reason = %q，期望包含 %q", c.name, got, c.want)
		}
	}
}

func TestAnalyzeCrashNeverEmpty(t *testing.T) {
	if got := AnalyzeCrash("", "", 1); got == "" {
		t.Fatal("没有任何线索时也要给出原因")
	}
}
