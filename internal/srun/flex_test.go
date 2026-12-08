package srun

import (
	"encoding/json"
	"testing"
)

// Srun 服务端在不同版本/配置下会把数值返回成 JSON 数字或 JSON 字符串,
// 两种都必须能解析(真实服务器 online_device_total 返回的是 "1")。
func TestFlexIntUnmarshal(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{`1`, 1},
		{`"1"`, 1},
		{`0`, 0},
		{`"0"`, 0},
		{`null`, 0},
		{`""`, 0},
		{`"12"`, 12},
		{`123`, 123},
		{`"1.0"`, 1},
		{`1.9`, 1},
	}
	for _, c := range cases {
		var f flexInt
		if err := json.Unmarshal([]byte(c.in), &f); err != nil {
			t.Errorf("flexInt(%s) 报错: %v", c.in, err)
			continue
		}
		if f.Int() != c.want {
			t.Errorf("flexInt(%s) = %d, want %d", c.in, f.Int(), c.want)
		}
	}
}

func TestFlexIntInvalid(t *testing.T) {
	var f flexInt
	if err := json.Unmarshal([]byte(`"abc"`), &f); err == nil {
		t.Error("非数字字符串应报错")
	}
}

func TestFlexNumberPreservesDecimal(t *testing.T) {
	cases := []struct{ in, want string }{
		{`12.5`, "12.5"},
		{`"12.5"`, "12.5"},
		{`0`, "0"},
		{`"0"`, "0"},
		{`null`, ""},
	}
	for _, c := range cases {
		var f flexNumber
		if err := json.Unmarshal([]byte(c.in), &f); err != nil {
			t.Errorf("flexNumber(%s) 报错: %v", c.in, err)
			continue
		}
		if f.String() != c.want {
			t.Errorf("flexNumber(%s) = %q, want %q", c.in, f.String(), c.want)
		}
	}
}

// 真实服务端响应的字段形状(数值以字符串返回)必须能完整解析。
func TestFlexStringAcceptsNumberAndString(t *testing.T) {
	cases := map[string]string{
		`"abc"`:   "abc",
		`123`:     "123",
		`"123"`:   "123",
		`""`:      "",
		`null`:    "",
		`0`:       "0",
		`"E2531"`: "E2531",
	}
	for in, want := range cases {
		var f flexString
		if err := json.Unmarshal([]byte(in), &f); err != nil {
			t.Errorf("flexString(%s) 报错: %v", in, err)
			continue
		}
		if string(f) != want {
			t.Errorf("flexString(%s) = %q, want %q", in, f, want)
		}
	}
	// 底层是 string,可直接与字面量比较(业务代码依赖这一点)
	var f flexString
	_ = json.Unmarshal([]byte(`"ok"`), &f)
	if f != "ok" {
		t.Errorf("与字面量比较失败: %q", f)
	}
}

// 真实 bug:服务端在错误响应里把 ecode 返回成数字,string 类型会解析失败
// (旧版本因此连续失败 122 次后守护进程退出)。
func TestRespAcceptsNumericEcode(t *testing.T) {
	raw := `{"error":"not_online","ecode":2531,"error_msg":"user not found","online_ip":"::"}`
	var res userInfoResp
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		t.Fatalf("ecode 为数字时应能解析: %v", err)
	}
	if string(res.Ecode) != "2531" {
		t.Errorf("Ecode = %q, want 2531", res.Ecode)
	}
	// 错误码翻译应能命中(字典键是 "E2531" 这类形式,这里只验证解析不报错)
	if string(res.Error) != "not_online" {
		t.Errorf("Error = %q", res.Error)
	}
}

func TestChallengeRespAcceptsNumericEcode(t *testing.T) {
	raw := `{"error":"E2531","ecode":2531,"error_msg":"x","challenge":"","exptime":600}`
	var res challengeResp
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		t.Fatalf("challengeResp 解析失败: %v", err)
	}
	if string(res.Ecode) != "2531" {
		t.Errorf("Ecode = %q", res.Ecode)
	}
	if res.Exptime.Int() != 600 {
		t.Errorf("Exptime = %d", res.Exptime.Int())
	}
}

func TestUserInfoRespAcceptsStringNumbers(t *testing.T) {
	raw := `{
		"error": "ok", "online_ip": "172.28.145.79", "user_mac": "AA:BB:CC:DD:EE:FF",
		"real_name": "张三", "user_name": "20240028", "domain": "",
		"products_name": "校园网", "billing_name": "免费",
		"user_balance": "12.5", "sum_bytes": "104857600", "sum_seconds": "3661",
		"remain_bytes": "0", "remain_seconds": "0", "online_device_total": "1"
	}`
	var res userInfoResp
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if res.Username != "20240028" {
		t.Errorf("Username = %q", res.Username)
	}
	if res.OnlineDeviceTotal.Int() != 1 {
		t.Errorf("OnlineDeviceTotal = %d", res.OnlineDeviceTotal.Int())
	}
	if res.SumBytes.Int() != 104857600 {
		t.Errorf("SumBytes = %d", res.SumBytes.Int())
	}
	if res.Balance.String() != "12.5" {
		t.Errorf("Balance = %q", res.Balance.String())
	}
}
