package srun

import "testing"

// 服务端在失败路径上会返回数字 0 作为 error 字段 —— 那不是错误码,
// 是"没有具体原因"。原样显示会让用户看到 "认证失败: 0(0)"。
func TestFriendlyErrIgnoresMeaninglessValues(t *testing.T) {
	cases := []struct {
		name                          string
		ployMsg, ecode, errorMsg, err string
		want                          string
	}{
		{"全是 0", "0", "0", "0", "0", "认证失败(服务端未返回具体原因)"},
		{"ecode 为 0 有 error_msg", "", "0", "帐号或密码错误", "0", "帐号或密码错误"},
		{"只有 error_msg", "", "", "用户不存在", "0", "用户不存在"},
		{"ecode 正常", "", "E2531", "", "0", "用户不存在"},
		{"ploy_msg 优先", "E2620", "E2531", "", "0", "已经在线了"},
		{"E0000 前缀跳过", "E0000:xx", "E2536", "", "0", "授权已过期"},
		{"E2901 特例", "", "E2901", "账号或密码错误", "0", "账号或密码错误"},
		{"E2901 无 error_msg", "", "E2901", "", "0", "第三方认证失败"},
	}
	for _, c := range cases {
		if got := FriendlyErr(c.ployMsg, c.ecode, c.errorMsg, c.err); got != c.want {
			t.Errorf("[%s] got %q, want %q", c.name, got, c.want)
		}
	}
}

// 错误码没有意义时,Error() 不应输出 "(0)"。
func TestAuthErrorOmitsMeaninglessCode(t *testing.T) {
	e := NewAuthError("0", "认证失败")
	if got := e.Error(); got != "认证失败" {
		t.Errorf("Error() = %q, want 认证失败", got)
	}
	e2 := NewAuthError("E2531", "用户不存在")
	if got := e2.Error(); got != "用户不存在(E2531)" {
		t.Errorf("Error() = %q, want 用户不存在(E2531)", got)
	}
}
