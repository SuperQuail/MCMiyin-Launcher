package launch

import (
	"fmt"
	"strings"
)

// AnalyzeCrash 分析崩溃原因，返回一句中文精简说明。
//
// 判定顺序（先命中先返回，对齐崩溃窗口里的常见原因）：
//
//	UnsupportedClassVersionError                  → Java 版本与游戏不兼容（过低）
//	Unsupported class file major version 等       → Java 版本过高
//	OutOfMemoryError / 堆设置超出可表示范围        → 内存不足或内存设置不合理
//	NoClassDefFoundError / ClassNotFoundException → 缺少依赖类
//	UnsatisfiedLinkError: Failed to locate library → 缺少本地库
//	SHA1 digest error / signer information …      → 游戏文件校验失败
//	Mixin / ModResolution / 重复模组 / 解压的模组   → 模组或加载器问题
//	GLFW / OpenGL 初始化失败                      → 显卡驱动问题
//	Manually triggered debug crash                → 手动触发的调试崩溃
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
	if javaTooNew(text) {
		return "Java 版本过高，该版本或模组不支持当前 Java，请改用更低版本的 Java"
	}

	if containsAnyFold(text, "OutOfMemoryError", "Java heap space", "GC overhead limit exceeded",
		"unable to create native thread", "unable to create new native thread") {
		return "内存不足，请调大最大内存或关闭其他程序"
	}
	if heapSizeRejected(text) {
		return "内存设置超出 Java 可用范围（可能使用了 32 位 Java），请调小最大内存或改用 64 位 Java"
	}

	if name := missingClassName(text); name != "" {
		return fmt.Sprintf("缺少依赖类：%s（游戏文件不完整或加载器安装不完整）", name)
	}
	if containsAnyFold(text, "UnsatisfiedLinkError: Failed to locate library") {
		return "缺少本地库文件，请重新安装该版本"
	}

	if fileVerificationFailed(text) {
		return "游戏文件校验失败（客户端 jar 被修改或损坏），请重新安装该版本"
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
	if containsAnyFold(text, "Found a duplicate mod", "Found duplicate mods:") {
		return "模组或加载器问题：mods 目录里存在重复的模组文件，请删除多余的那一份"
	}
	if containsAnyFold(text, "Extracted mod jars found", "The directories below appear to be extracted jar files") {
		return "mods 目录里存在被解压的模组 jar，请删除解压出来的目录"
	}

	if glfwFailed(text) {
		return "显卡驱动初始化失败，请更新显卡驱动或检查显卡是否支持 OpenGL"
	}

	if containsAnyFold(text, "Manually triggered debug crash") {
		return "这是手动触发的调试崩溃（游戏内按 F3+C）"
	}

	return ""
}

// javaTooNew 判断文本里有没有「Java 版本过高」的痕迹（旧版本游戏或模组在新 Java 上
// 常见的失败形式：类文件版本过新、内部 API 被移除、模块不再导出内部包）。
func javaTooNew(text string) bool {
	return containsAnyFold(text,
		"Unsupported class file major version",
		"Unable to make protected final java.lang.Class java.lang.ClassLoader.defineClass",
		"java.lang.NoSuchFieldException: ucp",
		"because module java.base does not export",
		"java.lang.ClassNotFoundException: jdk.nashorn.api.scripting.NashornScriptEngineFactory",
		"java.lang.ClassNotFoundException: java.lang.invoke.LambdaMetafactory",
	)
}

// heapSizeRejected 判断文本里有没有「堆大小设置被 JVM 拒绝」的痕迹。
//
// 32 位 JVM 无法预留过大的堆，JVM 会在启动阶段直接退出并打印这些信息。
func heapSizeRejected(text string) bool {
	return containsAnyFold(text,
		"Could not reserve enough space for",
		"The specified size exceeds the maximum representable size",
		"Invalid maximum heap size",
		"Too small maximum heap",
	)
}

// fileVerificationFailed 判断文本里有没有「jar 校验失败」的痕迹。
//
// 手工改过客户端 jar 或模组 jar 后，签名与摘要校验会失败。
func fileVerificationFailed(text string) bool {
	return containsAnyFold(text,
		"SHA1 digest error for",
		"signer information does not match signer information of other classes in the same package",
	)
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
