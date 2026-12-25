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
	//
	// 用 `dev` 而非 `dev wifi`:后者只列无线设备,活动状态不稳;
	// `dev` 能同时覆盖有线与无线,配合 STATE/CONNECTION 更可靠。
	if out, err := exec.Command("nmcli", "-t", "-f", "DEVICE,STATE,CONNECTION", "dev").Output(); err == nil {
		if ssid := parseNmcliDev(string(out)); ssid != "" {
			return ssid
		}
	}
	if out, err := exec.Command("iwgetid", "-r").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// parseNmcliDev 解析 `nmcli -t -f DEVICE,STATE,CONNECTION dev` 输出,
// 返回第一个已连接设备的连接名(SSID)。
//
// 不用 `dev wifi` 的 ACTIVE 列:它表示"是否为默认活动连接",
// 在 NetworkManager 多连接场景下常为 no,即使设备确实已连上。
// STATE=connected + CONNECTION 非空才是可靠判据。
func parseNmcliDev(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) < 3 {
			continue
		}
		state, conn := parts[1], parts[2]
		if !strings.HasPrefix(state, "connected") {
			continue
		}
		conn = strings.TrimSpace(conn)
		if conn == "" {
			continue
		}
		// 有线连接的 CONNECTION 是 "Wired connection 1" 之类,不是 SSID ——
		// 跳过它继续找,别因为插着网线就漏掉无线
		if isWiredProfile(conn) {
			continue
		}
		return unescapeNmcli(conn)
	}
	return ""
}

// isWiredProfile 判断连接名是否为有线连接配置(不是 SSID)。
func isWiredProfile(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "wired") || strings.HasPrefix(lower, "有线")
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
