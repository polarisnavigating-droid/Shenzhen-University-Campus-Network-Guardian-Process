// WiFi SSID 探测:双区守护依赖它判断当前在哪个网络。
//
// 失败策略:任何探测失败都返回 "",调用方(router)把 "" 视为"未知网络",
// 走"两个协议都试"的兜底 —— 探测不出 SSID 时宁可多试,不可误判。
package platform

import (
	"os/exec"
	"strings"
)

// WiFiSSID 返回当前连接的 WiFi 名称。
// 未连 WiFi、命令不存在、探测失败均返回 ""。
func WiFiSSID() string {
	if IsWindows() {
		out, err := exec.Command("netsh", "wlan", "show", "interfaces").Output()
		if err != nil {
			return ""
		}
		return parseNetshOutput(string(out))
	}

	// Linux:首选 NetworkManager(nmcli,桌面发行版基本都有),
	// 退回 wireless-tools(iwgetid)。两个都没有 → 未知网络。
	if out, err := exec.Command("nmcli", "-t", "-f", "ACTIVE,SSID", "dev", "wifi").Output(); err == nil {
		if ssid := parseNmcliOutput(string(out)); ssid != "" {
			return ssid
		}
	}
	if out, err := exec.Command("iwgetid", "-r").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// parseNmcliOutput 解析 `nmcli -t -f ACTIVE,SSID dev wifi` 输出。
//
// 每行形如 "yes:名字" / "no:名字";-t 分隔模式下 SSID 里的冒号会被转义为 "\:"。
// 取第一个活动连接。
func parseNmcliOutput(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "yes:") {
			continue
		}
		return unescapeNmcli(strings.TrimSpace(strings.TrimPrefix(line, "yes:")))
	}
	return ""
}

// unescapeNmcli 还原 nmcli -t 输出里转义的反斜杠与冒号。
func unescapeNmcli(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case ':', '\\':
				b.WriteByte(s[i+1])
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// parseNetshOutput 解析 `netsh wlan show interfaces` 输出,取接口的 SSID。
//
// 简体中文与英文版字段名里 SSID 均保持 ASCII,格式为 "SSID : 值";
// BSSID 行也含 "SSID" 字样,必须排除。未连接时没有 SSID 行,返回 ""。
func parseNetshOutput(out string) string {
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "SSID") || strings.HasPrefix(trimmed, "BSSID") {
			continue
		}
		if i := strings.IndexByte(trimmed, ':'); i >= 0 {
			return strings.TrimSpace(trimmed[i+1:])
		}
	}
	return ""
}
