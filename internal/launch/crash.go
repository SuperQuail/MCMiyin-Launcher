package launch

import (
	"fmt"
	"strings"
)

// AnalyzeCrash 分析崩溃原因，返回一句中文精简说明。
//
// 判定顺序（先命中先返回，对齐崩溃窗口里的常见原因）：
//
//	UnsupportedClassVersionError                  → Java 版本与游戏不兼容
//	OutOfMemoryError                              → 内存不足
//	NoClassDefFoundError / ClassNotFoundException → 缺少依赖类
//	MixinApplyError / ModResolutionException / ModuleResolutionException → 模组 / 加载器问题
//	GLFW / OpenGL 初始化失败                      → 显卡驱动问题
//	其它                                          → 游戏异常退出（退出码 N）
//
// 优先从 crash-report 文本里找线索（其记录最完整），找不到再看日志尾部。
func AnalyzeCrash(report, logTail string, exitCode int) string {
	for _, text := range []string{report, logTail} {
		if reason := analyzeCrashText(text); reason != "" {
			return reason
		}
	}
	return fmt.Sprintf("游戏异常退出（退出码 %d）", exitCode)
}

// analyzeCrashText 在一段文本里找崩溃线索；没有命中返回空串。
func analyzeCrashText(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}

	if containsAnyFold(text, "UnsupportedClassVersionError", "Unsupported major.minor version") {
		return "Java 版本与游戏不兼容"
	}

	if containsAnyFold(text, "OutOfMemoryError", "Java heap space", "GC overhead limit exceeded",
		"unable to create native thread", "unable to create new native thread") {
		return "内存不足，请调大最大内存或关闭其他程序"
	}

	if name := missingClassName(text); name != "" {
		return fmt.Sprintf("缺少依赖类：%s（游戏文件不完整或加载器安装不完整）", name)
	}

	if containsAnyFold(text, "MixinApplyError", "MixinTransformerError", "Mixin apply failed") {
		return "模组或加载器问题：Mixin 应用失败（MixinApplyError），请检查模组兼容性或重新安装加载器"
	}
	if containsAnyFold(text, "ModResolutionException") {
		return "模组或加载器问题：模组依赖解析失败（ModResolutionException），请检查模组依赖是否齐全"
	}
	if containsAnyFold(text, "ModuleResolutionException") {
		return "模组或加载器问题：模块解析失败（ModuleResolutionException），请检查模组与加载器版本"
	}

	if glfwFailed(text) {
		return "显卡驱动初始化失败，请更新显卡驱动或检查显卡是否支持 OpenGL"
	}

	return ""
}

// missingClassName 从 NoClassDefFoundError / ClassNotFoundException 中提取类名。
//
// 形如：
//
//	java.lang.NoClassDefFoundError: org/lwjgl/glfw/GLFW
//	java.lang.ClassNotFoundException: net.minecraft.client.Main
//	java.lang.NoClassDefFoundError: Could not initialize class com.example.Foo
func missingClassName(text string) string {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		idx := strings.Index(line, "NoClassDefFoundError")
		if idx < 0 {
			idx = strings.Index(line, "ClassNotFoundException")
		}
		if idx < 0 {
			continue
		}
		rest := line[idx:]
		colon := strings.Index(rest, ":")
		if colon < 0 {
			continue
		}
		name := strings.TrimSpace(rest[colon+1:])
		if name == "" {
			continue
		}
		// "Could not initialize class X" 这种写法：类名在后半句。
		const initPrefix = "Could not initialize class "
		if strings.HasPrefix(name, initPrefix) {
			name = strings.TrimSpace(strings.TrimPrefix(name, initPrefix))
		}
		// 只取到第一个空白 / 括号前（后面可能跟着 "(initialization failure)"）。
		if i := strings.IndexAny(name, " \t("); i > 0 {
			name = name[:i]
		}
		name = strings.TrimSuffix(strings.TrimSpace(name), ";")
		if name != "" {
			return name
		}
	}
	return ""
}

// glfwFailed 判断文本里有没有 GLFW / OpenGL 初始化失败的痕迹。
func glfwFailed(text string) bool {
	return containsAnyFold(text,
		"GLFW error",
		"Failed to create window",
		"Failed to create GLFW window",
		"Pixel format not accelerated",
		"does not appear to support OpenGL",
		"Could not create context",
		"OpenGL is not supported",
		"GLFWErrorCallback",
		"WGL: Failed",
		"GLX: Failed",
	)
}

// containsAnyFold 判断 text 里是否包含 needles 中的任意一个（忽略大小写）。
func containsAnyFold(text string, needles ...string) bool {
	lower := strings.ToLower(text)
	for _, needle := range needles {
		if strings.Contains(lower, strings.ToLower(needle)) {
			return true
		}
	}
	return false
}
