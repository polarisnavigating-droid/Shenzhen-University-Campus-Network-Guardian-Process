package srun

import "testing"

// 服务端有时只在错误文案里给出标识(错误码是数字 0),
// 分类时必须同时看 code 和 message。
func TestClassifyAuthErrorUsesMessage(t *testing.T) {
	cases := []struct {
		name    string
		code    string
		message string
		want    ErrorKind
	}{
		{"标准错误码", "E2531", "用户不存在", KindPermanent},
		{"未知错误码按临时", "E9999", "未知", KindTemporary},
		{"参数错误(只在文案里)", "0", "some_parameter_error", KindPermanent},
		{"凭据错误(只在文案里)", "0", "ldap_bind_error", KindPermanent},
		{"空错误码空文案", "", "", KindUnknown},
		{"空错误码有文案", "", "随便什么", KindUnknown},
	}
	for _, c := range cases {
		err := NewAuthError(c.code, c.message)
		var ae *AuthError
		if !asAuthError(err, &ae) {
			t.Fatalf("[%s] 不是 AuthError", c.name)
		}
		if ae.Kind != c.want {
			t.Errorf("[%s] Kind = %v, want %v", c.name, ae.Kind, c.want)
		}
	}
}

// asAuthError 是 errors.As 的简写(避免 import 冲突)。
func asAuthError(err error, target **AuthError) bool {
	if ae, ok := err.(*AuthError); ok {
		*target = ae
		return true
	}
	return false
}
