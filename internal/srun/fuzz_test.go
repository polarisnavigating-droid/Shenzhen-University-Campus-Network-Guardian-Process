package srun

import (
	"encoding/json"
	"testing"
)

// FuzzParseConfigPage 模糊测试配置页解析。
// 目标:任意 HTML 输入都不能 panic。
func FuzzParseConfigPage(f *testing.F) {
	f.Add([]byte(`<script id="acid">1</script><script id="ip">"1.2.3.4"</script><div id="cliVersion">1.0</div>`))
	f.Add([]byte(""))
	f.Add([]byte("<html"))
	f.Add([]byte(`<script id="portal">{</script>`))
	f.Add([]byte("<script id='acid'>1</script>"))
	f.Add([]byte(`<SCRIPT ID="acid">1</SCRIPT>`))

	f.Fuzz(func(t *testing.T, data []byte) {
		// 不 panic 即可;解析失败是正常结果
		_, _ = ParseConfigPage(data)
	})
}

// FuzzJSONPResponse 模糊测试 JSONP 剥壳解析。
// 这是协议层最脆弱的入口 —— 服务端返回格式异常时不能崩溃。
func FuzzJSONPResponse(f *testing.F) {
	f.Add([]byte(`jsonp({"error":"ok"})`))
	f.Add([]byte("jsonp()"))
	f.Add([]byte("jsonp("))
	f.Add([]byte("jsonp"))
	f.Add([]byte(""))
	f.Add([]byte(`jsonp({"a":1})extra`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var dst map[string]any
		_ = parseJSONP(data, &dst)
	})
}

// FuzzNormalizeAcid 模糊测试 ac_id 解析。
func FuzzNormalizeAcid(f *testing.F) {
	f.Add([]byte("1"))
	f.Add([]byte(`"2"`))
	f.Add([]byte(""))
	f.Add([]byte(`"abc"`))
	f.Add([]byte("1e999"))
	f.Add([]byte("99999999999999999999999999"))

	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = normalizeAcid(data)
	})
}

// FuzzFlexInt 模糊测试数值解析:任意 JSON 值都不能 panic。
func FuzzFlexInt(f *testing.F) {
	f.Add([]byte("1"))
	f.Add([]byte(`"1"`))
	f.Add([]byte("null"))
	f.Add([]byte("[]"))
	f.Add([]byte("{}"))
	f.Add([]byte(`"1e999"`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var v flexInt
		_ = json.Unmarshal(data, &v)
		var s flexString
		_ = json.Unmarshal(data, &s)
		var n flexNumber
		_ = json.Unmarshal(data, &n)
	})
}
