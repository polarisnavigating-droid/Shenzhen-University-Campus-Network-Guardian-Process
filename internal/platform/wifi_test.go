package platform

import "testing"

// TestParseNmcliDev 真实场景:nmcli 的 ACTIVE 列常为 no(多连接时),
// 必须用 DEVICE/STATE/CONNECTION 判据。
func TestParseNmcliDev(t *testing.T) {
	real := "wlp0s20f3:connected:SZU_CTC&CMCC\n" +
		"enx00e04c5e2730:connected:Wired connection 1\n" +
		"lo:connected (externally):lo\n" +
		"p2p-dev-wlp0s20f3:disconnected:\n" +
		"enp4s0:unavailable:\n"
	if got := parseNmcliDev(real); got != "SZU_CTC&CMCC" {
		t.Errorf("应解析出无线 SSID,得到 %q", got)
	}

	// 只有有线连接 → 没有 SSID
	onlyWired := "enp4s0:connected:Wired connection 1\n"
	if got := parseNmcliDev(onlyWired); got != "" {
		t.Errorf("只有有线时应为空,得到 %q", got)
	}

	// 无线在前、有线在后 → 取无线
	wirelessFirst := "wlp0s20f3:connected:SZU_WIFI\nenp4s0:connected:Wired connection 1\n"
	if got := parseNmcliDev(wirelessFirst); got != "SZU_WIFI" {
		t.Errorf("应取无线 SSID,得到 %q", got)
	}

	// 无连接
	if got := parseNmcliDev("enp4s0:unavailable:\n"); got != "" {
		t.Errorf("无连接时应为空,得到 %q", got)
	}

	// 空输出
	if got := parseNmcliDev(""); got != "" {
		t.Errorf("空输出应为空,得到 %q", got)
	}
}

// 有线在前、无线在后:也要能找到无线 SSID。
func TestParseNmcliDevWirelessAfterWired(t *testing.T) {
	in := "enp4s0:connected:Wired connection 1\nwlp0s20f3:connected:SZU_CTC&CMCC\n"
	if got := parseNmcliDev(in); got != "SZU_CTC&CMCC" {
		t.Errorf("应跳过有线取无线,得到 %q", got)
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
