package srun

import "strings"

// lookupZh 在 zh-CN 字典中查错误码/消息;查不到时原样返回。
func lookupZh(s string) string {
	if v, ok := errZhCN[s]; ok {
		return v
	}
	return s
}

// FriendlyErr 把服务器响应翻译为可读错误文案。
// 优先级与原版 Translate.translateError 一致:
//
//	ploy_msg(且不以 E0000 开头) > E2901 特例(error_msg) > ecode > error_msg > error
//
// 与原版的差异:省略英文 camelCase 消息归一化(messageFormat),服务器在中文
// 环境下实际返回以 ecode 为主,原文回退已足够;如需完全对齐再补归一化即可。
func FriendlyErr(ployMsg, ecode, errorMsg, err string) string {
	if ployMsg != "" && !strings.HasPrefix(ployMsg, "E0000") {
		return lookupZh(ployMsg)
	}
	if ecode == "E2901" {
		return lookupZh(errorMsg)
	}
	if ecode != "" {
		return lookupZh(ecode)
	}
	if errorMsg != "" {
		return lookupZh(errorMsg)
	}
	return lookupZh(err)
}
