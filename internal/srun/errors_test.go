package srun

import "testing"

func TestFriendlyErr(t *testing.T) {
	cases := []struct {
		name                          string
		ployMsg, ecode, errorMsg, err string
		want                          string
	}{
		{"ecode 优先", "", "E2533", "", "login_error", "密码错误次数超过限制，请5分钟后再重试登录"},
		{"E2901 用 error_msg", "", "E2901", "第三方返回的原文", "x", "第三方返回的原文"},
		{"ploy_msg 优先", "E2620", "E2531", "", "", "已经在线了"},
		{"未知 ecode 原样", "", "E9999", "", "x", "E9999"},
		{"error_msg 回退", "", "", "NotOnlineError", "y", "当前设备不在线"},
		{"全空落 error", "", "", "", "ip_already_online_error", "ip_already_online_error"},
		{"E0000 前缀的 ploy_msg 跳过", "E0000:xx", "E2536", "", "", "授权已过期"},
	}
	for _, c := range cases {
		if got := FriendlyErr(c.ployMsg, c.ecode, c.errorMsg, c.err); got != c.want {
			t.Errorf("[%s] got %q, want %q", c.name, got, c.want)
		}
	}
}
