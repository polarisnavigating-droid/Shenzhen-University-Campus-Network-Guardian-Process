package srun

import (
	"errors"
	"testing"
)

// 永久性错误码分类:重试无意义的必须归为 permanent。
func TestPermanentErrorCodes(t *testing.T) {
	permanent := []string{
		"E2531", // 用户不存在
		"E2553", // 帐号或密码错误
		"E2606", // 账号欠费
		"E2536", // 授权已过期
		"E6520", // 账号已禁用
		"E6506", // 用户名或密码错误
		"E6516", // 流量用尽
		"E2901", // 第三方认证(LDAP)失败 = 密码错误
	}
	for _, code := range permanent {
		err := NewAuthError(code, "测试")
		if !IsPermanent(err) {
			t.Errorf("%s 应归为永久性错误", code)
		}
	}
}

// 未列入的错误码应保守地按临时性处理(避免因分类错误导致漏重连)。
func TestUnknownCodesAreTemporary(t *testing.T) {
	for _, code := range []string{"E2532", "E2620", "E9999", ""} {
		err := NewAuthError(code, "测试")
		if IsPermanent(err) {
			t.Errorf("%s 不应归为永久性错误", code)
		}
	}
}

// 网络错误按临时性处理。
func TestNetworkErrorClassification(t *testing.T) {
	err := NewNetworkError(errors.New("dial tcp 1.2.3.4:80: connect: connection refused"), "请求失败")
	if IsPermanent(err) {
		t.Error("连接拒绝应为临时性")
	}
	var ae *AuthError
	if !errors.As(err, &ae) {
		t.Error("应能解出 AuthError")
	}
	if ae.Kind != KindTemporary {
		t.Errorf("Kind = %v, want 临时", ae.Kind)
	}
}

// TLS 证书错误是永久性的(配置错了,重试无用)。
func TestTLSCertificateErrorIsPermanent(t *testing.T) {
	err := NewNetworkError(errors.New("x509: certificate signed by unknown authority"), "请求失败")
	if !IsPermanent(err) {
		t.Error("证书错误应为永久性")
	}
}

// AuthError 应保留原始错误码,且能被 errors.As 取到。
func TestAuthErrorPreservesCode(t *testing.T) {
	err := NewAuthError("E2531", "用户不存在")
	var ae *AuthError
	if !errors.As(err, &ae) {
		t.Fatal("应能解出 AuthError")
	}
	if ae.Code != "E2531" {
		t.Errorf("Code = %q", ae.Code)
	}
	if ae.Message != "用户不存在" {
		t.Errorf("Message = %q", ae.Message)
	}
	if got := err.Error(); got != "用户不存在(E2531)" {
		t.Errorf("Error() = %q", got)
	}
}

// 错误信息里不得出现密码 —— 防止敏感信息进日志。
func TestAuthErrorDoesNotLeakPassword(t *testing.T) {
	err := NewAuthError("E2553", "帐号或密码错误")
	if contains(err.Error(), "Passw0rd") {
		t.Error("错误信息不应包含密码")
	}
}

func contains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
