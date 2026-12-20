package platform

import "testing"

func TestParseNmcliOutput(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"当前连接宿舍", "no:DIRECT-NJLAPTOP\nyes:SZU_CTC&CMCC\nno:SZU_WIFI\n", "SZU_CTC&CMCC"},
		{"当前连接教学区", "yes:SZU_WIFI\nno:SZU_CTC&CMCC\n", "SZU_WIFI"},
		{"无活动连接", "no:a\nno:b\n", ""},
		{"空输出", "", ""},
		{"SSID 含转义冒号", "yes:My\\:Net\n", "My:Net"},
		{"SSID 前后无多余空格", "yes:  SZU_WIFI  \n", "SZU_WIFI"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := parseNmcliOutput(c.in); got != c.want {
				t.Errorf("parseNmcliOutput(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestParseNetshOutput(t *testing.T) {
	// 简体中文 Windows 的 netsh wlan show interfaces 输出(字段名 SSID 保持 ASCII)
	connected := "\r\n用户界面版本\t: 10\r\n\r\n有一个接口:\r\n\r\n" +
		"    名称                   : WLAN\r\n" +
		"    描述                  : Intel(R) Wi-Fi\r\n" +
		"    GUID                  : xxx\r\n" +
		"    状态                  : 已连接\r\n" +
		"    SSID                  : SZU_WIFI\r\n" +
		"    BSSID                 : aa:bb:cc:dd:ee:ff\r\n" +
		"    网络类型              : 基础结构\r\n"
	if got := parseNetshOutput(connected); got != "SZU_WIFI" {
		t.Errorf("已连接时应解析出 SSID,得到 %q", got)
	}

	// 英文版
	en := "\n    Name                   : Wi-Fi\n" +
		"    State                  : connected\n" +
		"    SSID                   : SZU_CTC&CMCC\n" +
		"    BSSID                  : aa:bb:cc:dd:ee:ff\n"
	if got := parseNetshOutput(en); got != "SZU_CTC&CMCC" {
		t.Errorf("英文版应解析出 SSID,得到 %q", got)
	}

	// 未连接:没有 SSID 行
	disconnected := "\n    State                  : disconnected\n"
	if got := parseNetshOutput(disconnected); got != "" {
		t.Errorf("未连接时应为空,得到 %q", got)
	}
}
