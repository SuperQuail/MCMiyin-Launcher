package launch

// 系统信息探测与进程优先级由平台文件实现（platform_windows.go / platform_other.go）。
//
// 这三项在 Prepare / Start / QueryPhysicalMemory 里通过下面的包级变量调用：
// 单测替换它们即可固定主机状态（系统版本、物理内存、优先级设置结果），
// 不必依赖跑测试的那台机器。
var (
	systemVersionOf        = systemVersion
	physicalMemoryOf       = physicalMemoryBytes
	physicalMemoryStatusOf = queryPhysicalMemory
	applyPriorityOf        = applyProcessPriority
)

// 进程优先级取值（与 config 里的取值一致）。
const (
	priorityNormal      = "normal"
	priorityBelowNormal = "below_normal"
	priorityLow         = "low"
	priorityHigh        = "high"
)
