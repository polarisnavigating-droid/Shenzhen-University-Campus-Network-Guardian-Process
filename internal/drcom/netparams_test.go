package drcom

import "testing"

// TestParseNetParams 从认证页 URL 里解析网络参数。
//
// 用户从浏览器地址栏复制的是 /a79.htm?wlanuserip=...&wlanacip=... ,
// 这些是 Dr.COM 登录必需的网络参数 —— 服务器据此定位会话。
func TestParseNetParams(t *testing.T) {
	url := "http://172.30.255.42/a79.htm?wlanuserip=172.24.140.83&wlanacname=&wlanacip=172.30.255.41"
	p := parseNetParams(url)

	if p.UserIP != "172.24.140.83" {
		t.Errorf("UserIP = %q", p.UserIP)
	}
	if p.ACIP != "172.30.255.41" {
		t.Errorf("ACIP = %q", p.ACIP)
	}
	if p.ACName != "" {
		t.Errorf("ACName = %q, want 空", p.ACName)
	}
}

// 另一种参数顺序、大小写不同的写法也要认。
func TestParseNetParamsVariants(t *testing.T) {
	url := "http://172.30.255.42/a79.htm?wlanacip=172.30.255.41&wlanuserip=10.0.0.5"
	p := parseNetParams(url)
	if p.UserIP != "10.0.0.5" || p.ACIP != "172.30.255.41" {
		t.Errorf("参数顺序变化时解析失败: %+v", p)
	}
}

// URL 里没有这些参数时,字段留空(客户端会退回本机 IP 探测)。
func TestParseNetParamsEmpty(t *testing.T) {
	p := parseNetParams("http://172.30.255.42:801")
	if p.UserIP != "" || p.ACIP != "" {
		t.Errorf("无参数时应为空: %+v", p)
	}
}

// 网关地址参数名(wlanacname)保留原样。
func TestParseNetParamsACName(t *testing.T) {
	p := parseNetParams("http://x/a79.htm?wlanacname=CMCC&wlanuserip=1.2.3.4")
	if p.ACName != "CMCC" {
		t.Errorf("ACName = %q", p.ACName)
	}
}
