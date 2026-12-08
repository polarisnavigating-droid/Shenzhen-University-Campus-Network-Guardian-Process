package srun

import "testing"

func TestFormatFlow(t *testing.T) {
	cases := []struct {
		flow int64
		want string
	}{
		{0, "0 B"},
		{1024, "1.00 KB"},
		{1048576, "1.00 MB"},
		{1073741824, "1.00 GB"},
		{500, "500.00 B"},
	}
	for _, c := range cases {
		if got := FormatFlow(c.flow, 1024, 1024); got != c.want {
			t.Errorf("FormatFlow(%d) = %q, want %q", c.flow, got, c.want)
		}
	}
}

// TrafficCarry=1000 的服务端(深大部署即为此值)按 1000 进位。
func TestFormatFlowBase1000(t *testing.T) {
	cases := []struct {
		flow int64
		want string
	}{
		{0, "0 B"},
		{1000, "1.00 KB"},
		{1000000, "1.00 MB"},
		{1000000000, "1.00 GB"},
		{500, "500.00 B"},
	}
	for _, c := range cases {
		if got := FormatFlow(c.flow, 1000, 1024); got != c.want {
			t.Errorf("FormatFlow(%d, base1000) = %q, want %q", c.flow, got, c.want)
		}
	}
}

// promotion 阈值固定 1024:1000 进位下 1000KB → 0.98MB(照搬原版逻辑)
func TestFormatFlowPromotionThreshold(t *testing.T) {
	if got := FormatFlow(1000*1024, 1000, 1024); got != "1.02 MB" {
		t.Errorf("FormatFlow(1024000, base1000) = %q, want 1.02 MB", got)
	}
	if got := FormatFlow(1024*1024, 1024, 1024); got != "1.00 MB" {
		t.Errorf("FormatFlow(1048576, base1024) = %q, want 1.00 MB", got)
	}
}

func TestFormatTime(t *testing.T) {
	cases := []struct {
		sec  int64
		want string
	}{
		{0, "0 秒"},
		{45, "45秒"},
		{3661, "1小时1分1秒"},
		{86400, "1日"},
	}
	for _, c := range cases {
		if got := FormatTime(c.sec); got != c.want {
			t.Errorf("FormatTime(%d) = %q, want %q", c.sec, got, c.want)
		}
	}
}
