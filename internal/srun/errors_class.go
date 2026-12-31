package srun

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
)

// ErrorKind 是认证错误的类别,决定守护层该如何恢复。
type ErrorKind int

const (
	// KindTemporary 临时性错误:网络抖动、服务器临时异常 —— 应自动重试。
	KindTemporary ErrorKind = iota
	// KindPermanent 永久性错误:账号错误、欠费、认证系统被禁用 —— 重试无用。
	KindPermanent
	// KindUnknown 无法归类 —— 保守重试并保留诊断信息。
	KindUnknown
)

// String 返回可读类别名。
func (k ErrorKind) String() string {
	switch k {
	case KindTemporary:
		return "临时"
	case KindPermanent:
		return "永久"
	default:
		return "未知"
	}
}

// AuthError 是协议层返回的结构化错误,保留原始错误码供上层判断。
type AuthError struct {
	Kind    ErrorKind
	Code    string // 服务端错误码(如 E2531);网络错误时为空
	Message string // 已翻译的可读文案
	Err     error  // 原始错误(网络错误时非空)
}

func (e *AuthError) Error() string {
	// 错误码没有意义时(如数字 0)只显示消息,避免 "认证失败(0)" 这种提示
	if e.Code != "" && e.Code != "0" {
		return fmt.Sprintf("%s(%s)", e.Message, e.Code)
	}
	return e.Message
}

// Unwrap 支持 errors.Is/As。
func (e *AuthError) Unwrap() error { return e.Err }

// IsPermanent 判断是否为永久性错误。
func IsPermanent(err error) bool {
	var ae *AuthError
	if errors.As(err, &ae) {
		return ae.Kind == KindPermanent
	}
	return false
}

// permanentCodes 是永久性错误码集合。
//
// 依据 Srun 错误码语义人工整理(见 errors_map.go 的中文文案):
//   - 账号/凭据类:重试无意义
//   - 欠费/停用类:需要用户处理
//   - 认证系统不可用:等管理员
//
// 未列出的错误码一律按临时性处理(保守重试),避免因分类错误导致漏重连。
var permanentCodes = map[string]bool{
	// 账号不存在 / 已删除 / 资料被删
	"E2531": true, "E5992": true, "E6510": true, "E7001": true,
	// 密码错误 / 校验失败(注意:账号密码错误通常限次,反复重试会被锁)
	"E2553": true, "E6501": true, "E6506": true, "E2554": true,
	// 欠费 / 授权过期 / 账号被禁用
	"E2606": true, "E2536": true, "E6516": true, "E6517": true,
	"E6520": true, "E6508": true, "E3001": true, "E2617": true,
	// 认证系统被禁用
	"E2535": true, "E6500": true,
	// 客户端被禁止登录
	"E6515": true,
	// 参数/接口问题(重试无意义)
	"E5991": true, "E2607": true,
	// 需要绑定手机号等前置条件未满足
	"E2602": true, "E2611": true,
	// 第三方认证(LDAP)失败 —— 实际是账号或密码错误,重试无用
	"E2901": true,
}

// classifyNetworkError 判断网络类错误的类别。
//
// DNS 解析失败、连接超时、连接被拒 —— 都是临时性的(网络可能恢复)。
// TLS 证书错误 —— 永久性的(配置错了,重试无用)。
func classifyNetworkError(err error) ErrorKind {
	if err == nil {
		return KindUnknown
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return KindTemporary
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return KindPermanent
	}
	// 超时、连接拒绝、EOF 等 —— 临时
	var netErr net.Error
	if errors.As(err, &netErr) {
		return KindTemporary
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return KindTemporary
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "certificate") || strings.Contains(msg, "tls") {
		return KindPermanent
	}
	return KindTemporary
}

// classifyAuthError 对服务端返回的错误分类。
//
// code 是错误码(E2531 这类),message 是错误文案。
// 服务端有时只在 message 里给出英文错误串(如 some_parameter_error),
// 这时也要能归类 —— 只看 code 会把它误判成临时错误。
// containsAny 判断 s 是否包含 subs 中任一子串。
func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func classifyAuthError(code, message string) ErrorKind {
	if permanentCodes[code] {
		return KindPermanent
	}
	// 服务端只在错误文案里给出标识的情况
	if code == "" || code == "0" {
		switch {
		case strings.Contains(message, "parameter_error"):
			// 请求参数有问题(账号格式不对等),重试无用
			return KindPermanent
		case containsAny(message, "password", "密码", "bind", "账号或密码", "用户名或密码"):
			// 凭据相关(srun 返回英文,Dr.COM 返回中文文案)
			return KindPermanent
		}
	}
	if code == "" {
		return KindUnknown
	}
	return KindTemporary
}

// NewAuthError 构造一个按错误码分类的认证错误。
func NewAuthError(code, message string) error {
	return &AuthError{
		Kind:    classifyAuthError(code, message),
		Code:    code,
		Message: message,
	}
}

// NewNetworkError 构造一个网络错误。
func NewNetworkError(err error, message string) error {
	return &AuthError{
		Kind:    classifyNetworkError(err),
		Message: message,
		Err:     err,
	}
}
