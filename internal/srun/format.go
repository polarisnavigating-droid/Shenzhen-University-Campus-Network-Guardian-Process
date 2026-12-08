package srun

import (
	"fmt"
	"strings"
)

// FormatFlow 流量格式化,与原版 lib/index.js 的 formatFlow 等价。
//
// 参数语义照搬原版:
//
//	flow      字节数
//	mode      进位基数(1024 或 1000,由服务端配置 portal.TrafficCarry 决定)
//	promotion 进位阈值(固定 1024)
//
// 原版逻辑:先按 mode 找到所在量级,若 该量级下的数值 >= promotion 就再进一位,
// 否则停在本量级 —— 这会让 "1000 KB" 显示成 "0.98 MB"(1024 基数)。
func FormatFlow(flow int64, mode int64, promotion int64) string {
	if flow == 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	if mode <= 0 {
		mode = 1024
	}
	if promotion <= 0 {
		promotion = 1024
	}
	f := float64(flow)
	for i := 0; i < len(units); i++ {
		min := float64(pow(mode, i))
		max := float64(pow(mode, i+1))
		if min <= f && f < max {
			if (f / min) >= float64(promotion) {
				return fmt.Sprintf("%.2f %s", (f/min)/float64(mode), units[i+1])
			}
			return fmt.Sprintf("%.2f %s", f/min, units[i])
		}
	}
	return ""
}

func pow(base int64, exp int) int64 {
	result := int64(1)
	for i := 0; i < exp; i++ {
		result *= base
	}
	return result
}

// FormatTime 时长格式化,与原版 lib/index.js 的 formatTime 等价。
// format 支持 y/M/d/H/m/s 选位(原版的 'm' 为分钟、'M' 为月)。
func FormatTime(seconds int64) string {
	if seconds == 0 {
		return "0 秒"
	}
	type unit struct {
		label string
		value int64
	}
	units := []unit{
		{"年", 3600 * 24 * 365},
		{"月", 3600 * 24 * 30},
		{"日", 3600 * 24},
		{"小时", 3600},
		{"分", 60},
		{"秒", 1},
	}
	var b strings.Builder
	t := seconds
	for _, u := range units {
		if t < u.value {
			continue
		}
		fmt.Fprintf(&b, "%d%s", t/u.value, u.label)
		t %= u.value
	}
	return b.String()
}
