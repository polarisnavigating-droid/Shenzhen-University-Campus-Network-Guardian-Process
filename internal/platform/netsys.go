package platform

import (
	"net"
	"syscall"
)

// BindToDevice 返回一个把 socket 绑定到指定网卡的 Control 函数。
//
// 为什么需要:多网卡场景下"绑定源 IP"还不够 —— 路由表里到目标的路径
// 仍可能走另一张网卡(默认路由)。那样会出现"源 IP 属于 WiFi、实际从
// 有线出去"的不匹配,内核会拒绝或直接超时(实测 i/o timeout)。
//
// 指定出口网卡后,路由按那张网卡走,源 IP 与实际出口一致。
//
// Windows 不支持 SO_BINDTODEVICE,返回 nil(调用方据此跳过)。
func BindToDevice(iface string) func(network, address string, c syscall.RawConn) error {
	if iface == "" || IsWindows() {
		return nil
	}
	return func(network, address string, c syscall.RawConn) error {
		var serr error
		err := c.Control(func(fd uintptr) {
			serr = setBindToDevice(int(fd), iface)
		})
		if err != nil {
			return err
		}
		return serr
	}
}

// InterfaceForIP 找出持有该 IPv4 地址的网卡名。
//
// 找不到时返回空字符串(调用方跳过出口绑定)。
func InterfaceForIP(ip string) string {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return ""
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if ipNet.IP.Equal(parsed) {
				return iface.Name
			}
		}
	}
	return ""
}
