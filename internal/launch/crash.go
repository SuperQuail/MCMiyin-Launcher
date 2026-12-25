package launch

import (
	"fmt"
	"strings"
)

// AnalyzeCrash 分析崩溃原因，返回一句中文精简说明。
//
// 判定顺序（先命中先返回，对齐 HMCL CrashReportAnalyzer 的常见规则）：
//
//	UnsupportedClassVersionError                  → Java 版本与游戏不兼容（过低）
//	OpenJ9 / 需要 Java 11 / 类文件版本过新        → Java 版本或虚拟机不合适
//	OptiFine 与 Forge 不兼容 / 重复安装 OptiFine  → OptiFine 安装问题
//	Forge 安装不完整 / 参数重复                   → 加载器安装问题
//	OutOfMemoryError / 堆设置超出可表示范围        → 内存不足或内存设置不合理
//	NoClassDefFoundError / ClassNotFoundException → 缺少依赖类
//	UnsatisfiedLinkError: Failed to locate library → 缺少本地库
//	SHA1 digest error / signer information …      → 游戏文件校验失败
//	Mixin / ModResolution / 重复模组 / 解压的模组   → 模组或加载器问题
//	模组加载阶段崩溃 / 模组访问被拒 / 文件已存在   → 模组问题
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
	if containsAnyFold(text, "Open J9 is not supported", "OpenJ9 is incompatible", ".J9VMInternals.") {
		return "当前 Java 是 OpenJ9 虚拟机，部分模组与加载器需要 HotSpot 虚拟机，请改用 HotSpot 版本的 Java"
	}
	if javaTooNew(text) {
		return "Java 版本过高，该版本或模组不支持当前 Java，请改用更低版本的 Java"
	}
	if needsJava11(text) {
		return "模组或加载器需要 Java 11 及以上，请改用 Java 11 或更高版本的 Java"
	}
	if modLauncherJava8(text) {
		return "Forge 与该版本 Java 不兼容（JDK-8273826），请改用 Java 8u321 之前的 Java 8，或升级 Forge"
	}

	if optiFineForgeConflict(text) {
		return "OptiFine 与当前 Forge 版本不兼容，请更换 OptiFine 或 Forge 版本"
	}
	if containsAnyFold(text, "ResolutionException: Module optifine reads another module named optifine") {
		return "OptiFine 重复安装（mods 目录里也有 OptiFine），请删除其中一份"
	}
	if containsAnyFold(text, "InvalidLauncherSetupException: Invalid Services found OptiFine") {
		return "NeoForge 与 OptiFine 不兼容，请移除 OptiFine"
	}
	if containsAnyFold(text, "MultipleArgumentsForOptionException: Found multiple arguments for option") {
		return "Forge 重复安装（版本描述里出现重复参数），请删除多余的一份 Forge 后重新安装"
	}
	if incompleteForgeInstall(text) {
		return "Forge 安装不完整，请重新安装 Forge"
	}

	if containsAnyFold(text, "OutOfMemoryError", "Java heap space", "GC overhead limit exceeded",
		"unable to create native thread", "unable to create new native thread") {
		return "内存不足，请调大最大内存或关闭其他程序"
	}
	if heapSizeRejected(text) {
		return "内存设置超出 Java 可用范围（可能使用了 32 位 Java），请调小最大内存或改用 64 位 Java"
	}

	// 这两条是 NoClassDefFoundError 的具体形态，必须在通用的「缺少依赖类」之前判断。
	if containsAnyFold(text, "NoClassDefFoundError: org/spongepowered/asm/launch/MixinTweaker",
		"ClassNotFoundException: org.spongepowered.asm.launch.MixinTweaker") {
		return "缺少 Mixin 引导类（MixinTweaker），请重新安装 Forge 或加载器"
	}
	if containsAnyFold(text, "NoClassDefFoundError: org/spongepowered/asm/mixin/transformer/FabricMixinTransformerProxy") {
		return "Fabric 加载器版本过旧，请升级 Fabric 加载器"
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

	if containsAnyFold(text, "MixinApplyError", "MixinTransformerError", "Mixin apply failed",
		"mixin.injection.throwables.") {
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
	if modID := modLoadCrashID(text); modID != "" {
		return fmt.Sprintf("模组 %s 在加载阶段崩溃，请移除或更新该模组", modID)
	}
	if containsAnyFold(text, "IllegalAccessError: tried to access class") {
		return "模组或加载器问题：有类访问被拒绝（IllegalAccessError），请检查模组兼容性或重新安装加载器"
	}
	if containsAnyFold(text, "java.nio.file.FileAlreadyExistsException") {
		return "模组或加载器问题：有文件已存在导致加载失败，请按日志提示删除该文件"
	}
	if containsAnyFold(text, "Invalid module name: '' is not a Java identifier") {
		return "mods 目录里有文件名无法作为模块名的模组（如纯中文文件名），请改成带英文与数字的文件名"
	}
	if containsAnyFold(text, "maximum id range exceeded") {
		return "模组数量过多，超出了方块 / 物品 ID 上限，请减少模组数量"
	}
	if containsAnyFold(text, "Shaders Mod detected. Please remove it, OptiFine has built-in support for shaders") {
		return "请移除 Shaders Mod，OptiFine 已内置光影支持"
	}
	if containsAnyFold(text, "Maybe try a lower resolution resourcepack?", "Maybe try a lowerresolution resourcepack?",
		"1282: Invalid operation") {
		return "资源包分辨率过高或显卡不支持当前渲染操作，请降低资源包分辨率或更换资源包"
	}
	if containsAnyFold(text, "NSWindow drag regions should only be invalidated on the Main Thread!") {
		return "当前 Java 与 macOS 不兼容（JDK 8u261 已知问题），请更换 Java 版本"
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
		"java.lang.NullPointerException: Cannot read the array length because \"urls\" is null",
	)
}

// needsJava11 判断文本里有没有「模组或加载器需要 Java 11 及以上」的痕迹。
func needsJava11(text string) bool {
	return containsAnyFold(text,
		"no such method: sun.misc.Unsafe.defineAnonymousClass(Class,byte[],Object[])Class/invokeVirtual",
		"The requested compatibility level JAVA_11 could not be set",
	)
}

// modLauncherJava8 判断文本里有没有「Forge 1.16+ 与 Java 8u321 及以上（含 Java 17+）
// 不兼容」的痕迹（JDK-8273826：ManifestEntryVerifier 的构造方法签名变了）。
func modLauncherJava8(text string) bool {
	return containsAnyFold(text,
		"java.lang.NoSuchMethodError: 'void sun.security.util.ManifestEntryVerifier.<init>(java.util.jar.Manifest)'",
		"sun.security.util.ManifestEntryVerifier.<init>(Ljava/util/jar/Manifest;)V",
	)
}

// optiFineForgeConflict 判断文本里有没有「OptiFine 与当前 Forge 版本不兼容」的痕迹。
//
// 两者都会改写同一批游戏类，版本不匹配时表现为 NoSuchMethodError（缺方法 / 签名不符）
// 或 OptiFine 的反射工具类在初始化阶段失败。
func optiFineForgeConflict(text string) bool {
	return containsAnyFold(text,
		"NoSuchMethodError: 'java.lang.Class sun.misc.Unsafe.defineAnonymousClass(java.lang.Class, byte[], java.lang.Object[])'",
		"NoSuchMethodError: 'void net.minecraft.client.renderer.texture.SpriteContents.<init>(net.minecraft.resources.ResourceLocation,",
		"NoSuchMethodError: 'java.lang.String com.mojang.blaze3d.systems.RenderSystem.getBackendDescription()'",
		"NoSuchMethodError: 'void net.minecraftforge.client.gui.overlay.ForgeGui.renderSelectedItemName(net.minecraft.client.gui.GuiGraphics, int)'",
		"TRANSFORMER/net.optifine/net.optifine.reflect.Reflector.<clinit>(Reflector.java",
		"NoSuchMethodError: net.minecraft.world.server.ChunkManager$ProxyTicketManager.shouldForceTicks(J)Z",
	)
}

// incompleteForgeInstall 判断文本里有没有「Forge 安装不完整」的痕迹。
//
// 安装器只写了一半（缺 forge-<版本>-client.jar / fmlcore-<版本>.jar）时，BootstrapLauncher
// 在启动阶段就会报这些错误。
func incompleteForgeInstall(text string) bool {
	return containsAnyFold(text,
		"Invalid paths argument, contained no existing paths",
		"Failed to find Minecraft resource version",
		"Cannot find launch target fmlclient",
		"Could not find net/minecraft/client/Minecraft.class in classloader SecureModuleClassLoader",
	)
}

// modLoadCrashID 从「模组在加载阶段崩溃」的日志里取出模组 id。
//
// 两种写法（对齐 HMCL CrashReportAnalyzer）：
//
//	LoaderExceptionModCrash: Caught exception from <名称> (<id>)     （Forge）
//	Could not execute entrypoint stage '...' due to errors, provided by '<id>'!（Fabric）
func modLoadCrashID(text string) string {
	lines := strings.Split(text, "\n")
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if idx := strings.Index(line, "LoaderExceptionModCrash: Caught exception from "); idx >= 0 {
			rest := strings.TrimSpace(line[idx+len("LoaderExceptionModCrash: Caught exception from "):])
			if open := strings.LastIndex(rest, "("); open >= 0 {
				if close := strings.Index(rest[open:], ")"); close > 0 {
					if id := strings.TrimSpace(rest[open+1 : open+close]); id != "" {
						return id
					}
				}
			}
			if rest != "" {
				return rest
			}
		}
		if idx := strings.Index(line, "Could not execute entrypoint stage"); idx >= 0 {
			if marker := strings.Index(line, "provided by '"); marker >= 0 {
				rest := line[marker+len("provided by '"):]
				if end := strings.Index(rest, "'"); end > 0 {
					if id := strings.TrimSpace(rest[:end]); id != "" {
						return id
					}
				}
			}
		}
	}
	return ""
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
