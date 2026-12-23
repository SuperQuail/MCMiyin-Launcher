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
