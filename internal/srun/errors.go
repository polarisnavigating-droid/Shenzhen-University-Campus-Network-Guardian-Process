package srun

import "strings"

// lookupZh 在 zh-CN 字典中查错误码/消息;查不到时原样返回。
func lookupZh(s string) string {
	if v, ok := errZhCN[s]; ok {
		return v
	}
	return s
}

// meaningful 判断一个值是否携带信息。
//
// 服务端在某些失败路径下会返回数字 0 或 "ok" 作为 error 字段 ——
// 那是"没有具体错误码"而非错误码本身。原样显示会让用户看到
// "认证失败: 0(0)" 这种没法理解的提示。
func meaningful(s string) bool {
	switch s {
	case "", "0", "ok", "OK", "null", "nil":
		return false
	}
	return true
}

// FriendlyErr 把服务器响应翻译为可读错误文案。
// 优先级与原版 Translate.translateError 一致:
//
//	ploy_msg(且不以 E0000 开头) > E2901 特例(error_msg) > ecode > error_msg > error
//
// 与原版的差异:省略英文 camelCase 消息归一化(messageFormat),服务器在中文
// 环境下实际返回以 ecode 为主,原文回退已足够;如需完全对齐再补归一化即可。
func FriendlyErr(ployMsg, ecode, errorMsg, err string) string {
	if meaningful(ployMsg) && !strings.HasPrefix(ployMsg, "E0000") {
		return lookupZh(ployMsg)
	}
	if ecode == "E2901" {
		if meaningful(errorMsg) {
			return lookupZh(errorMsg)
		}
		return "第三方认证失败"
	}
	if meaningful(ecode) {
		return lookupZh(ecode)
	}
	if meaningful(errorMsg) {
		return lookupZh(errorMsg)
	}
	if meaningful(err) {
		return lookupZh(err)
	}
	// 全部字段都没有有效信息 —— 给一句能行动的话
	return "认证失败(服务端未返回具体原因)"
}
