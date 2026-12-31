package drcom

import (
	"net"
	"strings"
)

// iface 是网卡信息的最小抽象(便于测试)。
type iface struct {
	Name  string
	Addrs []string // CIDR 形式
}

// 本机 IP 探测:Dr.COM 的 login 接口必须带 wlan_user_ip / wlan_ac_ip,
// 缺了 nginx 直接返回 503(实测),拿不到 IP 就没法登录。
//
// 探测失败不是致命错误 —— 调用方决定降级策略。

// pickLocalIP 从网卡列表里挑一个可用于认证的 IPv4 地址。
//
// 跳过:回环(127.x)、link-local(169.254.x)、未分配地址(::)。
// 多网卡时取第一个 —— 认证走默认路由,通常就是它在承载流量。
func pickLocalIP(ifaces []iface) string {
	for _, f := range ifaces {
		for _, a := range f.Addrs {
			ip := a
			if i := strings.IndexByte(a, '/'); i >= 0 {
				ip = a[:i]
			}
			parsed := net.ParseIP(ip)
			if parsed == nil {
				continue
			}
			v4 := parsed.To4()
			if v4 == nil {
				continue // 跳过 IPv6
			}
			if v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsUnspecified() {
				continue
			}
			return v4.String()
		}
	}
	return ""
}

// localIP 探测本机 IPv4 地址(网卡遍历)。
func localIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	list := make([]iface, 0, len(ifaces))
	for _, f := range ifaces {
		if f.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := f.Addrs()
		if err != nil {
			continue
		}
		entry := iface{Name: f.Name}
		for _, a := range addrs {
			entry.Addrs = append(entry.Addrs, a.String())
		}
		list = append(list, entry)
	}
	return pickLocalIP(list)
}

// LocalIPFunc 返回本机 IPv4 的探测函数(测试可替换)。
type LocalIPFunc func() string

// defaultLocalIP 是生产环境用的探测实现。
func defaultLocalIP() string { return localIP() }
