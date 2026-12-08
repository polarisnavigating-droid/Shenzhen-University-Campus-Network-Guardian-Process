package platform

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"
)

// MetricsEnabled 控制是否周期性记录内存指标到日志。
//
// 默认关闭(纯守护程序不需要)。通过环境变量开启:
//
//	PORTAL_METRICS=1          每 5 分钟记录一次
//	PORTAL_METRICS=30         每 30 秒记录一次(秒)
//
// 这是分析用的观测手段,不是常驻调试服务器 —— 不引入 HTTP 端点。
var MetricsEnabled bool

// metricsInterval 是指标记录间隔。
var metricsInterval = 5 * time.Minute

// StartMetrics 若开启则后台定期记录内存指标。返回停止函数。
func StartMetrics(log Logger) (func(), bool) {
	if !MetricsEnabled {
		return func() {}, false
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(metricsInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				log.Info("内存指标",
					"堆存活", mb(ms.HeapAlloc),
					"堆已用", mb(ms.HeapInuse),
					"堆空闲", mb(ms.HeapIdle),
					"已归还OS", mb(ms.HeapReleased),
					"栈", mb(ms.StackInuse),
					"GC系统", mb(ms.GCSys),
					"总Sys", mb(ms.Sys),
					"GC次数", ms.NumGC,
					"协程", runtime.NumGoroutine(),
					"GOMAXPROCS", runtime.GOMAXPROCS(0))
			}
		}
	}()
	return func() { close(stop) }, true
}

// Logger 是日志接口(避免 platform 依赖 log/slog 的具体类型)。
type Logger interface {
	Info(msg string, args ...any)
}

// SetupMetrics 读取环境变量决定是否开启指标记录。
func SetupMetrics() {
	v := os.Getenv("PORTAL_METRICS")
	if v == "" {
		return
	}
	if v == "1" || v == "true" {
		MetricsEnabled = true
		return
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		MetricsEnabled = true
		metricsInterval = time.Duration(n) * time.Second
	}
}

func mb(n uint64) string {
	return fmt.Sprintf("%.2fMB", float64(n)/1048576)
}
