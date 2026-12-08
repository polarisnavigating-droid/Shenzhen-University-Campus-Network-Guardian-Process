package daemon

import (
	"log/slog"
	"time"
)

// dedupeLogger 对重复的错误日志做抑制:同一错误在窗口期内只记一次,
// 并附带"已重复 N 次"的汇总。守护程序长时间连不上服务器时,
// 逐条记录相同错误会迅速撑爆日志文件且毫无信息量。
type dedupeLogger struct {
	inner    *slog.Logger
	window   time.Duration
	lastMsg  string
	lastErr  string
	repeat   int
	lastEmit time.Time
	// now 可注入,便于测试
	now func() time.Time
}

// newDedupeLogger 返回带去重能力的日志器。window 为去重窗口(0 表示不去重)。
func newDedupeLogger(inner *slog.Logger, window time.Duration) *dedupeLogger {
	if inner == nil {
		inner = slog.Default()
	}
	return &dedupeLogger{inner: inner, window: window, now: time.Now}
}

// shouldLog 判断某条 (msg, err) 是否需要记录。
// 与上一次不同 → 立即记录;相同且在窗口内 → 抑制并计数;超出窗口 → 记录并给出汇总。
func (d *dedupeLogger) shouldLog(msg, errStr string) (emit bool, repeat int) {
	now := d.now()
	same := msg == d.lastMsg && errStr == d.lastErr

	if !same {
		d.flush()
		d.lastMsg, d.lastErr = msg, errStr
		d.lastEmit = now
		d.repeat = 1
		return true, 1
	}
	d.repeat++
	if d.window > 0 && now.Sub(d.lastEmit) < d.window {
		return false, d.repeat
	}
	// 超出窗口:记录一次并带上累计次数
	emit = true
	repeat = d.repeat
	d.lastEmit = now
	d.repeat = 1
	return emit, repeat
}

// flush 把累计的重复次数以汇总形式写出。
func (d *dedupeLogger) flush() {
	if d.repeat > 1 && d.lastMsg != "" {
		d.inner.Info("上一错误重复出现,已抑制中间重复日志",
			"消息", d.lastMsg, "次数", d.repeat)
	}
	d.repeat = 1
}

// Error 记录一条错误(带去重)。
func (d *dedupeLogger) Error(msg string, err error, attrs ...any) {
	errStr := ""
	if err != nil {
		errStr = err.Error()
	}
	emit, repeat := d.shouldLog(msg, errStr)
	if !emit {
		return
	}
	if repeat > 1 {
		attrs = append(attrs, "累计次数", repeat)
	}
	d.inner.Error(msg, append([]any{"错误", errStr}, attrs...)...)
}

// Warn 记录一条警告(带去重)。
func (d *dedupeLogger) Warn(msg string, err error, attrs ...any) {
	errStr := ""
	if err != nil {
		errStr = err.Error()
	}
	emit, repeat := d.shouldLog(msg, errStr)
	if !emit {
		return
	}
	if repeat > 1 {
		attrs = append(attrs, "累计次数", repeat)
	}
	d.inner.Warn(msg, append([]any{"错误", errStr}, attrs...)...)
}
