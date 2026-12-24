package launch

import (
	"path/filepath"
	"strings"

	"github.com/SuperQuail/MCMiyin-Launcher/internal/java"
)

// envVars 生成传给游戏进程与前后置命令的环境变量（对齐 HMCL DefaultLauncher
// 的 generateEnvVars）：
//
//	INST_NAME      实例展示名
//	INST_ID        实例 id
//	INST_DIR       版本描述文件所在目录（实例目录）
//	INST_MC_DIR    游戏工作目录（版本隔离时是实例目录）
//	INST_JAVA      java 可执行文件
//	INST_CLASSPATH 完整 classpath
//	INST_OPTIFINE  装了 OptiFine 时为 "1"
//	INST_FORGE / INST_NEOFORGE / INST_FABRIC / INST_QUILT / INST_LITELOADER /
//	INST_CLEANROOM / INST_LEGACYFABRIC  对应加载器存在时为 "1"
//
// 另外在 Windows 上把 APPDATA 指向游戏根目录的上级（对齐 HMCL：让游戏按游戏目录
// 而不是用户主目录定位数据）。游戏版本号用于区分 Fabric 与 Legacy Fabric。
func envVars(plan *Plan, libs []library, gameVersion string) map[string]string {
	env := map[string]string{
		"INST_NAME":      plan.InstanceName,
		"INST_ID":        plan.InstanceID,
		"INST_DIR":       plan.VersionDir,
		"INST_MC_DIR":    plan.GameDir,
		"INST_JAVA":      plan.Java.Path,
		"INST_CLASSPATH": strings.Join(plan.Classpath, classpathSeparator(plan.OS)),
	}
	for key, present := range loaderEnvVars(libs, gameVersion) {
		if present {
			env[key] = "1"
		}
	}
	if plan.OS == osWindows && strings.TrimSpace(plan.RootDir) != "" {
		env["APPDATA"] = filepath.Dir(plan.RootDir)
	}
	return env
}

// loaderEnvVars 按依赖库判断装了哪些加载器（对齐 HMCL 为每个 ModLoaderType 设置的
// 环境变量）。Legacy Fabric 与 Fabric 用同一份 fabric-loader 库，按基础版本区分：
// 1.14 以下算 Legacy Fabric。
func loaderEnvVars(libs []library, gameVersion string) map[string]bool {
	out := map[string]bool{}
	for _, lib := range libs {
		group, artifact := mavenGroupArtifact(lib.Name)
		switch {
		case strings.HasPrefix(group, "net.minecraftforge"):
			out["INST_FORGE"] = true
		case strings.HasPrefix(group, "net.neoforged"):
			out["INST_NEOFORGE"] = true
		case strings.HasPrefix(group, "org.quiltmc"):
			out["INST_QUILT"] = true
		case strings.HasPrefix(group, "com.mumfrey"):
			out["INST_LITELOADER"] = true
		case strings.HasPrefix(group, "com.cleanroommc"):
			out["INST_CLEANROOM"] = true
		case group == "net.fabricmc" && strings.Contains(artifact, "fabric-loader"):
			if legacyFabricVersion(gameVersion) {
				out["INST_LEGACYFABRIC"] = true
			} else {
				out["INST_FABRIC"] = true
			}
		case group == "optifine" || group == "net.optifine":
			if !strings.Contains(artifact, "launchwrapper") {
				out["INST_OPTIFINE"] = true
			}
		}
	}
	return out
}

// legacyFabricVersion 判断基础版本是否属于 Legacy Fabric 覆盖的老版本（1.14 之前）。
func legacyFabricVersion(gameVersion string) bool {
	v := strings.TrimSpace(gameVersion)
	if v == "" {
		return false
	}
	return !java.GameVersionAtLeast(v, "1.14")
}

// substitutionWith 把命令串里的 ${NAME} 占位符替换成环境变量取值。
//
// 未提供的占位符保持原样（与参数占位符的处理一致）。
func substitutionWith(command string, env map[string]string) string {
	cmd := strings.TrimSpace(command)
	if cmd == "" || !strings.Contains(cmd, "${") {
		return cmd
	}
	for key, value := range env {
		cmd = strings.ReplaceAll(cmd, "${"+key+"}", value)
	}
	return cmd
}
