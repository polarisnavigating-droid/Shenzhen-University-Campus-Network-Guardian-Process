package drcom

import (
	"context"
	"net/url"
	"testing"
)

// TestLoginSendsLocalIP 登录请求必须带 wlan_user_ip / wlan_ac_ip 等参数:
// 缺了它们服务器(nginx)直接返回 503,不返回 JSONP。
//
// IP 由调用方注入 —— 程序不能硬编码某台机器的地址。
func TestLoginSendsLocalIP(t *testing.T) {
	f := newFake(t, 200, jsonpBody(t, map[string]any{"result": 0, "msg": "账号不存在"}))

	err := f.client.Login(context.Background(), "u", "p", "")
	if err == nil {
		t.Fatal("应返回错误")
	}
	q := f.mu.Params
	for _, key := range []string{"wlan_user_ip", "wlan_ac_ip", "wlan_ac_name", "wlan_user_ipv6", "wlan_ap_mac"} {
		if _, ok := q[key]; !ok {
			t.Errorf("登录请求缺少参数 %q(缺了会拿到 HTTP 503)", key)
		}
	}
}

// TestLoginMissingIPStillBuildsRequest IP 取不到时不能把请求发出去
// (必然 503),而应给出明确错误。
func TestLoginMissingIPStillBuildsRequest(t *testing.T) {
	f := newFake(t, 200, jsonpBody(t, map[string]any{"result": 1, "msg": "ok"}))
	f.client.SetLocalIP(func() string { return "" }) // 模拟探测不到

	err := f.client.Login(context.Background(), "u", "p", "")
	if err == nil {
		t.Fatal("取不到本机 IP 时应报错")
	}
	if f.mu.Method != "" {
		t.Error("取不到 IP 时不应发出请求")
	}
}

// TestParseLocalIPFromInterfaces 从网卡列表里挑出可用地址。
func TestParseLocalIPFromInterfaces(t *testing.T) {
	cases := []struct {
		name string
		in   []iface
		want string
	}{
		{"单个 IPv4", []iface{{Name: "wlp0s20f3", Addrs: []string{"172.24.140.83/16"}}}, "172.24.140.83"},
		{"多个 IPv4 取第一个", []iface{
			{Name: "wlan", Addrs: []string{"172.24.140.83/16"}},
			{Name: "eth", Addrs: []string{"172.29.31.108/16"}},
		}, "172.24.140.83"},
		{"跳过回环", []iface{
			{Name: "lo", Addrs: []string{"127.0.0.1/8"}},
			{Name: "wlan", Addrs: []string{"172.24.140.83/16"}},
		}, "172.24.140.83"},
		{"跳过无地址网卡", []iface{{Name: "lo", Addrs: nil}}, ""},
		{"空列表", nil, ""},
		{"跳过 link-local", []iface{{Name: "eth", Addrs: []string{"169.254.1.1/16"}}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := pickLocalIP(c.in); got != c.want {
				t.Errorf("pickLocalIP = %q, want %q", got, c.want)
			}
		})
	}
}

// TestURLValuesEscaping 参数里的特殊字符要正确转义。
func TestURLValuesEscaping(t *testing.T) {
	v := url.Values{"user_password": {"p@ss&word=1"}}
	if got := v.Encode(); got != "user_password=p%40ss%26word%3D1" {
		t.Errorf("Encode = %q", got)
	}
}
