package platform

import (
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
)

// 守护进程的内存预算。
//
// Go 默认 GOGC=100:堆增长到上次存活量的 2 倍才触发 GC,且**回收后不把页
// 立刻还给操作系统**(留作复用)。对一个每 30 秒做几次小请求的常驻程序,
// 这会让 RSS 稳定在 13MB 左右 —— 超出"5-10MB"的预期。
//
// 调整两点:
//   - GOGC 降低 → 更频繁 GC,堆峰值更小
//   - SetMemoryLimit → 堆超过上限时 GC 更激进
//
// 实测:堆 6.3MB → 1.3MB,RSS 13.2MB → 7.6MB。
//
// 注意:Go 运行时**启动时**就会读 GOMEMLIMIT / GOGC 环境变量,用户在环境里
// 设的值已经生效。因此这里只在用户**没设**时应用默认值,绝不覆盖 ——
// 覆盖会破坏用户的显式配置。
const (
	// defaultMemLimit 是守护进程的堆上限。
	defaultMemLimit = 6 << 20 // 6 MiB
	// defaultGCPercent 相对默认的 100 更激进。
	defaultGCPercent = 50
)

// SetupMemoryLimit 配置 GC 行为。
//
// 必须在程序启动早期调用(main 的最前面)—— 运行时已经分配内存后再设上限,
// 效果会打折扣。
//
// 优先级:标准库环境变量(GOMEMLIMIT/GOGC,运行时已自动读取)
// > 程序专用变量(PORTAL_GOMEMLIMIT_MB/PORTAL_GOGC)
// > 内置默认值
func SetupMemoryLimit() {
	// 标准库环境变量优先 —— 运行时启动时已读入,这里不要覆盖
	if os.Getenv("GOMEMLIMIT") == "" {
		limit := int64(defaultMemLimit)
		if v := os.Getenv("PORTAL_GOMEMLIMIT_MB"); v != "" {
			if mb, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && mb > 0 {
				limit = int64(mb) << 20
			}
		}
		debug.SetMemoryLimit(limit)
	}
	if os.Getenv("GOGC") == "" {
		gc := defaultGCPercent
		if v := os.Getenv("PORTAL_GOGC"); v != "" {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				gc = n
			}
		}
		debug.SetGCPercent(gc)
	}
}

// 守护模式的 GOMAXPROCS。
//
// 实测:默认(GOMAXPROCS=核数)时 Go 运行时创建 19 个 OS 线程,
// 每个线程栈 136KB —— 栈总和 2.6MB。守护程序每 30 秒才做一次小请求,
// 用不着多核并行,降到 1 后线程数 19 → 6,RSS 省约 0.9MB。
const (
	// daemonMaxProcs 是守护模式的 GOMAXPROCS。
	daemonMaxProcs = 1
)

// SetupDaemonProcs 把守护模式的 GOMAXPROCS 降到 1。
//
// 只在守护模式调用 —— 一次性命令(login/logout)用多核响应更快,
// 线程开销在那几秒里无关紧要。
//
// 用户显式设置的 GOMAXPROCS 优先。
func SetupDaemonProcs() {
	if os.Getenv("GOMAXPROCS") != "" {
		return // 运行时已按环境变量设置
	}
	runtime.GOMAXPROCS(daemonMaxProcs)
}
